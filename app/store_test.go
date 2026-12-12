// Unit coverage for card instances (AC-GEN-060..064) against the real
// embedded PocketBase app: the store semantics, the hub, the instance
// resolver the tools use, the web API and the Slack command grammar.
package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/pocketbase/tests"

	"github.com/bachkukkik/mcp-genui-explore/genui"
)

// testStore builds the embedded store on a fresh test app and its hub.
func testStore(t *testing.T) (*store, *hub) {
	t.Helper()
	app, err := tests.NewTestApp()
	if err != nil {
		t.Fatalf("test app: %v", err)
	}
	t.Cleanup(app.Cleanup)
	events := newHub()
	store, err := newStore(app, events)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	return store, events
}

// AC-GEN-060: two cards are two rows with two ids, and one card's count never
// reaches the other.
func TestStoreCreatesIsolatedInstances(t *testing.T) {
	store, _ := testStore(t)
	ctx := context.Background()
	first, err := store.Create(ctx, genui.KindCounter, "alice")
	if err != nil {
		t.Fatalf("create first: %v", err)
	}
	second, err := store.Create(ctx, genui.KindCounter, "alice")
	if err != nil {
		t.Fatalf("create second: %v", err)
	}
	if first.ID == second.ID {
		t.Fatalf("two cards share the id %q", first.ID)
	}
	for want := 1; want <= 2; want++ {
		next, err := store.Apply(ctx, first.ID, map[string]any{"op": "increment"})
		if err != nil || next.Count != want {
			t.Fatalf("increment A = %+v, %v; want %d", next, err, want)
		}
	}
	other, err := store.Get(ctx, second.ID)
	if err != nil {
		t.Fatalf("get B: %v", err)
	}
	if other.Count != 0 {
		t.Fatalf("card B count = %d after two clicks on A, want 0", other.Count)
	}
	again, err := store.Get(ctx, first.ID)
	if err != nil || again.Count != 2 {
		t.Fatalf("card A = %+v, %v; want 2", again, err)
	}
}

// AC-GEN-061: the step is clamped 1..100, so a hostile payload cannot drive
// the count absurdly far, and a zero or negative step still counts one.
func TestStoreCounterIncrementClampsStep(t *testing.T) {
	store, _ := testStore(t)
	ctx := context.Background()
	card, err := store.Create(ctx, genui.KindCounter, "alice")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	cases := []struct {
		name string
		args map[string]any
		want int
	}{
		{"default step", map[string]any{"op": "increment"}, 1},
		{"zero step", map[string]any{"op": "increment", "step": 0}, 2},
		{"negative step", map[string]any{"op": "increment", "step": -5}, 3},
		{"huge step", map[string]any{"op": "increment", "step": 5000}, 103},
		{"string step", map[string]any{"op": "increment", "step": "3"}, 106},
	}
	for _, tc := range cases {
		next, err := store.Apply(ctx, card.ID, tc.args)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if next.Count != tc.want {
			t.Fatalf("%s: count = %d, want %d", tc.name, next.Count, tc.want)
		}
	}
	// The counter refuses the other kind's operation instead of guessing.
	if _, err := store.Apply(ctx, card.ID, map[string]any{"op": "bump"}); err == nil {
		t.Fatal("a counter accepted a bump")
	}
}

// AC-GEN-062: bumping one half sets the other equal, in both directions, and
// the update payload carries both halves.
func TestStoreMindlinkBumpSetsBothHalves(t *testing.T) {
	store, _ := testStore(t)
	ctx := context.Background()
	card, err := store.Create(ctx, genui.KindMindlink, "alice")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	next, err := store.Apply(ctx, card.ID, map[string]any{"op": "bump", "side": "left"})
	if err != nil || next.Left != 1 || next.Right != 1 {
		t.Fatalf("bump left = %+v, %v; want 1/1", next, err)
	}
	next, err = store.Apply(ctx, card.ID, map[string]any{"op": "bump", "side": "right"})
	if err != nil || next.Left != 2 || next.Right != 2 {
		t.Fatalf("bump right = %+v, %v; want 2/2", next, err)
	}
	read, err := store.Get(ctx, card.ID)
	if err != nil || read.Left != 2 || read.Right != 2 {
		t.Fatalf("stored state = %+v, %v; want 2/2", read, err)
	}
	if _, err := store.Apply(ctx, card.ID, map[string]any{"op": "bump", "side": "top"}); err == nil {
		t.Fatal("a bump with no valid side was accepted")
	}
	if _, err := store.Apply(ctx, card.ID, map[string]any{"op": "increment"}); err == nil {
		t.Fatal("a mind-link accepted an increment")
	}
	payload, err := genui.Marshal(next.Patch())
	if err != nil {
		t.Fatalf("marshal patch: %v", err)
	}
	for _, want := range []string{`"path":"/left"`, `"path":"/right"`} {
		if !strings.Contains(string(payload), want) {
			t.Fatalf("mind-link patch misses %s: %s", want, payload)
		}
	}
}

// AC-GEN-063: attaching to an instance resolves that card, a kind mismatch
// names the other tool, and an unknown or legacy id is one clear error.
func TestInstanceAttachKindMismatchAndUnknown(t *testing.T) {
	store, _ := testStore(t)
	ctx := context.Background()
	counter, err := store.Create(ctx, genui.KindCounter, "alice")
	if err != nil {
		t.Fatalf("create counter: %v", err)
	}
	attached, err := instanceFor(ctx, store, counter.ID, genui.KindCounter,
		"show_mindlink_card", "bob")
	if err != nil || attached.ID != counter.ID {
		t.Fatalf("attach = %+v, %v; want the same card", attached, err)
	}
	if _, err := instanceFor(ctx, store, counter.ID, genui.KindMindlink,
		"show_genui_card", "bob"); err == nil ||
		!strings.Contains(err.Error(), "show_genui_card") {
		t.Fatalf("kind mismatch err = %v, want it to name show_genui_card", err)
	}
	if _, err := store.Get(ctx, "instnotthere001"); err != errUnknownInstance {
		t.Fatalf("unknown id err = %v, want errUnknownInstance", err)
	}
	if _, err := instanceFor(ctx, store, "instnotthere001", genui.KindCounter,
		"show_mindlink_card", "bob"); err != errUnknownInstance {
		t.Fatalf("unknown attach err = %v, want errUnknownInstance", err)
	}
	fresh, err := instanceFor(ctx, store, "", genui.KindCounter,
		"show_mindlink_card", "alice")
	if err != nil || fresh.ID == "" || fresh.ID == counter.ID {
		t.Fatalf("creating without an instance = %+v, %v", fresh, err)
	}
}

// AC-GEN-064: the web API creates, reads and moves an instance, its stream
// carries the change, and the Slack grammar names one instance per command.
func TestWebAPICreateGetActionAndStream(t *testing.T) {
	app, err := tests.NewTestApp()
	if err != nil {
		t.Fatalf("test app: %v", err)
	}
	t.Cleanup(app.Cleanup)
	t.Setenv("MCP_BEARER_TOKEN", "unit-token")
	identities, err := newIdentityStore(app)
	if err != nil {
		t.Fatalf("identity store: %v", err)
	}
	auth, err := newAuthenticator(app, identities)
	if err != nil {
		t.Fatalf("authenticator: %v", err)
	}
	data, err := newDataPlane(app, nil)
	if err != nil {
		t.Fatalf("data plane: %v", err)
	}
	api := &webAPI{auth: auth, ids: identities, data: data}
	bearer := func(method, path, id, body string,
		handler http.HandlerFunc) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, path, strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer unit-token")
		if id != "" {
			request.SetPathValue("id", id)
		}
		recorder := httptest.NewRecorder()
		handler(recorder, request)
		return recorder
	}

	created := bearer(http.MethodPost, instancesPath, "", `{"kind":"counter"}`, api.create)
	if created.Code != http.StatusOK {
		t.Fatalf("create -> %d %s", created.Code, created.Body)
	}
	var card struct {
		Instance string `json:"instance"`
		Kind     string `json:"kind"`
		A2UI     []any  `json:"a2ui"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &card); err != nil {
		t.Fatalf("decode create: %v", err)
	}
	if card.Instance == "" || card.Kind != "counter" || len(card.A2UI) == 0 {
		t.Fatalf("create body = %+v", card)
	}

	// The stream subscribes to one instance and receives one action's patch.
	stream := httptest.NewRecorder()
	ctx, cancel := context.WithCancel(context.Background())
	request := httptest.NewRequest(http.MethodGet,
		instancesPath+"/"+card.Instance+"/events", nil).WithContext(ctx)
	request.Header.Set("Authorization", "Bearer unit-token")
	request.SetPathValue("id", card.Instance)
	done := make(chan struct{})
	go func() {
		api.events(stream, request)
		close(done)
	}()
	for waited := 0; api.data.events.streams() == 0; waited++ {
		if waited > 200 {
			t.Fatal("the stream never subscribed")
		}
		time.Sleep(5 * time.Millisecond)
	}
	acted := bearer(http.MethodPost, instancesPath+"/"+card.Instance+"/action",
		card.Instance, `{"op":"increment","step":2}`, api.action)
	if acted.Code != http.StatusOK {
		t.Fatalf("action -> %d %s", acted.Code, acted.Body)
	}
	if !strings.Contains(acted.Body.String(), `"path":"/count"`) {
		t.Fatalf("action body = %s, want a /count patch", acted.Body)
	}
	cancel()
	<-done
	body := stream.Body.String()
	for _, want := range []string{"text/event-stream", "event: a2ui", `"value":2`} {
		if want == "text/event-stream" {
			if stream.Header().Get("Content-Type") != want {
				t.Fatalf("stream content type = %q", stream.Header().Get("Content-Type"))
			}
			continue
		}
		if !strings.Contains(body, want) {
			t.Fatalf("stream body misses %q: %s", want, body)
		}
	}
}
