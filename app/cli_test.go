package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

// runTestCLI drives the real command tree with buffers, no process and no
// running server.
func runTestCLI(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := runCLIWith(args, &out, &errOut)
	return out.String(), errOut.String(), code
}

type testEnvelope struct {
	OK    bool            `json:"ok"`
	Data  json.RawMessage `json:"data"`
	Error *testErrorBody  `json:"error"`
}

type testErrorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// decodeEnvelope proves the contract's first half: exactly one JSON object.
func decodeEnvelope(t *testing.T, out string) testEnvelope {
	t.Helper()
	var env testEnvelope
	decoder := json.NewDecoder(strings.NewReader(out))
	if err := decoder.Decode(&env); err != nil {
		t.Fatalf("decode envelope: %v (output %q)", err, out)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		t.Fatalf("stdout held more than one JSON value: %q", out)
	}
	return env
}

func TestExitCodeMapping(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"runtime", failedf("boom"), exitFailure},
		{"usage", usagef("bad flag"), exitUsage},
		{"unauthorized", authf("no token"), exitAuth},
		{"forbidden", forbiddenf("denied"), exitAuth},
		{"reported", &cliError{Code: exitFailure, Reported: true},
			exitFailure},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			got := newCLIEnv(&out, &errOut).finish(tc.err)
			if got != tc.want {
				t.Fatalf("finish = %d, want %d", got, tc.want)
			}
			if tc.name == "reported" && (out.Len() != 0 ||
				errOut.Len() != 0) {
				t.Fatalf("reported error wrote %q %q",
					out.String(), errOut.String())
			}
		})
	}
}

func TestJSONEnvelope(t *testing.T) {
	out, _, code := runTestCLI(t, "capabilities", "--json")
	if code != exitOK {
		t.Fatalf("exit = %d", code)
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &keys); err != nil {
		t.Fatalf("envelope is not JSON: %v", err)
	}
	for _, key := range []string{"ok", "data", "error"} {
		if _, ok := keys[key]; !ok {
			t.Errorf("envelope has no %q key", key)
		}
	}
	if string(keys["error"]) != "null" {
		t.Fatalf("error = %s, want null", keys["error"])
	}
	env := decodeEnvelope(t, out)
	if !env.OK || env.Error != nil || len(env.Data) == 0 {
		t.Fatalf("envelope = %+v", env)
	}
}

func TestCapabilitiesJSON(t *testing.T) {
	out, errOut, code := runTestCLI(t, "capabilities", "--json")
	if code != exitOK {
		t.Fatalf("exit = %d, stderr = %q", code, errOut)
	}
	env := decodeEnvelope(t, out)
	if !env.OK || env.Error != nil {
		t.Fatalf("envelope = %+v", env)
	}
	var node capNode
	if err := json.Unmarshal(env.Data, &node); err != nil {
		t.Fatalf("decode data: %v", err)
	}
	if node.Name != "genui" {
		t.Fatalf("root name = %q", node.Name)
	}
	want := []string{"api", "capabilities", "card", "doctor",
		"healthcheck", "roles", "serve", "template", "test"}
	got := make(map[string]capNode, len(node.Commands))
	for _, cmd := range node.Commands {
		got[cmd.Name] = cmd
	}
	for _, name := range want {
		if _, ok := got[name]; !ok {
			t.Errorf("capabilities missing %q", name)
		}
	}
	if len(node.Flags) == 0 {
		t.Error("root published no flags")
	}
	card, ok := got["card"]
	if !ok {
		t.Fatal("no card node")
	}
	send, ok := findCapNode(card, "send")
	if !ok {
		t.Fatal("no card send node")
	}
	if !send.Mutates {
		t.Error("card send should be marked mutating")
	}
	if send.Use == "" || send.Short == "" {
		t.Error("card send has no use line or short description")
	}
}

func findCapNode(node capNode, name string) (capNode, bool) {
	for _, child := range node.Commands {
		if child.Name == name {
			return child, true
		}
	}
	return capNode{}, false
}

func TestPlainOutput(t *testing.T) {
	out, _, code := runTestCLI(t, "capabilities", "--plain")
	if code != exitOK {
		t.Fatalf("exit = %d", code)
	}
	if strings.Contains(out, "\x1b[") {
		t.Fatal("plain output carries ANSI")
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) < 9 {
		t.Fatalf("only %d lines", len(lines))
	}
	found := false
	for _, line := range lines {
		fields := strings.Split(line, "\t")
		if len(fields) != 3 {
			t.Fatalf("row %q has %d fields", line, len(fields))
		}
		if fields[0] == "genui card send" && fields[1] == "yes" {
			found = true
		}
	}
	if !found {
		t.Fatal("card send row missing from plain output")
	}
}

func TestGroupCommandJSONIsOneEnvelope(t *testing.T) {
	out, _, code := runTestCLI(t, "card", "--json")
	if code != exitOK {
		t.Fatalf("exit = %d", code)
	}
	env := decodeEnvelope(t, out)
	var node capNode
	if err := json.Unmarshal(env.Data, &node); err != nil {
		t.Fatalf("decode group data: %v", err)
	}
	if node.Name != "card" || len(node.Commands) != 3 {
		t.Fatalf("group node = %+v", node)
	}
}

func TestDryRunMakesNoRequest(t *testing.T) {
	var mu sync.Mutex
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			hits++
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
		}))
	defer server.Close()

	out, _, code := runTestCLI(t, "card", "send", cardKindDefault,
		"--dry-run", "--base-url", server.URL)
	if code != exitOK {
		t.Fatalf("card send dry-run exit = %d", code)
	}
	if !strings.Contains(out, "POST") ||
		!strings.Contains(out, instancesPath) {
		t.Fatalf("preview = %q", out)
	}
	jsonOut, _, code := runTestCLI(t, "card", "send", cardKindDefault,
		"--json", "--dry-run", "--base-url", server.URL)
	if code != exitOK {
		t.Fatalf("json dry-run exit = %d", code)
	}
	env := decodeEnvelope(t, jsonOut)
	var payload struct {
		DryRun bool   `json:"dry_run"`
		Method string `json:"method"`
		Path   string `json:"path"`
	}
	if err := json.Unmarshal(env.Data, &payload); err != nil {
		t.Fatalf("decode preview: %v", err)
	}
	if !payload.DryRun || payload.Method != http.MethodPost ||
		payload.Path != instancesPath {
		t.Fatalf("preview payload = %+v", payload)
	}

	if _, _, code := runTestCLI(t, "roles", "grant",
		"someone@example.com", "operator", "--dry-run",
		"--base-url", server.URL); code != exitOK {
		t.Fatalf("roles grant dry-run exit = %d", code)
	}

	mu.Lock()
	defer mu.Unlock()
	if hits != 0 {
		t.Fatalf("dry-run made %d requests", hits)
	}
}

func TestUnknownCommandExitsUsage(t *testing.T) {
	out, errOut, code := runTestCLI(t, "bogus-command")
	if code != exitUsage {
		t.Fatalf("exit = %d, want %d", code, exitUsage)
	}
	if out != "" {
		t.Fatalf("stdout = %q, want empty", out)
	}
	if !strings.Contains(errOut, "unknown command") {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestUnknownCommandJSONEnvelope(t *testing.T) {
	out, _, code := runTestCLI(t, "bogus-command", "--json")
	if code != exitUsage {
		t.Fatalf("exit = %d", code)
	}
	env := decodeEnvelope(t, out)
	if env.OK || env.Error == nil {
		t.Fatalf("envelope = %+v", env)
	}
	if env.Error.Code != "usage" {
		t.Fatalf("code = %q", env.Error.Code)
	}
}

func TestJSONAndPlainAreMutuallyExclusive(t *testing.T) {
	if _, _, code := runTestCLI(t, "capabilities", "--json",
		"--plain"); code != exitUsage {
		t.Fatalf("exit = %d, want %d", code, exitUsage)
	}
}

func TestCardListSendsBearerToken(t *testing.T) {
	t.Setenv(tokenEnv, "test-token")
	var mu sync.Mutex
	var path, auth string
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			path, auth = r.URL.Path, r.Header.Get("Authorization")
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"apps":[{"slug":"counter",` +
				`"title":"Counter","actions":["view"]}]}`))
		}))
	defer server.Close()

	out, errOut, code := runTestCLI(t, "card", "list", "--plain",
		"--base-url", server.URL)
	if code != exitOK {
		t.Fatalf("exit = %d, stderr = %q", code, errOut)
	}
	mu.Lock()
	gotPath, gotAuth := path, auth
	mu.Unlock()
	if gotPath != "/api/genui/apps" {
		t.Fatalf("path = %q", gotPath)
	}
	if gotAuth != "Bearer test-token" {
		t.Fatalf("authorization = %q", gotAuth)
	}
	if !strings.HasPrefix(out, "counter\tCounter\tview") {
		t.Fatalf("stdout = %q", out)
	}
}

func TestHealthcheckSucceedsQuietly(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/health" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.WriteHeader(http.StatusOK)
		}))
	defer server.Close()

	t.Setenv("GENUI_HEALTH_URL", server.URL+"/health")
	out, _, code := runTestCLI(t, "healthcheck")
	if code != exitOK {
		t.Fatalf("exit = %d", code)
	}
	if out != "" {
		t.Fatalf("stdout = %q, want empty", out)
	}
	t.Setenv("GENUI_HEALTH_URL", server.URL+"/absent")
	if _, _, code := runTestCLI(t, "healthcheck"); code != exitFailure {
		t.Fatalf("missing endpoint exit = %d", code)
	}
}

func TestAPIWritesStatusToStderr(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTeapot)
			_, _ = w.Write([]byte(`{"error":"nope"}`))
		}))
	defer server.Close()

	out, errOut, code := runTestCLI(t, "api", "get", "/anything",
		"--base-url", server.URL)
	if code != exitOK {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(errOut, "418") {
		t.Fatalf("stderr = %q, want the status line", errOut)
	}
	if !strings.Contains(out, `"error":"nope"`) {
		t.Fatalf("stdout = %q", out)
	}
	if strings.Contains(out, "418") {
		t.Fatalf("stdout carries the status: %q", out)
	}
}

func TestTierRecords(t *testing.T) {
	var out, errOut bytes.Buffer
	env := newCLIEnv(&out, &errOut)
	env.opts.json = true
	records := []tierRecord{
		{Tier: "unit", Status: "ok", DurationMS: 12, Failures: []string{}},
		{Tier: "smoke", Status: "fail", DurationMS: 3,
			Failures: []string{"GET /health: HTTP 500"}},
	}
	err := env.tierReport(records)
	var coded *cliError
	if !errors.As(err, &coded) || coded.Code != exitFailure ||
		!coded.Reported {
		t.Fatalf("tierReport error = %v", err)
	}
	envelope := decodeEnvelope(t, out.String())
	if envelope.OK || envelope.Error == nil ||
		envelope.Error.Code != "tier-failed" {
		t.Fatalf("envelope = %+v", envelope)
	}
	var payload struct {
		Tiers []tierRecord `json:"tiers"`
	}
	if err := json.Unmarshal(envelope.Data, &payload); err != nil {
		t.Fatalf("decode tiers: %v", err)
	}
	if len(payload.Tiers) != 2 {
		t.Fatalf("tiers = %d", len(payload.Tiers))
	}
	first, second := payload.Tiers[0], payload.Tiers[1]
	if first.Status != "ok" || first.DurationMS != 12 {
		t.Fatalf("first record = %+v", first)
	}
	if second.Status != "fail" || len(second.Failures) != 1 {
		t.Fatalf("second record = %+v", second)
	}
}

func TestMergeRoles(t *testing.T) {
	cases := []struct {
		name    string
		current []string
		wanted  []string
		add     bool
		want    []string
	}{
		{"add new", []string{"viewer"}, []string{"operator"}, true,
			[]string{"viewer", "operator"}},
		{"add existing", []string{"viewer"}, []string{"viewer"}, true,
			[]string{"viewer"}},
		{"remove one", []string{"viewer", "admin"}, []string{"viewer"},
			false, []string{"admin"}},
		{"case-insensitive remove", []string{"Viewer"}, []string{"viewer"},
			false, []string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := mergeRoles(tc.current, tc.wanted, tc.add)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("mergeRoles = %v, want %v", got, tc.want)
			}
		})
	}
}
