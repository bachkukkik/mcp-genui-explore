package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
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
	reply, err := slackCardReply(3, false)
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
	reply, err := slackCardReply(4, true)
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
		"https://hooks.slack.com@evil.example/x",
		"",
	}
	for _, raw := range refused {
		if _, ok := allowedResponseURL(raw); ok {
			t.Errorf("accepted a non-Slack URL: %s", raw)
		}
	}
}
