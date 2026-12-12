// In-app role administration (PRD 11): a deployment with no shell (Dokploy)
// still needs one way to create users and assign roles. One admin-only
// surface, three faces — the /admin page, the /api/admin JSON API and the MCP
// tool — and one write path per noun, applyRoles and applyPassword. Every
// write is a server-side app.Save, so the users collection rules that forbid a
// REST role write (identity_guard.go) stay exactly as they are.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/pocketbase/pocketbase/core"
)

const (
	// minPasswordLen is the initial-password rule for a created user.
	minPasswordLen = 12
	// subjectUsers names user administration in a deny envelope.
	subjectUsers = "users"
	// actionManage is user administration's action name; app actions stay
	// view and act.
	actionManage = "manage"
)

var (
	errConflict = errors.New("email already exists")
	errBadInput = errors.New("invalid input")
	errLockout  = errors.New("refusing to remove admin from yourself")
)

// adminServer holds what every face needs: the store for the write and the
// authenticator for the JSON API's bearer-or-cookie identity.
type adminServer struct {
	store *identityStore
	auth  *authenticator
	data  *dataPlane
}

func newAdminServer(store *identityStore, auth *authenticator,
	data *dataPlane) *adminServer {

	return &adminServer{store: store, auth: auth, data: data}
}

// register attaches every route. The page, the forms and the JSON API never
// share a method plus shape, so the mux patterns stay distinct.
func (a *adminServer) register(se *core.ServeEvent) {
	se.Router.GET("/admin", serve(a.page))
	se.Router.POST("/admin/users", serve(a.createForm))
	se.Router.POST("/admin/users/{id}/roles", serve(a.rolesForm))
	se.Router.GET("/api/admin/users", serve(a.listAPI))
	se.Router.POST("/api/admin/users", serve(a.createAPI))
	se.Router.PUT("/api/admin/users/{id}/roles", serve(a.rolesAPI))
	se.Router.POST("/admin/users/{id}/tenant", serve(a.tenantForm))
	se.Router.PUT("/api/admin/users/{id}/tenant", serve(a.tenantAPI))
	se.Router.POST("/admin/users/{id}/password", serve(a.passwordForm))
	se.Router.PUT("/api/admin/users/{id}/password", serve(a.passwordAPI))
}

// adminOnly reports whether a principal may administer users: a real user
// holding the admin role. The static service principal never qualifies — it
// is a deployment credential, and newAuthenticator refuses to make it admin.
func adminOnly(p *principal) bool {
	return p != nil && p.kind == kindUser && p.account().has(roleAdmin)
}

// parseRoles maps submitted values to the role vocabulary. A value outside
// viewer/operator/admin is refused, duplicates collapse, and the result is in
// rank order so a form round-trip is stable.
func parseRoles(raw []string) ([]Role, error) {
	seen := make(map[Role]bool, len(raw))
	for _, value := range raw {
		role := Role(strings.TrimSpace(value))
		if _, ok := roleRank[role]; !ok {
			return nil, fmt.Errorf("%q is not a role (viewer, operator, admin)",
				value)
		}
		seen[role] = true
	}
	out := make([]Role, 0, len(seen))
	for _, role := range []Role{roleViewer, roleOperator, roleAdmin} {
		if seen[role] {
			out = append(out, role)
		}
	}
	return out, nil
}

// hasRole reports exact membership, unlike has() which honours the rank.
func hasRole(roles []Role, want Role) bool {
	for _, held := range roles {
		if held == want {
			return true
		}
	}
	return false
}

// applyRoles is the one role-write path. It refuses an unknown target and a
// self-demotion, which would leave the deployment with no administrator.
func applyRoles(store *identityStore, actor *user, id string,
	roles []Role) (*user, error) {
	if actor == nil || id == "" {
		return nil, errNotFound
	}
	if id == actor.ID && !hasRole(roles, roleAdmin) {
		return nil, errLockout
	}
	return store.setRoles(id, roles)
}

// applyPassword is the one password-write path. It takes the same id/actor
// rules as applyRoles but no self guard: an admin resetting its own password
// is the recovery path for a lost one on a host with no shell.
//
// One rule governs sessions: you keep the session you are using, and anyone
// else whose password you reset is signed out. A reset of another user always
// rotates that user's token key, so revokeSelf counts only for the actor's
// own row. The log line names actor, target and whether sessions ended, never
// the value.
func applyPassword(store *identityStore, actor *user, id string,
	password string, revokeSelf bool) (*user, error) {

	if actor == nil || id == "" {
		return nil, errNotFound
	}
	target, err := store.userByID(id)
	if err != nil {
		return nil, errNotFound
	}
	keepSession := id == actor.ID && !revokeSelf
	if err := store.setPassword(id, password, keepSession); err != nil {
		return nil, err
	}
	log.Printf("identity: admin %s set password for %s (sessions revoked: %t)",
		actor.Email, target.Email, !keepSession)
	return target, nil
}

// --- store ---------------------------------------------------------------

// allUsers lists every user in email order.
func (s *identityStore) allUsers() ([]*user, error) {
	records, err := s.app.FindAllRecords(usersCollection)
	if err != nil {
		return nil, err
	}
	out := make([]*user, 0, len(records))
	for _, record := range records {
		out = append(out, userFromRecord(record))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Email < out[j].Email })
	return out, nil
}

// setRoles replaces the roles of one existing user.
func (s *identityStore) setRoles(id string, roles []Role) (*user, error) {
	record, err := s.app.FindRecordById(usersCollection, id)
	if err != nil {
		return nil, errNotFound
	}
	record.Set(rolesField, roleStrings(roles))
	if err := s.app.Save(record); err != nil {
		return nil, err
	}
	return userFromRecord(record), nil
}

// setPassword replaces one existing user's password, server-side.
// PocketBase's Record.SetPassword rotates the auth token key, which ends every
// PocketBase auth token that user holds — browser cookie sessions and bearer
// calls to /mcp alike. That is the default here, because a reset must be able
// to sign out a stolen session. keepSession writes the key back in a second
// Save, so the caller's own session survives its password change; OAuth tokens
// in oauth_tokens and Slack identity links are independent of the key and
// outlive either choice.
func (s *identityStore) setPassword(id, password string, keepSession bool) error {
	if id == "" || len(password) < minPasswordLen {
		return errBadInput
	}
	record, err := s.app.FindRecordById(usersCollection, id)
	if err != nil {
		return errNotFound
	}
	tokenKey := record.TokenKey()
	record.SetPassword(password)
	if err := s.app.Save(record); err != nil {
		return err
	}
	if !keepSession {
		return nil
	}
	record.Set(core.FieldNameTokenKey, tokenKey)
	return s.app.Save(record)
}

// tenantChoice validates an assignment: empty clears it, anything else must
// be a configured slug. A typo never becomes a tenant that resolves to
// nothing.
func (a *adminServer) tenantChoice(raw string) (string, error) {
	slug := strings.TrimSpace(raw)
	if !a.data.acceptsTenant(slug) {
		return "", fmt.Errorf("%q is not a configured tenant", slug)
	}
	return slug, nil
}

// setTenant replaces one user's tenant assignment; empty clears it.
func (s *identityStore) setTenant(id, tenant string) (*user, error) {
	record, err := s.app.FindRecordById(usersCollection, id)
	if err != nil {
		return nil, errNotFound
	}
	record.Set(tenantField, tenant)
	if err := s.app.Save(record); err != nil {
		return nil, err
	}
	return userFromRecord(record), nil
}

// createManagedUser creates a verified user with roles. It refuses a short
// password and an email that already exists, and writes through the same
// createUser the bootstrap seed uses.
func (s *identityStore) createManagedUser(email, password string,
	roles []Role) (*user, error) {

	email = strings.TrimSpace(email)
	if email == "" || len(password) < minPasswordLen {
		return nil, errBadInput
	}
	if _, err := s.app.FindAuthRecordByEmail(usersCollection, email); err == nil {
		return nil, errConflict
	}
	return s.createUser(email, password, roles)
}

// --- the page -----------------------------------------------------------

// view renders one table row per user; each row is its own form so a save
// changes one person.
func (a *adminServer) view(w http.ResponseWriter, r *http.Request,
	users []*user, actor *user) adminData {

	rows := make([]adminRow, 0, len(users))
	for _, u := range users {
		boxes := make([]roleBox, 0, len(roleValues()))
		for _, raw := range roleValues() {
			boxes = append(boxes, roleBox{
				Role: raw, Checked: hasRole(u.Roles, Role(raw)),
			})
		}
		rows = append(rows, adminRow{
			ID:     u.ID,
			Email:  u.Email,
			Roles:  strings.Join(roleStrings(u.Roles), ", "),
			Boxes:  boxes,
			Self:   u.ID == actor.ID,
			Tenant: u.Tenant,
		})
	}
	return adminData{
		CSRF:      ensureCSRF(w, r),
		Users:     rows,
		RoleNames: roleValues(),
		Tenants:   a.data.tenantSlugs(),
	}
}

// page is the console: the user list and the create form.
func (a *adminServer) page(w http.ResponseWriter, r *http.Request) {
	actor, ok := sessionUser(a.store, r)
	if !ok {
		http.Redirect(w, r, "/login?next="+url.QueryEscape("/admin"),
			http.StatusSeeOther)
		return
	}
	if !actor.has(roleAdmin) {
		renderMessage(w, http.StatusForbidden, "Not authorized",
			"The user console needs the admin role.")
		return
	}
	users, err := a.store.allUsers()
	if err != nil {
		renderMessage(w, http.StatusInternalServerError, "Console failed",
			"Could not read the user list.")
		return
	}
	renderPage(w, http.StatusOK, adminTemplate, a.view(w, r, users, actor))
}

// formActor applies the two guards every form POST needs — the CSRF token,
// then an admin session — and answers the request itself on refusal.
func (a *adminServer) formActor(w http.ResponseWriter,
	r *http.Request) (*user, bool) {

	if err := r.ParseForm(); err != nil {
		renderMessage(w, http.StatusBadRequest, "Bad request",
			"Invalid form body.")
		return nil, false
	}
	if !csrfOK(r, r.PostForm.Get("csrf")) {
		renderMessage(w, http.StatusBadRequest, "Bad request",
			"CSRF token missing or invalid.")
		return nil, false
	}
	actor, ok := sessionUser(a.store, r)
	if !ok {
		http.Redirect(w, r, "/login?next="+url.QueryEscape("/admin"),
			http.StatusSeeOther)
		return nil, false
	}
	if !actor.has(roleAdmin) {
		renderMessage(w, http.StatusForbidden, "Not authorized",
			"The user console needs the admin role.")
		return nil, false
	}
	return actor, true
}

// createForm creates a user from the console and returns to the list.
func (a *adminServer) createForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.formActor(w, r); !ok {
		return
	}
	roles, err := parseRoles(r.PostForm["roles"])
	if err != nil {
		renderMessage(w, http.StatusBadRequest, "Invalid roles", err.Error())
		return
	}
	_, err = a.store.createManagedUser(r.PostForm.Get("email"),
		r.PostForm.Get("password"), roles)
	switch {
	case errors.Is(err, errConflict):
		renderMessage(w, http.StatusConflict, "Email already exists",
			"That email already has an account. Set its roles instead.")
		return
	case err != nil:
		renderMessage(w, http.StatusBadRequest, "Cannot create user",
			"An email and an initial password of at least 12 characters are "+
				"required.")
		return
	}
	http.Redirect(w, r, "/admin", http.StatusSeeOther)
}

// rolesForm saves one row's checkboxes.
func (a *adminServer) rolesForm(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.formActor(w, r)
	if !ok {
		return
	}
	roles, err := parseRoles(r.PostForm["roles"])
	if err != nil {
		renderMessage(w, http.StatusBadRequest, "Invalid roles", err.Error())
		return
	}
	_, err = applyRoles(a.store, actor, r.PathValue("id"), roles)
	switch {
	case errors.Is(err, errLockout):
		renderMessage(w, http.StatusBadRequest, "Cannot remove your own admin",
			"Every deployment needs one administrator. Ask another admin to "+
				"change your roles.")
		return
	case err != nil:
		renderMessage(w, http.StatusNotFound, "No such user",
			"That user does not exist.")
		return
	}
	http.Redirect(w, r, "/admin", http.StatusSeeOther)
}

// passwordForm resets one row's password. The two fields must match; a short
// password is the store's errBadInput. Only the actor's own row renders the
// sign-out checkbox, and only for that row is the flag read. Success returns
// to the list so the page never carries the value back.
func (a *adminServer) passwordForm(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.formActor(w, r)
	if !ok {
		return
	}
	password := r.PostForm.Get("password")
	if password != r.PostForm.Get("confirm") {
		renderMessage(w, http.StatusBadRequest, "Passwords do not match",
			"Enter the same new password in both fields.")
		return
	}
	revoke := r.PostForm.Get("revoke_sessions") != ""
	_, err := applyPassword(a.store, actor, r.PathValue("id"), password, revoke)
	switch {
	case errors.Is(err, errBadInput):
		renderMessage(w, http.StatusBadRequest, "Password too short",
			"The new password must be at least 12 characters.")
		return
	case err != nil:
		renderMessage(w, http.StatusNotFound, "No such user",
			"That user does not exist.")
		return
	}
	http.Redirect(w, r, "/admin", http.StatusSeeOther)
}

// tenantForm saves one row's tenant select. The value must be a configured
// slug or empty; the store write is this server's own app.Save, which is how
// a non-superuser REST write is refused while the console still works.
func (a *adminServer) tenantForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.formActor(w, r); !ok {
		return
	}
	slug, err := a.tenantChoice(r.PostForm.Get("tenant"))
	if err != nil {
		renderMessage(w, http.StatusBadRequest, "Invalid tenant", err.Error())
		return
	}
	if _, err := a.store.setTenant(r.PathValue("id"), slug); err != nil {
		renderMessage(w, http.StatusNotFound, "No such user",
			"That user does not exist.")
		return
	}
	http.Redirect(w, r, "/admin", http.StatusSeeOther)
}

// --- the JSON API -------------------------------------------------------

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
