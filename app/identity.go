// Identity and authorization core (PRD 08): one role model, one decision
// function, and the validation primitives the OAuth 2.1 endpoints share.
// Nothing here touches HTTP or PocketBase, so every surface can call the same
// decision and be checked in isolation.
package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Role is one value of the `users.roles` multi-select. Rank orders them:
// admin satisfies every requirement, operator satisfies viewer.
type Role string

const (
	roleViewer   Role = "viewer"
	roleOperator Role = "operator"
	roleAdmin    Role = "admin"

	actionView = "view"
	actionAct  = "act"

	// appCounter and appMindlink are the two gated card kinds: view needs
	// viewer, act needs operator. A kind's slug is its catalogue row, so one
	// name gates the card, its state row and its tools.
	appCounter  = "counter"
	appMindlink = "mindlink"
	// appOps exists so hiding is demonstrable: admin-only for view and act.
	appOps = "ops"
	// appRender gates the genui/1 viewer: viewer for view, no act action.
	appRender = "render"

	// accessTokenTTL and refreshTokenTTL are PRD 08's chosen lifetimes.
	accessTokenTTL  = time.Hour
	refreshTokenTTL = 30 * 24 * time.Hour
	// codeTTL keeps authorization codes short-lived (<= 60 s).
	codeTTL = 60 * time.Second
	// nonceTTL bounds a Slack link. Single use is enforced by the store.
	nonceTTL = 10 * time.Minute

	providerSlack = "slack"
)

var roleRank = map[Role]int{roleViewer: 1, roleOperator: 2, roleAdmin: 3}

// roleValues is the select-field vocabulary, in rank order.
func roleValues() []string {
	return []string{string(roleViewer), string(roleOperator), string(roleAdmin)}
}

// user is one row of the only identity store (PocketBase `users`). Tenant is
// the remote-data assignment: empty means no tenant, which remote mode
// denies. It is identity data, so only a superuser or this server writes it.
type user struct {
	ID     string
	Email  string
	Roles  []Role
	Tenant string
}

// has reports whether the user holds required or a stronger role. Nil users,
// unknown roles and an empty requirement all fail closed.
func (u *user) has(required Role) bool {
	if u == nil || required == "" {
		return false
	}
	want, ok := roleRank[required]
	if !ok {
		return false
	}
	for _, held := range u.Roles {
		if roleRank[held] >= want {
			return true
		}
	}
	return false
}

// appInfo is one row of the gated catalogue.
type appInfo struct {
	Slug      string
	Title     string
	ViewRole  Role
	ActRole   Role
	AdminOnly bool
}

// decide is the whole rule set: view needs ViewRole, act needs ActRole, admin
// satisfies everything, a missing requirement means the action is not
// exposed, and an admin-only app is denied to everyone else.
func decide(u *user, app appInfo, action string) (bool, Role) {
	if u == nil || u.ID == "" {
		return false, ""
	}
	if app.AdminOnly && !u.has(roleAdmin) {
		return false, roleAdmin
	}
	var required Role
	switch action {
	case actionView:
		required = app.ViewRole
	case actionAct:
		required = app.ActRole
	default:
		return false, ""
	}
	if required == "" {
		return false, ""
	}
	return u.has(required), required
}

// denyText is the one wording every surface renders. Callers add their own
// envelope (tool error, ephemeral Slack message, HTTP 403 body).
func denyText(app, action string, required Role) string {
	if required == "" {
		return fmt.Sprintf("not authorized: %s.%s", app, action)
	}
	return fmt.Sprintf("not authorized: %s.%s needs role %s", app, action, required)
}

// validRedirectURI accepts any https origin and, per RFC 8252, an http
// loopback callback whose port varies per install.
func validRedirectURI(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Fragment != "" || parsed.User != nil || parsed.Host == "" {
		return false
	}
	switch parsed.Scheme {
	case "https":
		return true
	case "http":
		return loopbackHost(parsed.Hostname()) && parsed.Path != ""
	default:
		return false
	}
}

// loopbackHost is the only place plain http is tolerated.
func loopbackHost(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

// redirectAllowed applies exact matching. The one relaxation is a loopback
// port: the same scheme, host, path and query match on another port, which is
// what a desktop client needs and what RFC 8252 allows.
func redirectAllowed(registered, requested string) bool {
	if registered == "" || requested == "" {
		return false
	}
	if registered == requested {
		return true
	}
	a, err := url.Parse(registered)
	if err != nil {
		return false
	}
	b, err := url.Parse(requested)
	if err != nil {
		return false
	}
	if a.Scheme != "http" || b.Scheme != "http" || !loopbackHost(a.Hostname()) {
		return false
	}
	return a.Hostname() == b.Hostname() &&
		a.EscapedPath() == b.EscapedPath() &&
		a.RawQuery == b.RawQuery
}

// validChallenge accepts the base64url S256 output (43 chars) and the
// spec's wider 43..128 bound. Method is checked separately: S256 only.
func validChallenge(challenge string) bool {
	return len(challenge) >= 43 && len(challenge) <= 128
}

// validVerifier is RFC 7636's verifier alphabet and length.
func validVerifier(verifier string) bool {
	if len(verifier) < 43 || len(verifier) > 128 {
		return false
	}
	for _, r := range verifier {
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9':
		case r == '-', r == '.', r == '_', r == '~':
		default:
			return false
		}
	}
	return true
}

// pkceVerify recomputes S256 and compares in constant time. A wrong verifier
// and a malformed one are the same answer: no.
func pkceVerify(verifier, challenge string) bool {
	if !validVerifier(verifier) || !validChallenge(challenge) {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	got := base64.RawURLEncoding.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(got), []byte(challenge)) == 1
}

// randomToken is 32 crypto/rand bytes as base64url: an opaque, unguessable
// access token, refresh token, code, nonce or CSRF value. The raw value is
// returned once and never stored.
func randomToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// randomID is a shorter opaque identifier for a client_id.
func randomID() (string, error) {
	buf := make([]byte, 18)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// tokenHash is what the database keeps: SHA-256 hex, never the token.
func tokenHash(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// slackSubject is the one shape the identities collection stores for Slack:
// the team scopes the user, so the same user id in another workspace is a
// different subject.
func slackSubject(team, userID string) string {
	return team + ":" + userID
}

// safeNext keeps post-login redirects on this origin.
func safeNext(next string) string {
	if next == "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") {
		return "/"
	}
	if strings.ContainsAny(next, "\\\r\n") {
		return "/"
	}
	return next
}
