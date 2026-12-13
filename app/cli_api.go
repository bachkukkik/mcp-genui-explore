// genui api — the escape hatch.
//
// Any path on --base-url, any method, the same bearer token. The status line
// goes to stderr and the body to stdout, so a 404 body is still visible. An
// HTTP response is a completed call even at 4xx or 5xx, so the exit code
// stays 0 and the status line carries the outcome; credentials are never
// hidden, only the route list would be.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/spf13/cobra"
)

func newAPICmd(env *cliEnv) *cobra.Command {
	var body string
	cmd := &cobra.Command{
		Use:   "api <method> <path>",
		Short: "Call any endpoint; status to stderr, body to stdout",
		Long: "A raw authenticated call to any path on --base-url. Use it " +
			"when no command covers an endpoint yet: the CLI never hides " +
			"a route. --data sends a body.",
		Args:        exactArgs(2, "api <method> <path>"),
		Annotations: mutatesState(),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAPI(env, args[0], args[1], body)
		},
	}
	cmd.Flags().StringVar(&body, "data", "",
		"request body, JSON when valid and text otherwise")
	return cmd
}

func runAPI(env *cliEnv, method, path, body string) error {
	method = strings.ToUpper(method)
	if env.opts.dryRun {
		var shown any
		if body != "" {
			shown = body
		}
		return env.preview(method, path, shown)
	}
	var payload []byte
	contentType := "application/json"
	if body != "" {
		payload = []byte(body)
		if !json.Valid(payload) {
			contentType = "text/plain; charset=utf-8"
		}
	}
	status, raw, err := env.requestRaw(method, path, payload, contentType)
	if err != nil {
		return err
	}
	line := fmt.Sprintf("%d %s", status, http.StatusText(status))
	fmt.Fprintln(env.err, line)
	if env.opts.json {
		return env.emitOK(map[string]any{
			"status": status,
			"body":   asJSON(raw),
		})
	}
	if env.opts.plain {
		env.writeRows(apiRows(raw))
		return nil
	}
	if len(raw) == 0 {
		return nil
	}
	if _, err := env.out.Write(raw); err != nil {
		return failedf("write body: %v", err)
	}
	if !bytes.HasSuffix(raw, []byte("\n")) {
		fmt.Fprintln(env.out)
	}
	return nil
}

// apiRows renders a raw body as one single-column row per line, which is
// what --plain promises: no header, no reformatting.
func apiRows(raw []byte) [][]string {
	text := strings.TrimSuffix(string(raw), "\n")
	if text == "" {
		return [][]string{}
	}
	lines := strings.Split(text, "\n")
	rows := make([][]string, 0, len(lines))
	for _, line := range lines {
		rows = append(rows, []string{line})
	}
	return rows
}
