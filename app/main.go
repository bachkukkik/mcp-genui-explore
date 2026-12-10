// mcp-genui-explorer — one binary: PocketBase for auth and data, an MCP server
// at /mcp that ships an A2UI v1.0 surface as an MCP App, and the same renderer
// bundled at / for our own web UI.
package main

import (
	"context"
	"crypto/subtle"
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

	cardResourceURI = "a2ui://genui/card"
	cardDataURI     = "a2ui://genui/card/data"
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
	store, err := newStore(se.App)
	if err != nil {
		return err
	}
	auth, err := newGuard(se.App)
	if err != nil {
		return err
	}
	server := newMCPServer(store, string(page))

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

	streamable := mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return server },
		// Stateless + JSON responses: no session header to lose behind a proxy.
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true},
	)
	// One route per method: `Any("/mcp")` would collide with `GET /` in the
	// std mux (a method-less path pattern is broader than a GET subtree).
	for _, method := range []string{http.MethodPost, http.MethodGet, http.MethodDelete} {
		se.Router.Route(method, "/mcp", func(re *core.RequestEvent) error {
			auth.require(streamable).ServeHTTP(re.Response, re.Request)
			return nil
		})
	}

	se.Router.GET("/api/genui/card", func(re *core.RequestEvent) error {
		if !auth.authorized(re.Request) {
			writeUnauthorized(re.Response)
			return nil
		}
		count, err := store.count()
		if err != nil {
			return re.JSON(http.StatusInternalServerError, map[string]any{"error": "state read failed"})
		}
		return re.JSON(http.StatusOK, map[string]any{"messages": genui.Card(count)})
	})

	se.Router.POST("/api/genui/action", func(re *core.RequestEvent) error {
		if !auth.authorized(re.Request) {
			writeUnauthorized(re.Response)
			return nil
		}
		var body struct {
			Name    string         `json:"name"`
			Context map[string]any `json:"context"`
		}
		if err := json.NewDecoder(re.Request.Body).Decode(&body); err != nil {
			return re.JSON(http.StatusBadRequest, map[string]any{"error": "invalid json body"})
		}
		if body.Name != "" && body.Name != genui.ActionName {
			return re.JSON(http.StatusBadRequest, map[string]any{"error": "unknown action"})
		}
		count, err := store.apply(body.Context)
		if err != nil {
			return re.JSON(http.StatusInternalServerError, map[string]any{"error": "state write failed"})
		}
		return re.JSON(http.StatusOK, map[string]any{"messages": genui.CountUpdate(count)})
	})

	// S4 Slack. Deliberately outside the bearer guard: Slack authenticates
	// with its own request signature, and a bearer token would be a second
	// secret with nothing to guard on these two paths.
	slackAPI := newSlack(store)
	se.Router.POST("/slack/commands", slackAPI.command)
	se.Router.POST("/slack/interactions", slackAPI.interactions)

	return nil
}

// newMCPServer exposes one model-visible entry tool, one app-visible callback
// tool and the ui:// resource that carries the renderer.
func newMCPServer(store *store, page string) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{
		Name:    "mcp-genui-explorer",
		Title:   "GenUI Explorer",
		Version: version,
	}, nil)

	server.AddTool(&mcp.Tool{
		Name:  "show_genui_card",
		Title: "Show GenUI card",
		Description: "Open the GenUI Explorer card: an A2UI v1.0 surface with a live " +
			"counter and an increase button. Use it when the user asks to see the card.",
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		Meta:        appMeta("model"),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		count, err := store.count()
		if err != nil {
			return nil, fmt.Errorf("read state: %w", err)
		}
		card := genui.Card(count)
		return a2uiResult(card, card, cardResourceURI)
	})

	server.AddTool(&mcp.Tool{
		Name:        "genui_action",
		Title:       "GenUI action",
		Description: "Apply a button action from the GenUI card and return the A2UI data-model update.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"op": map[string]any{
					"type": "string", "enum": []string{"increment", "reset"}, "default": "increment",
					"description": "State operation requested by the card.",
				},
				"step": map[string]any{
					"type": "integer", "default": 1, "minimum": 1, "maximum": 100,
					"description": "Amount to add when op is increment.",
				},
			},
		},
		Meta: mcp.Meta{"ui": map[string]any{"visibility": []string{"app"}}},
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := map[string]any{}
		if len(req.Params.Arguments) > 0 {
			if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
				return nil, fmt.Errorf("invalid arguments: %w", err)
			}
		}
		count, err := store.apply(args)
		if err != nil {
			return nil, fmt.Errorf("write state: %w", err)
		}
		// The text item is the card at the new count; the resource stays the
		// one-message patch the app applies.
		patch := genui.CountUpdate(count)
		return a2uiResult(genui.Card(count), patch, cardDataURI)
	})

	server.AddResource(&mcp.Resource{
		URI:         genui.AppURI,
		Name:        "GenUI card app",
		Title:       "GenUI Explorer card",
		Description: "Self-contained MCP App with an embedded A2UI renderer.",
		MIMEType:    genui.AppMIME,
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
			URI:      genui.AppURI,
			MIMEType: genui.AppMIME,
			Text:     page,
		}}}, nil
	})

	return server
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

// appMeta is the MCP Apps tool annotation. `ui/resourceUri` is the legacy key;
// hosts that predate the nested form still read it.
func appMeta(visibility string) mcp.Meta {
	return mcp.Meta{
		"ui": map[string]any{
			"resourceUri": genui.AppURI,
			"visibility":  []string{visibility},
		},
		"ui/resourceUri": genui.AppURI,
	}
}

// store keeps the counter in PocketBase.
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

func (s *store) count() (int, error) {
	record, err := s.record()
	if err != nil {
		return 0, err
	}
	return record.GetInt(counterField), nil
}

// apply runs one card action and returns the new count.
func (s *store) apply(args map[string]any) (int, error) {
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

// guard is the AC-GEN-013 gate. Two credentials open it: the static
// MCP_BEARER_TOKEN, compared in constant time, and a PocketBase auth token for
// a record in the built-in `users` collection, validated by PocketBase itself.
// Either arrives as `Authorization: Bearer` or, absent that header, as `?key=`
// (claude.ai custom connectors send no headers; a query secret can land in
// proxy logs — a dev/exploration trade-off). An empty token never matches.
type guard struct {
	app   core.App
	token string
	// open is GENUI_DEV_NOAUTH=1 with no static token: a local run only.
	open bool
}

func newGuard(app core.App) (*guard, error) {
	token := strings.TrimSpace(os.Getenv("MCP_BEARER_TOKEN"))
	open := token == "" && os.Getenv("GENUI_DEV_NOAUTH") == "1"
	if token == "" && !open {
		return nil, errors.New(
			"MCP_BEARER_TOKEN is not set: refusing to expose /mcp and /api/genui/* " +
				"(set GENUI_DEV_NOAUTH=1 for a local no-auth run)",
		)
	}
	return &guard{app: app, token: token, open: open}, nil
}

func (g *guard) authorized(r *http.Request) bool {
	if g.open {
		return true
	}
	presented := presentedToken(r)
	if presented == "" {
		return false
	}
	if g.token != "" && subtle.ConstantTimeCompare([]byte(presented), []byte(g.token)) == 1 {
		return true
	}
	return g.userToken(presented)
}

// presentedToken reads the bearer value from the Authorization header or, when
// no header is sent, from the `?key=` fallback. Empty when neither carries one.
func presentedToken(r *http.Request) string {
	const prefix = "Bearer "
	header := r.Header.Get("Authorization")
	if header == "" {
		return strings.TrimSpace(r.URL.Query().Get("key"))
	}
	if !strings.HasPrefix(header, prefix) {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(header, prefix))
}

// userToken validates a PocketBase auth token and accepts it only for a record
// in the `users` collection. A token minted for any other auth collection —
// `_superusers` above all — is not an app credential.
func (g *guard) userToken(token string) bool {
	record, err := g.app.FindAuthRecordByToken(token, core.TokenTypeAuth)
	if err != nil || record == nil {
		return false
	}
	collection := record.Collection()
	return collection != nil && collection.Name == usersCollection
}

func (g *guard) require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !g.authorized(r) {
			writeUnauthorized(w)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeUnauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="genui"`)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
}
