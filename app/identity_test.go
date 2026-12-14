package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/tests"
)

// Unit coverage for the decision and the binding store (PRD 08,
// AC-GEN-036..039), against the real PocketBase collections.

// AC-GEN-036: the whole authorize matrix, fail closed. The rows come from the
// catalogue loaded once at boot, so this is the table the cache must return.
func TestAuthorizeMatrix(t *testing.T) {
	t.Log("AC-GEN-036: authorize allows/denies every case, fail closed")
	store, _ := testIdentity(t)
	viewer := &user{ID: "viewer", Roles: []Role{roleViewer}}
	operator := &user{ID: "operator", Roles: []Role{roleOperator}}
	admin := &user{ID: "admin", Roles: []Role{roleAdmin}}
	noRoles := &user{ID: "none"}

	cases := []struct {
		name     string
		account  *user
		app      string
		action   string
		allow    bool
		required Role
	}{
		// viewer/operator/admin x view/act for the two gated cards.
		{"viewer views counter", viewer, appCounter, actionView, true, roleViewer},
		{"viewer acts on counter", viewer, appCounter, actionAct, false, roleOperator},
		{"operator views counter", operator, appCounter, actionView, true, roleViewer},
		{"operator acts counter", operator, appCounter, actionAct, true, roleOperator},
		{"admin views counter", admin, appCounter, actionView, true, roleViewer},
		{"admin acts on counter", admin, appCounter, actionAct, true, roleOperator},
		{"viewer views mindlink", viewer, appMindlink, actionView, true, roleViewer},
		{"viewer acts mindlink", viewer, appMindlink, actionAct, false, roleOperator},
		{"operator views mindlink", operator, appMindlink, actionView, true, roleViewer},
		{"operator acts mindlink", operator, appMindlink, actionAct, true, roleOperator},
		{"admin acts on mindlink", admin, appMindlink, actionAct, true, roleOperator},
		// The admin-only app answers to admin alone, for both actions.
		{"admin views ops", admin, appOps, actionView, true, roleAdmin},
		{"admin acts on ops", admin, appOps, actionAct, true, roleAdmin},
		{"operator views ops", operator, appOps, actionView, false, roleAdmin},
		{"operator acts on ops", operator, appOps, actionAct, false, roleAdmin},
		{"viewer views ops", viewer, appOps, actionView, false, roleAdmin},
		{"viewer acts on ops", viewer, appOps, actionAct, false, roleAdmin},
		// Fail closed: nothing cached, nothing known, nothing held.
		{"unknown app", admin, "nope", actionView, false, ""},
		{"unknown action", admin, appCounter, "delete", false, ""},
		{"user with no role", noRoles, appCounter, actionView, false, roleViewer},
		{"nil user", nil, appCounter, actionView, false, ""},
	}
	for _, tc := range cases {
		allow, required := store.authorize(tc.account, tc.app, tc.action)
		if allow != tc.allow {
			t.Errorf("%s: allow = %v, want %v", tc.name, allow, tc.allow)
		}
		if required != tc.required {
			t.Errorf("%s: required = %q, want %q",
				tc.name, required, tc.required)
		}
	}

	// The catalogue booted with exactly the seeded slugs, so the matrix above
	// ran against real rows rather than an empty map.
	for _, slug := range []string{appCounter, appMindlink, appOps} {
		if _, ok := store.catalogue[slug]; !ok {
			t.Errorf("%s is missing from the boot catalogue", slug)
		}
	}
	// A store with no app at all still decides, which is the query the cache
	// removes: a lookup here would panic on the nil core.App.
	cached := &identityStore{catalogue: store.catalogue}
	if allow, required := cached.authorize(operator, appCounter, actionAct); !allow ||
		required != roleOperator {
		t.Fatalf("catalogue-only store: %v %q", allow, required)
	}
}

// AC-GEN-036: the catalogue is cached, but roles are not — a role change made
// after boot through the console's write path is honoured on the next call.
func TestAuthorizeRolesStayLive(t *testing.T) {
	t.Log("AC-GEN-036: cached catalogue, live roles")
	store, _ := testIdentity(t)
	account, err := store.createUser("live@example.test", "password123",
		[]Role{roleViewer})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	if allow, required := store.authorize(account, appCounter, actionAct); allow ||
		required != roleOperator {
		t.Fatalf("viewer act on counter = %v %q", allow, required)
	}

	promoted, err := store.setRoles(account.ID, []Role{roleOperator})
	if err != nil {
		t.Fatalf("set roles: %v", err)
	}
	if allow, required := store.authorize(promoted, appCounter, actionAct); !allow ||
		required != roleOperator {
		t.Fatalf("promoted act on counter = %v %q", allow, required)
	}

	// A fresh read of the record, not the returned copy, still decides:
	// tokens and sessions resolve roles per request.
	reloaded, err := store.userByID(account.ID)
	if err != nil {
		t.Fatalf("reload user: %v", err)
	}
	if allow, _ := store.authorize(reloaded, appMindlink, actionAct); !allow {
		t.Fatal("a role change after boot was not reflected")
	}
}

// AC-GEN-037: a nonce binds once; reuse and expiry fail and leave identities
// untouched.
func TestLinkNonceSingleUseAndExpiry(t *testing.T) {
	t.Log("AC-GEN-037: link nonce is single use and expires")
	store, _ := testIdentity(t)
	now := time.Now()

	raw, err := store.createLinkNonce(providerSlack, "T1:U1", now)
	if err != nil {
		t.Fatalf("create nonce: %v", err)
	}
	subject, err := store.consumeLinkNonce(raw, providerSlack, now)
	if err != nil || subject != "T1:U1" {
		t.Fatalf("first consume = %q, %v", subject, err)
	}
	if _, err := store.consumeLinkNonce(raw, providerSlack, now); err == nil {
		t.Fatal("a second use of the same nonce succeeded")
	}
	if _, err := store.userForSubject(providerSlack, "T1:U1"); err == nil {
		t.Fatal("consuming a nonce wrote an identity")
	}

	expired, err := store.createLinkNonce(providerSlack, "T1:U2", now)
	if err != nil {
		t.Fatalf("create second nonce: %v", err)
	}
	if _, err := store.consumeLinkNonce(expired, providerSlack,
		now.Add(nonceTTL+time.Minute)); err == nil {
		t.Fatal("an expired nonce was accepted")
	}
	records, err := store.app.FindAllRecords(identitiesCollection)
	if err != nil {
		t.Fatalf("read identities: %v", err)
	}
	if len(records) != 0 {
		t.Fatalf("failed bindings left %d identity rows", len(records))
	}
}

// AC-GEN-038: a linked pair resolves; the same user id in another team does
// not.
func TestSlackSubjectResolution(t *testing.T) {
	t.Log("AC-GEN-038: Slack pair resolves per team, or needs the link")
	store, _ := testIdentity(t)
	first, err := store.createUser("first@example.test", "password123",
		[]Role{roleViewer})
	if err != nil {
		t.Fatalf("create first: %v", err)
	}
	second, err := store.createUser("second@example.test", "password123",
		[]Role{roleOperator})
	if err != nil {
		t.Fatalf("create second: %v", err)
	}

	if err := store.bindSubject(providerSlack,
		slackSubject("T1", "U1"), first.ID); err != nil {
		t.Fatalf("bind: %v", err)
	}
	got, err := store.userForSubject(providerSlack, slackSubject("T1", "U1"))
	if err != nil || got.ID != first.ID {
		t.Fatalf("linked pair = %v, %v", got, err)
	}
	if _, err := store.userForSubject(providerSlack,
		slackSubject("T2", "U1")); err == nil {
		t.Fatal("another team's identical user id resolved")
	}

	if err := store.bindSubject(providerSlack,
		slackSubject("T2", "U1"), second.ID); err != nil {
		t.Fatalf("bind second: %v", err)
	}
	got, err = store.userForSubject(providerSlack, slackSubject("T2", "U1"))
	if err != nil || got.ID != second.ID {
		t.Fatalf("second team pair = %v, %v", got, err)
	}
	if _, err := store.userForSubject(providerSlack,
		slackSubject("T1", "U9")); err == nil {
		t.Fatal("an unlinked pair resolved")
	}
}

// AC-GEN-039: the raw token is not in the store; its SHA-256 is.
func TestTokenStoreHoldsHashesOnly(t *testing.T) {
	t.Log("AC-GEN-039: token store holds hashes only")
	store, _ := testIdentity(t)
	account, err := store.createUser("hash@example.test", "password123",
		[]Role{roleOperator})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	pair, err := store.issueTokens(account.ID, "client", testBase+"/mcp", time.Now())
	if err != nil {
		t.Fatalf("issue: %v", err)
	}

	if _, err := store.app.FindFirstRecordByFilter(tokensCollection,
		"token_sha256={:hash}", dbx.Params{"hash": pair.Access}); err == nil {
		t.Fatal("the raw access token is stored")
	}
	record, err := store.app.FindFirstRecordByFilter(tokensCollection,
		"token_sha256={:hash}", dbx.Params{"hash": tokenHash(pair.Access)})
	if err != nil {
		t.Fatalf("hashed access token not found: %v", err)
	}
	if record.GetString("refresh_sha256") != tokenHash(pair.Refresh) {
		t.Fatal("the refresh token is not stored as a SHA-256")
	}
	if record.GetString("token_sha256") == pair.Access {
		t.Fatal("token_sha256 holds the raw value")
	}
}

// AC-GEN-040: the bootstrap env pair is authoritative on every boot, for both
// the users collection and PocketBase's own `_superusers` collection.
func TestBootstrapAdminReconcile(t *testing.T) {
	t.Log("AC-GEN-040: bootstrap admin reconciles on every boot")

	app, err := tests.NewTestApp()
	if err != nil {
		t.Fatalf("test app: %v", err)
	}
	t.Cleanup(app.Cleanup)
	t.Setenv("PUBLIC_BASE_URL", testBase)

	const email = "bootstrap@example.test"
	t.Setenv("GENUI_BOOTSTRAP_ADMIN_EMAIL", email)

	// boot runs the real startup path with one password, so a second call is
	// a second boot over the same data.
	boot := func(password string) *identityStore {
		t.Setenv("GENUI_BOOTSTRAP_ADMIN_PASSWORD", password)
		store, err := newIdentityStore(app)
		if err != nil {
			t.Fatalf("boot: %v", err)
		}
		return store
	}

	first := boot("first-password-1")
	assertBootstrapAdmin(t, first, email, "first-password-1")
	if !loginAccepted(first, email, "first-password-1") {
		t.Fatal("first boot: the env password does not log in")
	}

	// The console password change is what orphaned the env pair in
	// production, so a boot has to undo it.
	record, err := app.FindAuthRecordByEmail(usersCollection, email)
	if err != nil {
		t.Fatalf("load users record: %v", err)
	}
	record.SetPassword("console-password-3")
	if err := app.Save(record); err != nil {
		t.Fatalf("console password change: %v", err)
	}
	if !loginAccepted(first, email, "console-password-3") {
		t.Fatal("console password change did not take")
	}

	second := boot("second-password-2")
	assertBootstrapAdmin(t, second, email, "second-password-2")
	assertPassword(t, second, usersCollection, email, "second-password-2", true)
	assertPassword(t, second, usersCollection, email, "first-password-1", false)
	assertPassword(t, second, usersCollection, email, "console-password-3", false)
	assertPassword(t, second, superusersCollection, email,
		"first-password-1", false)
	assertPassword(t, second, superusersCollection, email,
		"console-password-3", false)
	if loginAccepted(second, email, "first-password-1") {
		t.Fatal("the previous env password still logs in")
	}

	// A `_superusers` token is still not an app credential (PRD 08).
	superuser, err := second.app.FindAuthRecordByEmail(superusersCollection,
		email)
	if err != nil {
		t.Fatalf("load superuser record: %v", err)
	}
	token, err := superuser.NewAuthToken()
	if err != nil {
		t.Fatalf("superuser token: %v", err)
	}
	if _, err := second.userFromToken(token); err == nil {
		t.Fatal("a _superusers token was accepted as an app credential")
	}

	// Idempotent: the same boot again keeps one working login and one
	// record per collection.
	third := boot("second-password-2")
	assertBootstrapAdmin(t, third, email, "second-password-2")
	assertCount(t, third, usersCollection, email, 1)
	assertCount(t, third, superusersCollection, email, 1)
}

// assertBootstrapAdmin checks both records and the login handler for one
// credential pair.
func assertBootstrapAdmin(t *testing.T, store *identityStore,
	email, password string) {
	t.Helper()
	assertPassword(t, store, usersCollection, email, password, true)
	assertPassword(t, store, superusersCollection, email, password, true)
	record, err := store.app.FindAuthRecordByEmail(usersCollection, email)
	if err != nil {
		t.Fatalf("users record %s: %v", email, err)
	}
	roles := record.GetStringSlice(rolesField)
	if !containsRole(roles, roleAdmin) {
		t.Fatalf("roles = %v, want admin", roles)
	}
	if !record.GetBool("verified") {
		t.Fatal("the bootstrap admin is not verified")
	}
	if !loginAccepted(store, email, password) {
		t.Fatal("the env password does not log in")
	}
}

// assertPassword is the check the login handler makes, per collection.
func assertPassword(t *testing.T, store *identityStore, collection, email,
	password string, want bool) {
	t.Helper()
	record, err := store.app.FindAuthRecordByEmail(collection, email)
	if err != nil {
		t.Fatalf("%s record %s: %v", collection, email, err)
	}
	if got := record.ValidatePassword(password); got != want {
		t.Fatalf("%s record %s: validates = %v, want %v",
			collection, email, got, want)
	}
}

// assertCount pins the row count for one email, so a reconcile that inserts
// on every boot fails here.
func assertCount(t *testing.T, store *identityStore, collection, email string,
	want int64) {
	t.Helper()
	got, err := store.app.CountRecords(collection, dbx.HashExp{"email": email})
	if err != nil {
		t.Fatalf("count %s: %v", collection, err)
	}
	if got != want {
		t.Fatalf("%s holds %d rows for %s, want %d", collection, got, email, want)
	}
}

// loginAccepted posts the browser login form: 303 is the success shape, and
// 401 is the bug this test exists for.
func loginAccepted(store *identityStore, email, password string) bool {
	const csrf = "unit-tier-csrf-token-for-the-bootstrap-test"
	form := url.Values{"email": {email}, "password": {password},
		"csrf": {csrf}, "next": {"/"}}
	request := httptest.NewRequest(http.MethodPost, "/login",
		strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.AddCookie(&http.Cookie{Name: csrfCookie, Value: csrf})
	recorder := httptest.NewRecorder()
	newLoginServer(store).post(recorder, request)
	return recorder.Code == http.StatusSeeOther
}
