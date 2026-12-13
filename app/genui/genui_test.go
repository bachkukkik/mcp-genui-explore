package genui

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var updateFixtures = flag.Bool("update", false, "rewrite tests/fixtures from the current code")

const fixtureDir = "../../tests/fixtures"

// FixtureInstance is the fixed instance id every fixture pins, so a diff shows
// a payload change and not a fresh id.
const FixtureInstance = "inst00000000001"

func checkFixture(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join(fixtureDir, name)

	if *updateFixtures {
		var pretty bytes.Buffer
		if err := json.Indent(&pretty, got, "", "  "); err != nil {
			t.Fatalf("indent %s: %v", name, err)
		}
		pretty.WriteByte('\n')
		if err := os.WriteFile(path, pretty.Bytes(), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		return
	}

	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture %s: %v (re-run with -update to create it)", name, err)
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, want); err != nil {
		t.Fatalf("fixture %s is not valid JSON: %v", name, err)
	}
	if !bytes.Equal(compact.Bytes(), got) {
		t.Fatalf("%s does not match the fixture\n got: %s\nwant: %s", name, got, compact.Bytes())
	}
}

// checkTextFixture pins the payload half of AC-GEN-011 (payload half).
func checkTextFixture(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join(fixtureDir, name)

	if *updateFixtures {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		return
	}

	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture %s: %v (re-run with -update to create it)", name, err)
	}
	if string(want) != got {
		t.Fatalf("%s does not match the fixture\n got: %q\nwant: %q", name, got, string(want))
	}
}

// AC-GEN-011 (payload half): the card builder reproduces the pinned A2UI v1.0
// payload byte for byte, so the portable core is language-neutral. The button
// context carries the instance, which is what makes two cards independent.
func TestCardMatchesFixture(t *testing.T) {
	payload, err := Marshal(Card(FixtureInstance, 0))
	if err != nil {
		t.Fatalf("marshal card: %v", err)
	}
	checkFixture(t, "a2ui_counter_card.json", payload)
}

func TestMindlinkCardMatchesFixture(t *testing.T) {
	payload, err := Marshal(MindlinkCard(FixtureInstance, 0, 0))
	if err != nil {
		t.Fatalf("marshal mindlink card: %v", err)
	}
	checkFixture(t, "a2ui_mindlink_card.json", payload)
}

// AC-GEN-011: A2UI fixture -> Block Kit fixture, byte for byte.
func TestBlockKitMatchesFixture(t *testing.T) {
	card, err := os.ReadFile(filepath.Join(fixtureDir, "a2ui_counter_card.json"))
	if err != nil {
		t.Fatalf("read a2ui fixture: %v", err)
	}
	blocks, err := BlockKit(card)
	if err != nil {
		t.Fatalf("translate: %v", err)
	}
	checkFixture(t, "blockkit_counter_card.json", blocks)
}

// AC-GEN-062: the mind-link card translates to a header, two readouts and two
// buttons whose value carries the instance and the side.
func TestMindlinkBlockKitMatchesFixture(t *testing.T) {
	card, err := os.ReadFile(filepath.Join(fixtureDir, "a2ui_mindlink_card.json"))
	if err != nil {
		t.Fatalf("read a2ui fixture: %v", err)
	}
	blocks, err := BlockKit(card)
	if err != nil {
		t.Fatalf("translate: %v", err)
	}
	checkFixture(t, "blockkit_mindlink_card.json", blocks)
	if !bytes.Contains(blocks, []byte(FixtureInstance)) {
		t.Fatalf("block kit lost the instance: %s", blocks)
	}
}

// AC-GEN-014 (degrade path): the same card renders as Markdown, bindings
// resolved, so a host that rejects the app still shows readable state.
func TestMarkdownMatchesFixture(t *testing.T) {
	card, err := os.ReadFile(filepath.Join(fixtureDir, "a2ui_counter_card.json"))
	if err != nil {
		t.Fatalf("read a2ui fixture: %v", err)
	}
	markdown, err := Markdown(card)
	if err != nil {
		t.Fatalf("render markdown: %v", err)
	}
	checkTextFixture(t, "markdown_counter_card.md", markdown)
}

// AC-GEN-062: the mind-link Markdown shows both halves and both hints.
func TestMindlinkMarkdownMatchesFixture(t *testing.T) {
	card, err := os.ReadFile(filepath.Join(fixtureDir, "a2ui_mindlink_card.json"))
	if err != nil {
		t.Fatalf("read a2ui fixture: %v", err)
	}
	markdown, err := Markdown(card)
	if err != nil {
		t.Fatalf("render markdown: %v", err)
	}
	checkTextFixture(t, "markdown_mindlink_card.md", markdown)
}

// AC-GEN-014: a data-model patch alone moves the Markdown count too, which is
// how a degraded host follows an increment.
func TestMarkdownAppliesCountUpdate(t *testing.T) {
	card, err := os.ReadFile(filepath.Join(fixtureDir, "a2ui_counter_card.json"))
	if err != nil {
		t.Fatalf("read a2ui fixture: %v", err)
	}
	var messages []map[string]any
	if err := json.Unmarshal(card, &messages); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
	messages = append(messages, map[string]any{
		"version":         Version10,
		"updateDataModel": map[string]any{"surfaceId": SurfaceID, "path": "/count", "value": 7},
	})
	patch, err := json.Marshal(messages)
	if err != nil {
		t.Fatalf("encode patch: %v", err)
	}
	markdown, err := Markdown(patch)
	if err != nil {
		t.Fatalf("render markdown: %v", err)
	}
	if !strings.Contains(markdown, "Count: 7") {
		t.Fatalf("data-model update did not reach the markdown: %q", markdown)
	}
	if strings.Contains(markdown, "Count: 0") {
		t.Fatalf("stale count survived the update: %q", markdown)
	}
}

// AC-GEN-011 (binding half): a data-model update alone must move the rendered
// count, without rebuilding the component tree.
func TestBlockKitAppliesCountUpdate(t *testing.T) {
	card, err := os.ReadFile(filepath.Join(fixtureDir, "a2ui_counter_card.json"))
	if err != nil {
		t.Fatalf("read a2ui fixture: %v", err)
	}
	var messages []map[string]any
	if err := json.Unmarshal(card, &messages); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
	messages = append(messages, map[string]any{
		"version":         Version10,
		"updateDataModel": map[string]any{"surfaceId": SurfaceID, "path": "/count", "value": 7},
	})
	patch, err := json.Marshal(messages)
	if err != nil {
		t.Fatalf("encode patch: %v", err)
	}
	blocks, err := BlockKit(patch)
	if err != nil {
		t.Fatalf("translate: %v", err)
	}
	if !bytes.Contains(blocks, []byte("Count: 7")) {
		t.Fatalf("data-model update did not reach the block text: %s", blocks)
	}
	if bytes.Contains(blocks, []byte("Count: 0")) {
		t.Fatalf("stale count survived the update: %s", blocks)
	}
}

// AC-GEN-062: one mind-link update payload moves both halves. The two
// messages are what a host applies in one go, so the halves cannot disagree.
func TestMindlinkUpdatePatchesBothHalves(t *testing.T) {
	payload, err := Marshal(MindlinkUpdate(3, 3))
	if err != nil {
		t.Fatalf("marshal update: %v", err)
	}
	var messages []struct {
		UpdateDataModel *UpdateDataModel `json:"updateDataModel"`
	}
	if err := json.Unmarshal(payload, &messages); err != nil {
		t.Fatalf("decode update: %v", err)
	}
	if len(messages) != 2 {
		t.Fatalf("mind-link update has %d messages, want 2", len(messages))
	}
	got := map[string]any{}
	for _, message := range messages {
		if message.UpdateDataModel == nil {
			t.Fatal("mind-link update carried a non-patch message")
		}
		if message.UpdateDataModel.SurfaceID != MindlinkSurfaceID {
			t.Fatalf("patch targets surface %q", message.UpdateDataModel.SurfaceID)
		}
		got[message.UpdateDataModel.Path] = message.UpdateDataModel.Value
	}
	// JSON numbers decode as float64; compare their text so the assertion
	// does not care about the decoder's numeric type.
	for _, path := range []string{"/left", "/right"} {
		if value, ok := got[path]; !ok || fmt.Sprint(value) != "3" {
			t.Fatalf("mind-link update patches %v, want %s = 3", got, path)
		}
	}
}

// AC-GEN-060: each button context carries its own instance, the increment op
// for a counter and the bump op plus side for a mind-link.
func TestActionContextCarriesInstance(t *testing.T) {
	for _, tc := range []struct {
		name    string
		payload []any
		op      string
		sides   []string
	}{
		{"counter", Card(FixtureInstance, 2), OpIncrement, nil},
		{"mindlink", MindlinkCard(FixtureInstance, 0, 0), OpBump,
			[]string{"left", "right"}},
	} {
		raw, err := Marshal(tc.payload)
		if err != nil {
			t.Fatalf("%s: marshal: %v", tc.name, err)
		}
		var messages []struct {
			UpdateComponents *UpdateComponents `json:"updateComponents"`
		}
		if err := json.Unmarshal(raw, &messages); err != nil {
			t.Fatalf("%s: decode: %v", tc.name, err)
		}
		found := map[string]bool{}
		for _, message := range messages {
			if message.UpdateComponents == nil {
				continue
			}
			for _, component := range message.UpdateComponents.Components {
				if component.Action == nil {
					continue
				}
				context := component.Action.Event.Context
				if context["instance"] != FixtureInstance {
					t.Fatalf("%s: button context %v has no instance", tc.name, context)
				}
				if context["op"] != tc.op {
					t.Fatalf("%s: op = %v, want %q", tc.name, context["op"], tc.op)
				}
				side, _ := context["side"].(string)
				found[side] = true
			}
		}
		if len(found) == 0 {
			t.Fatalf("%s: no button carries a context", tc.name)
		}
		for _, side := range tc.sides {
			if !found[side] {
				t.Fatalf("%s: no button carries side %q (found %v)",
					tc.name, side, found)
			}
		}
	}
}
