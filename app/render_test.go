package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/bachkukkik/mcp-genui-explore/genui"
)

const renderFixtureDir = "../tests/fixtures/render-cases"

// largeMarkdownFixture materializes the over-bound markdown case in a fresh
// temp directory. The 100,001-character JSON is past the repo's 20 KB
// tracked-file cap, so it is generated per run and never written under
// tests/fixtures.
func largeMarkdownFixture(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "markdown_too_long.json")
	payload, err := json.Marshal(map[string]any{
		"genui": 1,
		"kind":  "markdown",
		"data":  map[string]any{"markdown": strings.Repeat("x", 100001)},
	})
	if err != nil {
		t.Fatalf("build large markdown case: %v", err)
	}
	if err := os.WriteFile(path, payload, 0o644); err != nil {
		t.Fatalf("write large markdown case: %v", err)
	}
	return path
}

func compileSchema(t *testing.T, raw []byte) *jsonschema.Resolved {
	t.Helper()
	var schema jsonschema.Schema
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatalf("decode schema: %v", err)
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		t.Fatalf("resolve schema: %v", err)
	}
	return resolved
}

func validateFixture(t *testing.T, resolved *jsonschema.Resolved, path string) error {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var instance any
	if err := json.Unmarshal(raw, &instance); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
	return resolved.Validate(instance)
}

// AC-GEN-301: the schema validates every valid fixture and rejects every
// invalid one; the embedded copy stays byte-identical to docs/api.
func TestRenderSchemaCases(t *testing.T) {
	t.Log("AC-GEN-301: schema validates valid/ and rejects invalid/ cases")
	largeCase := largeMarkdownFixture(t)
	docsSchema, err := os.ReadFile("../docs/api/render-contract.schema.json")
	if err != nil {
		t.Fatalf("read docs schema: %v", err)
	}
	if string(genui.SchemaJSON()) != string(docsSchema) {
		t.Fatal("embedded schema differs from docs/api/render-contract.schema.json")
	}
	resolved := compileSchema(t, docsSchema)

	valid, err := filepath.Glob(filepath.Join(renderFixtureDir, "valid", "*.json"))
	if err != nil {
		t.Fatalf("glob valid: %v", err)
	}
	if len(valid) < 6 {
		t.Fatalf("need at least one valid case per kind, got %d", len(valid))
	}
	for _, path := range valid {
		if err := validateFixture(t, resolved, path); err != nil {
			t.Errorf("valid case %s rejected: %v", filepath.Base(path), err)
		}
	}

	invalid, err := filepath.Glob(filepath.Join(renderFixtureDir, "invalid", "*.json"))
	if err != nil {
		t.Fatalf("glob invalid: %v", err)
	}
	if len(invalid) < 9 {
		t.Fatalf("need the required invalid cases, got %d", len(invalid))
	}
	for _, path := range invalid {
		if err := validateFixture(t, resolved, path); err == nil {
			t.Errorf("invalid case %s was accepted", filepath.Base(path))
		}
	}
	if err := validateFixture(t, resolved, largeCase); err == nil {
		t.Errorf("invalid case %s was accepted", filepath.Base(largeCase))
	}

	var legacy any
	if err := json.Unmarshal([]byte(`{"a2ui":[]}`), &legacy); err != nil {
		t.Fatal(err)
	}
	if err := resolved.Validate(legacy); err == nil {
		t.Fatal("schema accepted a legacy card payload as an envelope")
	}
}

// AC-GEN-302: Envelope builds the map and rejects unknown kind/nil data;
// ViewerResult carries the envelope, summary and viewer resource URI.
func TestRenderEnvelopeHelpers(t *testing.T) {
	t.Log("AC-GEN-302: Envelope and ViewerResult helpers")
	data := map[string]any{"html": "<p>hi</p>"}
	envelope, err := genui.Envelope("html", data)
	if err != nil {
		t.Fatalf("Envelope: %v", err)
	}
	if envelope["genui"] != 1 || envelope["kind"] != "html" {
		t.Fatalf("unexpected envelope: %#v", envelope)
	}
	if _, err := genui.Envelope("chart", data); err == nil ||
		!strings.Contains(err.Error(), "kind") {
		t.Fatalf("unknown kind err = %v, want kind error", err)
	}
	if _, err := genui.Envelope("html", nil); err == nil ||
		!strings.Contains(err.Error(), "data") {
		t.Fatalf("nil data err = %v, want data error", err)
	}
	var nilMap map[string]any
	if _, err := genui.Envelope("html", nilMap); err == nil {
		t.Fatal("typed nil data was accepted")
	}

	result, err := genui.ViewerResult("html", data, "Panel")
	if err != nil {
		t.Fatalf("ViewerResult: %v", err)
	}
	structured, ok := result.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("StructuredContent type %T", result.StructuredContent)
	}
	if structured["kind"] != "html" || structured["title"] != "Panel" {
		t.Fatalf("StructuredContent = %#v", structured)
	}
	uiMeta, _ := result.Meta["ui"].(map[string]any)
	if uiMeta["resourceUri"] != genui.ViewerURI {
		t.Fatalf("Meta ui.resourceUri = %v", uiMeta["resourceUri"])
	}
	if result.Meta["ui/resourceUri"] != genui.ViewerURI {
		t.Fatalf("legacy resourceUri = %v", result.Meta["ui/resourceUri"])
	}
	if len(result.Content) != 1 {
		t.Fatalf("content items = %d", len(result.Content))
	}
	text, _ := result.Content[0].(*mcp.TextContent)
	if text == nil || !strings.Contains(text.Text, "html") || !strings.Contains(text.Text, "Panel") {
		t.Fatalf("summary = %#v", result.Content[0])
	}
	if _, err := genui.ViewerResult("image", map[string]any{"src": "javascript:alert(1)"}); err == nil {
		t.Fatal("ViewerResult accepted invalid data")
	}
}

func connectTestServer(t *testing.T, server *mcp.Server) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })
	client := mcp.NewClient(&mcp.Implementation{Name: "render-test", Version: "0"}, nil)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = clientSession.Close() })
	return clientSession
}

func toolByName(t *testing.T, session *mcp.ClientSession, name string) *mcp.Tool {
	t.Helper()
	list, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	for _, tool := range list.Tools {
		if tool.Name == name {
			return tool
		}
	}
	return nil
}

func resultText(result *mcp.CallToolResult) string {
	for _, item := range result.Content {
		if text, ok := item.(*mcp.TextContent); ok {
			return text.Text
		}
	}
	return ""
}

func callShowRender(t *testing.T, session *mcp.ClientSession, arguments map[string]any) *mcp.CallToolResult {
	t.Helper()
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "show_render", Arguments: arguments,
	})
	if err != nil {
		t.Fatalf("tools/call show_render: %v", err)
	}
	return result
}

func enumValues(raw any) map[string]bool {
	out := map[string]bool{}
	switch values := raw.(type) {
	case []string:
		for _, value := range values {
			out[value] = true
		}
	case []any:
		for _, value := range values {
			if text, ok := value.(string); ok {
				out[text] = true
			}
		}
	}
	return out
}

// AC-GEN-303: show_render is listed for the viewer role, enumerates the six
// kinds, validates data and refuses foreign-origin URLs.
func TestShowRenderTool(t *testing.T) {
	t.Log("AC-GEN-303: show_render listing, auth, validation and origin gate")
	store, _ := testIdentity(t)
	viewer := &principal{user: user{ID: "viewer-1", Roles: []Role{roleViewer}}, kind: kindUser}
	server := newMCPServer(nil, "bundle-html", viewer, store, testBase)
	session := connectTestServer(t, server)

	tool := toolByName(t, session, "show_render")
	if tool == nil {
		t.Fatal("show_render missing from viewer tools/list")
	}
	uiMeta, _ := tool.Meta["ui"].(map[string]any)
	if uiMeta["resourceUri"] != genui.ViewerURI {
		t.Fatalf("show_render resourceUri = %v", uiMeta["resourceUri"])
	}
	input, _ := tool.InputSchema.(map[string]any)
	properties, _ := input["properties"].(map[string]any)
	kindSchema, _ := properties["kind"].(map[string]any)
	kinds := enumValues(kindSchema["enum"])
	for _, want := range genui.RenderKinds {
		if !kinds[want] {
			t.Fatalf("input schema kind enum misses %q: %v", want, kinds)
		}
	}

	ok := callShowRender(t, session, map[string]any{
		"kind":  "html",
		"data":  map[string]any{"src": testBase + "/panel.html", "height": 300},
		"title": "Own panel",
	})
	if ok.IsError {
		t.Fatalf("same-origin html refused: %s", resultText(ok))
	}
	structured, _ := ok.StructuredContent.(map[string]any)
	if structured["genui"] == nil || structured["kind"] != "html" {
		t.Fatalf("show_render structuredContent = %#v", structured)
	}
	if uiMeta, _ := ok.Meta["ui"].(map[string]any); uiMeta["resourceUri"] != genui.ViewerURI {
		t.Fatalf("tool result resourceUri = %v", uiMeta["resourceUri"])
	}

	dataImage := callShowRender(t, session, map[string]any{
		"kind": "image",
		"data": map[string]any{"src": "data:image/png;base64,AAAA"},
	})
	if dataImage.IsError {
		t.Fatalf("data:image image refused: %s", resultText(dataImage))
	}
	bigMarkdown := callShowRender(t, session, map[string]any{
		"kind": "markdown",
		"data": map[string]any{"markdown": strings.Repeat("x", 100001)},
	})
	if text := resultText(bigMarkdown); !bigMarkdown.IsError || len(text) > 200 ||
		strings.Contains(text, "xxx") {
		t.Fatalf("over-cap markdown error = %v %q", bigMarkdown.IsError, text)
	}

	refusals := []struct {
		name  string
		args  map[string]any
		field string
	}{
		{"foreign html src", map[string]any{
			"kind": "html", "data": map[string]any{"src": "https://evil.example/x.html"},
		}, "src"},
		{"foreign image src", map[string]any{
			"kind": "image", "data": map[string]any{"src": "https://evil.example/p.png"},
		}, "src"},
		{"foreign media poster", map[string]any{
			"kind": "media",
			"data": map[string]any{
				"src": testBase + "/clip.mp4", "type": "video",
				"poster": "https://evil.example/poster.png",
			},
		}, "poster"},
		{"foreign model preview", map[string]any{
			"kind": "model",
			"data": map[string]any{"previews": []any{
				map[string]any{"src": testBase + "/front.png"},
				map[string]any{"src": "https://evil.example/side.png"},
			}},
		}, "previews[1].src"},
		{"foreign model download", map[string]any{
			"kind": "model",
			"data": map[string]any{
				"previews": []any{map[string]any{"src": testBase + "/front.png"}},
				"download": map[string]any{"href": "https://evil.example/model.glb"},
			},
		}, "download.href"},
		{"invalid media type", map[string]any{
			"kind": "media",
			"data": map[string]any{"src": testBase + "/a.mp4", "type": "iframe"},
		}, "type"},
		{"uppercase https", map[string]any{
			"kind": "html", "data": map[string]any{"src": "HTTPS://genui.test/x.html"},
		}, "src"},
		{"uppercase javascript", map[string]any{
			"kind": "image", "data": map[string]any{"src": "JAVASCRIPT:alert(1)"},
		}, "src"},
		{"leading whitespace", map[string]any{
			"kind": "html", "data": map[string]any{"src": " https://genui.test/x.html"},
		}, "src"},
		{"trailing whitespace", map[string]any{
			"kind": "html", "data": map[string]any{"src": "https://genui.test/x.html "},
		}, "src"},
		{"protocol-relative", map[string]any{
			"kind": "image", "data": map[string]any{"src": "//evil.example/p.png"},
		}, "src"},
		{"userinfo", map[string]any{
			"kind": "image", "data": map[string]any{"src": "https://a@evil.example/p.png"},
		}, "src"},
		{"svg in html src", map[string]any{
			"kind": "html",
			"data": map[string]any{"src": "data:image/svg+xml;base64,PHN2Zy8+"},
		}, "src"},
		{"svg in media src", map[string]any{
			"kind": "media",
			"data": map[string]any{
				"src": "data:image/svg+xml;base64,PHN2Zy8+", "type": "video",
			},
		}, "src"},
		{"svg in media poster", map[string]any{
			"kind": "media",
			"data": map[string]any{
				"src": testBase + "/clip.mp4", "type": "video",
				"poster": "data:image/svg+xml;base64,PHN2Zy8+",
			},
		}, "poster"},
		{"svg in model download", map[string]any{
			"kind": "model",
			"data": map[string]any{
				"previews": []any{map[string]any{"src": testBase + "/front.png"}},
				"download": map[string]any{"href": "data:image/svg+xml;base64,PHN2Zy8+"},
			},
		}, "download.href"},
	}
	for _, tc := range refusals {
		result := callShowRender(t, session, tc.args)
		if !result.IsError {
			t.Errorf("%s: accepted", tc.name)
			continue
		}
		if text := resultText(result); !strings.Contains(text, tc.field) {
			t.Errorf("%s: error %q does not name field %q", tc.name, text, tc.field)
		}
	}

	accepted := []struct {
		name, base string
		args       map[string]any
	}{
		{"default port url", testBase, map[string]any{
			"kind": "html", "data": map[string]any{"src": testBase + ":443/panel.html"},
		}},
		{"default port base", testBase + ":443", map[string]any{
			"kind": "html", "data": map[string]any{"src": testBase + "/panel.html"},
		}},
		{"same-host path", testBase, map[string]any{
			"kind": "image", "data": map[string]any{"src": testBase + "/pixel.png"},
		}},
		{"svg in image src", testBase, map[string]any{
			"kind": "image",
			"data": map[string]any{"src": "data:image/svg+xml;base64,PHN2Zy8+"},
		}},
	}
	for _, tc := range accepted {
		acceptServer := newMCPServer(nil, "bundle-html", viewer, store, tc.base)
		acceptSession := connectTestServer(t, acceptServer)
		if result := callShowRender(t, acceptSession, tc.args); result.IsError {
			t.Errorf("%s: refused: %s", tc.name, resultText(result))
		}
	}

	noBaseServer := newMCPServer(nil, "bundle-html", viewer, store, "")
	noBaseSession := connectTestServer(t, noBaseServer)
	noBaseURL := callShowRender(t, noBaseSession, map[string]any{
		"kind": "html", "data": map[string]any{"src": testBase + "/panel.html"},
	})
	if text := resultText(noBaseURL); !noBaseURL.IsError ||
		!strings.Contains(text, "PUBLIC_BASE_URL") || !strings.Contains(text, "src") {
		t.Fatalf("no-base url call = %v %q", noBaseURL.IsError, text)
	}
	noBaseInline := callShowRender(t, noBaseSession, map[string]any{
		"kind": "html", "data": map[string]any{"html": "<p>inline</p>"},
	})
	if noBaseInline.IsError {
		t.Fatalf("no-base inline html refused: %s", resultText(noBaseInline))
	}
	noBaseMarkdown := callShowRender(t, noBaseSession, map[string]any{
		"kind": "markdown", "data": map[string]any{"markdown": "# Inline"},
	})
	if noBaseMarkdown.IsError {
		t.Fatalf("no-base markdown refused: %s", resultText(noBaseMarkdown))
	}

	noRole := &principal{user: user{ID: "none-1"}, kind: kindUser}
	deniedServer := newMCPServer(nil, "bundle-html", noRole, store, testBase)
	deniedSession := connectTestServer(t, deniedServer)
	if toolByName(t, deniedSession, "show_render") != nil {
		t.Fatal("show_render listed for a principal without the viewer role")
	}
	denied := callShowRender(t, deniedSession, map[string]any{
		"kind": "html", "data": map[string]any{"html": "<p>x</p>"},
	})
	if !denied.IsError || !strings.Contains(resultText(denied), "not authorized") {
		t.Fatalf("no-role call = %v %q", denied.IsError, resultText(denied))
	}

	anonServer := newMCPServer(nil, "bundle-html", nil, store, testBase)
	anonSession := connectTestServer(t, anonServer)
	anon := callShowRender(t, anonSession, map[string]any{
		"kind": "html", "data": map[string]any{"html": "<p>x</p>"},
	})
	if !anon.IsError || !strings.Contains(resultText(anon), "not authorized") {
		t.Fatalf("nil principal call = %v %q", anon.IsError, resultText(anon))
	}
}

func resourceDomains(meta mcp.Meta) (connect, resource, frame any) {
	ui, _ := meta["ui"].(map[string]any)
	csp, _ := ui["csp"].(map[string]any)
	return csp["connectDomains"], csp["resourceDomains"], csp["frameDomains"]
}

func containsDomain(raw any, want string) bool {
	switch values := raw.(type) {
	case []string:
		for _, value := range values {
			if value == want {
				return true
			}
		}
	case []any:
		for _, value := range values {
			if value == want {
				return true
			}
		}
	}
	return false
}

// AC-GEN-304: the viewer resource is listed with the app MIME, its bytes equal
// the card app's, and its CSP domains appear only with a configured base.
func TestViewerResource(t *testing.T) {
	t.Log("AC-GEN-304: ui://genui/viewer resource and conditional CSP")
	store, _ := testIdentity(t)
	viewer := &principal{user: user{ID: "viewer-1", Roles: []Role{roleViewer}}, kind: kindUser}
	server := newMCPServer(nil, "shared-bundle-bytes", viewer, store, testBase)
	session := connectTestServer(t, server)

	resources, err := session.ListResources(context.Background(), nil)
	if err != nil {
		t.Fatalf("resources/list: %v", err)
	}
	var viewerRes *mcp.Resource
	for _, resource := range resources.Resources {
		if resource.URI == genui.ViewerURI {
			viewerRes = resource
		}
	}
	if viewerRes == nil {
		t.Fatal("ui://genui/viewer missing from resources/list")
	}
	if viewerRes.MIMEType != genui.AppMIME {
		t.Fatalf("viewer mimeType = %q", viewerRes.MIMEType)
	}
	connect, resource, frame := resourceDomains(viewerRes.Meta)
	if !containsDomain(connect, testBase) || !containsDomain(resource, testBase) ||
		!containsDomain(frame, testBase) {
		t.Fatalf("viewer csp domains = %v / %v / %v", connect, resource, frame)
	}

	cardRead, err := session.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: genui.AppURI})
	if err != nil {
		t.Fatalf("read card resource: %v", err)
	}
	viewerRead, err := session.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: genui.ViewerURI})
	if err != nil {
		t.Fatalf("read viewer resource: %v", err)
	}
	cardText := cardRead.Contents[0].Text
	viewerText := viewerRead.Contents[0].Text
	if cardText == "" || viewerText != cardText {
		t.Fatalf("viewer bytes (%d) differ from card bytes (%d)",
			len(viewerText), len(cardText))
	}

	plainServer := newMCPServer(nil, "shared-bundle-bytes", viewer, store, "")
	plainSession := connectTestServer(t, plainServer)
	plainList, err := plainSession.ListResources(context.Background(), nil)
	if err != nil {
		t.Fatalf("plain resources/list: %v", err)
	}
	for _, resource := range plainList.Resources {
		if resource.URI != genui.ViewerURI {
			continue
		}
		if c, r, f := resourceDomains(resource.Meta); c != nil || r != nil || f != nil {
			t.Fatalf("unconfigured viewer declared csp domains: %v / %v / %v", c, r, f)
		}
	}
}

// AC-GEN-305: Envelope round-trips through viewer results and all three
// carriers; a legacy card payload is not mistaken for an envelope.
func TestRenderEnvelopeRoundTripAndLegacy(t *testing.T) {
	t.Log("AC-GEN-305: envelope round trip and legacy payload recognition")
	data := map[string]any{"markdown": "# Hello"}
	result, err := genui.ViewerResult("markdown", data, "Note")
	if err != nil {
		t.Fatalf("ViewerResult: %v", err)
	}
	fromStructured, ok := genui.ParseEnvelope(result)
	if !ok || fromStructured["kind"] != "markdown" || fromStructured["title"] != "Note" {
		t.Fatalf("structured carrier = %#v %v", fromStructured, ok)
	}
	encoded, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatalf("marshal envelope: %v", err)
	}
	resourceCarrier := &mcp.CallToolResult{Content: []mcp.Content{
		&mcp.EmbeddedResource{Resource: &mcp.ResourceContents{
			URI: genui.ViewerURI, MIMEType: "application/json", Text: string(encoded),
		}},
	}}
	fromResource, ok := genui.ParseEnvelope(resourceCarrier)
	if !ok || fromResource["kind"] != "markdown" {
		t.Fatalf("resource carrier = %#v %v", fromResource, ok)
	}
	for _, text := range []string{
		string(encoded),
		"[Resource from host at ui://genui/viewer] " + string(encoded),
	} {
		textCarrier := &mcp.CallToolResult{Content: []mcp.Content{
			&mcp.TextContent{Text: text},
		}}
		fromText, ok := genui.ParseEnvelope(textCarrier)
		if !ok || fromText["kind"] != "markdown" {
			t.Fatalf("text carrier = %#v %v (text %q)", fromText, ok, text)
		}
	}

	legacy := &mcp.CallToolResult{
		StructuredContent: map[string]any{"a2ui": []any{}},
		Content: []mcp.Content{
			&mcp.TextContent{Text: "### GenUI Explorer\n\nCount: 0"},
			&mcp.EmbeddedResource{Resource: &mcp.ResourceContents{
				URI: cardResourceURI, MIMEType: genui.A2UIMIME, Text: `[{"version":"1.0"}]`,
			}},
		},
	}
	if envelope, ok := genui.ParseEnvelope(legacy); ok {
		t.Fatalf("legacy payload parsed as envelope: %#v", envelope)
	}
}
