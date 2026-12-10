// The OAuth 2.1 authorization server for MCP hosts (PRD 08): RFC 9728 and
// RFC 8414 metadata, RFC 7591 dynamic registration, PKCE-only authorize with
// consent, and the code/refresh token grants. Tokens are opaque and stored as
// SHA-256; nothing here logs a credential.
package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type oauthServer struct {
	store *identityStore
	now   func() time.Time
}

func newOAuthServer(store *identityStore) *oauthServer {
	return &oauthServer{store: store, now: time.Now}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeOAuthError(w http.ResponseWriter, status int, code, description string) {
	writeJSON(w, status, map[string]any{
		"error":             code,
		"error_description": description,
	})
}

// protectedResource is RFC 9728: the /mcp URL and the issuer that mints
// tokens for it.
func (s *oauthServer) protectedResource(w http.ResponseWriter, r *http.Request) {
	base := publicBase(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"resource":              base + "/mcp",
		"authorization_servers": []string{base},
		"bearer_methods_supported": []string{
			"header",
		},
	})
}

// authorizationServer is RFC 8414. S256 is the only challenge method and
// client_credentials is absent on purpose: it cannot identify a person.
func (s *oauthServer) authorizationServer(w http.ResponseWriter, r *http.Request) {
	base := publicBase(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                base,
		"authorization_endpoint":                base + "/oauth/authorize",
		"token_endpoint":                        base + "/oauth/token",
		"registration_endpoint":                 base + "/oauth/register",
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":      []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"none"},
		"scopes_supported":                      []string{"genui"},
	})
}

// register is RFC 7591 dynamic client registration for public clients. No
// client secret is minted; PKCE is the proof at the token endpoint.
func (s *oauthServer) register(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeOAuthError(w, http.StatusMethodNotAllowed, "invalid_request", "POST only")
		return
	}
	var body struct {
		ClientName   string   `json:"client_name"`
		RedirectURIs []string `json:"redirect_uris"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	if err := decoder.Decode(&body); err != nil {
		writeOAuthError(w, http.StatusBadRequest, "invalid_client_metadata",
			"body must be JSON with redirect_uris")
		return
	}
	if len(body.RedirectURIs) == 0 {
		writeOAuthError(w, http.StatusBadRequest, "invalid_redirect_uri",
			"at least one redirect_uri is required")
		return
	}
	for _, uri := range body.RedirectURIs {
		if !validRedirectURI(uri) {
			writeOAuthError(w, http.StatusBadRequest, "invalid_redirect_uri",
				"redirect_uri must be https, or http on a loopback host")
			return
		}
	}
	name := strings.TrimSpace(body.ClientName)
	if name == "" {
		name = "MCP client"
	}
	client, err := s.store.createClient(name, body.RedirectURIs)
	if err != nil {
		writeOAuthError(w, http.StatusInternalServerError, "server_error",
			"client registration failed")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"client_id":                  client.ID,
		"client_name":                client.Name,
		"redirect_uris":              client.RedirectURIs,
		"token_endpoint_auth_method": "none",
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
	})
}

// authorizeRequest is the parameter set both the GET and the POST carry.
type authorizeRequest struct {
	ResponseType string
	ClientID     string
	RedirectURI  string
	Challenge    string
	Method       string
	State        string
	Resource     string
}

func authorizeParams(values url.Values) authorizeRequest {
	return authorizeRequest{
		ResponseType: values.Get("response_type"),
		ClientID:     values.Get("client_id"),
		RedirectURI:  values.Get("redirect_uri"),
		Challenge:    values.Get("code_challenge"),
		Method:       values.Get("code_challenge_method"),
		State:        values.Get("state"),
		Resource:     values.Get("resource"),
	}
}

// checkAuthorize validates everything before any redirect or consent render.
// A redirect_uri is only echoed back after the client row and exact match
// both hold.
func (s *oauthServer) checkAuthorize(req *authorizeRequest, r *http.Request) (*oauthClient, error) {
	if req.ResponseType != "code" {
		return nil, fmt.Errorf("response_type must be code")
	}
	client, err := s.store.client(req.ClientID)
	if err != nil {
		return nil, fmt.Errorf("unknown client_id")
	}
	if !client.allows(req.RedirectURI) {
		return nil, fmt.Errorf("redirect_uri is not registered for this client")
	}
	if req.Method != "S256" || !validChallenge(req.Challenge) {
		return nil, fmt.Errorf("PKCE is required: code_challenge_method=S256")
	}
	switch req.Resource {
	case "":
		req.Resource = mcpResource(r)
	case mcpResource(r):
	default:
		return nil, fmt.Errorf("resource must be %s", mcpResource(r))
	}
	return client, nil
}

func (s *oauthServer) authorize(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		s.authorizeDecision(w, r)
		return
	}
	s.authorizeConsent(w, r)
}

// authorizeConsent validates the request, requires the browser session, and
// renders the consent form. Validation failures render 400 and redirect
// nowhere — the redirect_uri is not trusted yet.
func (s *oauthServer) authorizeConsent(w http.ResponseWriter, r *http.Request) {
	req := authorizeParams(r.URL.Query())
	client, err := s.checkAuthorize(&req, r)
	if err != nil {
		renderMessage(w, http.StatusBadRequest, "Authorization error", err.Error())
		return
	}
	account, ok := sessionUser(s.store, r)
	if !ok {
		target := "/login?next=" + url.QueryEscape(r.URL.RequestURI())
		http.Redirect(w, r, target, http.StatusSeeOther)
		return
	}
	renderPage(w, http.StatusOK, consentTemplate, consentData{
		Client: clientName(client),
		Email:  account.Email,
		Fields: []hiddenField{
			{Name: "csrf", Value: ensureCSRF(w, r)},
			{Name: "response_type", Value: req.ResponseType},
			{Name: "client_id", Value: req.ClientID},
			{Name: "redirect_uri", Value: req.RedirectURI},
			{Name: "code_challenge", Value: req.Challenge},
			{Name: "code_challenge_method", Value: req.Method},
			{Name: "state", Value: req.State},
			{Name: "resource", Value: req.Resource},
		},
	})
}

// authorizeDecision re-validates every hidden field, then issues a code. The
// CSRF token is a double submit: the cookie and the form must agree.
func (s *oauthServer) authorizeDecision(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		renderMessage(w, http.StatusBadRequest, "Bad request", "Invalid form body.")
		return
	}
	if !csrfOK(r, r.PostForm.Get("csrf")) {
		renderMessage(w, http.StatusBadRequest, "Bad request",
			"CSRF token missing or invalid.")
		return
	}
	req := authorizeParams(r.PostForm)
	client, err := s.checkAuthorize(&req, r)
	if err != nil {
		renderMessage(w, http.StatusBadRequest, "Authorization error", err.Error())
		return
	}
	account, ok := sessionUser(s.store, r)
	if !ok {
		renderMessage(w, http.StatusUnauthorized, "Session expired",
			"Sign in again, then restart the connection.")
		return
	}
	if r.PostForm.Get("decision") != "allow" {
		redirectTo(w, r, req.RedirectURI, url.Values{
			"error": {"access_denied"},
			"state": {req.State},
		})
		return
	}
	code, err := s.store.createCode(authCode{
		ClientID:    client.ID,
		RedirectURI: req.RedirectURI,
		Challenge:   req.Challenge,
		Resource:    req.Resource,
		UserID:      account.ID,
		ExpiresAt:   s.now().Add(codeTTL),
	})
	if err != nil {
		renderMessage(w, http.StatusInternalServerError, "Authorization failed",
			"The code could not be issued.")
		return
	}
	redirectTo(w, r, req.RedirectURI, url.Values{
		"code":  {code},
		"state": {req.State},
	})
}

func clientName(client *oauthClient) string {
	if client.Name != "" {
		return client.Name
	}
	return client.ID
}

// redirectTo appends parameters to a redirect_uri that has already passed the
// exact-match check.
func redirectTo(w http.ResponseWriter, r *http.Request, raw string, values url.Values) {
	target, err := url.Parse(raw)
	if err != nil {
		renderMessage(w, http.StatusInternalServerError, "Redirect failed",
			"The registered redirect_uri is not a URL.")
		return
	}
	query := target.Query()
	for key, list := range values {
		if len(list) > 0 && list[0] != "" {
			query.Set(key, list[0])
		}
	}
	target.RawQuery = query.Encode()
	http.Redirect(w, r, target.String(), http.StatusFound)
}

// token serves both grants. A public client sends client_id in the body; no
// secret is accepted because none was issued.
func (s *oauthServer) token(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeOAuthError(w, http.StatusMethodNotAllowed, "invalid_request", "POST only")
		return
	}
	if err := r.ParseForm(); err != nil {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "invalid form body")
		return
	}
	clientID := strings.TrimSpace(r.PostForm.Get("client_id"))
	if clientID == "" {
		writeOAuthError(w, http.StatusBadRequest, "invalid_client", "client_id is required")
		return
	}
	if _, err := s.store.client(clientID); err != nil {
		writeOAuthError(w, http.StatusBadRequest, "invalid_client", "unknown client_id")
		return
	}
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		s.exchangeCode(w, r, clientID)
	case "refresh_token":
		s.exchangeRefresh(w, r, clientID)
	default:
		writeOAuthError(w, http.StatusBadRequest, "unsupported_grant_type",
			"authorization_code and refresh_token only")
	}
}

func (s *oauthServer) exchangeCode(w http.ResponseWriter, r *http.Request, clientID string) {
	redirectURI := r.PostForm.Get("redirect_uri")
	verifier := r.PostForm.Get("code_verifier")
	resource := r.PostForm.Get("resource")
	pair, err := s.store.redeemCode(r.PostForm.Get("code"), s.now(),
		func(code *authCode) error {
			if code.ClientID != clientID || code.RedirectURI != redirectURI {
				return errInvalidGrant
			}
			if resource != "" && resource != code.Resource {
				return errInvalidGrant
			}
			if !pkceVerify(verifier, code.Challenge) {
				return errInvalidGrant
			}
			return nil
		})
	if err != nil {
		writeOAuthError(w, http.StatusBadRequest, "invalid_grant",
			"authorization code is invalid, expired or already used")
		return
	}
	writeToken(w, pair)
}

func (s *oauthServer) exchangeRefresh(w http.ResponseWriter, r *http.Request, clientID string) {
	pair, err := s.store.rotateRefresh(r.PostForm.Get("refresh_token"), clientID, s.now())
	if err != nil {
		writeOAuthError(w, http.StatusBadRequest, "invalid_grant",
			"refresh token is invalid or expired")
		return
	}
	writeToken(w, pair)
}

func writeToken(w http.ResponseWriter, pair *tokenPair) {
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token":  pair.Access,
		"token_type":    "Bearer",
		"expires_in":    pair.ExpiresIn,
		"refresh_token": pair.Refresh,
	})
}
