package genui

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Slack Block Kit — the S4 adapter. A2UI is the authoring format; Slack gets a
// rewrite, not an iframe (PRD 01 P4).

type plainText struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type mrkdwn struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type headerBlock struct {
	Type string    `json:"type"`
	Text plainText `json:"text"`
}

type sectionBlock struct {
	Type string `json:"type"`
	Text mrkdwn `json:"text"`
}

type buttonElement struct {
	Type     string    `json:"type"`
	Text     plainText `json:"text"`
	ActionID string    `json:"action_id"`
	Value    string    `json:"value,omitempty"`
	Style    string    `json:"style,omitempty"`
}

type actionsBlock struct {
	Type     string          `json:"type"`
	Elements []buttonElement `json:"elements"`
}

// BlockKitMessage is the Slack `blocks` envelope.
type BlockKitMessage struct {
	Blocks []any `json:"blocks"`
}

var expressionPattern = regexp.MustCompile(`\$\{([^}]+)\}`)

// BlockKit translates an A2UI message list into Slack Block Kit, applying
// `updateDataModel` first so bound text resolves against the final state.
// JSON in, JSON out: nothing here knows about Slack's HTTP surface.
func BlockKit(a2ui []byte) ([]byte, error) {
	var messages []map[string]any
	if err := json.Unmarshal(a2ui, &messages); err != nil {
		return nil, fmt.Errorf("decode a2ui payload: %w", err)
	}

	model := map[string]any{}
	for _, message := range messages {
		if update, ok := message["updateDataModel"].(map[string]any); ok {
			applyUpdate(model, update)
		}
	}

	blocks := []any{}
	for _, message := range messages {
		update, ok := message["updateComponents"].(map[string]any)
		if !ok {
			continue
		}
		components, _ := update["components"].([]any)
		buttonChildren := buttonChildIDs(components)
		byID := componentsByID(components)

		for _, raw := range components {
			component, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			id, _ := component["id"].(string)
			switch component["component"] {
			case "Text":
				// A button's label is not a block of its own.
				if buttonChildren[id] {
					continue
				}
				text := resolveText(component["text"], model)
				if text == "" {
					continue
				}
				if strings.HasPrefix(text, "#") {
					blocks = append(blocks, headerBlock{
						Type: "header",
						Text: plainText{Type: "plain_text", Text: strings.TrimSpace(strings.TrimLeft(text, "#"))},
					})
					continue
				}
				blocks = append(blocks, sectionBlock{
					Type: "section",
					Text: mrkdwn{Type: "mrkdwn", Text: text},
				})
			case "Button":
				if button, ok := buttonBlock(component, byID, model); ok {
					blocks = append(blocks, button)
				}
			}
		}
	}

	return json.Marshal(BlockKitMessage{Blocks: blocks})
}

func buttonChildIDs(components []any) map[string]bool {
	ids := map[string]bool{}
	for _, raw := range components {
		if component, ok := raw.(map[string]any); ok {
			if child, ok := component["child"].(string); ok && child != "" {
				ids[child] = true
			}
		}
	}
	return ids
}

func componentsByID(components []any) map[string]map[string]any {
	byID := map[string]map[string]any{}
	for _, raw := range components {
		if component, ok := raw.(map[string]any); ok {
			if id, ok := component["id"].(string); ok {
				byID[id] = component
			}
		}
	}
	return byID
}

func buttonBlock(component map[string]any, byID map[string]map[string]any, model map[string]any) (actionsBlock, bool) {
	label := ""
	if child, ok := component["child"].(string); ok {
		label = strings.TrimSpace(resolveText(byID[child]["text"], model))
	}
	action, ok := component["action"].(map[string]any)
	if !ok {
		return actionsBlock{}, false
	}
	event, ok := action["event"].(map[string]any)
	if !ok {
		return actionsBlock{}, false
	}
	name, _ := event["name"].(string)
	if name == "" {
		return actionsBlock{}, false
	}
	value := ""
	if context, ok := event["context"].(map[string]any); ok && len(context) > 0 {
		encoded, err := json.Marshal(context)
		if err == nil {
			value = string(encoded)
		}
	}
	style := ""
	if variant, ok := component["variant"].(string); ok && variant == "primary" {
		style = "primary"
	}
	if label == "" {
		label = name
	}
	return actionsBlock{
		Type: "actions",
		Elements: []buttonElement{{
			Type:     "button",
			Text:     plainText{Type: "plain_text", Text: label},
			ActionID: name,
			Value:    value,
			Style:    style,
		}},
	}, true
}

// resolveText handles the two text shapes the basic catalog allows: a literal
// string and a `formatString` binding over the data model.
func resolveText(raw any, model map[string]any) string {
	switch value := raw.(type) {
	case string:
		return interpolate(value, model)
	case map[string]any:
		call, _ := value["@call"].(string)
		if call != "formatString" {
			return ""
		}
		args, _ := value["args"].(map[string]any)
		template, _ := args["value"].(string)
		return interpolate(template, model)
	}
	return ""
}

func interpolate(template string, model map[string]any) string {
	return expressionPattern.ReplaceAllStringFunc(template, func(match string) string {
		path := strings.TrimPrefix(expressionPattern.FindStringSubmatch(match)[1], "/")
		value, ok := lookup(model, path)
		if !ok {
			return match
		}
		return fmt.Sprint(value)
	})
}

func lookup(model map[string]any, path string) (any, bool) {
	var current any = model
	for _, segment := range strings.Split(path, "/") {
		if segment == "" {
			continue
		}
		object, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		current, ok = object[segment]
		if !ok {
			return nil, false
		}
	}
	return current, true
}

func applyUpdate(model map[string]any, update map[string]any) {
	path, _ := update["path"].(string)
	if path == "" || path == RootPath {
		root, _ := update["value"].(map[string]any)
		for key := range model {
			delete(model, key)
		}
		for key, value := range root {
			model[key] = value
		}
		return
	}
	segments := strings.Split(strings.TrimPrefix(path, "/"), "/")
	current := model
	for _, segment := range segments[:len(segments)-1] {
		next, ok := current[segment].(map[string]any)
		if !ok {
			next = map[string]any{}
			current[segment] = next
		}
		current = next
	}
	current[segments[len(segments)-1]] = update["value"]
}

// CountFromContext reads the counter step an A2UI action carried, clamped to
// 1..100 so a hostile payload cannot drive the state absurdly far: a step
// outside the range moves the count by the nearest bound, not by its own
// value.
func CountFromContext(context map[string]any) int {
	step := 1
	if raw, ok := context["step"]; ok {
		if parsed, err := strconv.Atoi(fmt.Sprint(raw)); err == nil {
			step = parsed
		}
	}
	if step < 1 {
		return 1
	}
	if step > 100 {
		return 100
	}
	return step
}
