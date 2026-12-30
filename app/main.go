// mcp-genui-explore — one binary: PocketBase for auth and data, an MCP server
// at /mcp that ships A2UI v1.0 surfaces as MCP Apps, the same renderer bundled
// at / for our own web UI, and the OAuth 2.1 authorization server that gives
// each MCP host a per-user token (PRD 08).
package main

import (
	"embed"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pocketbase/pocketbase"
	"github.com/pocketbase/pocketbase/core"

	"github.com/bachkukkik/mcp-genui-explore/genui"
	"github.com/bachkukkik/mcp-genui-explore/theme"
)

const (
	version = "0.1.0"

	// usersCollection is PocketBase's built-in auth collection. Only a token
	// for a record here is an app credential — never `_superusers`.
	usersCollection = "users"
)

//go:embed web/index.html
var webAssets embed.FS

func main() {
	// The CLI owns argv: `serve` — or a bare `genui` — starts the server
	// through the seam below, and every other command is a thin shell over
	// an HTTP endpoint that already exists. `genui healthcheck` is what the
	// image probes with, because the final stage is scratch and has no shell.
	serveApp = runServer
	os.Exit(runCLI(os.Args[1:]))
}

// runServer is the process entry point the CLI's serve command calls, and
// what a bare `genui` calls too. PocketBase parses os.Args itself, so argv
// must name `serve` before it starts: cobra has already consumed the word the
// user typed, so a bare invocation reaches this point with no subcommand at
// all, and PocketBase's own root command would print help and exit without
// ever serving. The rewrite is deliberate, not incidental.
func runServer() error {
	os.Args = pocketbaseArgv(os.Args)
	app := pocketbase.New()
	bindUsersGuards(app)

	app.OnServe().BindFunc(func(se *core.ServeEvent) error {
		if err := registerRoutes(se); err != nil {
			return err
		}
		return se.Next()
	})

	return app.Start()
}

// pocketbaseArgv returns argv shaped for PocketBase's own command line. Two
// invocations reach it: the CLI's serve command (or a bare `genui`), and the
// PocketBase commands this CLI does not reimplement — `superuser` and
// `migrate`, which the test harness and the deploy playbook call directly.
//
// PocketBase parses os.Args itself, and cobra has already consumed the word
// the user typed, so a bare invocation arrives here with no subcommand at
// all; PocketBase's root would print help and exit 0 having served nothing.
// Naming `serve` is the fix, and it is deliberate. An argv that already
// starts with a PocketBase command is returned untouched, so a passthrough
// keeps its own subcommand and flags.
func pocketbaseArgv(argv []string) []string {
	if len(argv) > 1 && (argv[1] == "serve" || pocketbaseCommands[argv[1]]) {
		return argv
	}
	out := make([]string, 0, len(argv)+1)
	out = append(out, argv[0], "serve")
	return append(out, argv[1:]...)
}

// residentBytes reads this process's resident set from /proc/self/statm
// (pages resident times the page size). Zero where /proc is unavailable.
func residentBytes() int64 {
	raw, err := os.ReadFile("/proc/self/statm")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(raw))
	if len(fields) < 2 {
		return 0
	}
	pages, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil {
		return 0
	}
	return pages * int64(os.Getpagesize())
}

// registerRoutes mounts every route this binary serves.
func registerRoutes(se *core.ServeEvent) error {
	page, err := webAssets.ReadFile("web/index.html")
	if err != nil {
		return fmt.Errorf("read embedded ui: %w", err)
	}
	// Data mode is configuration, not a build tag: GENUI_TENANTS unset means
	// embedded, exactly as before (PRD 02 "Data mode").
	tenants, err := loadTenants(os.Getenv(tenantsEnv))
	if err != nil {
		return err
	}
	data, err := newDataPlane(se.App, tenants)
	if err != nil {
		return err
	}
	identities, err := newIdentityStore(se.App)
	if err != nil {
		return err
	}
	auth, err := newAuthenticator(se.App, identities)
	if err != nil {
		return err
	}
	oauth := newOAuthServer(identities)
	login := newLoginServer(identities)
	admin := newAdminServer(identities, auth, data)

	se.Router.GET("/health", func(re *core.RequestEvent) error {
		// Plain "ok" is the probe contract; ?verbose=1 adds the process's own
		// resident set, which is how AC-GEN-102 measures idle memory on a
		// daemon whose docker stats reports nothing.
		if re.Request.URL.Query().Get("verbose") == "1" {
			rss := residentBytes()
			return re.JSON(http.StatusOK, map[string]any{
				"status":    "ok",
				"rss_bytes": rss,
				"rss_mb":    float64(rss) / (1 << 20),
			})
		}
		return re.String(http.StatusOK, "ok")
	})

	se.Router.GET("/", func(re *core.RequestEvent) error {
		re.Response.Header().Set("Cache-Control", "no-store")
		return re.HTML(http.StatusOK, string(page))
	})

	// One server per request: the stateless transport already creates one
	// session per request, so carrying the principal this way keeps tools/list
	// and the tool handlers on the same identity (no shared mutable state).
	streamable := mcp.NewStreamableHTTPHandler(
		func(r *http.Request) *mcp.Server {
			owner := principalFrom(r.Context())
			return newMCPServer(data, string(page), owner, identities,
				publicBase(r), configuredPublicBase())
		},
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true},
	)
	// One route per method: `Any("/mcp")` would collide with `GET /` in the
	// std mux (a method-less path pattern is broader than a GET subtree).
	methods := []string{
		http.MethodPost, http.MethodGet, http.MethodDelete,
	}
	for _, method := range methods {
		se.Router.Route(method, "/mcp", func(re *core.RequestEvent) error {
			auth.requireMCP(streamable).ServeHTTP(re.Response, re.Request)
			return nil
		})
	}

	// OAuth 2.1 discovery and authorization server (PRD 08).
	se.Router.GET(protectedResourcePath, serve(oauth.protectedResource))
	se.Router.GET("/.well-known/oauth-authorization-server",
		serve(oauth.authorizationServer))
	se.Router.POST("/oauth/register", serve(oauth.register))
	se.Router.GET("/oauth/authorize", serve(oauth.authorize))
	se.Router.POST("/oauth/authorize", serve(oauth.authorize))
	se.Router.POST("/oauth/token", serve(oauth.token))

	// Browser session and Slack account linking.
	se.Router.GET("/login", serve(login.get))
	se.Router.POST("/login", serve(login.post))
	se.Router.GET("/link", serve(login.linkGet))
	se.Router.POST("/link", serve(login.linkPost))

	// In-app role administration (PRD 11): the /admin console, its forms and
	// the /api/admin JSON API. admin.register also mounts
	// /vendor/genui-live.js through RegisterAdminLive, so main names it once.
	admin.register(se)

	// The self-describing surfaces: the design-token stylesheet every page
	// links, and the discovery page plus OpenAPI document at /api.
	theme.RegisterTheme(se)
	RegisterAPIDoc(se)

	registerWebAPI(se, auth, identities, data)

	// S4 Slack. Deliberately outside the bearer guard: Slack authenticates
	// with its own request signature, and a bearer token would be a second
	// secret with nothing to guard on these two paths.
	slackAPI := newSlack(data, identities)
	se.Router.POST("/slack/commands", slackAPI.command)
	se.Router.POST("/slack/interactions", slackAPI.interactions)

	return nil
}

// serve adapts a plain net/http handler to PocketBase's router event. Every
// new handler is a plain handler so the unit tier can drive it with httptest.
func serve(handler http.HandlerFunc) func(*core.RequestEvent) error {
	return func(re *core.RequestEvent) error {
		handler(re.Response, re.Request)
		return nil
	}
}

// a2uiResult carries one A2UI payload in every shape a host may forward: a
// Markdown rendering (any host reads it — the AC-GEN-014 degrade path), the
// embedded resource (Open WebUI forwards it intact) and structuredContent
// (claude.ai flattens resources into a text item, so this is the only shape it
// keeps machine-readable). `display` is what the text renders — the card at
// its current values — while `messages` is the payload the app applies. No
// OutputSchema: the untyped handler means the SDK neither derives nor
// validates one.
func a2uiResult(display, messages []any,
	uri string) (*mcp.CallToolResult, error) {
	payload, err := genui.Marshal(messages)
	if err != nil {
		return nil, err
	}
	rendered, err := genui.Marshal(display)
	if err != nil {
		return nil, err
	}
	text, err := genui.Markdown(rendered)
	if err != nil {
		return nil, fmt.Errorf("render markdown: %w", err)
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: text},
			&mcp.EmbeddedResource{Resource: &mcp.ResourceContents{
				URI:      uri,
				MIMEType: genui.A2UIMIME,
				Text:     string(payload),
			}},
		},
		StructuredContent: map[string]any{"a2ui": messages},
	}, nil
}
