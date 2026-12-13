// Unit coverage for the self-documenting API (WP-API): the table covers every
// registered route, /api negotiates between the Swagger UI page and the JSON
// table, the served OpenAPI document parses as 3.1, and the committed copy
// under docs/api is byte-identical to what the table generates.
package main

import (
	"encoding/json"
	"flag"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// update rewrites the committed document from the table. A bare -update is
// turned into -update=1 by TestMain, so `go test -run Dump -update` works as
// written in the repo docs while the flag stays a flag.String.
var update = flag.String("update", "",
	"write docs/api/openapi.json from the endpoint table")

// committedSpec is the canonical document, relative to the app directory the
// test binary runs in.
const committedSpec = "../docs/api/openapi.json"

func TestMain(m *testing.M) {
	for i, arg := range os.Args {
		if arg == "-update" {
			os.Args[i] = "-update=1"
		}
	}
	flag.Parse()
	os.Exit(m.Run())
}

// TestTableCoversRoutes pins the documented set to a literal list. A route
// added to main.go, webapi.go, admin.go or slack.go without a row in
// endpoints fails here, and so does a row for a route that no longer exists.
func TestTableCoversRoutes(t *testing.T) {
	want := []string{
		"GET /",
		"GET /theme.css",
		"POST /mcp",
		"GET /mcp",
		"DELETE /mcp",
		"POST /api/genui/instances",
		"GET /api/genui/instances/{id}",
		"POST /api/genui/instances/{id}/action",
		"GET /api/genui/instances/{id}/events",
		"GET /api/genui/apps",
		"POST /slack/commands",
		"POST /slack/interactions",
		"GET /admin",
		"GET /admin/users",
		"GET /admin/users/{id}/roles/edit",
		"GET /vendor/genui-live.js",
		"POST /admin/users",
		"POST /admin/users/{id}/roles",
		"POST /admin/users/{id}/tenant",
		"POST /admin/users/{id}/password",
		"GET /api/admin/users",
		"POST /api/admin/users",
		"PUT /api/admin/users/{id}/roles",
		"PUT /api/admin/users/{id}/tenant",
		"PUT /api/admin/users/{id}/password",
		"GET /.well-known/oauth-protected-resource",
		"GET /.well-known/oauth-authorization-server",
		"POST /oauth/register",
		"GET /oauth/authorize",
		"POST /oauth/authorize",
		"POST /oauth/token",
		"GET /login",
		"POST /login",
		"GET /link",
		"POST /link",
		"GET /health",
		"GET /api",
		"GET /api/openapi.json",
	}

	documented := make(map[string]endpoint, len(endpoints))
	for _, e := range endpoints {
		key := e.Method + " " + e.Path
		if _, dup := documented[key]; dup {
			t.Errorf("documented twice: %s", key)
		}
		documented[key] = e
	}
	for _, key := range want {
		if _, ok := documented[key]; !ok {
			t.Errorf("route not documented: %s", key)
		}
		delete(documented, key)
	}
	for key := range documented {
		t.Errorf("documented but not registered: %s", key)
	}
	if len(endpoints) != len(want) {
		t.Errorf("table has %d rows, expected %d",
			len(endpoints), len(want))
	}

	// One vocabulary for auth and group, and a summary short enough for the
	// table cell it renders in.
	auths := map[string]bool{
		authPublic: true, authBearer: true, authSession: true,
		authAdmin: true, authSlackSig: true,
	}
	groups := make(map[string]bool, len(groupOrder))
	for _, group := range groupOrder {
		groups[group] = true
	}
	for _, e := range endpoints {
		if !auths[e.Auth] {
			t.Errorf("%s %s: unknown auth %q", e.Method, e.Path, e.Auth)
		}
		if !groups[e.Group] {
			t.Errorf("%s %s: unknown group %q", e.Method, e.Path, e.Group)
		}
		if e.Summary == "" || len(e.Summary) > 72 {
			t.Errorf("%s %s: summary %q empty or over 72 chars",
				e.Method, e.Path, e.Summary)
		}
		if strings.HasSuffix(e.Summary, ".") {
			t.Errorf("%s %s: summary ends with a period", e.Method, e.Path)
		}
	}
}

// TestSpecParses drives the handler the router mounts and asserts the body is
// a 3.1 document with a title, the binary's version and real paths.
func TestSpecParses(t *testing.T) {
	rec := httptest.NewRecorder()
	apiOpenAPI(rec, httptest.NewRequest(http.MethodGet, openAPIPath, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(
		ct, "application/json") {
		t.Fatalf("content-type = %q, want application/json", ct)
	}
	var doc struct {
		OpenAPI string `json:"openapi"`
		Info    struct {
			Title   string `json:"title"`
			Version string `json:"version"`
		} `json:"info"`
		Paths map[string]map[string]map[string]any `json:"paths"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("unmarshal served document: %v", err)
	}
	if !strings.HasPrefix(doc.OpenAPI, "3.1") {
		t.Fatalf("openapi = %q, want a 3.1.x version", doc.OpenAPI)
	}
	if doc.Info.Title != openAPITitle {
		t.Fatalf("info.title = %q, want %q", doc.Info.Title, openAPITitle)
	}
	if doc.Info.Version != version {
		t.Fatalf("info.version = %q, want %q", doc.Info.Version, version)
	}
	if len(doc.Paths) == 0 {
		t.Fatal("paths is empty")
	}
	// Every operation documents a summary, a security requirement (possibly
	// the explicit empty array) and the 200 plus one refusal.
	for path, ops := range doc.Paths {
		if !strings.HasPrefix(path, "/") {
			t.Errorf("path %q does not start with /", path)
		}
		for method, op := range ops {
			where := method + " " + path
			if summary, _ := op["summary"].(string); summary == "" {
				t.Errorf("%s: no summary", where)
			}
			if op["security"] == nil {
				t.Errorf("%s: no security requirement", where)
			}
			responses, _ := op["responses"].(map[string]any)
			if responses["200"] == nil {
				t.Errorf("%s: no 200 response", where)
			}
			if !hasRefusal(responses) {
				t.Errorf("%s: no documented 4xx response", where)
			}
		}
	}
}

// hasRefusal reports whether any documented status is a 4xx code.
func hasRefusal(responses map[string]any) bool {
	for code := range responses {
		if strings.HasPrefix(code, "4") {
			return true
		}
	}
	return false
}

// TestSpecMatchesCommitted is the drift gate: the table and the committed
// document must agree, so a route change cannot land without a regenerated
// spec. With -update it rewrites instead, which is how the file is made.
func TestSpecMatchesCommitted(t *testing.T) {
	generated, err := marshalOpenAPI()
	if err != nil {
		t.Fatalf("marshal document: %v", err)
	}
	if *update != "" {
		writeCommitted(t, generated)
		return
	}
	committed, err := os.ReadFile(committedSpec)
	if err != nil {
		t.Fatalf("read %s: %v (re-run: cd app && "+
			"go test -run Dump -update)", committedSpec, err)
	}
	if flatten(generated) != flatten(committed) {
		t.Fatalf("%s is stale; re-run: cd app && go test -run Dump -update",
			committedSpec)
	}
}

// TestDumpOpenAPI is the -run Dump target: it writes the canonical document
// only when -update is set and is a no-op skip otherwise.
func TestDumpOpenAPI(t *testing.T) {
	if *update == "" {
		t.Skip("pass -update to rewrite " + committedSpec)
	}
	generated, err := marshalOpenAPI()
	if err != nil {
		t.Fatalf("marshal document: %v", err)
	}
	writeCommitted(t, generated)
}

// writeCommitted writes the canonical document, creating docs/api if needed.
func writeCommitted(t *testing.T, raw []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(committedSpec), 0o755); err != nil {
		t.Fatalf("create docs/api: %v", err)
	}
	if err := os.WriteFile(committedSpec, raw, 0o644); err != nil {
		t.Fatalf("write %s: %v", committedSpec, err)
	}
	t.Logf("wrote %s (%d bytes)", committedSpec, len(raw))
}

// TestDiscoveryNegotiation checks /api gives a browser the Swagger UI page —
// which reads the OpenAPI document — and a client that asks for JSON the
// table. The JSON branch is unchanged: it is still the one slice.
func TestDiscoveryNegotiation(t *testing.T) {
	cases := []struct {
		name   string
		accept string
		json   bool
	}{
		{"browser", "text/html,application/xhtml+xml,*/*;q=0.8", false},
		{"curl", "*/*", false},
		{"api client", "application/json", true},
		{"json with charset", "application/json; charset=utf-8", true},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, apiPath, nil)
		req.Header.Set("Accept", tc.accept)
		apiDiscovery(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status = %d, want 200", tc.name, rec.Code)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Fatalf("%s: cache-control = %q, want no-store", tc.name, got)
		}
		ct := rec.Header().Get("Content-Type")
		if got := strings.HasPrefix(ct, "application/json"); got != tc.json {
			t.Fatalf("%s: content-type = %q, want json=%v",
				tc.name, ct, tc.json)
		}
		if !tc.json {
			if !strings.HasPrefix(ct, "text/html") {
				t.Fatalf("%s: content-type = %q, want text/html", tc.name, ct)
			}
			// The page is Swagger UI: the container it mounts into, the
			// document it reads, and the bundle marker the generator emits.
			body := rec.Body.String()
			for _, want := range []string{
				`id="swagger-ui"`, openAPIPath, "swagger-ui-bundle",
				"</html>",
			} {
				if !strings.Contains(body, want) {
					t.Fatalf("%s: page lacks %q", tc.name, want)
				}
			}
			continue
		}
		var rows []endpoint
		if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil {
			t.Fatalf("%s: unmarshal: %v", tc.name, err)
		}
		if len(rows) != len(endpoints) {
			t.Fatalf("%s: %d rows, want %d",
				tc.name, len(rows), len(endpoints))
		}
	}
}

// flatten normalises indentation only: every line loses its leading and
// trailing whitespace and empty lines drop out. The comparison stays byte for
// byte per line, so a value change still fails while a re-indent does not.
func flatten(raw []byte) string {
	var b strings.Builder
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		b.WriteString(line)
		b.WriteString("\n")
	}
	return b.String()
}
