// The genui/1 render contract: one envelope, many modalities. The envelope
// rules live in render_contract.schema.json (kept byte-identical to
// docs/api/render-contract.schema.json by AC-GEN-301), embedded here so the
// binary validates without reading the tree at runtime.
package genui

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ViewerURI is the MCP resource that serves the shared renderer bundle.
const ViewerURI = "ui://genui/viewer"

// RenderKind is one value of the envelope's `kind` field.
type RenderKind string

const (
	RenderA2UI     RenderKind = "a2ui"
	RenderHTML     RenderKind = "html"
	RenderImage    RenderKind = "image"
	RenderMedia    RenderKind = "media"
	RenderModel    RenderKind = "model"
	RenderMarkdown RenderKind = "markdown"
)

// RenderKinds is the closed vocabulary of envelope kinds, in schema order.
var RenderKinds = []string{
	string(RenderA2UI), string(RenderHTML), string(RenderImage),
	string(RenderMedia), string(RenderModel), string(RenderMarkdown),
}

//go:embed render_contract.schema.json
var renderContractSchema []byte

var (
	schemaOnce     sync.Once
	resolvedSchema *jsonschema.Resolved
	schemaErr      error
)

// SchemaJSON returns a copy of the embedded contract schema bytes.
func SchemaJSON() []byte { return bytes.Clone(renderContractSchema) }

func schemaValidator() (*jsonschema.Resolved, error) {
	schemaOnce.Do(func() {
		var schema jsonschema.Schema
		if err := json.Unmarshal(renderContractSchema, &schema); err != nil {
			schemaErr = fmt.Errorf("decode render contract schema: %w", err)
			return
		}
		resolvedSchema, schemaErr = schema.Resolve(nil)
		if schemaErr != nil {
			schemaErr = fmt.Errorf("resolve render contract schema: %w", schemaErr)
		}
	})
	return resolvedSchema, schemaErr
}

// KnownRenderKind reports whether kind is one of the six contract kinds.
func KnownRenderKind(kind string) bool {
	for _, candidate := range RenderKinds {
		if kind == candidate {
			return true
		}
	}
	return false
}

// Envelope builds the genui/1 envelope for a known kind and non-nil data.
func Envelope(kind string, data any) (map[string]any, error) {
	if !KnownRenderKind(kind) {
		return nil, fmt.Errorf("kind: unknown render kind %q", kind)
	}
	if data == nil {
		return nil, errors.New("data is required")
	}
	value := reflect.ValueOf(data)
	if value.Kind() == reflect.Map && value.IsNil() {
		return nil, errors.New("data is required")
	}
	return map[string]any{"genui": 1, "kind": kind, "data": data}, nil
}

// ValidateEnvelope validates one envelope against the contract schema.
func ValidateEnvelope(envelope map[string]any) error {
	validator, err := schemaValidator()
	if err != nil {
		return err
	}
	if err := validator.Validate(envelope); err != nil {
		return fmt.Errorf("invalid envelope: %w", err)
	}
	return nil
}

// FieldError turns a schema validation error into one short line naming the
// failing field and a fixed reason. It never echoes the instance value and
// caps the whole message at 200 characters.
func FieldError(err error) string {
	message := strings.TrimPrefix(err.Error(), "invalid envelope: ")
	var parts []string
	for strings.HasPrefix(message, "validating ") {
		message = strings.TrimPrefix(message, "validating ")
		cut := strings.Index(message, ": ")
		if cut < 0 {
			break
		}
		parts = append(parts, schemaPathFields(message[:cut])...)
		message = message[cut+2:]
	}
	field := strings.Join(parts, ".")
	text := "invalid render data: "
	if field != "" {
		text += field + ": "
	}
	text += schemaReason(message)
	if len(text) > 200 {
		text = text[:200]
	}
	return text
}

// schemaPathFields extracts data property names from one schema path, marking
// array item properties with [].
func schemaPathFields(path string) []string {
	segments := strings.Split(path, "/")
	var parts []string
	for i := 0; i < len(segments); i++ {
		switch segments[i] {
		case "properties":
			if i+1 < len(segments) {
				parts = append(parts, segments[i+1])
				i++
			}
		case "items":
			if len(parts) > 0 {
				parts[len(parts)-1] += "[]"
			}
		}
	}
	return parts
}

// schemaReason maps the validator's reason to a fixed phrase so no instance
// value can reach the tool error.
func schemaReason(reason string) string {
	switch {
	case strings.HasPrefix(reason, "maxLength:"):
		return "maxLength exceeded"
	case strings.HasPrefix(reason, "minLength:"):
		return "minLength not met"
	case strings.HasPrefix(reason, "pattern:"):
		return "pattern mismatch"
	case strings.HasPrefix(reason, "enum:"):
		return "value is not one of the allowed values"
	case strings.HasPrefix(reason, "const:"):
		return "unexpected value"
	case strings.HasPrefix(reason, "type:"):
		return "wrong type"
	case strings.HasPrefix(reason, "required:"):
		return strings.TrimPrefix(reason, "required: ")
	case strings.HasPrefix(reason, "minItems:"):
		return "too few items"
	case strings.HasPrefix(reason, "maxItems:"):
		return "too many items"
	case strings.HasPrefix(reason, "unexpected additional properties"):
		return "unexpected field"
	case strings.HasPrefix(reason, "oneOf:"), strings.HasPrefix(reason, "anyOf:"):
		return "does not match an allowed shape"
	case strings.HasPrefix(reason, "not:"):
		return "matches a forbidden shape"
	case strings.HasPrefix(reason, "minProperties:"),
		strings.HasPrefix(reason, "maxProperties:"):
		return "wrong number of fields"
	case strings.HasPrefix(reason, "minimum:"),
		strings.HasPrefix(reason, "maximum:"),
		strings.HasPrefix(reason, "exclusiveMinimum:"),
		strings.HasPrefix(reason, "exclusiveMaximum:"),
		strings.HasPrefix(reason, "multipleOf:"):
		return "number out of range"
	}
	return "invalid value"
}

// ViewerResult returns the tool result every viewer tool sends: the envelope
// in StructuredContent, a short text summary, and the viewer resource URI.
func ViewerResult(kind string, data any, title ...string) (*mcp.CallToolResult, error) {
	envelope, err := Envelope(kind, data)
	if err != nil {
		return nil, err
	}
	summary := kind
	if len(title) > 0 && strings.TrimSpace(title[0]) != "" {
		envelope["title"] = title[0]
		summary = kind + ": " + title[0]
	}
	if err := ValidateEnvelope(envelope); err != nil {
		return nil, err
	}
	return &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: summary}},
		StructuredContent: envelope,
		Meta: mcp.Meta{
			"ui":             map[string]any{"resourceUri": ViewerURI},
			"ui/resourceUri": ViewerURI,
		},
	}, nil
}

// ParseEnvelope reads an envelope from a tool result in contract order:
// structuredContent, then a resource item's text, then a text item. A legacy
// card payload (an a2ui value with no envelope) returns false so the caller
// can keep the old path.
func ParseEnvelope(result *mcp.CallToolResult) (map[string]any, bool) {
	if result == nil {
		return nil, false
	}
	if envelope, ok := asEnvelope(result.StructuredContent); ok {
		return envelope, true
	}
	for _, item := range result.Content {
		resource, ok := item.(*mcp.EmbeddedResource)
		if !ok || resource.Resource == nil {
			continue
		}
		if envelope, ok := parseEnvelopeText(resource.Resource.Text); ok {
			return envelope, true
		}
	}
	for _, item := range result.Content {
		text, ok := item.(*mcp.TextContent)
		if !ok {
			continue
		}
		if envelope, ok := parseEnvelopeText(text.Text); ok {
			return envelope, true
		}
	}
	return nil, false
}

func parseEnvelopeText(raw string) (map[string]any, bool) {
	text := strings.TrimSpace(raw)
	if envelope, ok := parseEnvelopeJSON(text); ok {
		return envelope, true
	}
	if strings.HasPrefix(text, "[Resource from ") {
		if index := strings.Index(text, "] "); index >= 0 {
			return parseEnvelopeJSON(strings.TrimSpace(text[index+2:]))
		}
	}
	return nil, false
}

func parseEnvelopeJSON(text string) (map[string]any, bool) {
	var parsed any
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		return nil, false
	}
	return asEnvelope(parsed)
}

func asEnvelope(value any) (map[string]any, bool) {
	object, ok := value.(map[string]any)
	if !ok {
		return nil, false
	}
	if _, present := object["genui"]; !present {
		return nil, false
	}
	return object, true
}
