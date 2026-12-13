// Unit coverage for the two htmx-inspired patterns (PRD 16,
// AC-HTM-002..006): the fragment and full-page shapes of active search, the
// admin gate in front of both, the inline role edit round-trip, and the CSRF
// check a fragment request still carries.
package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// harnessPassword is long enough for the store's 12-character rule.
const harnessPassword = "harness-password-1"

// harnessCSRF is the double-submit token every harness request carries; a
// test that wants a refusal sends a different one.
const harnessCSRF = "harness-csrf-0123456789abcdef0123"

// adminHarness is one console with three subjects: an admin session, a
// viewer session and the store behind both.
type adminHarness struct {
	server *adminServer
	store  *identityStore
	admin  *user
	viewer *user
	adminC *http.Cookie
	viewC  *http.Cookie
}

func newAdminHarness(t *testing.T) *adminHarness {
	t.Helper()
	store, _ := testIdentity(t)
	plane, err := newDataPlane(store.app, nil)
	if err != nil {
		t.Fatalf("data plane: %v", err)
	}
	h := &adminHarness{server: newAdminServer(store, nil, plane), store: store}
	h.admin = h.mkUser(t, "admin-live@example.test", roleAdmin)
	h.viewer = h.mkUser(t, "viewer-live@example.test", roleViewer)
	h.adminC = h.mint(t, h.admin)
	h.viewC = h.mint(t, h.viewer)
	return h
}

func (h *adminHarness) mkUser(t *testing.T, email string, role Role) *user {
	t.Helper()
	created, err := h.store.createUser(email, harnessPassword, []Role{role})
	if err != nil {
		t.Fatalf("create %s: %v", email, err)
	}
	return created
}

// mint is a real PocketBase auth token, so the session path under test is
// the one the browser uses.
func (h *adminHarness) mint(t *testing.T, u *user) *http.Cookie {
	t.Helper()
	record, err := h.store.app.FindRecordById(usersCollection, u.ID)
	if err != nil {
		t.Fatalf("load %s: %v", u.ID, err)
	}
	token, err := record.NewAuthToken()
	if err != nil {
		t.Fatalf("mint %s: %v", u.ID, err)
	}
	return &http.Cookie{Name: sessionCookie, Value: token}
}

// get builds one GET: the session cookie, and the fragment header when the
// call is a fragment request. The CSRF cookie rides along as a browser's
// would, so a form post can double-submit it.
func (h *adminHarness) get(t *testing.T, target string, cookie *http.Cookie,
	hx bool) *http.Request {

	t.Helper()
	request := httptest.NewRequest(http.MethodGet, target, nil)
	if cookie != nil {
		request.AddCookie(cookie)
	}
	request.AddCookie(&http.Cookie{Name: csrfCookie, Value: harnessCSRF})
	if hx {
		request.Header.Set("HX-Request", "true")
	}
	return request
}

// post is the same for a form body.
func (h *adminHarness) post(t *testing.T, target, body string,
	cookie *http.Cookie, hx bool) *http.Request {

	t.Helper()
	request := httptest.NewRequest(http.MethodPost, target,
		strings.NewReader(body))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if cookie != nil {
		request.AddCookie(cookie)
	}
	request.AddCookie(&http.Cookie{Name: csrfCookie, Value: harnessCSRF})
	if hx {
		request.Header.Set("HX-Request", "true")
	}
	return request
}

func call(handle http.HandlerFunc,
	request *http.Request) *httptest.ResponseRecorder {

	recorder := httptest.NewRecorder()
	handle(recorder, request)
	return recorder
}

// isFragment rejects a whole document: a fragment response must not carry
// the frame, or the script would nest a page inside a table body.
func isFragment(t *testing.T, body string) {
	t.Helper()
	for _, chrome := range []string{"<!doctype html>", "<html", "</html>",
		`href="/theme.css"`} {
		if strings.Contains(body, chrome) {
			t.Fatalf("fragment carries page chrome %q", chrome)
		}
	}
}

// AC-HTM-002: an HX-Request search answers with the table body only, and
// only the rows that match.
func TestSearchFragment(t *testing.T) {
	h := newAdminHarness(t)
	request := h.get(t, "/admin/users?q=viewer", h.adminC, true)
	recorder := call(h.server.search, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("fragment search -> %d %s", recorder.Code,
			recorder.Body.String())
	}
	body := recorder.Body.String()
	isFragment(t, body)
	if !strings.Contains(body, h.viewer.Email) {
		t.Fatalf("fragment omits the matching row: %q", body)
	}
	if strings.Contains(body, h.admin.Email) {
		t.Fatalf("fragment carries the filtered-out row: %q", body)
	}
	if !strings.Contains(body, "<tr>") {
		t.Fatalf("fragment is not a row set: %q", body)
	}
}

// AC-HTM-003: the same query without the header is the whole console,
// filtered — the no-script path.
func TestSearchFullPage(t *testing.T) {
	h := newAdminHarness(t)
	request := h.get(t, "/admin/users?q=viewer", h.adminC, false)
	recorder := call(h.server.search, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("full search -> %d", recorder.Code)
	}
	body := recorder.Body.String()
	for _, want := range []string{"<!doctype html>", `href="/theme.css"`,
		"</html>", h.viewer.Email, `value="viewer"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("full page lacks %q", want)
		}
	}
	if strings.Contains(body, h.admin.Email) {
		t.Fatal("full page carries the filtered-out row")
	}
}

// AC-HTM-004: search is admin-gated. A viewer gets a refusal, an anonymous
// browser gets the sign-in redirect — neither gets rows.
func TestSearchRequiresAdmin(t *testing.T) {
	h := newAdminHarness(t)
	viewer := call(h.server.search,
		h.get(t, "/admin/users?q=", h.viewC, true))
	if viewer.Code != http.StatusForbidden {
		t.Fatalf("viewer search -> %d, want 403", viewer.Code)
	}
	if strings.Contains(viewer.Body.String(), h.admin.Email) {
		t.Fatal("refused viewer still received rows")
	}
	anonymous := call(h.server.search,
		h.get(t, "/admin/users?q=", nil, true))
	if anonymous.Code != http.StatusSeeOther {
		t.Fatalf("anonymous search -> %d, want 303", anonymous.Code)
	}
	if got := anonymous.Header().Get("Location"); !strings.HasPrefix(got,
		"/login") {
		t.Fatalf("anonymous search redirect -> %q", got)
	}
}

// AC-HTM-005: the inline form round-trips. The edit fragment is a form, the
// save answers with the read-only row, and the store holds the new roles.
func TestInlineRoleEdit(t *testing.T) {
	h := newAdminHarness(t)
	target := "/admin/users/" + h.viewer.ID + "/roles/edit"
	request := h.get(t, target, h.adminC, true)
	request.SetPathValue("id", h.viewer.ID)
	recorder := call(h.server.rolesEdit, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("edit fragment -> %d %s", recorder.Code,
			recorder.Body.String())
	}
	form := recorder.Body.String()
	isFragment(t, form)
	for _, want := range []string{`name="roles"`, `name="csrf"`,
		"data-live-form", "/admin/users/" + h.viewer.ID + "/roles"} {
		if !strings.Contains(form, want) {
			t.Fatalf("edit fragment lacks %q: %q", want, form)
		}
	}

	// The no-script path is the same form on its own page, so a browser
	// without the fragment script can still edit roles.
	plain := h.get(t, target, h.adminC, false)
	plain.SetPathValue("id", h.viewer.ID)
	paged := call(h.server.rolesEdit, plain)
	if paged.Code != http.StatusOK {
		t.Fatalf("edit page -> %d", paged.Code)
	}
	page := paged.Body.String()
	if !strings.Contains(page, "<!doctype html>") ||
		!strings.Contains(page, "data-live-form") {
		t.Fatal("the no-script edit path is not a page carrying the form")
	}

	save := h.post(t, "/admin/users/"+h.viewer.ID+"/roles",
		"csrf="+harnessCSRF+"&roles=operator", h.adminC, true)
	save.SetPathValue("id", h.viewer.ID)
	saved := call(h.server.rolesForm, save)
	if saved.Code != http.StatusOK {
		t.Fatalf("inline save -> %d %s", saved.Code, saved.Body.String())
	}
	body := saved.Body.String()
	isFragment(t, body)
	if !strings.Contains(body, "operator") ||
		!strings.Contains(body, "data-live-edit") {
		t.Fatalf("save did not return the read-only row: %q", body)
	}
	stored, err := h.store.userByID(h.viewer.ID)
	if err != nil {
		t.Fatalf("reload target: %v", err)
	}
	if !hasRole(stored.Roles, roleOperator) {
		t.Fatalf("stored roles = %v, want operator", stored.Roles)
	}
}

// AC-HTM-006: a fragment post carries the CSRF check. A wrong token is
// refused and nothing is written; the header alone is not authorisation.
func TestFragmentCSRF(t *testing.T) {
	h := newAdminHarness(t)
	save := h.post(t, "/admin/users/"+h.viewer.ID+"/roles",
		"csrf=not-the-cookie&roles=admin", h.adminC, true)
	save.SetPathValue("id", h.viewer.ID)
	recorder := call(h.server.rolesForm, save)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("bad CSRF fragment -> %d, want 400", recorder.Code)
	}
	stored, err := h.store.userByID(h.viewer.ID)
	if err != nil {
		t.Fatalf("reload target: %v", err)
	}
	if hasRole(stored.Roles, roleAdmin) {
		t.Fatal("a refused fragment still wrote the role change")
	}
}
