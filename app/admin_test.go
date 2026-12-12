// Unit coverage for in-app role administration (PRD 11, AC-GEN-050..054):
// the role vocabulary, the lockout guard that keeps one administrator, the
// admin-only predicate that excludes the static service principal, the create
// rule behind the console's 409, and the password write behind recovery.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"testing"
)

// AC-GEN-050: parseRoles accepts a subset, collapses duplicates, answers in
// rank order and refuses a value outside the vocabulary.
func TestParseRoles(t *testing.T) {
	t.Log("AC-GEN-050: parseRoles subset, duplicates, unknown")
	cases := []struct {
		name string
		raw  []string
		want []Role
		ok   bool
	}{
		{"subset", []string{"operator"}, []Role{roleOperator}, true},
		{"empty", nil, []Role{}, true},
		{"duplicates collapse", []string{"viewer", "viewer", "admin"},
			[]Role{roleViewer, roleAdmin}, true},
		{"rank order", []string{"admin", "viewer"}, []Role{roleViewer, roleAdmin}, true},
		{"whitespace trimmed", []string{" admin "}, []Role{roleAdmin}, true},
		{"unknown role", []string{"viewer", "superuser"}, nil, false},
		{"empty value", []string{""}, nil, false},
	}
	for _, tc := range cases {
		got, err := parseRoles(tc.raw)
		if tc.ok != (err == nil) {
			t.Fatalf("%s: err = %v, want ok=%v", tc.name, err, tc.ok)
		}
		if !tc.ok {
			continue
		}
		if len(got) != len(tc.want) {
			t.Fatalf("%s: roles = %v, want %v", tc.name, got, tc.want)
		}
		for i := range tc.want {
			if got[i] != tc.want[i] {
				t.Fatalf("%s: roles = %v, want %v", tc.name, got, tc.want)
			}
		}
	}
}

// AC-GEN-051: an admin cannot remove its own admin role; a second admin can.
func TestApplyRolesLockout(t *testing.T) {
	t.Log("AC-GEN-051: self-demotion refused, stored roles unchanged")
	store, _ := testIdentity(t)
	admin, err := store.createUser("admin-one@example.test", "admin-one-123",
		[]Role{roleAdmin})
	if err != nil {
		t.Fatalf("create admin: %v", err)
	}
	second, err := store.createUser("admin-two@example.test", "admin-two-123",
		[]Role{roleAdmin})
	if err != nil {
		t.Fatalf("create second admin: %v", err)
	}
	target, err := store.createUser("target@example.test", "target-1234",
		[]Role{roleViewer})
	if err != nil {
		t.Fatalf("create target: %v", err)
	}

	if _, err := applyRoles(store, admin, admin.ID, []Role{roleOperator}); !errors.Is(err, errLockout) {
		t.Fatalf("self-demotion err = %v, want errLockout", err)
	}
	stored, err := store.userByID(admin.ID)
	if err != nil {
		t.Fatalf("reload admin: %v", err)
	}
	if !hasRole(stored.Roles, roleAdmin) {
		t.Fatalf("self-demotion changed stored roles to %v", stored.Roles)
	}

	// Another admin may demote, and an operator promotion lands.
	if _, err := applyRoles(store, second, admin.ID, []Role{roleViewer}); err != nil {
		t.Fatalf("another admin demotes: %v", err)
	}
	promoted, err := applyRoles(store, admin, target.ID, []Role{roleOperator})
	if err != nil {
		t.Fatalf("promote target: %v", err)
	}
	if !hasRole(promoted.Roles, roleOperator) || hasRole(promoted.Roles, roleViewer) {
		t.Fatalf("promoted roles = %v, want [operator]", promoted.Roles)
	}

	// An unknown target is not a lockout; it is not found.
	if _, err := applyRoles(store, admin, "missing", []Role{roleViewer}); !errors.Is(err, errNotFound) {
		t.Fatalf("unknown target err = %v, want errNotFound", err)
	}
}

// AC-GEN-052: only a real user holding admin may administer users. The static
// service principal never qualifies, even if a role were misconfigured.
func TestAdminOnly(t *testing.T) {
	t.Log("AC-GEN-052: service principal and non-admins are not admins")
	cases := []struct {
		name string
		p    *principal
		want bool
	}{
		{"admin user", &principal{user: user{ID: "u1", Roles: []Role{roleAdmin}}, kind: kindUser}, true},
		{"viewer user", &principal{user: user{ID: "u2", Roles: []Role{roleViewer}}, kind: kindUser}, false},
		{"operator user", &principal{user: user{ID: "u3", Roles: []Role{roleOperator}}, kind: kindUser}, false},
		{"service with admin", &principal{user: user{ID: "service", Roles: []Role{roleAdmin}}, kind: kindService}, false},
		{"service operator", &principal{user: user{ID: "service", Roles: []Role{roleOperator}}, kind: kindService}, false},
		{"nil principal", nil, false},
	}
	for _, tc := range cases {
		if got := adminOnly(tc.p); got != tc.want {
			t.Errorf("%s: adminOnly = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// AC-GEN-053: creating a user through the console refuses a short password and
// an email that already exists (the page's 400 and the API's 409).
func TestCreateManagedUser(t *testing.T) {
	t.Log("AC-GEN-053: createManagedUser refuses short password and duplicate email")
	store, _ := testIdentity(t)
	if _, err := store.createManagedUser("new@example.test", "short",
		[]Role{roleViewer}); !errors.Is(err, errBadInput) {
		t.Fatalf("short password err = %v, want errBadInput", err)
	}
	if _, err := store.createManagedUser("  ", "long-enough-123",
		[]Role{roleViewer}); !errors.Is(err, errBadInput) {
		t.Fatalf("empty email err = %v, want errBadInput", err)
	}
	created, err := store.createManagedUser("new@example.test", "long-enough-123",
		[]Role{roleViewer})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.Email != "new@example.test" || !hasRole(created.Roles, roleViewer) {
		t.Fatalf("created = %+v", created)
	}
	if _, err := store.createManagedUser("new@example.test", "long-enough-123",
		[]Role{roleOperator}); !errors.Is(err, errConflict) {
		t.Fatalf("duplicate email err = %v, want errConflict", err)
	}
}

// AC-GEN-054: an admin sets any user's password, its own included. The write
// is server-side and the old password stops working. One rule governs
// sessions: another user's reset always rotates that user's token key, so a
// token minted before it stops resolving, while the actor's own reset keeps its
// session unless revokeSelf asks otherwise. Short and unknown ids are refused,
// and neither the log line nor the user JSON carries a value.
func TestSetPassword(t *testing.T) {
	t.Log("AC-GEN-054: another user is signed out, self kept unless revoked")
	store, _ := testIdentity(t)
	admin, err := store.createUser("admin-pw@example.test", "admin-pw-1234",
		[]Role{roleAdmin})
	if err != nil {
		t.Fatalf("create admin: %v", err)
	}
	target, err := store.createUser("target-pw@example.test", "target-pw-1234",
		[]Role{roleViewer})
	if err != nil {
		t.Fatalf("create target: %v", err)
	}
	mint := func(id string) string {
		t.Helper()
		record, err := store.app.FindRecordById(usersCollection, id)
		if err != nil {
			t.Fatalf("load %s: %v", id, err)
		}
		token, err := record.NewAuthToken()
		if err != nil {
			t.Fatalf("mint %s: %v", id, err)
		}
		return token
	}
	targetToken := mint(target.ID)
	adminToken := mint(admin.ID)

	err = store.setPassword(target.ID, "short", false)
	if !errors.Is(err, errBadInput) {
		t.Fatalf("short password err = %v, want errBadInput", err)
	}
	err = store.setPassword("missing", "long-enough-5678", false)
	if !errors.Is(err, errNotFound) {
		t.Fatalf("unknown id err = %v, want errNotFound", err)
	}

	var logged strings.Builder
	reset := func(id, password string, revoke bool) (*user, error) {
		var buf bytes.Buffer
		previous := log.Writer()
		log.SetOutput(&buf)
		updated, err := applyPassword(store, admin, id, password, revoke)
		log.SetOutput(previous)
		logged.WriteString(buf.String())
		return updated, err
	}
	// Another user's row: revokeSelf is ignored, so the reset signs it out.
	updated, err := reset(target.ID, "target-pw-5678", false)
	if err != nil {
		t.Fatalf("applyPassword: %v", err)
	}
	if updated.Email != target.Email {
		t.Fatalf("updated = %+v, want %s", updated, target.Email)
	}
	// The actor's own row: the session is kept unless asked otherwise.
	if _, err := reset(admin.ID, "admin-pw-5678", false); err != nil {
		t.Fatalf("applyPassword for self: %v", err)
	}

	record, err := store.app.FindRecordById(usersCollection, target.ID)
	if err != nil {
		t.Fatalf("reload target: %v", err)
	}
	if !record.ValidatePassword("target-pw-5678") ||
		record.ValidatePassword("target-pw-1234") {
		t.Fatal("old password still valid or new password not stored")
	}
	if _, err := store.userFromToken(targetToken); !errors.Is(err,
		errNotFound) {
		t.Fatalf("another user's pre-change token still resolves: %v", err)
	}
	if _, err := store.userFromToken(adminToken); err != nil {
		t.Fatalf("actor's own pre-change token rejected: %v", err)
	}
	adminRecord, err := store.app.FindRecordById(usersCollection, admin.ID)
	if err != nil {
		t.Fatalf("reload admin: %v", err)
	}
	if !adminRecord.ValidatePassword("admin-pw-5678") {
		t.Fatal("admin's own password not set")
	}

	// The same actor, now asking for its own sign-out.
	if _, err := reset(admin.ID, "admin-pw-9012", true); err != nil {
		t.Fatalf("applyPassword with revoke: %v", err)
	}
	if _, err := store.userFromToken(adminToken); !errors.Is(err,
		errNotFound) {
		t.Fatalf("revoked actor's token still resolves: %v", err)
	}
	if _, err := store.userFromToken(mint(admin.ID)); err != nil {
		t.Fatalf("token minted after the revoke rejected: %v", err)
	}

	want := "identity: admin admin-pw@example.test set password for " +
		"target-pw@example.test (sessions revoked: true)"
	if !strings.Contains(logged.String(), want) {
		t.Fatalf("log = %q, want %q", logged.String(), want)
	}
	kept := "identity: admin admin-pw@example.test set password for " +
		"admin-pw@example.test (sessions revoked: false)"
	if !strings.Contains(logged.String(), kept) {
		t.Fatalf("log = %q, want %q", logged.String(), kept)
	}
	encoded, err := json.Marshal(adminJSON(updated))
	if err != nil {
		t.Fatalf("marshal user: %v", err)
	}
	for _, value := range []string{"target-pw-5678", "admin-pw-5678",
		"admin-pw-9012"} {
		if strings.Contains(logged.String(), value) ||
			strings.Contains(string(encoded), value) {
			t.Fatalf("password %q leaked into the log or JSON", value)
		}
	}
}
