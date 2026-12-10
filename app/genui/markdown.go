package genui

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Markdown renders an A2UI message list as Markdown — the AC-GEN-014 degrade
// path for a host that rejects the MCP App. Bindings resolve against the data
// model exactly as BlockKit resolves them, so an `updateDataModel` patch alone
// moves the rendered count. A heading keeps the level its author wrote; a
// button becomes a hint line, because a plain text host cannot click it.
func Markdown(a2ui []byte) (string, error) {
	var messages []map[string]any
	if err := json.Unmarshal(a2ui, &messages); err != nil {
		return "", fmt.Errorf("decode a2ui payload: %w", err)
	}

	model := map[string]any{}
	for _, message := range messages {
		if update, ok := message["updateDataModel"].(map[string]any); ok {
			applyUpdate(model, update)
		}
	}

	lines := []string{}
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
				// A button's label is not a paragraph of its own.
				if buttonChildren[id] {
					continue
				}
				text := strings.TrimSpace(resolveText(component["text"], model))
				if text != "" {
					lines = append(lines, text)
				}
			case "Button":
				if hint, ok := actionHint(component, byID, model); ok {
					lines = append(lines, hint)
				}
			}
		}
	}

	// A patch-only payload (the count update) has no tree to render: the data
	// model it carries is the state the host would have applied.
	if len(lines) == 0 {
		for _, key := range sortedKeys(model) {
			lines = append(lines, fmt.Sprintf("%s: %v", key, model[key]))
		}
	}
	if len(lines) == 0 {
		return "", nil
	}
	return strings.Join(lines, "\n\n") + "\n", nil
}

// actionHint renders one button as the line a Markdown host can act on: the
// label, the tool that performs the action, and nothing clickable.
func actionHint(component map[string]any, byID map[string]map[string]any, model map[string]any) (string, bool) {
	label := ""
	if child, ok := component["child"].(string); ok {
		label = strings.TrimSpace(resolveText(byID[child]["text"], model))
	}
	action, ok := component["action"].(map[string]any)
	if !ok {
		return "", false
	}
	event, ok := action["event"].(map[string]any)
	if !ok {
		return "", false
	}
	name, _ := event["name"].(string)
	if name == "" {
		return "", false
	}
	if label == "" {
		label = name
	}
	return fmt.Sprintf("_Action: %s (use the %s tool)_", label, name), true
}

func sortedKeys(model map[string]any) []string {
	keys := make([]string, 0, len(model))
	for key := range model {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
