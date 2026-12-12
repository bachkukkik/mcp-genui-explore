// The agent-facing output contract for the genui CLI.
//
// stdout carries data only: logs, progress and diagnostics go to stderr, so
// a caller pipes stdout into a parser without stripping noise. One invocation
// writes one result — a JSON envelope under --json, tab-separated rows under
// --plain, or a short human rendering otherwise. The envelope never changes
// shape:
//
//	{"ok": true, "data": ..., "error": null}
//	{"ok": false, "data": null, "error": {"code": "...", "message": "..."}}
//
// `code` is a stable machine token (usage, unauthorized, forbidden, failed,
// http-status, doctor-failed, tier-failed), so an agent branches on it, never
// on prose. `data` is the command's payload, exactly as `genui capabilities
// --json` documents it.
//
// Exit codes are part of the contract: 0 success, 1 runtime failure, 2 usage
// error, 3 authentication or authorization failure. A command signals 2 or 3
// by returning a *cliError carrying that Code; anything else is a runtime
// failure.
//
// --dry-run is honoured by every mutating command: it prints the method and
// path it would call and exits 0 without opening a connection. The CLI never
// prompts on stdin, and --yes is accepted silently for symmetry with
// interactive tools.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	// exitOK is a completed command.
	exitOK = 0
	// exitFailure is a runtime failure: the call ran and something broke.
	exitFailure = 1
	// exitUsage is a malformed invocation: bad flag, command or argument.
	exitUsage = 2
	// exitAuth is a missing or rejected credential.
	exitAuth = 3
)

const (
	// defaultBaseURL is where a local serve listens (PocketBase's default).
	defaultBaseURL = "http://127.0.0.1:8090"
	// defaultTimeout bounds every HTTP call this CLI makes.
	defaultTimeout = 10 * time.Second
	// healthTimeout matches the historical healthcheck probe.
	healthTimeout = 2 * time.Second
	// maxBodyBytes caps one response body read, so no call is unbounded.
	maxBodyBytes = 4 << 20
	// tokenEnv names the bearer token every authenticated call uses.
	tokenEnv = "GENUI_TOKEN"
)

// cliOptions holds the global flags. Every command reads them from the one
// cliEnv it was built with, never from package state, so tests stay parallel
// safe.
type cliOptions struct {
	json    bool
	plain   bool
	dryRun  bool
	yes     bool
	baseURL string
}

// cliEnv carries the output streams and parsed flags through the command tree.
type cliEnv struct {
	out  io.Writer
	err  io.Writer
	opts cliOptions
}

func newCLIEnv(out, errOut io.Writer) *cliEnv {
	return &cliEnv{
		out:  out,
		err:  errOut,
		opts: cliOptions{baseURL: defaultBaseURL},
	}
}

// colour reports whether ANSI colour may be written. NO_COLOR wins, a stream
// that is not a terminal loses, and --plain/--json are always plain text.
func (e *cliEnv) colour() bool {
	if e.opts.plain || e.opts.json || os.Getenv("NO_COLOR") != "" {
		return false
	}
	file, ok := e.out.(*os.File)
	if !ok {
		return false
	}
	info, err := file.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

// cliError is a failure with a contract exit code and a machine token.
// Reported means the command already wrote its result, so the entry point
// must only map the code and stay quiet on both streams.
type cliError struct {
	Code     int
	ID       string
	Message  string
	Reported bool
}

func (c *cliError) Error() string { return c.Message }

func usagef(format string, args ...any) error {
	return &cliError{Code: exitUsage, ID: "usage",
		Message: fmt.Sprintf(format, args...)}
}

func authf(format string, args ...any) error {
	return &cliError{Code: exitAuth, ID: "unauthorized",
		Message: fmt.Sprintf(format, args...)}
}

func forbiddenf(format string, args ...any) error {
	return &cliError{Code: exitAuth, ID: "forbidden",
		Message: fmt.Sprintf(format, args...)}
}

func failedf(format string, args ...any) error {
	return &cliError{Code: exitFailure, ID: "failed",
		Message: fmt.Sprintf(format, args...)}
}

// cliEnvelope is the one JSON object a --json invocation writes.
type cliEnvelope struct {
	OK    bool          `json:"ok"`
	Data  any           `json:"data"`
	Error *cliErrorBody `json:"error"`
}

type cliErrorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *cliEnv) emit(env cliEnvelope) error {
	encoder := json.NewEncoder(e.out)
	encoder.SetEscapeHTML(false)
	return encoder.Encode(env)
}

func (e *cliEnv) emitOK(data any) error {
	return e.emit(cliEnvelope{OK: true, Data: data})
}

func (e *cliEnv) emitFail(id, message string, data any) error {
	return e.emit(cliEnvelope{Data: data,
		Error: &cliErrorBody{Code: id, Message: message}})
}

// writeRows is --plain: tab-separated values, no header, no ANSI.
func (e *cliEnv) writeRows(rows [][]string) {
	for _, row := range rows {
		fmt.Fprintln(e.out, strings.Join(row, "\t"))
	}
}

// report writes one successful result in the selected output mode. data is
// the JSON payload, rows the --plain rendering, and human the default view.
func (e *cliEnv) report(data any, rows [][]string, human func()) error {
	switch {
	case e.opts.json:
		return e.emitOK(data)
	case e.opts.plain:
		e.writeRows(rows)
		return nil
	}
	if human != nil {
		human()
	}
	return nil
}

// finish maps an execution error to its exit code and reports it. A typed
// *cliError keeps its own code and token; anything else is a runtime
// failure. An untyped "unknown command" is a usage error, the one shape
// cobra produces without passing through our validators.
func (e *cliEnv) finish(err error) int {
	code, id, message := exitFailure, "failed", err.Error()
	var coded *cliError
	if errors.As(err, &coded) {
		code, id, message = coded.Code, coded.ID, coded.Message
		if coded.Reported {
			return code
		}
	} else if strings.Contains(message, "unknown command") {
		code, id = exitUsage, "usage"
	}
	if e.opts.json {
		_ = e.emitFail(id, message, nil)
		return code
	}
	fmt.Fprintln(e.err, "genui:", message)
	if code == exitUsage {
		fmt.Fprintln(e.err, `run "genui --help" for usage`)
	}
	return code
}

// preview is --dry-run for an HTTP call: it states the method and path the
// command would use and never opens a connection.
func (e *cliEnv) preview(method, path string, body any) error {
	payload := map[string]any{
		"dry_run": true, "method": method, "path": path,
	}
	if body != nil {
		payload["body"] = body
	}
	switch {
	case e.opts.json:
		return e.emitOK(payload)
	case e.opts.plain:
		fmt.Fprintf(e.out, "dry-run\t%s\t%s\n", method, path)
	default:
		fmt.Fprintf(e.out, "dry-run: %s %s\n", method, path)
	}
	return nil
}

// previewArgv is --dry-run for a command that runs a program, not a request.
func (e *cliEnv) previewArgv(argv []string) error {
	line := strings.Join(argv, " ")
	switch {
	case e.opts.json:
		return e.emitOK(map[string]any{
			"dry_run": true, "command": line,
		})
	case e.opts.plain:
		fmt.Fprintf(e.out, "dry-run\t%s\n", line)
	default:
		fmt.Fprintf(e.out, "dry-run: %s\n", line)
	}
	return nil
}

// token returns GENUI_TOKEN, or "" when unset. Read per call so a test can
// set it without touching process-wide state at init.
func (e *cliEnv) token() string { return os.Getenv(tokenEnv) }

// requireToken is the admin surface's precondition: no token, exit 3, before
// any request leaves the process.
func (e *cliEnv) requireToken() error {
	if e.token() == "" {
		return authf("%s is not set", tokenEnv)
	}
	return nil
}

// url resolves a path against --base-url. An absolute URL passes through,
// which is what makes `genui api` a real escape hatch.
func (e *cliEnv) url(path string) string {
	if strings.HasPrefix(path, "http://") ||
		strings.HasPrefix(path, "https://") {
		return path
	}
	return strings.TrimRight(e.opts.baseURL, "/") + "/" +
		strings.TrimLeft(path, "/")
}

// request performs one authenticated JSON call and returns the status and
// body. The caller decides whether the status is an error, because `genui
// api` must show a 404 body rather than swallow it.
func (e *cliEnv) request(method, path string, body any) (int, []byte, error) {
	var payload []byte
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, nil, failedf("encode body: %v", err)
		}
		payload = raw
	}
	return e.requestRaw(method, path, payload, "application/json")
}

func (e *cliEnv) requestRaw(method, path string,
	payload []byte, contentType string) (int, []byte, error) {

	var reader io.Reader
	if payload != nil {
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequest(method, e.url(path), reader)
	if err != nil {
		return 0, nil, usagef("%v", err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Accept", "application/json")
	if token := e.token(); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{Timeout: defaultTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, failedf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return resp.StatusCode, nil, failedf("read body: %v", err)
	}
	return resp.StatusCode, raw, nil
}

// statusError maps a non-2xx response onto the contract: 401 and 403 are
// credential failures (3), everything else is a runtime failure (1).
func statusError(method, path string, status int, body []byte) error {
	detail := snippet(body)
	switch status {
	case http.StatusUnauthorized:
		return authf("%s %s: HTTP %d %s", method, path, status, detail)
	case http.StatusForbidden:
		return forbiddenf("%s %s: HTTP %d %s", method, path, status, detail)
	}
	return &cliError{Code: exitFailure, ID: "http-status",
		Message: fmt.Sprintf("%s %s: HTTP %d %s", method, path, status,
			detail)}
}

// decodeBody parses a JSON response into v.
func decodeBody(raw []byte, v any) error {
	if err := json.Unmarshal(raw, v); err != nil {
		return failedf("decode response: %v", err)
	}
	return nil
}

// asJSON keeps a body that is already JSON as JSON, and falls back to text.
// It is what makes `genui api` honest about any endpoint, not just ours.
func asJSON(raw []byte) any {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return ""
	}
	var value any
	if err := json.Unmarshal(trimmed, &value); err == nil {
		return value
	}
	return string(trimmed)
}

// snippet collapses a body to one short line for an error message.
func snippet(body []byte) string {
	text := strings.Join(strings.Fields(string(body)), " ")
	if len(text) > 200 {
		return text[:200] + "..."
	}
	return text
}

// printJSON writes one indented JSON value followed by a newline.
func printJSON(out io.Writer, value any) {
	encoder := json.NewEncoder(out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	_ = encoder.Encode(value)
}
