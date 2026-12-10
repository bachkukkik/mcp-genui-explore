package main

import (
	"testing"
	"time"

	"github.com/pocketbase/dbx"
)

// Unit coverage for the decision and the binding store (PRD 08,
// AC-GEN-036..039), against the real PocketBase collections.

// AC-GEN-036: the whole authorize matrix, fail closed.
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
		{"viewer views counter", viewer, appCounter, actionView, true, roleViewer},
		{"viewer acts on counter", viewer, appCounter, actionAct, false, roleOperator},
		{"operator views counter", operator, appCounter, actionView, true, roleViewer},
		{"operator acts on counter", operator, appCounter, actionAct, true, roleOperator},
		{"admin acts on counter", admin, appCounter, actionAct, true, roleOperator},
		{"admin views ops", admin, appOps, actionView, true, roleAdmin},
		{"viewer views ops", viewer, appOps, actionView, false, roleAdmin},
		{"viewer acts on ops", viewer, appOps, actionAct, false, roleAdmin},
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
