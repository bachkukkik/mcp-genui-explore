package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/bachkukkik/mcp-genui-explore/genui"
)

// Slack request signing (S4, AC-GEN-017). The HMAC vector below is pinned so
// the verifier is checked against an outside computation, not against its own
// signer.

const (
	testSecret    = "test-signing-secret"
	testTimestamp = "1700000000"
	testBody      = "command=%2Fgenui&text=show"
	// hex(HMAC-SHA256("test-signing-secret", "v0:1700000000:command=%2Fgenui&text=show"))
	testSignature = "v0=7c22212b7e92cf52c38df3181e6abf8cafd7a697c1524e617db16e0bb9deea45"
)

func signedHeader(timestamp, signature string) http.Header {
	header := http.Header{}
	header.Set("X-Slack-Request-Timestamp", timestamp)
	header.Set("X-Slack-Signature", signature)
	return header
}

func testNow() time.Time { return time.Unix(1700000000, 0) }

func TestSlackSignatureVector(t *testing.T) {
	if got := slackSignature(testSecret, testTimestamp, []byte(testBody)); got != testSignature {
		t.Fatalf("signature = %s, want %s", got, testSignature)
	}
}

func TestVerifySlackAcceptsValidRequest(t *testing.T) {
	header := signedHeader(testTimestamp, testSignature)
	if !verifySlack(testSecret, header, []byte(testBody), testNow()) {
		t.Fatal("a correctly signed request was rejected")
	}
	// A 4-minute-old request is still inside the window.
	if !verifySlack(testSecret, header, []byte(testBody), testNow().Add(4*time.Minute)) {
		t.Fatal("a request inside the 5-minute window was rejected")
	}
}

func TestVerifySlackRejectsBadSignature(t *testing.T) {
	body := []byte(testBody)
	cases := map[string]http.Header{
		"no headers":      http.Header{},
		"missing hmac":    signedHeader(testTimestamp, ""),
		"missing ts":      signedHeader("", testSignature),
		"wrong hmac":      signedHeader(testTimestamp, "v0=deadbeef"),
		"wrong secret":    signedHeader(testTimestamp, slackSignature("other-secret", testTimestamp, body)),
		"tampered body":   signedHeader(testTimestamp, testSignature),
		"unparsable ts":   signedHeader("not-a-number", testSignature),
		"unprefixed hmac": signedHeader(testTimestamp, strings.TrimPrefix(testSignature, "v0=")),
	}
	for name, header := range cases {
		payload := body
		if name == "tampered body" {
			payload = []byte(testBody + "&user_name=mallory")
		}
		if verifySlack(testSecret, header, payload, testNow()) {
			t.Errorf("%s: accepted an invalid request", name)
		}
	}
	if verifySlack("", signedHeader(testTimestamp, testSignature), body, testNow()) {
		t.Error("no secret: accepted a request")
	}
}

func TestVerifySlackRejectsStaleTimestamp(t *testing.T) {
	header := signedHeader(testTimestamp, testSignature)
	body := []byte(testBody)
	for name, now := range map[string]time.Time{
		"6 minutes old": testNow().Add(6 * time.Minute),
		"6 minutes new": testNow().Add(-6 * time.Minute),
	} {
		if verifySlack(testSecret, header, body, now) {
			t.Errorf("%s: accepted a request outside the 5-minute window", name)
		}
	}
}

func TestSlackCardReply(t *testing.T) {
	state := &cardState{ID: "inst00000000001", Kind: genui.KindCounter, Count: 3}
	reply, err := slackCardReply(state, false)
	if err != nil {
		t.Fatalf("build reply: %v", err)
	}
	if reply.ResponseType != "in_channel" {
		t.Errorf("response_type = %q, want in_channel", reply.ResponseType)
	}
	if reply.ReplaceOriginal {
		t.Error("a command reply must not replace an original message")
	}
	if !strings.Contains(reply.Text, "count 3") {
		t.Errorf("text fallback = %q, want it to carry the count", reply.Text)
	}
	blocks, err := json.Marshal(reply.Blocks)
	if err != nil {
		t.Fatalf("marshal blocks: %v", err)
	}
	for _, want := range []string{`"header"`, "GenUI Explorer", "Count: 3", "genui_action"} {
		if !strings.Contains(string(blocks), want) {
			t.Errorf("blocks missing %q: %s", want, blocks)
		}
	}
}

func TestSlackCardReplyReplace(t *testing.T) {
	state := &cardState{ID: "inst00000000001", Kind: genui.KindCounter, Count: 4}
	reply, err := slackCardReply(state, true)
	if err != nil {
		t.Fatalf("build reply: %v", err)
	}
	if !reply.ReplaceOriginal {
		t.Error("replace_original must be set for a response_url update")
	}
	if reply.ResponseType != "" {
		t.Errorf("response_type = %q, want it omitted on an update", reply.ResponseType)
	}
}

func TestAllowedResponseURL(t *testing.T) {
	allowed := []string{
		"https://hooks.slack.com/actions/T000/B000/abc",
		"https://hooks.slack.com//commands/T000/1234/xyz",
	}
	for _, raw := range allowed {
		if _, ok := allowedResponseURL(raw); !ok {
			t.Errorf("refused a Slack URL: %s", raw)
		}
	}
	refused := []string{
		"http://hooks.slack.com/actions/T000/B000/abc",
		"https://evil.example/actions",
		"https://slack.com.evil.example/x",
		"https://notslack.com/x",
		"https://127.0.0.1:8080/x",
		"https://***@evil.example/x",
		"",
	}
	for _, raw := range refused {
		if _, ok := allowedResponseURL(raw); ok {
			t.Errorf("accepted a non-Slack URL: %s", raw)
		}
	}
}

// AC-GEN-064: the /genui grammar makes a new counter card, "link" a new
// mind-link card and "show <instance>" that card; every rendered button value
// carries the instance it belongs to.
func TestSlackCommandGrammar(t *testing.T) {
	store, _ := testStore(t)
	identity, _ := testIdentity(t)
	api := &slack{data: &dataPlane{embedded: store}, ids: identity}
	p := &principal{user: user{ID: "slack-user", Roles: []Role{roleOperator}},
		kind: kindUser}
	ctx := context.Background()

	counter, refusal := api.commandState(ctx, store, p, nil)
	if refusal != nil || counter == nil || counter.Kind != genui.KindCounter {
		t.Fatalf("bare /genui = %+v, %+v; want a new counter", counter, refusal)
	}
	other, _ := api.commandState(ctx, store, p, []string{"show"})
	if other == nil || other.ID == counter.ID {
		t.Fatalf("a second bare /genui reused %q", counter.ID)
	}

	linked, refusal := api.commandState(ctx, store, p, []string{"link"})
	if refusal != nil || linked == nil || linked.Kind != genui.KindMindlink {
		t.Fatalf("/genui link = %+v, %+v; want a mind-link", linked, refusal)
	}

	shown, refusal := api.commandState(ctx, store, p, []string{"show", counter.ID})
	if refusal != nil || shown == nil || shown.ID != counter.ID {
		t.Fatalf("/genui show = %+v, %+v; want the counter", shown, refusal)
	}

	_, missing := api.commandState(ctx, store, p,
		[]string{"show", "instnotthere001"})
	if missing == nil || missing.ResponseType != "ephemeral" ||
		!strings.Contains(missing.Text, "unknown card instance") {
		t.Fatalf("unknown show = %+v", missing)
	}
	_, usage := api.commandState(ctx, store, p, []string{"dance"})
	if usage == nil || !strings.Contains(usage.Text, "usage:") {
		t.Fatalf("unknown verb = %+v", usage)
	}

	reply, err := slackCardReply(linked, false)
	if err != nil {
		t.Fatalf("mind-link reply: %v", err)
	}
	blocks, _ := json.Marshal(reply.Blocks)
	if !strings.Contains(string(blocks), linked.ID) ||
		!strings.Contains(reply.Text, "left 0, right 0") {
		t.Fatalf("mind-link reply misses its instance or halves: %s / %q",
			blocks, reply.Text)
	}
}
