// mcp-genui-explorer — one binary: PocketBase for auth and data, an MCP server
// at /mcp that ships an A2UI v1.0 surface as an MCP App, the same renderer
// bundled at / for our own web UI, and the OAuth 2.1 authorization server that
// gives each MCP host a per-user token (PRD 08).
package main

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase"
	"github.com/pocketbase/pocketbase/core"

	"github.com/bachkukkik/mcp-genui-explorer/genui"
)

const (
	version = "0.1.0"

	// stateCollection holds the app data. PocketBase owns the storage (PRD 01
	// P3): the counter lives in a collection, not in a Go variable.
	stateCollection = "genui_state"
	surfaceField    = "surface_id"
	counterField    = "counter"

	// usersCollection is PocketBase's built-in auth collection. Only a token
	// for a record here is an app credential — never `_superusers`.
	usersCollection = "users"
)

//go:embed web/index.html
var webAssets embed.FS

func main() {
	// `genui healthcheck` exists so the image needs no shell: the final stage is
	// scratch, and Docker/Fly can still probe the app through its own binary.
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck())
	}

	app := pocketbase.New()
	bindUsersGuards(app)

	app.OnServe().BindFunc(func(se *core.ServeEvent) error {
		if err := registerRoutes(se); err != nil {
			return err
		}
		return se.Next()
	})

	if err := app.Start(); err != nil {
		log.Fatal(err)
	}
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

// healthcheck probes the local server and returns a process exit code.
func healthcheck() int {
	url := os.Getenv("GENUI_HEALTH_URL")
	if url == "" {
		url = "http://127.0.0.1:8090/health"
	}
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		fmt.Fprintln(os.Stderr, "healthcheck:", err)
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "healthcheck: status", resp.StatusCode)
		return 1
	}
	return 0
}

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
			return newMCPServer(data, string(page), principalFrom(r.Context()), identities)
		},
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true},
	)
	// One route per method: `Any("/mcp")` would collide with `GET /` in the
	// std mux (a method-less path pattern is broader than a GET subtree).
	for _, method := range []string{http.MethodPost, http.MethodGet, http.MethodDelete} {
		se.Router.Route(method, "/mcp", func(re *core.RequestEvent) error {
			auth.requireMCP(streamable).ServeHTTP(re.Response, re.Request)
			return nil
		})
	}

	// OAuth 2.1 discovery and authorization server (PRD 08).
	se.Router.GET(protectedResourcePath, serve(oauth.protectedResource))
	se.Router.GET("/.well-known/oauth-authorization-server", serve(oauth.authorizationServer))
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
	// the /api/admin JSON API.
	admin.register(se)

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

// registerWebAPI serves the standalone renderer (S5). Identity is the browser
// session cookie or a bearer token; every action passes authorize().
func registerWebAPI(se *core.ServeEvent, auth *authenticator,
	ids *identityStore, data *dataPlane) {

	se.Router.GET("/api/genui/card", func(re *core.RequestEvent) error {
		p := auth.resolve(re.Request)
		if p == nil {
			writeWebUnauthorized(re.Response)
			return nil
		}
		app := re.Request.URL.Query().Get("app")
		if app == "" {
			app = appCounter
		}
		if allow, required := ids.authorize(p.account(), app, actionView); !allow {
			writeForbidden(re.Response, app, actionView, required)
			return nil
		}
		if app == appOps {
			return re.JSON(http.StatusOK, map[string]any{"messages": genui.OpsCard()})
		}
		counter, ok := storeForWeb(re.Response, data, p)
		if !ok {
			return nil
		}
		count, err := counter.Count(re.Request.Context())
		if err != nil {
			return re.JSON(http.StatusInternalServerError,
				map[string]any{"error": "state read failed"})
		}
		return re.JSON(http.StatusOK, map[string]any{"messages": genui.Card(count)})
	})

	se.Router.POST("/api/genui/action", func(re *core.RequestEvent) error {
		p := auth.resolve(re.Request)
		if p == nil {
			writeWebUnauthorized(re.Response)
			return nil
		}
		var body struct {
			Name    string         `json:"name"`
			App     string         `json:"app"`
			Context map[string]any `json:"context"`
		}
		if err := json.NewDecoder(re.Request.Body).Decode(&body); err != nil {
			return re.JSON(http.StatusBadRequest, map[string]any{"error": "invalid json body"})
		}
		if body.App == "" {
			body.App = appCounter
		}
		if allow, required := ids.authorize(p.account(), body.App, actionAct); !allow {
			writeForbidden(re.Response, body.App, actionAct, required)
			return nil
		}
		if body.App != appCounter {
			return re.JSON(http.StatusBadRequest,
				map[string]any{"error": "app has no actions"})
		}
		if body.Name != "" && body.Name != genui.ActionName {
			return re.JSON(http.StatusBadRequest, map[string]any{"error": "unknown action"})
		}
		counter, ok := storeForWeb(re.Response, data, p)
		if !ok {
			return nil
		}
		count, err := counter.Apply(re.Request.Context(), body.Context)
		if err != nil {
			return re.JSON(http.StatusInternalServerError,
				map[string]any{"error": "state write failed"})
		}
		return re.JSON(http.StatusOK, map[string]any{"messages": genui.CountUpdate(count)})
	})

	se.Router.GET("/api/genui/apps", func(re *core.RequestEvent) error {
		p := auth.resolve(re.Request)
		if p == nil {
			writeWebUnauthorized(re.Response)
			return nil
		}
		apps, err := ids.visibleApps(p.account())
		if err != nil {
			return re.JSON(http.StatusInternalServerError,
				map[string]any{"error": "app list failed"})
		}
		rows := make([]map[string]any, 0, len(apps))
		for _, app := range apps {
			actions := []string{actionView}
			if allow, _ := ids.authorize(p.account(), app.Slug, actionAct); allow {
				actions = append(actions, actionAct)
			}
			rows = append(rows, map[string]any{
				"slug": app.Slug, "title": app.Title, "actions": actions,
			})
		}
		return re.JSON(http.StatusOK, map[string]any{"apps": rows})
	})
}

// storeForWeb resolves the request's data store and, in remote mode without
// an assignment, answers 403 itself with the resolver's denial.
func storeForWeb(w http.ResponseWriter, data *dataPlane,
	p *principal) (dataStore, bool) {

	counter, err := data.storeFor(p)
	if err != nil {
		writeJSONError(w, http.StatusForbidden, err.Error())
		return nil, false
	}
	return counter, true
}

// a2uiResult carries one A2UI payload in every shape a host may forward: a
// Markdown rendering (any host reads it — the AC-GEN-014 degrade path), the
// embedded resource (Open WebUI forwards it intact) and structuredContent
// (claude.ai flattens resources into a text item, so this is the only shape it
// keeps machine-readable). `display` is what the text renders — the card at
// the current count — while `messages` is the payload the app applies. No
// OutputSchema: the untyped handler means the SDK neither derives nor
// validates one.
func a2uiResult(display, messages []any, uri string) (*mcp.CallToolResult, error) {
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

// store keeps the counter in this process's PocketBase: embedded data mode,
// the default and the only mode before tenants existed.
type store struct {
	app core.App
}

func newStore(app core.App) (*store, error) {
	if _, err := app.FindCollectionByNameOrId(stateCollection); err == nil {
		return &store{app: app}, nil
	}
	collection := core.NewBaseCollection(stateCollection)
	collection.Fields.Add(
		&core.TextField{Name: surfaceField, Required: true},
		&core.NumberField{Name: counterField, OnlyInt: true},
	)
	if err := app.Save(collection); err != nil {
		return nil, fmt.Errorf("create %s collection: %w", stateCollection, err)
	}
	return &store{app: app}, nil
}

// record returns the single state record, creating it on first use.
// A concurrent first request may create a second row; the reader takes the
// first, so the slice tolerates it rather than paying for a lock.
func (s *store) record() (*core.Record, error) {
	record, err := s.app.FindFirstRecordByFilter(
		stateCollection, surfaceField+" = {:surface}", dbx.Params{"surface": genui.SurfaceID},
	)
	if err == nil {
		return record, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	collection, err := s.app.FindCollectionByNameOrId(stateCollection)
	if err != nil {
		return nil, err
	}
	record = core.NewRecord(collection)
	record.Set(surfaceField, genui.SurfaceID)
	record.Set(counterField, 0)
	if err := s.app.Save(record); err != nil {
		return nil, err
	}
	return record, nil
}

// Count reads the embedded count (the dataStore interface, embedded mode).
func (s *store) Count(_ context.Context) (int, error) {
	record, err := s.record()
	if err != nil {
		return 0, err
	}
	return record.GetInt(counterField), nil
}

// Apply runs one card action in the embedded store and returns the new count.
func (s *store) Apply(_ context.Context, args map[string]any) (int, error) {
	record, err := s.record()
	if err != nil {
		return 0, err
	}
	count := record.GetInt(counterField)
	if op, _ := args["op"].(string); op == "reset" {
		count = 0
	} else {
		count += genui.CountFromContext(args)
	}
	record.Set(counterField, count)
	if err := s.app.Save(record); err != nil {
		return 0, err
	}
	return count, nil
}
