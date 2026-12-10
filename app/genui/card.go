// Package genui is the portable core: A2UI v1.0 in, JSON out. No HTTP, no
// PocketBase, no MCP — so the same transform can be re-implemented in
// `pb_hooks` JavaScript later and pinned by the same JSON fixtures (PRD 01 P5).
package genui

import "encoding/json"

// Wire constants shared by every adapter.
const (
	Version10 = "1.0"

	SurfaceID = "genui_card"
	CatalogID = "https://a2ui.org/specification/v1_0/catalogs/basic/catalog.json"

	// A2UIMIME is the MIME type an MCP App host forwards into the renderer.
	A2UIMIME = "application/a2ui+json"
	// AppMIME is the MCP Apps HTML profile (an iframe document, not a web page).
	AppMIME = "text/html;profile=mcp-app"
	// AppURI is the MCP resource that serves the bundled renderer.
	AppURI = "ui://genui/card"
	// ActionName is both the A2UI button event and the app-visible tool name.
	ActionName = "genui_action"

	CardTitle = "### GenUI Explorer"
	RootPath  = "/"
)

// CreateSurface starts a surface against a catalog.
type CreateSurface struct {
	SurfaceID string `json:"surfaceId"`
	CatalogID string `json:"catalogId"`
}

// CreateSurfaceMessage is the first message of a surface payload.
type CreateSurfaceMessage struct {
	Version       string        `json:"version"`
	CreateSurface CreateSurface `json:"createSurface"`
}

// Component is one node of the A2UI component tree (basic catalog subset).
type Component struct {
	ID        string   `json:"id"`
	Component string   `json:"component"`
	Text      any      `json:"text,omitempty"`
	Child     string   `json:"child,omitempty"`
	Children  []string `json:"children,omitempty"`
	Variant   string   `json:"variant,omitempty"`
	Action    *Action  `json:"action,omitempty"`
}

// Action is what a Button does when clicked.
type Action struct {
	Event Event `json:"event"`
}

// Event names an A2UI action and carries its resolved context.
type Event struct {
	Name    string         `json:"name"`
	Context map[string]any `json:"context,omitempty"`
}

// FunctionCall binds a text value to a catalog function.
type FunctionCall struct {
	Call string   `json:"@call"`
	Args CallArgs `json:"args"`
}

// CallArgs holds the arguments of a FunctionCall.
type CallArgs struct {
	Value string `json:"value"`
}

// UpdateComponents replaces the component tree of a surface.
type UpdateComponents struct {
	SurfaceID  string      `json:"surfaceId"`
	Components []Component `json:"components"`
}

// UpdateComponentsMessage carries UpdateComponents.
type UpdateComponentsMessage struct {
	Version          string           `json:"version"`
	UpdateComponents UpdateComponents `json:"updateComponents"`
}

// UpdateDataModel sets one JSON-pointer path of the surface data model.
type UpdateDataModel struct {
	SurfaceID string `json:"surfaceId"`
	Path      string `json:"path"`
	Value     any    `json:"value"`
}

// UpdateDataModelMessage carries UpdateDataModel.
type UpdateDataModelMessage struct {
	Version         string          `json:"version"`
	UpdateDataModel UpdateDataModel `json:"updateDataModel"`
}

// CountModel is the surface data model of the counter card.
type CountModel struct {
	Count int `json:"count"`
}

func actionContext() map[string]any {
	return map[string]any{"op": "increment", "step": 1}
}

// Card is the whole A2UI payload for the counter card at the given count.
func Card(count int) []any {
	return []any{
		CreateSurfaceMessage{
			Version:       Version10,
			CreateSurface: CreateSurface{SurfaceID: SurfaceID, CatalogID: CatalogID},
		},
		UpdateComponentsMessage{
			Version: Version10,
			UpdateComponents: UpdateComponents{
				SurfaceID:  SurfaceID,
				Components: cardComponents(),
			},
		},
		UpdateDataModelMessage{
			Version: Version10,
			UpdateDataModel: UpdateDataModel{
				SurfaceID: SurfaceID,
				Path:      RootPath,
				Value:     CountModel{Count: count},
			},
		},
	}
}

func cardComponents() []Component {
	return []Component{
		{ID: "root", Component: "Card", Child: "main_column"},
		{ID: "main_column", Component: "Column", Children: []string{"title_text", "count_text", "increment_button"}},
		{ID: "title_text", Component: "Text", Text: CardTitle},
		{ID: "count_text", Component: "Text", Text: FunctionCall{
			Call: "formatString",
			Args: CallArgs{Value: "Count: ${/count}"},
		}},
		{ID: "increment_button_text", Component: "Text", Text: "Increase counter"},
		{
			ID:        "increment_button",
			Component: "Button",
			Child:     "increment_button_text",
			Variant:   "primary",
			Action:    &Action{Event: Event{Name: ActionName, Context: actionContext()}},
		},
	}
}

// CountUpdate is the A2UI payload a surface applies after the counter changes.
// It patches `/count` only, so the component tree is not rebuilt.
func CountUpdate(count int) []any {
	return []any{
		UpdateDataModelMessage{
			Version: Version10,
			UpdateDataModel: UpdateDataModel{
				SurfaceID: SurfaceID,
				Path:      "/count",
				Value:     count,
			},
		},
	}
}

// OpsSurfaceID is the admin-only surface's id, kept apart from the counter so
// a host never mixes their component trees.
const OpsSurfaceID = "genui_ops"

// OpsCard is the whole payload for the admin-only `ops` app. It is small on
// purpose: the app exists to make hiding and denial demonstrable.
func OpsCard() []any {
	return []any{
		CreateSurfaceMessage{
			Version:       Version10,
			CreateSurface: CreateSurface{SurfaceID: OpsSurfaceID, CatalogID: CatalogID},
		},
		UpdateComponentsMessage{
			Version: Version10,
			UpdateComponents: UpdateComponents{
				SurfaceID: OpsSurfaceID,
				Components: []Component{
					{ID: "root", Component: "Card", Child: "ops_column"},
					{ID: "ops_column", Component: "Column", Children: []string{"ops_title", "ops_body"}},
					{ID: "ops_title", Component: "Text", Text: "### GenUI Ops"},
					{ID: "ops_body", Component: "Text", Text: "Admin-only operational surface."},
				},
			},
		},
		UpdateDataModelMessage{
			Version: Version10,
			UpdateDataModel: UpdateDataModel{
				SurfaceID: OpsSurfaceID,
				Path:      RootPath,
				Value:     map[string]any{"status": "ok"},
			},
		},
	}
}

// Marshal renders any payload as compact JSON.
func Marshal(v any) ([]byte, error) { return json.Marshal(v) }
