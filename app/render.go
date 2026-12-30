// The genui/1 viewer face (PRD 19): one sample tool, one resource, one shared
// bundle. show_render serves any kind through the same viewer app; the card
// tools keep their own resources and wire shape unchanged.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/bachkukkik/mcp-genui-explore/genui"
)

// addViewerSurface registers the modality-agnostic viewer tool and resource.
// configuredBase is configuredPublicBase(): the same-origin URL gate allows
// only that origin, refuses URL fields when it is empty, and the resource
// declares its CSP domains only when it is set.
func addViewerSurface(server *mcp.Server, page string, p *principal,
	ids *identityStore, configuredBase string) {

	server.AddTool(&mcp.Tool{
		Name:  "show_render",
		Title: "Show render",
		Description: "Render one genui/1 payload through the viewer app: pass a `kind` " +
			"(a2ui, html, image, media, model, markdown) and its `data`. Requires the " +
			"viewer role. Local html/src, image/src, media/src and media/poster, and " +
			"model preview/download URLs must use this server's public origin; data:image " +
			"URLs are allowed, except data:image/svg+xml only in image fields.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"kind": map[string]any{
					"type":        "string",
					"enum":        genui.RenderKinds,
					"description": "Render modality.",
				},
				"data": map[string]any{
					"type":        "object",
					"description": "Kind-specific data validated by docs/api/render-contract.schema.json.",
				},
				"title": map[string]any{
					"type": "string", "maxLength": 200,
					"description": "Optional display title (at most 200 characters).",
				},
			},
			"required": []string{"kind", "data"},
		},
		Meta: appMeta(genui.ViewerURI, "model"),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if allow, required := ids.authorize(p.account(), appRender, actionView); !allow {
			return denied(appRender, actionView, required), nil
		}
		var args struct {
			Kind  string          `json:"kind"`
			Data  json.RawMessage `json:"data"`
			Title string          `json:"title"`
		}
		if len(req.Params.Arguments) > 0 {
			if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
				return toolError("invalid arguments: " + err.Error()), nil
			}
		}
		if len(args.Data) == 0 || string(args.Data) == "null" {
			return toolError("data is required"), nil
		}
		var data any
		if err := json.Unmarshal(args.Data, &data); err != nil {
			return toolError("data must be a JSON object"), nil
		}
		envelope, err := genui.Envelope(args.Kind, data)
		if err != nil {
			return toolError(err.Error()), nil
		}
		if args.Title != "" {
			envelope["title"] = args.Title
		}
		if err := genui.ValidateEnvelope(envelope); err != nil {
			return toolError(genui.FieldError(err)), nil
		}
		object, ok := data.(map[string]any)
		if !ok {
			return toolError("data must be an object"), nil
		}
		if err := checkRenderOrigins(args.Kind, object, configuredBase); err != nil {
			return toolError(err.Error()), nil
		}
		result, err := genui.ViewerResult(args.Kind, data, args.Title)
		if err != nil {
			return toolError(genui.FieldError(err)), nil
		}
		return result, nil
	})

	resource := &mcp.Resource{
		URI:         genui.ViewerURI,
		Name:        "GenUI render viewer",
		Title:       "GenUI render viewer",
		Description: "Shared MCP App viewer for the genui/1 render contract; same bytes as the card app.",
		MIMEType:    genui.AppMIME,
	}
	if configuredBase != "" {
		domains := []string{configuredBase}
		resource.Meta = mcp.Meta{
			"ui": map[string]any{
				"csp": map[string]any{
					"connectDomains":  domains,
					"resourceDomains": domains,
					"frameDomains":    domains,
				},
			},
		}
	}
	server.AddResource(resource, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
			URI:      genui.ViewerURI,
			MIMEType: genui.AppMIME,
			Text:     page,
		}}}, nil
	})
}

// checkRenderOrigins refuses a URL field whose origin is not the configured
// public origin; data:image URLs are otherwise allowed, and
// data:image/svg+xml is allowed only in img-only fields. With no configured
// public base every URL field is refused. Every message names the field.
func checkRenderOrigins(kind string, data map[string]any, configuredBase string) error {
	base := strings.TrimRight(strings.TrimSpace(configuredBase), "/")
	wantScheme, wantHost, wantPort, baseOK := normalizeOrigin(base)
	check := func(field string, raw any, allowSVG bool) error {
		value, ok := raw.(string)
		if !ok || value == "" {
			return nil
		}
		if base == "" {
			return fmt.Errorf("data.%s: URLs are disabled until PUBLIC_BASE_URL is set", field)
		}
		if !baseOK {
			return fmt.Errorf("data.%s: server PUBLIC_BASE_URL is invalid", field)
		}
		if value != strings.TrimSpace(value) {
			return fmt.Errorf("data.%s: URL has leading or trailing whitespace", field)
		}
		lower := strings.ToLower(value)
		if strings.HasPrefix(lower, "data:image/") {
			if strings.HasPrefix(lower, "data:image/svg+xml") && !allowSVG {
				return fmt.Errorf("data.%s: data:image/svg+xml is only allowed in image fields", field)
			}
			return nil
		}
		parsed, err := url.Parse(value)
		if err != nil || parsed.Host == "" || parsed.User != nil {
			return fmt.Errorf("data.%s must be on this server's origin %s", field, base)
		}
		scheme, host, port, ok := normalizeOrigin(value)
		if !ok || scheme != wantScheme || host != wantHost || port != wantPort {
			return fmt.Errorf("data.%s is not on this server's origin %s", field, base)
		}
		return nil
	}
	switch kind {
	case string(genui.RenderHTML):
		return check("src", data["src"], false)
	case string(genui.RenderImage):
		return check("src", data["src"], true)
	case string(genui.RenderMedia):
		if err := check("src", data["src"], false); err != nil {
			return err
		}
		return check("poster", data["poster"], false)
	case string(genui.RenderModel):
		if previews, ok := data["previews"].([]any); ok {
			for index, raw := range previews {
				preview, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				if err := check(fmt.Sprintf("previews[%d].src", index), preview["src"], true); err != nil {
					return err
				}
			}
		}
		if download, ok := data["download"].(map[string]any); ok {
			return check("download.href", download["href"], false)
		}
	}
	return nil
}

// normalizeOrigin returns a lowercased scheme and host plus the effective
// port (443 for https, 80 for http when absent).
func normalizeOrigin(raw string) (scheme, host, port string, ok bool) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || parsed.User != nil {
		return "", "", "", false
	}
	scheme = strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", "", "", false
	}
	host = strings.ToLower(parsed.Hostname())
	if host == "" {
		return "", "", "", false
	}
	port = parsed.Port()
	if port == "" {
		if scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	return scheme, host, port, true
}
