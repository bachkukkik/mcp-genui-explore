// PocketBase-backed identity store (PRD 08 data model). One users collection
// is the only place a person and a role exist; the OAuth collections hold
// hashes, never usable credentials.
package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

const (
	appsCollection       = "apps"
	clientsCollection    = "oauth_clients"
	codesCollection      = "oauth_codes"
	tokensCollection     = "oauth_tokens"
	identitiesCollection = "identities"
	noncesCollection     = "link_nonces"
	superusersCollection = "_superusers"

	rolesField = "roles"
)

var (
	errNotFound      = errors.New("not found")
	errInvalidGrant  = errors.New("invalid_grant")
	errWrongAudience = errors.New("token audience mismatch")
	errTokenExpired  = errors.New("token expired")
	errNonceUsed     = errors.New("nonce already used")
	errNonceExpired  = errors.New("nonce expired")
	errNonceInvalid  = errors.New("nonce not found")
)

// identityStore is the one gateway to the identity data. A transaction hands
// a copy with the txApp so every read and write in it shares a snapshot.
type identityStore struct {
	app core.App
	// catalogue is the gated apps rows keyed by slug, loaded once after
	// seedApps. Nothing writes that collection at runtime, so the map is
	// read-only after boot and concurrent readers need no lock.
	catalogue map[string]appInfo
}

// newIdentityStore creates or verifies every collection, seeds the gated app
// catalogue and loads it, then reconciles the bootstrap admin when the two
// env names are set.
func newIdentityStore(app core.App) (*identityStore, error) {
	if err := ensureRolesField(app); err != nil {
		return nil, err
	}
	if err := ensureTenantField(app); err != nil {
		return nil, err
	}
	if err := ensureUsersRules(app); err != nil {
		return nil, fmt.Errorf("users rules: %w", err)
	}
	users, err := app.FindCollectionByNameOrId(usersCollection)
	if err != nil {
		return nil, fmt.Errorf("users collection: %w", err)
	}
	relation := func(name string) *core.RelationField {
		return &core.RelationField{Name: name, CollectionId: users.Id, MaxSelect: 1}
	}
	specs := []struct {
		name   string
		fields []core.Field
	}{
		{appsCollection, []core.Field{
			&core.TextField{Name: "slug", Required: true},
			&core.TextField{Name: "title"},
			&core.SelectField{Name: "required_role_view", Values: roleValues(), MaxSelect: 1},
			&core.SelectField{Name: "required_role_act", Values: roleValues(), MaxSelect: 1},
			&core.BoolField{Name: "admin_only"},
		}},
		{clientsCollection, []core.Field{
			&core.TextField{Name: "client_id", Required: true},
			&core.TextField{Name: "client_name"},
			&core.JSONField{Name: "redirect_uris", MaxSize: 4096},
			&core.AutodateField{Name: "created", OnCreate: true},
		}},
		{codesCollection, []core.Field{
			&core.TextField{Name: "code_sha256", Required: true},
			&core.TextField{Name: "client_id"},
			&core.TextField{Name: "redirect_uri"},
			&core.TextField{Name: "code_challenge"},
			&core.TextField{Name: "resource"},
			relation("user"),
			&core.DateField{Name: "expires_at"},
			&core.DateField{Name: "used_at"},
		}},
		{tokensCollection, []core.Field{
			relation("user"),
			&core.TextField{Name: "client"},
			&core.TextField{Name: "audience"},
			&core.DateField{Name: "expires_at"},
			&core.TextField{Name: "token_sha256"},
			&core.TextField{Name: "refresh_sha256"},
			&core.DateField{Name: "refresh_expires_at"},
			&core.AutodateField{Name: "created", OnCreate: true},
		}},
		{identitiesCollection, []core.Field{
			&core.TextField{Name: "provider"},
			&core.TextField{Name: "subject"},
			relation("user"),
		}},
		{noncesCollection, []core.Field{
			&core.TextField{Name: "provider"},
			&core.TextField{Name: "subject"},
			&core.TextField{Name: "nonce_sha256"},
			&core.DateField{Name: "expires_at"},
			&core.DateField{Name: "used_at"},
		}},
	}
	for _, spec := range specs {
		if err := ensureCollection(app, spec.name, spec.fields); err != nil {
			return nil, err
		}
	}

	store := &identityStore{app: app}
	if err := store.seedApps(); err != nil {
		return nil, err
	}
	if err := store.loadCatalogue(); err != nil {
		return nil, err
	}
	if err := store.reconcileBootstrapAdmin(); err != nil {
		return nil, err
	}
	return store, nil
}

// ensureRolesField adds `roles` to PocketBase's built-in users collection.
// The field is the entire role store, so a copy of pb_data names roles only.
func ensureRolesField(app core.App) error {
	users, err := app.FindCollectionByNameOrId(usersCollection)
	if err != nil {
		return fmt.Errorf("users collection: %w", err)
	}
	if users.Fields.GetByName(rolesField) != nil {
		return nil
	}
	users.Fields.Add(&core.SelectField{
		Name:      rolesField,
		Values:    roleValues(),
		MaxSelect: len(roleValues()),
	})
	return app.Save(users)
}

// ensureTenantField adds `tenant` to the users collection, idempotently. It
// mirrors roles: a text field, no API rule that lets a caller write it.
func ensureTenantField(app core.App) error {
	users, err := app.FindCollectionByNameOrId(usersCollection)
	if err != nil {
		return fmt.Errorf("users collection: %w", err)
	}
	if users.Fields.GetByName(tenantField) != nil {
		return nil
	}
	users.Fields.Add(&core.TextField{Name: tenantField})
	return app.Save(users)
}

// ensureCollection creates a base collection only when it is missing. Base
// collections carry no API rules, so only this process (or a superuser) can
// read them; a token row is never exposed over REST.
func ensureCollection(app core.App, name string, fields []core.Field) error {
	if _, err := app.FindCollectionByNameOrId(name); err == nil {
		return nil
	}
	collection := core.NewBaseCollection(name)
	collection.Fields.Add(fields...)
	if err := app.Save(collection); err != nil {
		return fmt.Errorf("create %s: %w", name, err)
	}
	return nil
}

// seedApps writes the catalogue rows the build spec names. Existing rows
// are left alone so an operator can tune a role without a restart undoing it.
func (s *identityStore) seedApps() error {
	seeds := []appInfo{
		{Slug: appCounter, Title: "GenUI counter",
			ViewRole: roleViewer, ActRole: roleOperator},
		{Slug: appMindlink, Title: "GenUI mind-link",
			ViewRole: roleViewer, ActRole: roleOperator},
		{Slug: appOps, Title: "GenUI ops",
			ViewRole: roleAdmin, ActRole: roleAdmin, AdminOnly: true},
		{Slug: appRender, Title: "GenUI render viewer",
			ViewRole: roleViewer, ActRole: roleOperator},
	}
	collection, err := s.app.FindCollectionByNameOrId(appsCollection)
	if err != nil {
		return err
	}
	for _, app := range seeds {
		if _, err := s.app.FindFirstRecordByFilter(appsCollection,
			"slug={:slug}", dbx.Params{"slug": app.Slug}); err == nil {
			continue
		}
		record := core.NewRecord(collection)
		record.Set("slug", app.Slug)
		record.Set("title", app.Title)
		record.Set("required_role_view", string(app.ViewRole))
		record.Set("required_role_act", string(app.ActRole))
		record.Set("admin_only", app.AdminOnly)
		if err := s.app.Save(record); err != nil {
			return fmt.Errorf("seed app %s: %w", app.Slug, err)
		}
	}
	return nil
}

// loadCatalogue reads the seeded rows into memory once, after seedApps. That
// collection has no runtime writer, so every authorize call after boot skips
// a query and the map stays immutable; a role edited in the console therefore
// takes effect on the next boot, not mid-flight.
func (s *identityStore) loadCatalogue() error {
	records, err := s.app.FindAllRecords(appsCollection)
	if err != nil {
		return fmt.Errorf("load app catalogue: %w", err)
	}
	s.catalogue = make(map[string]appInfo, len(records))
	for _, record := range records {
		s.catalogue[record.GetString("slug")] = appFromRecord(record)
	}
	return nil
}

// reconcileBootstrapAdmin makes the env pair authoritative on every boot:
// the users record and PocketBase's `_superusers` record both end up with
// the env password, so a password changed in the console cannot orphan what
// the operator deployed. The password is never logged.
func (s *identityStore) reconcileBootstrapAdmin() error {
	email := strings.TrimSpace(os.Getenv("GENUI_BOOTSTRAP_ADMIN_EMAIL"))
	password := os.Getenv("GENUI_BOOTSTRAP_ADMIN_PASSWORD")
	if email == "" || password == "" {
		return nil
	}
	if err := s.reconcileUser(email, password); err != nil {
		return fmt.Errorf("reconcile bootstrap admin: %w", err)
	}
	if err := s.reconcileSuperuser(email, password); err != nil {
		return fmt.Errorf("reconcile bootstrap superuser: %w", err)
	}
	log.Printf("identity: reconciled bootstrap admin %s", email)
	return nil
}

// reconcileUser creates the admin when the email is unknown. An existing
// record takes the env password, `verified`, and the admin role in at most
// one save; any other role it holds survives.
func (s *identityStore) reconcileUser(email, password string) error {
	record, err := s.app.FindAuthRecordByEmail(usersCollection, email)
	if err != nil {
		_, err := s.createUser(email, password, []Role{roleAdmin})
		return err
	}
	changed := false
	if !record.ValidatePassword(password) {
		record.SetPassword(password)
		changed = true
	}
	if !record.GetBool("verified") {
		record.Set("verified", true)
		changed = true
	}
	roles := record.GetStringSlice(rolesField)
	if !containsRole(roles, roleAdmin) {
		record.Set(rolesField, append(roles, string(roleAdmin)))
		changed = true
	}
	if !changed {
		return nil
	}
	return s.app.Save(record)
}

// reconcileSuperuser upserts the PocketBase admin so /_ accepts the same
// credentials. A superuser token is still not an app credential: only
// userFromToken decides that, and it refuses every collection but users.
func (s *identityStore) reconcileSuperuser(email, password string) error {
	record, err := s.app.FindAuthRecordByEmail(superusersCollection, email)
	if err == nil {
		if record.ValidatePassword(password) {
			return nil
		}
		record.SetPassword(password)
		return s.app.Save(record)
	}
	collection, err := s.app.FindCollectionByNameOrId(superusersCollection)
	if err != nil {
		return err
	}
	record = core.NewRecord(collection)
	record.SetEmail(email)
	record.SetPassword(password)
	return s.app.Save(record)
}

func containsRole(roles []string, want Role) bool {
	for _, role := range roles {
		if role == string(want) {
			return true
		}
	}
	return false
}

// createUser is the one path to a users record, used by the bootstrap
// reconcile and by tests.
func (s *identityStore) createUser(email, password string, roles []Role) (*user, error) {
	collection, err := s.app.FindCollectionByNameOrId(usersCollection)
	if err != nil {
		return nil, err
	}
	record := core.NewRecord(collection)
	record.SetEmail(email)
	record.SetPassword(password)
	record.Set("verified", true)
	record.Set(rolesField, roleStrings(roles))
	if err := s.app.Save(record); err != nil {
		return nil, err
	}
	return userFromRecord(record), nil
}

func roleStrings(roles []Role) []string {
	out := make([]string, 0, len(roles))
	for _, role := range roles {
		out = append(out, string(role))
	}
	return out
}

func userFromRecord(record *core.Record) *user {
	roles := make([]Role, 0, len(roleValues()))
	for _, raw := range record.GetStringSlice(rolesField) {
		if _, ok := roleRank[Role(raw)]; ok {
			roles = append(roles, Role(raw))
		}
	}
	return &user{ID: record.Id, Email: record.Email(), Roles: roles,
		Tenant: record.GetString(tenantField)}
}

func (s *identityStore) userByID(id string) (*user, error) {
	if id == "" {
		return nil, errNotFound
	}
	record, err := s.app.FindRecordById(usersCollection, id)
	if err != nil {
		return nil, err
	}
	return userFromRecord(record), nil
}

func (s *identityStore) userByEmail(email string) (*user, error) {
	record, err := s.app.FindAuthRecordByEmail(usersCollection, email)
	if err != nil {
		return nil, err
	}
	return userFromRecord(record), nil
}

// userFromToken accepts a PocketBase auth token only for the users
// collection: a `_superusers` token is not an app credential.
func (s *identityStore) userFromToken(raw string) (*user, error) {
	record, err := s.app.FindAuthRecordByToken(raw, core.TokenTypeAuth)
	if err != nil || record == nil {
		return nil, errNotFound
	}
	collection := record.Collection()
	if collection == nil || collection.Name != usersCollection {
		return nil, errNotFound
	}
	return userFromRecord(record), nil
}

// authorize decides from the boot catalogue, with no query. Unknown app,
// unknown action and a missing role all deny, exactly as a failed lookup did.
func (s *identityStore) authorize(u *user, app, action string) (bool, Role) {
	info, ok := s.catalogue[app]
	if !ok {
		return false, ""
	}
	return decide(u, info, action)
}

func appFromRecord(record *core.Record) appInfo {
	return appInfo{
		Slug:      record.GetString("slug"),
		Title:     record.GetString("title"),
		ViewRole:  Role(record.GetString("required_role_view")),
		ActRole:   Role(record.GetString("required_role_act")),
		AdminOnly: record.GetBool("admin_only"),
	}
}

// visibleApps is the app list a principal may see: an admin-only app is
// omitted rather than shown disabled.
func (s *identityStore) visibleApps(u *user) ([]appInfo, error) {
	records, err := s.app.FindAllRecords(appsCollection)
	if err != nil {
		return nil, err
	}
	out := make([]appInfo, 0, len(records))
	for _, record := range records {
		app := appFromRecord(record)
		if allow, _ := decide(u, app, actionView); allow {
			out = append(out, app)
		}
	}
	return out, nil
}

// --- OAuth clients -------------------------------------------------------

type oauthClient struct {
	ID           string
	Name         string
	RedirectURIs []string
}

func (s *identityStore) client(clientID string) (*oauthClient, error) {
	record, err := s.app.FindFirstRecordByFilter(clientsCollection,
		"client_id={:id}", dbx.Params{"id": clientID})
	if err != nil {
		return nil, err
	}
	client := &oauthClient{
		ID:   record.GetString("client_id"),
		Name: record.GetString("client_name"),
	}
	if err := record.UnmarshalJSONField("redirect_uris", &client.RedirectURIs); err != nil {
		return nil, err
	}
	return client, nil
}

func (s *identityStore) createClient(name string, redirectURIs []string) (*oauthClient, error) {
	id, err := randomID()
	if err != nil {
		return nil, err
	}
	collection, err := s.app.FindCollectionByNameOrId(clientsCollection)
	if err != nil {
		return nil, err
	}
	record := core.NewRecord(collection)
	record.Set("client_id", id)
	record.Set("client_name", name)
	record.Set("redirect_uris", redirectURIs)
	if err := s.app.Save(record); err != nil {
		return nil, err
	}
	return &oauthClient{ID: id, Name: name, RedirectURIs: redirectURIs}, nil
}

func (c *oauthClient) allows(redirectURI string) bool {
	for _, registered := range c.RedirectURIs {
		if redirectAllowed(registered, redirectURI) {
			return true
		}
	}
	return false
}

// --- authorization codes ------------------------------------------------

type authCode struct {
	ClientID    string
	RedirectURI string
	Challenge   string
	Resource    string
	UserID      string
	ExpiresAt   time.Time
}

func (s *identityStore) createCode(code authCode) (string, error) {
	raw, err := randomToken()
	if err != nil {
		return "", err
	}
	collection, err := s.app.FindCollectionByNameOrId(codesCollection)
	if err != nil {
		return "", err
	}
	record := core.NewRecord(collection)
	record.Set("code_sha256", tokenHash(raw))
	record.Set("client_id", code.ClientID)
	record.Set("redirect_uri", code.RedirectURI)
	record.Set("code_challenge", code.Challenge)
	record.Set("resource", code.Resource)
	record.Set("user", code.UserID)
	record.Set("expires_at", code.ExpiresAt)
	if err := s.app.Save(record); err != nil {
		return "", err
	}
	return raw, nil
}

// redeemCode consumes a code once and mints the pair in the same transaction.
// verify re-checks everything the token request restates.
func (s *identityStore) redeemCode(raw string, now time.Time, verify func(*authCode) error) (*tokenPair, error) {
	var pair *tokenPair
	err := s.app.RunInTransaction(func(tx core.App) error {
		store := &identityStore{app: tx, catalogue: s.catalogue}
		record, err := tx.FindFirstRecordByFilter(codesCollection,
			"code_sha256={:hash} && used_at=''", dbx.Params{"hash": tokenHash(raw)})
		if err != nil {
			return errInvalidGrant
		}
		code := authCode{
			ClientID:    record.GetString("client_id"),
			RedirectURI: record.GetString("redirect_uri"),
			Challenge:   record.GetString("code_challenge"),
			Resource:    record.GetString("resource"),
			UserID:      record.GetString("user"),
			ExpiresAt:   record.GetDateTime("expires_at").Time(),
		}
		if !code.ExpiresAt.After(now) {
			return errInvalidGrant
		}
		if err := verify(&code); err != nil {
			return err
		}
		record.Set("used_at", now)
		if err := tx.Save(record); err != nil {
			return err
		}
		pair, err = store.issueTokens(code.UserID, code.ClientID, code.Resource, now)
		return err
	})
	if err != nil {
		return nil, err
	}
	return pair, nil
}

// --- tokens -------------------------------------------------------------

type tokenPair struct {
	Access    string
	Refresh   string
	ExpiresIn int
}

// issueTokens stores hashes only. The raw values exist in this function and
// in the response body; nothing else keeps them.
func (s *identityStore) issueTokens(userID, clientID, audience string, now time.Time) (*tokenPair, error) {
	access, err := randomToken()
	if err != nil {
		return nil, err
	}
	refresh, err := randomToken()
	if err != nil {
		return nil, err
	}
	collection, err := s.app.FindCollectionByNameOrId(tokensCollection)
	if err != nil {
		return nil, err
	}
	record := core.NewRecord(collection)
	record.Set("user", userID)
	record.Set("client", clientID)
	record.Set("audience", audience)
	record.Set("expires_at", now.Add(accessTokenTTL))
	record.Set("refresh_expires_at", now.Add(refreshTokenTTL))
	record.Set("token_sha256", tokenHash(access))
	record.Set("refresh_sha256", tokenHash(refresh))
	if err := s.app.Save(record); err != nil {
		return nil, err
	}
	return &tokenPair{
		Access:    access,
		Refresh:   refresh,
		ExpiresIn: int(accessTokenTTL.Seconds()),
	}, nil
}

// accessUser resolves an opaque access token, with the audience and expiry
// checks that make a leaked token for another resource useless here.
func (s *identityStore) accessUser(raw, audience string, now time.Time) (*user, error) {
	record, err := s.app.FindFirstRecordByFilter(tokensCollection,
		"token_sha256={:hash}", dbx.Params{"hash": tokenHash(raw)})
	if err != nil {
		return nil, errNotFound
	}
	if record.GetString("audience") != audience {
		return nil, errWrongAudience
	}
	if !record.GetDateTime("expires_at").Time().After(now) {
		return nil, errTokenExpired
	}
	return s.userByID(record.GetString("user"))
}

// rotateRefresh replaces the pair in place, so the presented refresh token
// and the access token it came with both stop working.
func (s *identityStore) rotateRefresh(raw, clientID string, now time.Time) (*tokenPair, error) {
	var pair *tokenPair
	err := s.app.RunInTransaction(func(tx core.App) error {

		record, err := tx.FindFirstRecordByFilter(tokensCollection,
			"refresh_sha256={:hash}", dbx.Params{"hash": tokenHash(raw)})
		if err != nil {
			return errInvalidGrant
		}
		if record.GetString("client") != clientID {
			return errInvalidGrant
		}
		if !record.GetDateTime("refresh_expires_at").Time().After(now) {
			return errInvalidGrant
		}
		access, err := randomToken()
		if err != nil {
			return err
		}
		refresh, err := randomToken()
		if err != nil {
			return err
		}
		record.Set("expires_at", now.Add(accessTokenTTL))
		record.Set("refresh_expires_at", now.Add(refreshTokenTTL))
		record.Set("token_sha256", tokenHash(access))
		record.Set("refresh_sha256", tokenHash(refresh))
		if err := tx.Save(record); err != nil {
			return err
		}
		pair = &tokenPair{
			Access:    access,
			Refresh:   refresh,
			ExpiresIn: int(accessTokenTTL.Seconds()),
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return pair, nil
}
