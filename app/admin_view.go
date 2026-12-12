// The admin console's view layer: the data one row needs, the page section
// and the two fragments the htmx-inspired patterns swap in. It lives apart
// from admin.go so neither file approaches the per-file size cap.
package main

import (
	"html/template"
	"net/http"
	"strings"
)

// roleBox is one checkbox: a role name and whether the user holds it.
type roleBox struct {
	Role    string
	Checked bool
}

// adminRow is one user in the console, with its roles checkbox set, its
// own password form — which offers the sign-out checkbox on the actor's own
// row only — and, in remote data mode, its tenant select.
type adminRow struct {
	ID     string
	Email  string
	Roles  string
	Boxes  []roleBox
	Self   bool
	Tenant string
}

// adminData is the console page: every row, the create form's role
// vocabulary, and the query the search box is currently showing.
type adminData struct {
	CSRF      string
	Users     []adminRow
	RoleNames []string
	Query     string
	// Tenants is empty in embedded mode, which is what hides the column.
	Tenants []string
}

// adminEditData fills the inline roles form (the Click To Edit pattern).
type adminEditData struct {
	ID    string
	Email string
	CSRF  string
	Boxes []roleBox
}

// chrome marks the console as the admin nav destination.
func (adminData) chrome() (string, string) { return "Users", "admin" }

// rowFor builds one row's view data. A nil actor means the row is being
// rendered outside a page (a fragment), where no row is "you".
func (a *adminServer) rowFor(u *user, actor *user) adminRow {
	boxes := make([]roleBox, 0, len(roleValues()))
	for _, raw := range roleValues() {
		boxes = append(boxes, roleBox{
			Role: raw, Checked: hasRole(u.Roles, Role(raw)),
		})
	}
	return adminRow{
		ID:     u.ID,
		Email:  u.Email,
		Roles:  strings.Join(roleStrings(u.Roles), ", "),
		Boxes:  boxes,
		Self:   actor != nil && u.ID == actor.ID,
		Tenant: u.Tenant,
	}
}

// view renders one table row per user; each row is its own form so a save
// changes one person.
func (a *adminServer) view(w http.ResponseWriter, r *http.Request,
	users []*user, actor *user) adminData {

	rows := make([]adminRow, 0, len(users))
	for _, u := range users {
		rows = append(rows, a.rowFor(u, actor))
	}
	return adminData{
		CSRF:      ensureCSRF(w, r),
		Users:     rows,
		RoleNames: roleValues(),
		Tenants:   a.data.tenantSlugs(),
	}
}

// editView is the inline form's data: the same boxes the page carries, plus
// the double-submit token the POST will send back.
func (a *adminServer) editView(w http.ResponseWriter, r *http.Request,
	target *user) adminEditData {

	row := a.rowFor(target, nil)
	return adminEditData{ID: row.ID, Email: row.Email,
		CSRF: ensureCSRF(w, r), Boxes: row.Boxes}
}

// adminPage is the console section the layout wraps.
const adminPage = `<h1>Users</h1>
<form class="search" method="get" action="/admin/users" role="search">
<input type="search" name="q" value="{{.Query}}" placeholder="Search users"
 aria-label="Search users" autocomplete="off"
 data-live-search data-live-target="admin-rows">
<noscript><button type="submit" class="quiet">Search</button></noscript>
</form>
<p><small>{{len .Users}} shown</small></p>
<table>
<thead><tr><th>User</th><th>Roles</th><th>Password</th>
{{if .Tenants}}<th>Tenant</th>{{end}}</tr></thead>
<tbody id="admin-rows">{{template "adminRows" .}}</tbody>
</table>
<h2>Create user</h2>
<form method="post" action="/admin/users">
<input type="hidden" name="csrf" value="{{.CSRF}}">
<label>Email <input type="email" name="email" required autocomplete="off">
</label>
<label>Initial password (12+ characters)
 <input type="password" name="password" required minlength="12"
 autocomplete="new-password"></label>
{{range .RoleNames}}<label class="box"><input type="checkbox" name="roles"
 value="{{.}}"> {{.}}</label>{{end}}
<button type="submit">Create user</button>
</form>`

// adminRows is the table body: the innerHTML the active-search pattern
// swaps, and the same markup the full page renders.
const adminRows = `{{define "adminRows"}}{{range .Users}}{{$row := .}}<tr>
<td>{{$row.Email}}{{if $row.Self}} (you){{end}}
{{if $.Tenants}}<br><small>tenant: {{$row.Tenant}}</small>{{end}}</td>
<td>{{template "adminRead" $row}}</td>
<td><form method="post" action="/admin/users/{{$row.ID}}/password">
<input type="hidden" name="csrf" value="{{$.CSRF}}">
<label>New password <input type="password" name="password" required
 minlength="12" autocomplete="new-password"></label>
<label>Confirm <input type="password" name="confirm" required
 minlength="12" autocomplete="new-password"></label>
{{if $row.Self}}<label><input type="checkbox" name="revoke_sessions"
 value="1"> Sign out all my sessions (including this one)</label>
{{else}}<small>Signs this user out everywhere.</small>{{end}}
<button type="submit">Set password</button>
</form></td>
{{if $.Tenants}}<td><form method="post"
 action="/admin/users/{{$row.ID}}/tenant">
<input type="hidden" name="csrf" value="{{$.CSRF}}">
<select name="tenant">
<option value="">none</option>
{{range $.Tenants}}<option value="{{.}}"
{{if eq . $row.Tenant}} selected{{end}}>{{.}}</option>{{end}}
</select>
<button type="submit">Save tenant</button>
</form></td>{{end}}
</tr>
{{end}}{{end}}`

// adminRead is a row's roles as text plus the link that opens the inline
// form. It is both what the page shows and what the save swaps back in, and
// it is itself the click-to-edit target: the whole cell becomes the form, so
// the swap replaces one element instead of nesting inside one.
const adminRead = `{{define "adminRead"}}<a class="roles"` +
	` href="/admin/users/{{.ID}}/roles/edit" data-live-edit>` +
	`<small>{{if .Roles}}{{.Roles}}{{else}}no roles{{end}}</small><br>Edit` +
	`</a>{{end}}`

// adminEdit is the inline roles form: the Click To Edit fragment, and the
// form the click-to-edit script posts back.
const adminEdit = `{{define "adminEdit"}}<form method="post" class="inline"
 action="/admin/users/{{.ID}}/roles" data-live-form>
<input type="hidden" name="csrf" value="{{.CSRF}}">
{{range .Boxes}}<label class="box"><input type="checkbox" name="roles"
 value="{{.Role}}"{{if .Checked}} checked{{end}}> {{.Role}}</label>{{end}}
<button type="submit">Save roles</button>
<a href="/admin" class="quiet">Cancel</a>
</form>{{end}}`

// adminEditPage is the inline form with a heading, for the no-script path:
// following the link without the fragment script lands here.
const adminEditPage = `{{define "adminEditPage"}}<h1>Edit roles</h1>
<p><small>{{.Email}}</small></p>
{{template "adminEdit" .}}{{end}}`

// adminTemplate is the page plus the fragments, in one tree so the page can
// include them and a fragment request can render one by name.
var adminTemplate = template.Must(template.New("admin").
	Parse(adminPage + adminRows + adminRead + adminEdit + adminEditPage))
