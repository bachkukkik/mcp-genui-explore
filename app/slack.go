// Slack surface (S4). No bot token, no OAuth: Slack signs every request it
// sends, so SLACK_SIGNING_SECRET is the whole configuration. The card travels
// as Block Kit — translated from A2UI, never rendered (PRD 01 P4).
package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/pocketbase/pocketbase/core"

	"github.com/bachkukkik/mcp-genui-explorer/genui"
)

const (
	// slackSigningSecretName is the only Slack configuration there is.
	slackSigningSecretName = "SLACK_SIGNING_SECRET"

	// slackSkew is Slack's own replay window: older or future-dated
	// timestamps are refused even when the HMAC is correct.
	slackSkew = 5 * time.Minute

	// slackBodyLimit caps the raw body read before any parsing.
	slackBodyLimit = 1 << 20

	// slackResponseWindow bounds the deferred response_url POST.
	slackResponseWindow = 5 * time.Second
)

// slack serves the two Slack endpoints. The secret is read once at boot:
// rotating it means a restart, which beats a getenv on every request.
type slack struct {
	data   *dataPlane
	ids    *identityStore
	secret string
	client *http.Client
}

func newSlack(data *dataPlane, ids *identityStore) *slack {
	return &slack{
		data:   data,
		ids:    ids,
		secret: strings.TrimSpace(os.Getenv(slackSigningSecretName)),
		client: &http.Client{Timeout: slackResponseWindow},
	}
}

// configured is false on a deployment with no secret. Every /slack/* request
// then answers 503 — an unsigned request is never accepted.
func (s *slack) configured() bool { return s.secret != "" }

// slackSignature is Slack's v0 scheme:
//
//	"v0=" + hex(HMAC-SHA256(secret, "v0:<timestamp>:<raw body>"))
func slackSignature(secret, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("v0:" + timestamp + ":"))
	mac.Write(body)
	return "v0=" + hex.EncodeToString(mac.Sum(nil))
}

// verifySlack accepts a request only when its HMAC matches and its timestamp
// sits inside slackSkew of now. hmac.Equal is the constant-time compare.
func verifySlack(secret string, header http.Header, body []byte, now time.Time) bool {
	timestamp := header.Get("X-Slack-Request-Timestamp")
	signature := header.Get("X-Slack-Signature")
	if secret == "" || timestamp == "" || signature == "" {
		return false
	}
	sent, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return false
	}
	if skew := now.Sub(time.Unix(sent, 0)); skew > slackSkew || skew < -slackSkew {
		return false
	}
	return hmac.Equal([]byte(slackSignature(secret, timestamp, body)), []byte(signature))
}

// readVerified consumes the raw body and checks the signature before anything
// parses it. A non-zero status means the caller must refuse with that code.
func (s *slack) readVerified(re *core.RequestEvent) ([]byte, int) {
	if !s.configured() {
		return nil, http.StatusServiceUnavailable
	}
	body, err := io.ReadAll(io.LimitReader(re.Request.Body, slackBodyLimit))
	if err != nil {
		return nil, http.StatusBadRequest
	}
	if !verifySlack(s.secret, re.Request.Header, body, time.Now()) {
		return nil, http.StatusUnauthorized
	}
	return body, 0
}

// slackRefusal is the body for a refused /slack/* request.
func slackRefusal(status int) string {
	if status == http.StatusServiceUnavailable {
		return "slack not configured"
	}
	return "invalid signature"
}

// slackReply is the JSON Slack accepts from both a command response and a
// response_url POST; replace_original is set only when editing the message an
// action came from.
type slackReply struct {
	ResponseType    string `json:"response_type,omitempty"`
	Text            string `json:"text"`
	ReplaceOriginal bool   `json:"replace_original,omitempty"`
	Blocks          []any  `json:"blocks,omitempty"`
}

// slackCardReply renders the card's Block Kit form at count. Text is the
// fallback Slack shows in notifications and where blocks cannot render.
func slackCardReply(count int, replace bool) (slackReply, error) {
	payload, err := genui.Marshal(genui.Card(count))
	if err != nil {
		return slackReply{}, err
	}
	encoded, err := genui.BlockKit(payload)
	if err != nil {
		return slackReply{}, err
	}
	var message genui.BlockKitMessage
	if err := json.Unmarshal(encoded, &message); err != nil {
		return slackReply{}, err
	}
	reply := slackReply{
		Text:            fmt.Sprintf("GenUI Explorer — count %d", count),
		ReplaceOriginal: replace,
		Blocks:          message.Blocks,
	}
	if !replace {
		reply.ResponseType = "in_channel"
	}
	return reply, nil
}

// command answers the slash command with the card as it stands. Slack sends
// form-encoded text, but the reply needs no argument: the command is "show me
// the card", so only the state matters.
func (s *slack) command(re *core.RequestEvent) error {
	body, status := s.readVerified(re)
	if status != 0 {
		return re.String(status, slackRefusal(status))
	}
	form, err := url.ParseQuery(string(body))
	if err != nil {
		return re.String(http.StatusBadRequest, "invalid form body")
	}
	p, linked := s.principal(form.Get("team_id"), form.Get("user_id"))
	if !linked {
		return s.answerLink(re, form.Get("team_id"), form.Get("user_id"))
	}
	if allow, required := s.ids.authorize(p.account(), appCounter, actionView); !allow {
		return re.JSON(http.StatusOK, slackReply{
			ResponseType: "ephemeral",
			Text:         denyText(appCounter, actionView, required),
		})
	}
	// Slack's identity is the linked user, so the tenant comes from that
	// record like every other surface.
	counter, err := s.data.storeFor(p)
	if err != nil {
		return re.JSON(http.StatusOK, slackReply{
			ResponseType: "ephemeral", Text: err.Error()})
	}
	count, err := counter.Count(re.Request.Context())
	if err != nil {
		log.Printf("slack: read state: %v", err)
		return re.String(http.StatusInternalServerError, "state read failed")
	}
	reply, err := slackCardReply(count, false)
	if err != nil {
		log.Printf("slack: build reply: %v", err)
		return re.String(http.StatusInternalServerError, "reply build failed")
	}
	return re.JSON(http.StatusOK, reply)
}

// principal resolves the signed team+user pair through `identities`. A pair
// with no row is not an error: it is the link flow's entry point.
func (s *slack) principal(team, userID string) (*principal, bool) {
	if team == "" || userID == "" {
		return nil, false
	}
	u, err := s.ids.userForSubject(providerSlack, slackSubject(team, userID))
	if err != nil {
		return nil, false
	}
	return &principal{user: *u, kind: kindUser}, true
}

// answerLink mints a single-use nonce and answers ephemerally: the channel
// never sees another person's link.
func (s *slack) answerLink(re *core.RequestEvent, team, userID string) error {
	if team == "" || userID == "" {
		return re.JSON(http.StatusOK, slackReply{
			ResponseType: "ephemeral",
			Text:         "Slack sent no team_id/user_id, so this workspace cannot be linked.",
		})
	}
	nonce, err := s.ids.createLinkNonce(providerSlack,
		slackSubject(team, userID), time.Now())
	if err != nil {
		log.Printf("slack: create link nonce: %v", err)
		return re.String(http.StatusInternalServerError, "link failed")
	}
	link := publicBase(re.Request) + "/link?nonce=" + url.QueryEscape(nonce)
	return re.JSON(http.StatusOK, slackReply{
		ResponseType: "ephemeral",
		Text:         "Link your account first (10 minutes, single use): " + link,
	})
}

// slackAction is the one element of an interactivity payload that matters:
// which button, and the JSON context its value carries.
type slackAction struct {
	ActionID string `json:"action_id"`
	Value    string `json:"value"`
}

// slackPayload is the subset of an interactivity payload this app reads.
type slackUser struct {
	ID string `json:"id"`
}

type slackPayload struct {
	Type        string        `json:"type"`
	ResponseURL string        `json:"response_url"`
	Actions     []slackAction `json:"actions"`
	Team        slackUser     `json:"team"`
	User        slackUser     `json:"user"`
}

// cardAction returns our button's action. Everything else — another block
// action, a view submission — is acked and ignored.
func (p slackPayload) cardAction() (slackAction, bool) {
	if p.Type != "block_actions" {
		return slackAction{}, false
	}
	for _, action := range p.Actions {
		if action.ActionID == genui.ActionName {
			return action, true
		}
	}
	return slackAction{}, false
}

// interactions applies a button click, acks in place, and hands the message
// update to a goroutine. Slack retries anything slower than 3 s; the outbound
// POST is the slow half, so it cannot sit in front of the ack.
func (s *slack) interactions(re *core.RequestEvent) error {
	body, status := s.readVerified(re)
	if status != 0 {
		return re.String(status, slackRefusal(status))
	}
	form, err := url.ParseQuery(string(body))
	if err != nil {
		return re.String(http.StatusBadRequest, "invalid form body")
	}
	var payload slackPayload
	if err := json.Unmarshal([]byte(form.Get("payload")), &payload); err != nil {
		return re.String(http.StatusBadRequest, "invalid payload")
	}
	action, ours := payload.cardAction()
	if !ours {
		re.Response.WriteHeader(http.StatusOK)
		return nil
	}
	p, linked := s.principal(payload.Team.ID, payload.User.ID)
	if !linked {
		return s.answerLink(re, payload.Team.ID, payload.User.ID)
	}
	if allow, required := s.ids.authorize(p.account(), appCounter, actionAct); !allow {
		return re.JSON(http.StatusOK, slackReply{
			ResponseType: "ephemeral",
			Text:         denyText(appCounter, actionAct, required),
		})
	}
	context := map[string]any{}
	if err := json.Unmarshal([]byte(action.Value), &context); err != nil {
		return re.String(http.StatusBadRequest, "invalid action value")
	}
	counter, err := s.data.storeFor(p)
	if err != nil {
		return re.JSON(http.StatusOK, slackReply{
			ResponseType: "ephemeral", Text: err.Error()})
	}
	count, err := counter.Apply(re.Request.Context(), context)
	if err != nil {
		// Slack needs its ack whatever the store did; the log carries the
		// failure and the message simply does not update.
		log.Printf("slack: apply action: %v", err)
		re.Response.WriteHeader(http.StatusOK)
		return nil
	}
	re.Response.WriteHeader(http.StatusOK)
	go s.postUpdate(payload.ResponseURL, count)
	return nil
}

// postUpdate edits the clicked message in place through the response_url Slack
// handed us. That URL comes from the request body, so it is host-checked
// first: a valid signature must still not be able to aim this app at an
// internal address.
func (s *slack) postUpdate(responseURL string, count int) {
	target, ok := allowedResponseURL(responseURL)
	if !ok {
		log.Printf("slack: refusing response_url %q", responseURL)
		return
	}
	reply, err := slackCardReply(count, true)
	if err != nil {
		log.Printf("slack: build update: %v", err)
		return
	}
	encoded, err := json.Marshal(reply)
	if err != nil {
		log.Printf("slack: encode update: %v", err)
		return
	}
	request, err := http.NewRequest(http.MethodPost, target, bytes.NewReader(encoded))
	if err != nil {
		log.Printf("slack: build update request: %v", err)
		return
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := s.client.Do(request)
	if err != nil {
		log.Printf("slack: post update: %v", err)
		return
	}
	defer response.Body.Close()
	// Slack answers a refused update with a 4xx and {"ok":false,"error":...};
	// the status alone hides which half failed, so the head of the body rides
	// along in the same line.
	body, _ := io.ReadAll(io.LimitReader(response.Body, 512))
	_, _ = io.Copy(io.Discard, response.Body)
	if response.StatusCode/100 != 2 {
		log.Printf("slack: post update: status %d: %s", response.StatusCode, strings.TrimSpace(string(body)))
	}
}

// allowedResponseURL keeps the outbound POST on Slack: https only, and the
// host must end in .slack.com. Hostname() is what gets compared, so userinfo
// and port tricks cannot smuggle another host past the suffix test.
func allowedResponseURL(raw string) (string, bool) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return "", false
	}
	if !strings.HasSuffix(strings.ToLower(parsed.Hostname()), ".slack.com") {
		return "", false
	}
	return parsed.String(), true
}
