// The MCP surface (S1): the tools, one resource, and the one authorization
// call each tool makes before it produces any A2UI. The go-sdk builds a
// server per HTTP request in stateless mode, so the tool list and the handlers
// share the request's principal.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/bachkukkik/mcp-genui-explorer/genui"
)

const (
	cardResourceURI = "a2ui://genui/card"
	cardDataURI     = "a2ui://genui/card/data"
	opsResourceURI  = "a2ui://genui/ops"
)

// newMCPServer exposes the model-visible entry tools, the app-visible
// callback tool and the ui:// resource. Every handler authorizes the captured
// principal; a nil principal fails closed. The data store is resolved from
// that same principal, so a tool argument can never select a tenant.
func newMCPServer(data *dataPlane, page string, p *principal, ids *identityStore) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{
		Name:    "mcp-genui-explorer",
		Title:   "GenUI Explorer",
		Version: version,
	}, nil)

	server.AddTool(&mcp.Tool{
		Name:  "show_genui_card",
		Title: "Show GenUI card",
		Description: "Open the GenUI Explorer card: an A2UI v1.0 surface with a live " +
			"counter and an increase button. Use it when the user asks to see the card. " +
			"Requires the viewer role.",
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		Meta:        appMeta(genui.AppURI, "model"),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if allow, required := ids.authorize(p.account(), appCounter, actionView); !allow {
			return denied(appCounter, actionView, required), nil
		}
		counter, err := data.storeFor(p)
		if err != nil {
			return toolError(err.Error()), nil
		}
		count, err := counter.Count(ctx)
		if err != nil {
			return nil, fmt.Errorf("read state: %w", err)
		}
		card := genui.Card(count)
		return a2uiResult(card, card, cardResourceURI)
	})

	server.AddTool(&mcp.Tool{
		Name:        "genui_action",
		Title:       "GenUI action",
		Description: "Apply a button action from the GenUI card and return the A2UI data-model update. Requires the operator role.",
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
		if allow, required := ids.authorize(p.account(), appCounter, actionAct); !allow {
			return denied(appCounter, actionAct, required), nil
		}
		args := map[string]any{}
		if len(req.Params.Arguments) > 0 {
			if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
				return nil, fmt.Errorf("invalid arguments: %w", err)
			}
		}
		counter, err := data.storeFor(p)
		if err != nil {
			return toolError(err.Error()), nil
		}
		count, err := counter.Apply(ctx, args)
		if err != nil {
			return nil, fmt.Errorf("write state: %w", err)
		}
		// The text item is the card at the new count; the resource stays the
		// one-message patch the app applies.
		patch := genui.CountUpdate(count)
		return a2uiResult(genui.Card(count), patch, cardDataURI)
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
		Description: "Self-contained MCP App with an embedded A2UI renderer.",
		MIMEType:    genui.AppMIME,
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
			URI:      genui.AppURI,
			MIMEType: genui.AppMIME,
			Text:     page,
		}}}, nil
	})

	server.AddReceivingMiddleware(toolsListFilter(p, ids))
	return server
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
