// Browser session and account linking (PRD 08): /login authenticates against
// PocketBase and stores the PB token in an HttpOnly, SameSite=Lax cookie;
// /link consumes a one-time Slack nonce once the same session is present.
package main

import (
	"crypto/subtle"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	sessionCookie = "genui_session"
	csrfCookie    = "genui_csrf"

	// sessionMaxAge is a browser convenience; the PB token itself expires on
	// PocketBase's own schedule and is re-validated on every request.
	sessionMaxAge = 7 * 24 * 60 * 60
	csrfMaxAge    = 60 * 60
)

type loginServer struct {
	store *identityStore
	now   func() time.Time
}

func newLoginServer(store *identityStore) *loginServer {
	return &loginServer{store: store, now: time.Now}
}

// setCookie is the one cookie shape: path-wide, HttpOnly, SameSite=Lax, and
// Secure whenever the public origin is https.
func setCookie(w http.ResponseWriter, r *http.Request, name, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   strings.HasPrefix(publicBase(r), "https://"),
	})
}

// ensureCSRF returns the double-submit token, setting the cookie when absent.
func ensureCSRF(w http.ResponseWriter, r *http.Request) string {
	if cookie, err := r.Cookie(csrfCookie); err == nil && len(cookie.Value) >= 32 {
		return cookie.Value
	}
	value, err := randomToken()
	if err != nil {
		return ""
	}
	setCookie(w, r, csrfCookie, value, csrfMaxAge)
	return value
}

// csrfOK compares the form field with the cookie in constant time.
func csrfOK(r *http.Request, formValue string) bool {
	if formValue == "" {
		return false
	}
	cookie, err := r.Cookie(csrfCookie)
	if err != nil || cookie.Value == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(formValue)) == 1
}

// sessionUser validates the browser cookie as a PocketBase `users` token.
func sessionUser(store *identityStore, r *http.Request) (*user, bool) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil || cookie.Value == "" {
		return nil, false
	}
	u, err := store.userFromToken(cookie.Value)
	if err != nil {
		return nil, false
	}
	return u, true
}

// get renders the sign-in form, or leaves an existing session alone.
func (l *loginServer) get(w http.ResponseWriter, r *http.Request) {
	next := safeNext(r.URL.Query().Get("next"))
	if _, ok := sessionUser(l.store, r); ok {
		http.Redirect(w, r, next, http.StatusSeeOther)
		return
	}
	renderPage(w, http.StatusOK, loginTemplate, loginData{
		Next: next,
		CSRF: ensureCSRF(w, r),
	})
}

// post authenticates with email and password. A missing record and a wrong
// password get the same answer, and neither is logged.
func (l *loginServer) post(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		renderMessage(w, http.StatusBadRequest, "Bad request", "Invalid form body.")
		return
	}
	next := safeNext(r.PostForm.Get("next"))
	if !csrfOK(r, r.PostForm.Get("csrf")) {
		renderMessage(w, http.StatusBadRequest, "Bad request",
			"CSRF token missing or invalid.")
		return
	}
	email := strings.TrimSpace(r.PostForm.Get("email"))
	password := r.PostForm.Get("password")
	record, err := l.store.app.FindAuthRecordByEmail(usersCollection, email)
	if err != nil || password == "" || !record.ValidatePassword(password) {
		renderPage(w, http.StatusUnauthorized, loginTemplate, loginData{
			Next:  next,
			CSRF:  ensureCSRF(w, r),
			Error: "Invalid email or password.",
		})
		return
	}
	token, err := record.NewAuthToken()
	if err != nil {
		renderMessage(w, http.StatusInternalServerError, "Sign-in failed",
			"Could not create a session.")
		return
	}
	setCookie(w, r, sessionCookie, token, sessionMaxAge)
	http.Redirect(w, r, next, http.StatusSeeOther)
}

// linkGet requires a session, then shows the confirmation. A bad nonce shows
// 410 and never reaches the binding step.
func (l *loginServer) linkGet(w http.ResponseWriter, r *http.Request) {
	nonce := r.URL.Query().Get("nonce")
	if nonce == "" {
		renderMessage(w, http.StatusBadRequest, "Missing link",
			"This link has no nonce.")
		return
	}
	account, ok := sessionUser(l.store, r)
	if !ok {
		target := "/login?next=" +
			url.QueryEscape("/link?nonce="+url.QueryEscape(nonce))
		http.Redirect(w, r, target, http.StatusSeeOther)
		return
	}
	subject, err := l.store.peekLinkNonce(nonce, providerSlack, l.now())
	if err != nil {
		renderLinkGone(w)
		return
	}
	renderPage(w, http.StatusOK, linkTemplate, linkData{
		Email:   account.Email,
		Subject: subject,
		Nonce:   nonce,
		CSRF:    ensureCSRF(w, r),
	})
}

// linkPost burns the nonce and writes the mapping. The nonce is consumed
// before the identity write, so a reuse cannot bind a second user.
func (l *loginServer) linkPost(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		renderMessage(w, http.StatusBadRequest, "Bad request", "Invalid form body.")
		return
	}
	if !csrfOK(r, r.PostForm.Get("csrf")) {
		renderMessage(w, http.StatusBadRequest, "Bad request",
			"CSRF token missing or invalid.")
		return
	}
	account, ok := sessionUser(l.store, r)
	if !ok {
		target := "/login?next=" + url.QueryEscape("/link")
		http.Redirect(w, r, target, http.StatusSeeOther)
		return
	}
	subject, err := l.store.consumeLinkNonce(
		r.PostForm.Get("nonce"), providerSlack, l.now())
	if err != nil {
		renderLinkGone(w)
		return
	}
	if err := l.store.bindSubject(providerSlack, subject, account.ID); err != nil {
		renderMessage(w, http.StatusInternalServerError, "Link failed",
			"The account could not be linked. Ask the bot for a new link.")
		return
	}
	renderMessage(w, http.StatusOK, "Linked",
		"Slack identity "+subject+" is now linked to "+account.Email+
			". You can return to Slack.")
}

func renderLinkGone(w http.ResponseWriter) {
	renderMessage(w, http.StatusGone, "Link expired",
		"This link is expired or was already used. Ask the bot for a new one.")
}
