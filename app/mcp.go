// The MCP surface (S1): the tools, one resource, and the one authorization
// call each tool makes before it produces any A2UI. The go-sdk builds a
// server per HTTP request in stateless mode, so the tool list and the handlers
// share the request's principal.
//
// A card is an instance: `show_genui_card` and `show_mindlink_card` create one
// when called without an `instance` and attach to one when called with it, so
// two placements share a state only on purpose (docs/13).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/bachkukkik/mcp-genui-explore/genui"
)

const (
	cardResourceURI     = "a2ui://genui/card"
	cardDataURI         = "a2ui://genui/card/data"
	mindlinkResourceURI = "a2ui://genui/mindlink"
	mindlinkDataURI     = "a2ui://genui/mindlink/data"
	opsResourceURI      = "a2ui://genui/ops"
)

// newMCPServer exposes the model-visible entry tools, the app-visible
// callback tool and the ui:// resource. Every handler authorizes the captured
// principal; a nil principal fails closed. The data store is resolved from
// that same principal, so a tool argument can never select a tenant.
func newMCPServer(data *dataPlane, page string, p *principal, ids *identityStore,
	origin, configuredBase string) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{
		Name:    "mcp-genui-explore",
		Title:   "GenUI Explorer",
		Version: version,
	}, nil)

	server.AddTool(&mcp.Tool{
		Name:  "show_genui_card",
		Title: "Show GenUI card",
		Description: "Open the GenUI Explorer counter card: an A2UI v1.0 surface with its own " +
			"live counter and an increase button. Call it WITHOUT `instance` to get a new, " +
			"separate card. Pass an `instance` id to attach to an existing card, so two " +
			"placements share one state. Requires the viewer role.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"instance": map[string]any{
					"type":        "string",
					"description": "Existing card instance id; omit to create a new card.",
				},
			},
		},
		Meta: appMeta(genui.AppURI, "model"),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if allow, required := ids.authorize(p.account(), appCounter, actionView); !allow {
			return denied(appCounter, actionView, required), nil
		}
		store, err := data.storeFor(p)
		if err != nil {
			return toolError(err.Error()), nil
		}
		instance := instanceArgument(req.Params.Arguments)
		state, err := instanceFor(ctx, store, instance, genui.KindCounter,
			"show_mindlink_card", p.ID)
		if err != nil {
			return toolError(err.Error()), nil
		}
		card := state.Card()
		return a2uiResult(card, card, cardResourceURI)
	})

	server.AddTool(&mcp.Tool{
		Name:  "show_mindlink_card",
		Title: "Show GenUI mind-link card",
		Description: "Open the GenUI mind-link card: one A2UI v1.0 surface whose two halves " +
			"stay equal — bumping one sets the other in the same update. Call it WITHOUT " +
			"`instance` to get a new, separate card. Pass an `instance` id to attach to an " +
			"existing card, so two placements share one state. Requires the viewer role.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"instance": map[string]any{
					"type":        "string",
					"description": "Existing mind-link instance id; omit to create a new card.",
				},
			},
		},
		Meta: appMeta(genui.AppURI, "model"),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if allow, required := ids.authorize(p.account(), appMindlink, actionView); !allow {
			return denied(appMindlink, actionView, required), nil
		}
		store, err := data.storeFor(p)
		if err != nil {
			return toolError(err.Error()), nil
		}
		instance := instanceArgument(req.Params.Arguments)
		state, err := instanceFor(ctx, store, instance, genui.KindMindlink,
			"show_genui_card", p.ID)
		if err != nil {
			return toolError(err.Error()), nil
		}
		card := state.Card()
		return a2uiResult(card, card, mindlinkResourceURI)
	})

	server.AddTool(&mcp.Tool{
		Name:        "genui_action",
		Title:       "GenUI action",
		Description: "Apply a button action to ONE card instance and return the A2UI data-model update. `instance` is required: it comes from the card's button context, or from an earlier show call. Requires the operator role for the card's kind.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"instance": map[string]any{
					"type":        "string",
					"description": "Card instance id the action applies to.",
				},
				"op": map[string]any{
					"type": "string", "enum": []string{genui.OpIncrement, genui.OpBump},
					"default":     genui.OpIncrement,
					"description": "State operation: increment a counter, bump one half of a mind-link.",
				},
				"step": map[string]any{
					"type": "integer", "default": 1, "minimum": 1, "maximum": 100,
					"description": "Amount to add when op is increment.",
				},
				"side": map[string]any{
					"type": "string", "enum": []string{"left", "right"},
					"description": "Half to move when op is bump.",
				},
			},
			"required": []string{"instance"},
		},
		Meta: mcp.Meta{"ui": map[string]any{"visibility": []string{"app"}}},
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := map[string]any{}
		if len(req.Params.Arguments) > 0 {
			if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
				return nil, fmt.Errorf("invalid arguments: %w", err)
			}
		}
		instance, _ := args["instance"].(string)
		if strings.TrimSpace(instance) == "" {
			return toolError("instance is required: pass the card's instance id"), nil
		}
		store, err := data.storeFor(p)
		if err != nil {
			return toolError(err.Error()), nil
		}
		state, err := store.Get(ctx, instance)
		if err != nil {
			return toolError(err.Error()), nil
		}
		if allow, required := ids.authorize(p.account(), state.Kind, actionAct); !allow {
			return denied(state.Kind, actionAct, required), nil
		}
		next, err := store.Apply(ctx, instance, args)
		if err != nil {
			return toolError(err.Error()), nil
		}
		return a2uiResult(next.Card(), next.Patch(), dataURIFor(next.Kind))
	})

	// Admin-only. It stays registered so a direct call gets this handler's
	// denial rather than "unknown tool"; tools/list hides it per request in
	// toolsListFilter. go-sdk v1.9.1 has no per-session filter, but the
	// stateless factory gives us one server per request, which is equivalent.
	server.AddTool(&mcp.Tool{
		Name:        "show_ops_card",
		Title:       "Show ops card",
		Description: "Open the admin-only GenUI ops surface. Requires the admin role.",
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		Meta:        appMeta(opsResourceURI, "model"),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if allow, required := ids.authorize(p.account(), appOps, actionView); !allow {
			return denied(appOps, actionView, required), nil
		}
		card := genui.OpsCard()
		return a2uiResult(card, card, opsResourceURI)
	})

	// Admin-only user administration (PRD 11). It shares applyRoles with the
	// /admin page and the JSON API, so the lockout guard and the role
	// vocabulary are one rule on every face.
	server.AddTool(&mcp.Tool{
		Name:  "set_user_roles",
		Title: "Set user roles",
		Description: "Replace a user's roles (viewer, operator, admin) by email " +
			"and return a text summary. Requires the admin role.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"email": map[string]any{
					"type": "string", "description": "Email of the user to change.",
				},
				"roles": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string"},
					"description": "Roles to grant: viewer, operator, admin.",
				},
			},
			"required": []string{"email", "roles"},
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if !adminOnly(p) {
			return denied(subjectUsers, actionManage, roleAdmin), nil
		}
		var args struct {
			Email string   `json:"email"`
			Roles []string `json:"roles"`
		}
		if len(req.Params.Arguments) > 0 {
			if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
				return nil, fmt.Errorf("invalid arguments: %w", err)
			}
		}
		roles, err := parseRoles(args.Roles)
		if err != nil {
			return toolError(err.Error()), nil
		}
		target, err := ids.userByEmail(strings.TrimSpace(args.Email))
		if err != nil {
			return toolError("no user with that email"), nil
		}
		updated, err := applyRoles(ids, p.account(), target.ID, roles)
		if errors.Is(err, errLockout) {
			return toolError(errLockout.Error()), nil
		}
		if err != nil {
			return nil, fmt.Errorf("set roles: %w", err)
		}
		summary := strings.Join(roleStrings(updated.Roles), ", ")
		if summary == "" {
			summary = "none"
		}
		return textResult(fmt.Sprintf("roles for %s: %s", updated.Email, summary)), nil
	})

	server.AddResource(&mcp.Resource{
		URI:         genui.AppURI,
		Name:        "GenUI card app",
		Title:       "GenUI Explorer card",
		Description: "Self-contained MCP App with an embedded A2UI renderer that draws either card kind.",
		MIMEType:    genui.AppMIME,
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
			URI:      genui.AppURI,
			MIMEType: genui.AppMIME,
			Text:     page,
		}}}, nil
	})

	addViewerSurface(server, page, p, ids, origin, configuredBase)
	server.AddReceivingMiddleware(toolsListFilter(p, ids))
	return server
}

// instanceArgument reads the optional `instance` an entry tool was given.
func instanceArgument(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var args struct {
		Instance string `json:"instance"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return ""
	}
	return strings.TrimSpace(args.Instance)
}

// instanceFor resolves an entry tool's `instance`: empty creates a new card of
// kind, present attaches to the card that already holds that state. A card of
// the other kind is refused by naming the tool that fits, so the model can
// correct itself.
func instanceFor(ctx context.Context, store dataStore, instance, kind, otherTool, owner string) (*cardState, error) {
	if instance == "" {
		return store.Create(ctx, kind, owner)
	}
	state, err := store.Get(ctx, instance)
	if err != nil {
		return nil, err
	}
	if state.Kind != kind {
		return nil, fmt.Errorf("instance %s is a %s card; use %s to attach to it",
			instance, state.Kind, otherTool)
	}
	return state, nil
}

// dataURIFor is the a2ui:// resource a patch rides on, one per card kind.
func dataURIFor(kind string) string {
	if kind == genui.KindMindlink {
		return mindlinkDataURI
	}
	return cardDataURI
}

// toolsListFilter removes the admin-only tools from tools/list for anyone who
// could not call them. The handlers stay registered, so denial and hiding are
// both true.
func toolsListFilter(p *principal, ids *identityStore) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			result, err := next(ctx, method, req)
			if err != nil || method != "tools/list" {
				return result, err
			}
			hidden := map[string]bool{}
			if allow, _ := ids.authorize(p.account(), appOps, actionView); !allow {
				hidden["show_ops_card"] = true
			}
			if allow, _ := ids.authorize(p.account(), appRender, actionView); !allow {
				hidden["show_render"] = true
			}
			if !adminOnly(p) {
				hidden["set_user_roles"] = true
			}
			if len(hidden) == 0 {
				return result, nil
			}
			list, ok := result.(*mcp.ListToolsResult)
			if !ok {
				return result, nil
			}
			filtered := make([]*mcp.Tool, 0, len(list.Tools))
			for _, tool := range list.Tools {
				if !hidden[tool.Name] {
					filtered = append(filtered, tool)
				}
			}
			trimmed := *list
			trimmed.Tools = filtered
			return &trimmed, nil
		}
	}
}

// denied is the MCP rendering of a deny: a tool error naming the app, the
// action and the role that would have allowed it. No A2UI is generated.
func denied(app, action string, required Role) *mcp.CallToolResult {
	return toolError(denyText(app, action, required))
}

// toolError is a refused-but-handled call: a tool error carrying the reason
// and no payload.
func toolError(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{&mcp.TextContent{Text: text}},
	}
}

// textResult is a plain-text answer to a tool that changes state instead of
// rendering a surface.
func textResult(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: text}},
	}
}

// appMeta is the MCP Apps tool annotation. `ui/resourceUri` is the legacy key;
// hosts that predate the nested form still read it.
func appMeta(resourceURI, visibility string) mcp.Meta {
	return mcp.Meta{
		"ui": map[string]any{
			"resourceUri": resourceURI,
			"visibility":  []string{visibility},
		},
		"ui/resourceUri": resourceURI,
	}
}
