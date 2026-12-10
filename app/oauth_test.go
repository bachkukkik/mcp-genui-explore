package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/pocketbase/tests"
)

// Unit coverage for the authorization server wire (PRD 08, AC-GEN-030..035).
// Every test runs against a real PocketBase test app, so the store the e2e
// exercises is the store these assertions read.

const testBase = "https://genui.test"

func testIdentity(t *testing.T) (*identityStore, *oauthServer) {
	t.Helper()
	t.Setenv("PUBLIC_BASE_URL", testBase)
	app, err := tests.NewTestApp()
	if err != nil {
		t.Fatalf("test app: %v", err)
	}
	t.Cleanup(app.Cleanup)
	store, err := newIdentityStore(app)
	if err != nil {
		t.Fatalf("identity store: %v", err)
	}
	return store, newOAuthServer(store)
}

func pkcePair() (verifier, challenge string) {
	raw := sha256.Sum256([]byte("a fixed verifier seed for the unit tier"))
	verifier = base64.RawURLEncoding.EncodeToString(raw[:])
	sum := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(sum[:])
	return verifier, challenge
}

func registerClient(t *testing.T, server *oauthServer, redirect string) string {
	t.Helper()
	body := fmt.Sprintf(
		`{"client_name":"unit client","redirect_uris":[%q]}`, redirect)
	request := httptest.NewRequest(http.MethodPost, "/oauth/register",
		strings.NewReader(body))
	recorder := httptest.NewRecorder()
	server.register(recorder, request)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("register -> %d %s", recorder.Code, recorder.Body.String())
	}
	var response struct {
		ClientID     string   `json:"client_id"`
		ClientSecret string   `json:"client_secret"`
		RedirectURIs []string `json:"redirect_uris"`
		AuthMethod   string   `json:"token_endpoint_auth_method"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("register body: %v", err)
	}
	if response.ClientID == "" {
		t.Fatal("register returned no client_id")
	}
	if response.ClientSecret != "" {
		t.Fatal("register returned a client_secret for a public client")
	}
	if response.AuthMethod != "none" {
		t.Fatalf("token_endpoint_auth_method = %q, want none",
			response.AuthMethod)
	}
	return response.ClientID
}

func authorizeURL(clientID, redirect, challenge, method string) string {
	values := url.Values{
		"response_type":         {"code"},
		"client_id":             {clientID},
		"redirect_uri":          {redirect},
		"code_challenge":        {challenge},
		"code_challenge_method": {method},
		"state":                 {"state-1"},
		"resource":              {testBase + "/mcp"},
	}
	return "/oauth/authorize?" + values.Encode()
}

// AC-GEN-030: DCR accepts a public client and returns a client_id with no
// secret. A non-loopback http redirect is refused.
func TestRegisterPublicClient(t *testing.T) {
	t.Log("AC-GEN-030: dynamic registration returns a public client_id")
	_, server := testIdentity(t)
	const callback = "https://claude.ai/api/mcp/auth_callback"
	clientID := registerClient(t, server, callback)
	if clientID == "" {
		t.Fatal("empty client_id")
	}

	body := `{"client_name":"bad","redirect_uris":["http://evil.example/cb"]}`
	request := httptest.NewRequest(http.MethodPost, "/oauth/register",
		strings.NewReader(body))
	recorder := httptest.NewRecorder()
	server.register(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("http non-loopback redirect -> %d, want 400", recorder.Code)
	}

	loopback := registerClient(t, server, "http://127.0.0.1:1234/callback")
	if loopback == "" {
		t.Fatal("loopback client has no id")
	}
}

// AC-GEN-031: PKCE is required, plain is refused, S256 accepts.
func TestAuthorizeRequiresPKCE(t *testing.T) {
	t.Log("AC-GEN-031: PKCE S256 is required, plain is refused")
	_, server := testIdentity(t)
	const redirect = "https://claude.ai/api/mcp/auth_callback"
	clientID := registerClient(t, server, redirect)
	_, challenge := pkcePair()

	cases := map[string]struct {
		challenge string
		method    string
	}{
		"no challenge":   {"", "S256"},
		"plain method":   {challenge, "plain"},
		"missing method": {challenge, ""},
	}
	for name, tc := range cases {
		recorder := httptest.NewRecorder()
		server.authorize(recorder, httptest.NewRequest(http.MethodGet,
			authorizeURL(clientID, redirect, tc.challenge, tc.method), nil))
		if recorder.Code != http.StatusBadRequest {
			t.Errorf("%s -> %d, want 400", name, recorder.Code)
		}
		if location := recorder.Header().Get("Location"); location != "" {
			t.Errorf("%s redirected to %q", name, location)
		}
	}

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet,
		authorizeURL(clientID, redirect, challenge, "S256"), nil)
	request.Host = "genui.test"
	server.authorize(recorder, request)
	if recorder.Code != http.StatusSeeOther {
		t.Fatalf("S256 -> %d, want 303 to /login", recorder.Code)
	}
	if location := recorder.Header().Get("Location"); !strings.HasPrefix(location, "/login?next=") {
		t.Fatalf("S256 redirect = %q, want /login", location)
	}
}

// AC-GEN-032: the redirect_uri must match exactly, and a rejection does not
// redirect anywhere. A loopback port may vary.
func TestAuthorizeRedirectExactMatch(t *testing.T) {
	t.Log("AC-GEN-032: redirect_uri is matched exactly, no redirect on refusal")
	_, server := testIdentity(t)
	const redirect = "https://claude.ai/api/mcp/auth_callback"
	clientID := registerClient(t, server, redirect)
	_, challenge := pkcePair()

	for name, requested := range map[string]string{
		"other host":  "https://evil.example/cb",
		"other path":  "https://claude.ai/api/other_callback",
		"extra query": redirect + "?x=1",
	} {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet,
			authorizeURL(clientID, requested, challenge, "S256"), nil)
		request.Host = "genui.test"
		server.authorize(recorder, request)
		if recorder.Code != http.StatusBadRequest {
			t.Errorf("%s -> %d, want 400", name, recorder.Code)
		}
		if location := recorder.Header().Get("Location"); location != "" {
			t.Errorf("%s redirected to %q, want no redirect", name, location)
		}
	}

	loopbackID := registerClient(t, server, "http://127.0.0.1:1234/callback")
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet,
		authorizeURL(loopbackID, "http://127.0.0.1:5432/callback", challenge, "S256"), nil)
	request.Host = "genui.test"
	server.authorize(recorder, request)
	if recorder.Code != http.StatusSeeOther {
		t.Fatalf("loopback port variation -> %d, want 303", recorder.Code)
	}
}

// AC-GEN-033: a code is bound to its verifier and is single use. A wrong
// verifier must not consume it.
func TestTokenCodeVerifierAndReplay(t *testing.T) {
	t.Log("AC-GEN-033: code bound to verifier, single use")
	store, server := testIdentity(t)
	const redirect = "https://claude.ai/api/mcp/auth_callback"
	clientID := registerClient(t, server, redirect)
	verifier, challenge := pkcePair()

	account, err := store.createUser("code@example.test", "password123",
		[]Role{roleOperator})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	code, err := store.createCode(authCode{
		ClientID:    clientID,
		RedirectURI: redirect,
		Challenge:   challenge,
		Resource:    testBase + "/mcp",
		UserID:      account.ID,
		ExpiresAt:   time.Now().Add(time.Minute),
	})
	if err != nil {
		t.Fatalf("create code: %v", err)
	}

	tokenValues := func(secret string) url.Values {
		return url.Values{
			"grant_type":    {"authorization_code"},
			"client_id":     {clientID},
			"code":          {code},
			"redirect_uri":  {redirect},
			"code_verifier": {secret},
			"resource":      {testBase + "/mcp"},
		}
	}

	recorder := httptest.NewRecorder()
	server.token(recorder, formRequest("/oauth/token", tokenValues("wrong-verifier")))
	if recorder.Code != http.StatusBadRequest ||
		!strings.Contains(recorder.Body.String(), "invalid_grant") {
		t.Fatalf("wrong verifier -> %d %s", recorder.Code, recorder.Body.String())
	}

	recorder = httptest.NewRecorder()
	server.token(recorder, formRequest("/oauth/token", tokenValues(verifier)))
	if recorder.Code != http.StatusOK {
		t.Fatalf("correct verifier -> %d %s", recorder.Code, recorder.Body.String())
	}
	var pair struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &pair); err != nil {
		t.Fatalf("token body: %v", err)
	}
	if len(pair.Access) < 32 || len(pair.Refresh) < 32 {
		t.Fatalf("tokens are too short: %d/%d", len(pair.Access), len(pair.Refresh))
	}

	recorder = httptest.NewRecorder()
	server.token(recorder, formRequest("/oauth/token", tokenValues(verifier)))
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("replayed code -> %d, want 400", recorder.Code)
	}
}

func formRequest(path string, values url.Values) *http.Request {
	request := httptest.NewRequest(http.MethodPost, path,
		strings.NewReader(values.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return request
}

// AC-GEN-034: an otherwise valid token for another audience is useless here.
func TestAccessTokenAudience(t *testing.T) {
	t.Log("AC-GEN-034: audience must be the public /mcp URL")
	store, _ := testIdentity(t)
	account, err := store.createUser("aud@example.test", "password123",
		[]Role{roleViewer})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	now := time.Now()
	pair, err := store.issueTokens(account.ID, "client", testBase+"/other", now)
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if _, err := store.accessUser(pair.Access, testBase+"/mcp", now); err == nil {
		t.Fatal("token for another audience resolved")
	}
	if _, err := store.accessUser(pair.Access, testBase+"/other", now); err != nil {
		t.Fatalf("token for its own audience did not resolve: %v", err)
	}
}

// AC-GEN-035: 401 carries resource_metadata; 200 carries no challenge.
func TestMCPUnauthorizedChallenge(t *testing.T) {
	t.Log("AC-GEN-035: 401 carries resource_metadata, 200 does not")
	store, _ := testIdentity(t)
	auth := &authenticator{
		store:        store,
		serviceToken: "service-token",
		serviceRole:  roleOperator,
		now:          time.Now,
	}
	okHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	protected := auth.requireMCP(okHandler)

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "http://genui.test/mcp", nil)
	protected.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("no token -> %d, want 401", recorder.Code)
	}
	want := `Bearer resource_metadata="` + testBase + protectedResourcePath + `"`
	if got := recorder.Header().Get("WWW-Authenticate"); got != want {
		t.Fatalf("WWW-Authenticate = %q, want %q", got, want)
	}

	recorder = httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodPost, "http://genui.test/mcp", nil)
	request.Header.Set("Authorization", "Bearer service-token")
	protected.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("service token -> %d, want 200", recorder.Code)
	}
	if header := recorder.Header().Get("WWW-Authenticate"); header != "" {
		t.Fatalf("200 carried WWW-Authenticate %q", header)
	}
}
