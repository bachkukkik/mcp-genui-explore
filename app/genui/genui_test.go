package genui

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var updateFixtures = flag.Bool("update", false, "rewrite tests/fixtures from the current code")

const fixtureDir = "../../tests/fixtures"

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

// AC-GEN-011 (payload half): the card builder reproduces the pinned A2UI v1.0
// payload byte for byte, so the portable core is language-neutral.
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

func TestCardMatchesFixture(t *testing.T) {
	payload, err := Marshal(Card(0))
	if err != nil {
		t.Fatalf("marshal card: %v", err)
	}
	checkFixture(t, "a2ui_counter_card.json", payload)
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
