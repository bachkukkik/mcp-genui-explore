// Package genui is the portable core: A2UI v1.0 in, JSON out. No HTTP, no
// PocketBase, no MCP — so the same transform can be re-implemented in
// `pb_hooks` JavaScript later and pinned by the same JSON fixtures (PRD 01 P5).
package genui

import "encoding/json"

// Wire constants shared by every adapter.
const (
	Version10 = "1.0"

	SurfaceID = "genui_card"
	// MindlinkSurfaceID is the second surface: one card, two halves that move
	// together.
	MindlinkSurfaceID = "genui_mindlink"
	CatalogID         = "https://a2ui.org/specification/v1_0/catalogs/basic/catalog.json"

	// A2UIMIME is the MIME type an MCP App host forwards into the renderer.
	A2UIMIME = "application/a2ui+json"
	// AppMIME is the MCP Apps HTML profile (an iframe document, not a web page).
	AppMIME = "text/html;profile=mcp-app"
	// AppURI is the MCP resource that serves the bundled renderer.
	AppURI = "ui://genui/card"
	// ActionName is both the A2UI button event and the app-visible tool name.
	ActionName = "genui_action"

	// KindCounter and KindMindlink are both the `genui_state.kind` values and
	// the app slugs the role gate reads. One card instance has one kind.
	KindCounter  = "counter"
	KindMindlink = "mindlink"

	// OpIncrement and OpBump are the two state operations a card can ask for.
	OpIncrement = "increment"
	OpBump      = "bump"

	CardTitle     = "### GenUI Explorer"
	MindlinkTitle = "### GenUI Mind-link"
	RootPath      = "/"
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

// MindlinkModel is the surface data model of the mind-link card: two halves a
// single patch payload moves together.
type MindlinkModel struct {
	Left  int `json:"left"`
	Right int `json:"right"`
}

func actionContext(instance string) map[string]any {
	return map[string]any{"instance": instance, "op": OpIncrement, "step": 1}
}

func bumpContext(instance, side string) map[string]any {
	return map[string]any{"instance": instance, "op": OpBump, "side": side}
}

// Card is the whole A2UI payload for one counter instance at the given count.
// The instance travels in the button context, so a host that shows two cards
// sends each click back to its own card.
func Card(instance string, count int) []any {
	return []any{
		CreateSurfaceMessage{
			Version:       Version10,
			CreateSurface: CreateSurface{SurfaceID: SurfaceID, CatalogID: CatalogID},
		},
		UpdateComponentsMessage{
			Version: Version10,
			UpdateComponents: UpdateComponents{
				SurfaceID:  SurfaceID,
				Components: cardComponents(instance),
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

func cardComponents(instance string) []Component {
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
			Action:    &Action{Event: Event{Name: ActionName, Context: actionContext(instance)}},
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

// MindlinkCard is the whole A2UI payload for one mind-link instance. Both
// halves are components of ONE card, so a single data-model patch reaches both
// in every host: the realtime mind-link needs no second surface and no server
// push.
func MindlinkCard(instance string, left, right int) []any {
	return []any{
		CreateSurfaceMessage{
			Version:       Version10,
			CreateSurface: CreateSurface{SurfaceID: MindlinkSurfaceID, CatalogID: CatalogID},
		},
		UpdateComponentsMessage{
			Version: Version10,
			UpdateComponents: UpdateComponents{
				SurfaceID:  MindlinkSurfaceID,
				Components: mindlinkComponents(instance),
			},
		},
		UpdateDataModelMessage{
			Version: Version10,
			UpdateDataModel: UpdateDataModel{
				SurfaceID: MindlinkSurfaceID,
				Path:      RootPath,
				Value:     MindlinkModel{Left: left, Right: right},
			},
		},
	}
}

// mindlinkComponents is a Row of two Cards, built only from the components the
// shipped basic catalog really carries (Row, Card, Column, Text, Button).
func mindlinkComponents(instance string) []Component {
	return []Component{
		{ID: "root", Component: "Card", Child: "mindlink_column"},
		{ID: "mindlink_column", Component: "Column", Children: []string{"mindlink_title", "halves_row"}},
		{ID: "mindlink_title", Component: "Text", Text: MindlinkTitle},
		{ID: "halves_row", Component: "Row", Children: []string{"left_card", "right_card"}},
		{ID: "left_card", Component: "Card", Child: "left_column"},
		{ID: "left_column", Component: "Column", Children: []string{"left_readout", "left_button"}},
		{ID: "left_readout", Component: "Text", Text: FunctionCall{
			Call: "formatString",
			Args: CallArgs{Value: "Left: ${/left}"},
		}},
		{ID: "left_button_text", Component: "Text", Text: "Bump left"},
		{
			ID:        "left_button",
			Component: "Button",
			Child:     "left_button_text",
			Action:    &Action{Event: Event{Name: ActionName, Context: bumpContext(instance, "left")}},
		},
		{ID: "right_card", Component: "Card", Child: "right_column"},
		{ID: "right_column", Component: "Column", Children: []string{"right_readout", "right_button"}},
		{ID: "right_readout", Component: "Text", Text: FunctionCall{
			Call: "formatString",
			Args: CallArgs{Value: "Right: ${/right}"},
		}},
		{ID: "right_button_text", Component: "Text", Text: "Bump right"},
		{
			ID:        "right_button",
			Component: "Button",
			Child:     "right_button_text",
			Action:    &Action{Event: Event{Name: ActionName, Context: bumpContext(instance, "right")}},
		},
	}
}

// MindlinkUpdate patches `/left` and `/right` in ONE payload, so both halves
// change in the same update. A host applies the message list atomically as far
// as the user can see: no intermediate state shows one half moved.
func MindlinkUpdate(left, right int) []any {
	return []any{
		UpdateDataModelMessage{
			Version: Version10,
			UpdateDataModel: UpdateDataModel{
				SurfaceID: MindlinkSurfaceID,
				Path:      "/left",
				Value:     left,
			},
		},
		UpdateDataModelMessage{
			Version: Version10,
			UpdateDataModel: UpdateDataModel{
				SurfaceID: MindlinkSurfaceID,
				Path:      "/right",
				Value:     right,
			},
		},
	}
}

// OpsSurfaceID is the admin-only surface's id, kept apart from the cards so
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
