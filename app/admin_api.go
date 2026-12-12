// The admin console's JSON API (PRD 11): the same three faces as the forms
// — one write path per noun — with a bearer-or-cookie identity instead of a
// browser session. Split out of admin.go so each file stays well inside the
// per-file cap, and kept package-level so nothing that calls it changes.
package main

import (
	"encoding/json"
	"errors"
	"net/http"
)

type adminUserJSON struct {
	ID     string   `json:"id"`
	Email  string   `json:"email"`
	Roles  []string `json:"roles"`
	Tenant string   `json:"tenant"`
}

func adminJSON(u *user) adminUserJSON {
	return adminUserJSON{ID: u.ID, Email: u.Email, Roles: roleStrings(u.Roles),
		Tenant: u.Tenant}
}

// resolve applies the API's identity rules: identity from cookie, OAuth
// bearer or service token (authenticator.resolve), then admin only.
func (a *adminServer) resolve(w http.ResponseWriter,
	r *http.Request) (*principal, bool) {

	p := a.auth.resolve(r)
	if p == nil {
		writeWebUnauthorized(w)
		return nil, false
	}
	if !adminOnly(p) {
		writeForbidden(w, subjectUsers, actionManage, roleAdmin)
		return nil, false
	}
	return p, true
}

func writeJSONError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]any{"error": message})
}

// listAPI returns every user and its roles, for a script or a curl check.
func (a *adminServer) listAPI(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.resolve(w, r); !ok {
		return
	}
	users, err := a.store.allUsers()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "user list failed")
		return
	}
	rows := make([]adminUserJSON, 0, len(users))
	for _, u := range users {
		rows = append(rows, adminJSON(u))
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": rows})
}

// createAPI creates a user from a JSON body.
func (a *adminServer) createAPI(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.resolve(w, r); !ok {
		return
	}
	var body struct {
		Email    string   `json:"email"`
		Password string   `json:"password"`
		Roles    []string `json:"roles"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	roles, err := parseRoles(body.Roles)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	created, err := a.store.createManagedUser(body.Email, body.Password, roles)
	switch {
	case errors.Is(err, errConflict):
		writeJSONError(w, http.StatusConflict, "email already exists")
		return
	case err != nil:
		writeJSONError(w, http.StatusBadRequest,
			"email and a password of at least 12 characters are required")
		return
	}
	writeJSON(w, http.StatusCreated, adminJSON(created))
}

// tenantAPI replaces one user's tenant assignment (AC-GEN-202): the only
// way an admin sets which tenant's data a person reaches.
func (a *adminServer) tenantAPI(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.resolve(w, r); !ok {
		return
	}
	var body struct {
		Tenant string `json:"tenant"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	slug, err := a.tenantChoice(body.Tenant)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	updated, err := a.store.setTenant(r.PathValue("id"), slug)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, "no such user")
		return
	}
	writeJSON(w, http.StatusOK, adminJSON(updated))
}

// rolesAPI replaces one user's roles.
func (a *adminServer) rolesAPI(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.resolve(w, r)
	if !ok {
		return
	}
	var body struct {
		Roles []string `json:"roles"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	roles, err := parseRoles(body.Roles)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	updated, err := applyRoles(a.store, actor.account(), r.PathValue("id"),
		roles)
	switch {
	case errors.Is(err, errLockout):
		writeJSONError(w, http.StatusBadRequest, errLockout.Error())
		return
	case err != nil:
		writeJSONError(w, http.StatusNotFound, "no such user")
		return
	}
	writeJSON(w, http.StatusOK, adminJSON(updated))
}

// passwordAPI resets one user's password (AC-GEN-154). A reset of another user
// always ends that user's sessions; `revoke_sessions` applies to the caller's
// own row only and defaults to false. The response carries the user's id and
// email only — never the password.
func (a *adminServer) passwordAPI(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.resolve(w, r)
	if !ok {
		return
	}
	var body struct {
		Password       string `json:"password"`
		RevokeSessions bool   `json:"revoke_sessions"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	updated, err := applyPassword(a.store, actor.account(), r.PathValue("id"),
		body.Password, body.RevokeSessions)
	switch {
	case errors.Is(err, errBadInput):
		writeJSONError(w, http.StatusBadRequest,
			"password must be at least 12 characters")
		return
	case err != nil:
		writeJSONError(w, http.StatusNotFound, "no such user")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": updated.ID, "email": updated.Email,
	})
}
