// The two server-side halves of the htmx patterns this repo adopts (PRD 16,
// grounded in kb/raw/htmx-patterns.md). Both reuse admin.go's authorisation
// — guard for a read, formActor for the write that already existed — and
// differ from the plain page only in what they render.
package main

import (
	"net/http"
	"strings"
)

// hxRequest reports whether this request came from the fragment script. The
// header is htmx's own, so swapping the real library in later changes
// nothing on this side.
func hxRequest(r *http.Request) bool {
	return r.Header.Get("HX-Request") == "true"
}

// filterUsers keeps the rows whose email, roles or tenant contain the
// query, case insensitively. An empty query keeps every row.
func filterUsers(users []*user, query string) []*user {
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		return users
	}
	out := make([]*user, 0, len(users))
	for _, u := range users {
		haystack := strings.ToLower(u.Email + " " + u.Tenant + " " +
			strings.Join(roleStrings(u.Roles), " "))
		if strings.Contains(haystack, needle) {
			out = append(out, u)
		}
	}
	return out
}

// search is Active Search (kb/raw/htmx-patterns.md, the upstream
// examples/active-search page): one handler, two render paths. A fragment
// request gets the table body alone; a plain GET gets the whole console,
// filtered, so the search box also works with JavaScript disabled.
func (a *adminServer) search(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.guard(w, r)
	if !ok {
		return
	}
	query := r.URL.Query().Get("q")
	users, err := a.store.allUsers()
	if err != nil {
		renderMessage(w, http.StatusInternalServerError, "Console failed",
			"Could not read the user list.")
		return
	}
	data := a.view(w, r, filterUsers(users, query), actor)
	data.Query = strings.TrimSpace(query)
	if hxRequest(r) {
		renderNamed(w, http.StatusOK, adminTemplate, "adminRows", data)
		return
	}
	renderPage(w, http.StatusOK, adminTemplate, data)
}

// rolesEdit is Click To Edit (kb/raw/htmx-patterns.md, the upstream
// examples/click-to-edit page): one row's roles become a form. A fragment
// request gets just the form; following the link with no script running
// gets the form on its own page, so the pattern still degrades.
func (a *adminServer) rolesEdit(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.guard(w, r); !ok {
		return
	}
	target, err := a.store.userByID(r.PathValue("id"))
	if err != nil {
		renderMessage(w, http.StatusNotFound, "No such user",
			"That user does not exist.")
		return
	}
	data := a.editView(w, r, target)
	if hxRequest(r) {
		renderNamed(w, http.StatusOK, adminTemplate, "adminEdit", data)
		return
	}
	renderLayout(w, http.StatusOK, pageData{
		Title:   "Edit roles",
		Nav:     "admin",
		Content: markup(adminTemplate, "adminEditPage", data),
	})
}

// renderRow answers a fragment save with the row's read-only roles, which
// is the shape the inline form replaced.
func (a *adminServer) renderRow(w http.ResponseWriter, updated *user,
	actor *user) {

	renderNamed(w, http.StatusOK, adminTemplate, "adminRead",
		a.rowFor(updated, actor))
}
