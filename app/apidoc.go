// The binary's own HTTP API (WP-API), generated from one table: a discovery
// page at /api, the same rows as JSON, and an OpenAPI 3.1 document at
// /api/openapi.json. The table below is the only source. A route that is
// registered but absent here is a defect TestTableCoversRoutes catches; a
// document that has drifted from the table is a defect TestSpecMatchesCommitted
// catches.
package main

import (
	"encoding/json"
	"html"
	"html/template"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/pocketbase/pocketbase/core"
)

const (
	// apiPath lists every route this binary serves; it documents itself.
	apiPath = "/api"
	// openAPIPath is the machine-readable copy of the same table.
	openAPIPath = "/api/openapi.json"
	// openAPITitle is info.title, the project name.
	openAPITitle = "mcp-genui-explore"
	// openAPIVersion is the one 3.1 minor the document claims.
	openAPIVersion = "3.1.0"
)

// Auth classes: the credential a caller must present. One value per entry,
// and the OpenAPI security requirement is derived from it, never repeated.
const (
	authPublic   = "public"
	authBearer   = "bearer"
	authSession  = "session"
	authAdmin    = "admin"
	authSlackSig = "slack-signature"
)

// Groups, in the order the discovery page lists them.
const (
	groupGenUI = "genui"
	groupAdmin = "admin"
	groupAuth  = "auth"
	groupOps   = "ops"
)

// endpoint is one documented route: what a caller needs to pick a call and
// know what it costs them. Summary is one line, no trailing period.
type endpoint struct {
	Method  string `json:"method"`
	Path    string `json:"path"`
	Auth    string `json:"auth"`
	Summary string `json:"summary"`
	Group   string `json:"group"`
}

// groupOrder is the page's section order. The table is authored in the same
// order, so the JSON reads grouped too and no sort is needed.
var groupOrder = []string{groupGenUI, groupAdmin, groupAuth, groupOps}

// endpoints is the source of truth for both faces. Adding a route to main.go,
// webapi.go, admin.go or slack.go without a row here fails the build.
var endpoints = []endpoint{
	// genui: the card surface — renderer page, MCP transport, instance API
	// and the two Slack callbacks.
	{"GET", "/", authPublic,
		"Serve the embedded A2UI renderer page", groupGenUI},
	{"GET", "/theme.css", authPublic,
		"Serve the generated design-token stylesheet", groupGenUI},
	{"POST", "/mcp", authBearer,
		"MCP JSON-RPC: initialize, tools/list, tools/call", groupGenUI},
	{"GET", "/mcp", authBearer,
		"Open the MCP streamable HTTP transport", groupGenUI},
	{"DELETE", "/mcp", authBearer,
		"Close an MCP transport session", groupGenUI},
	{"POST", "/api/genui/instances", authBearer,
		"Create a card instance of one kind", groupGenUI},
	{"GET", "/api/genui/instances/{id}", authBearer,
		"Read one card instance and its A2UI payload", groupGenUI},
	{"POST", "/api/genui/instances/{id}/action", authBearer,
		"Apply one button action to an instance", groupGenUI},
	{"GET", "/api/genui/instances/{id}/events", authBearer,
		"Stream one instance's updates as server-sent events", groupGenUI},
	{"GET", "/api/genui/apps", authBearer,
		"List the apps the caller may view", groupGenUI},
	{"POST", "/slack/commands", authSlackSig,
		"Slash command: render a card in Slack", groupGenUI},
	{"POST", "/slack/interactions", authSlackSig,
		"Block-action callback: apply one card action", groupGenUI},

	// admin: the console's forms and the JSON API that mirrors them. Both
	// need the admin role; the forms also need the session cookie's CSRF.
	{"GET", "/admin", authAdmin,
		"Role console: users, roles, passwords, tenant", groupAdmin},
	{"GET", "/admin/users", authAdmin,
		"Search users; full page or an HX fragment", groupAdmin},
	{"GET", "/admin/users/{id}/roles/edit", authAdmin,
		"Render one user's role editor fragment", groupAdmin},
	{"GET", "/vendor/genui-live.js", authPublic,
		"Serve the console's fragment-swap script", groupAdmin},
	{"POST", "/admin/users", authAdmin,
		"Create a user from the console form", groupAdmin},
	{"POST", "/admin/users/{id}/roles", authAdmin,
		"Replace a user's roles from the console form", groupAdmin},
	{"POST", "/admin/users/{id}/tenant", authAdmin,
		"Assign a user's tenant from the console form", groupAdmin},
	{"POST", "/admin/users/{id}/password", authAdmin,
		"Set a user's password from the console form", groupAdmin},
	{"GET", "/api/admin/users", authAdmin,
		"List users and their roles as JSON", groupAdmin},
	{"POST", "/api/admin/users", authAdmin,
		"Create a user and return it as JSON", groupAdmin},
	{"PUT", "/api/admin/users/{id}/roles", authAdmin,
		"Replace a user's roles as JSON", groupAdmin},
	{"PUT", "/api/admin/users/{id}/tenant", authAdmin,
		"Assign a user's tenant as JSON", groupAdmin},
	{"PUT", "/api/admin/users/{id}/password", authAdmin,
		"Set a user's password as JSON", groupAdmin},

	// auth: OAuth 2.1 discovery, the authorization server itself, the
	// browser session and Slack account linking.
	{"GET", "/.well-known/oauth-protected-resource", authPublic,
		"RFC 9728 metadata for the /mcp resource", groupAuth},
	{"GET", "/.well-known/oauth-authorization-server", authPublic,
		"RFC 8414 metadata for this authorization server", groupAuth},
	{"POST", "/oauth/register", authPublic,
		"Dynamic client registration", groupAuth},
	{"GET", "/oauth/authorize", authSession,
		"Render the consent page for a client", groupAuth},
	{"POST", "/oauth/authorize", authSession,
		"Approve or deny a consent decision", groupAuth},
	{"POST", "/oauth/token", authPublic,
		"Exchange a code or refresh token for an access token", groupAuth},
	{"GET", "/login", authPublic,
		"Render the sign-in page", groupAuth},
	{"POST", "/login", authPublic,
		"Sign in and set the session cookie", groupAuth},
	{"GET", "/link", authSession,
		"Render the Slack account-link confirmation", groupAuth},
	{"POST", "/link", authSession,
		"Bind a Slack identity to the signed-in user", groupAuth},

	// ops: what a probe and a client read first.
	{"GET", "/health", authPublic,
		"Liveness probe; ?verbose=1 adds the resident set", groupOps},
	{"GET", "/api", authPublic,
		"This discovery page, HTML or JSON by Accept", groupOps},
	{"GET", "/api/openapi.json", authPublic,
		"OpenAPI 3.1 document for every route", groupOps},
}

// RegisterAPIDoc mounts the discovery page and the OpenAPI document. Call it
// from the OnServe hook beside the other registers.
func RegisterAPIDoc(se *core.ServeEvent) {
	se.Router.GET(apiPath, serve(apiDiscovery))
	se.Router.GET(openAPIPath, serve(apiOpenAPI))
}

// apiDiscovery answers /api: JSON when the Accept header prefers it, the
// grouped table otherwise. Both come from the same slice.
func apiDiscovery(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if prefersJSON(r.Header.Get("Accept")) {
		raw, err := json.MarshalIndent(endpoints, "", "  ")
		if err != nil {
			writeJSON(w, http.StatusInternalServerError,
				map[string]any{"error": "document failed"})
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(append(raw, '\n'))
		return
	}
	renderLayout(w, http.StatusOK, pageData{
		Title:   "HTTP API",
		Nav:     "api",
		Content: template.HTML(discoveryPage()),
	})
}

// apiOpenAPI answers /api/openapi.json with the generated document.
func apiOpenAPI(w http.ResponseWriter, r *http.Request) {
	raw, err := marshalOpenAPI()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError,
			map[string]any{"error": "document failed"})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

// prefersJSON reports whether the Accept header ranks JSON above HTML. A
// browser's text/html beats its */* fallback, so it keeps the page; a client
// asking for application/json gets the slice.
func prefersJSON(accept string) bool {
	jsonQ, htmlQ := -1.0, -1.0
	for _, part := range strings.Split(accept, ",") {
		media, params, err := mime.ParseMediaType(strings.TrimSpace(part))
		if err != nil {
			continue
		}
		q := 1.0
		if raw, ok := params["q"]; ok {
			if parsed, err := strconv.ParseFloat(raw, 64); err == nil {
				q = parsed
			}
		}
		switch media {
		case "application/json":
			jsonQ = max(jsonQ, q)
		case "text/html", "application/xhtml+xml":
			htmlQ = max(htmlQ, q)
		case "*/*":
			// Weigh the wildcard just under an explicit HTML ask, so a
			// browser (text/html, */*) stays on the page and a bare */*
			// stays on the page too.
			htmlQ = max(htmlQ, 0.9*q)
		}
	}
	return jsonQ >= 0 && jsonQ > htmlQ
}

// discoveryPage renders the table, grouped, as markup; the shared page
// frame wraps it. Every value is escaped below.
func discoveryPage() string {
	var b strings.Builder
	b.WriteString("<h1>HTTP API</h1>\n")
	b.WriteString("<p>")
	b.WriteString(strconv.Itoa(len(endpoints)))
	b.WriteString(" routes. The same table as ")
	b.WriteString("<a href=\"" + openAPIPath + "\">OpenAPI 3.1</a>")
	b.WriteString(", or JSON here with ")
	b.WriteString("<code>Accept: application/json</code>.</p>\n")
	for _, group := range groupOrder {
		b.WriteString("<h2>" + html.EscapeString(group) + "</h2>\n")
		b.WriteString("<table>\n<tr><th>Method</th><th>Path</th>")
		b.WriteString("<th>Auth</th><th>Summary</th></tr>\n")
		for _, e := range endpoints {
			if e.Group != group {
				continue
			}
			b.WriteString("<tr><td class=\"m\">")
			b.WriteString(html.EscapeString(e.Method))
			b.WriteString("</td><td class=\"p\">")
			b.WriteString(html.EscapeString(e.Path))
			b.WriteString("</td><td>")
			b.WriteString(html.EscapeString(e.Auth))
			b.WriteString("</td><td>")
			b.WriteString(html.EscapeString(e.Summary))
			b.WriteString("</td></tr>\n")
		}
		b.WriteString("</table>\n")
	}
	return b.String()
}

// openAPIDocument builds the 3.1 document from the table as plain maps.
// encoding/json sorts map keys, so the bytes are stable run to run and a byte
// comparison against the committed copy is meaningful.
func openAPIDocument() map[string]any {
	paths := make(map[string]any, len(endpoints))
	for _, e := range endpoints {
		ops, ok := paths[e.Path].(map[string]any)
		if !ok {
			ops = make(map[string]any, 2)
			paths[e.Path] = ops
		}
		ops[strings.ToLower(e.Method)] = operation(e)
	}
	return map[string]any{
		"openapi": openAPIVersion,
		"info": map[string]any{
			"title":   openAPITitle,
			"version": version,
		},
		"servers":    []any{map[string]any{"url": "/"}},
		"paths":      paths,
		"components": components(),
	}
}

// operation is one table row in OpenAPI shape: summary, the security derived
// from Auth, the path's own parameters and exactly two documented responses.
// Group is deliberately not a tag: the page groups by it, and leaving it out
// of the document buys the headroom the 20 KB cap needs for new routes.
func operation(e endpoint) map[string]any {
	op := map[string]any{
		"summary":   e.Summary,
		"security":  securityRequirement(e.Auth),
		"responses": responses(e),
	}
	if params := pathParameters(e.Path); len(params) > 0 {
		op["parameters"] = params
	}
	return op
}

// pathParameters declares every {name} segment of a path. A strict linter
// rejects a template whose parameter is not described, so the row's path is
// the only place the name is written.
func pathParameters(path string) []any {
	var params []any
	for rest := path; ; {
		open := strings.Index(rest, "{")
		if open < 0 {
			return params
		}
		span := strings.Index(rest[open:], "}")
		if span < 0 {
			return params
		}
		params = append(params, map[string]any{
			"name":     rest[open+1 : open+span],
			"in":       "path",
			"required": true,
			"schema":   map[string]any{"type": "string"},
		})
		rest = rest[open+span+1:]
	}
}

// securityRequirement maps an auth class to an OpenAPI requirement. Public is
// an explicit empty array: that is what says "no credential", where a missing
// key would inherit a document-wide default.
func securityRequirement(auth string) []any {
	switch auth {
	case authBearer:
		return []any{map[string][]string{"bearerAuth": {}}}
	case authSession, authAdmin:
		return []any{map[string][]string{"sessionAuth": {}}}
	case authSlackSig:
		return []any{map[string][]string{"slackSignature": {}}}
	}
	return []any{}
}

// responses documents the success a handler returns and the refusal its auth
// class produces — no more, so the document stays inside the size cap.
func responses(e endpoint) map[string]any {
	code, desc := "400", "Invalid request."
	switch e.Auth {
	case authBearer, authSession:
		code, desc = "401", "Missing or invalid credentials."
	case authAdmin:
		code, desc = "403", "Not an administrator."
	case authSlackSig:
		code, desc = "401", "Missing or invalid Slack signature."
	}
	return map[string]any{
		"200": map[string]any{"description": "OK"},
		code:  map[string]any{"description": desc},
	}
}

// components declares the three credentials the table can name. Values live
// in the environment or a cookie; nothing secret is written here.
func components() map[string]any {
	return map[string]any{
		"securitySchemes": map[string]any{
			"bearerAuth": map[string]any{
				"type": "http", "scheme": "bearer",
			},
			"sessionAuth": map[string]any{
				"type": "apiKey", "in": "cookie", "name": sessionCookie,
			},
			"slackSignature": map[string]any{
				"type": "apiKey", "in": "header",
				"name": "X-Slack-Signature",
			},
		},
	}
}

// marshalOpenAPI renders the document with a stable two-space indent and a
// trailing newline, so the committed file diffs cleanly.
func marshalOpenAPI() ([]byte, error) {
	raw, err := json.MarshalIndent(openAPIDocument(), "", "  ")
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}
