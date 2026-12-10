// Unit coverage for remote data mode (PRD 02 AC-GEN-201, AC-GEN-202):
// tenant configuration parsing, principal -> store resolution, the REST
// client, and the guard rule that keeps `tenant` out of a caller's own
// record. A fake tenant stands in for a stock PocketBase, so this tier needs
// no process at all.
package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fakeTenant is a stock tenant in miniature: superuser auth, a collection
// that starts missing, and the one state row.
type fakeTenant struct {
	mu         sync.Mutex
	token      string
	collection bool
	created    bool
	counter    int
	authCalls  int
	requests   []string
}

func (f *fakeTenant) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.Method+" "+r.URL.Path)
	if r.URL.Path == authPath {
		f.authCalls++
		writeFakeJSON(w, http.StatusOK, map[string]any{"token": f.token})
		return
	}
	if r.Header.Get("Authorization") != f.token {
		writeFakeJSON(w, http.StatusForbidden, map[string]any{"message": "no"})
		return
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == collectionsPath+"/"+stateCollection:
		if !f.collection {
			writeFakeJSON(w, http.StatusNotFound, nil)
			return
		}
		writeFakeJSON(w, http.StatusOK, map[string]any{"name": stateCollection})
	case r.Method == http.MethodPost && r.URL.Path == collectionsPath:
		f.collection = true
		writeFakeJSON(w, http.StatusOK, map[string]any{"name": stateCollection})
	case r.Method == http.MethodGet && r.URL.Path == recordsPath+"/"+stateRecordID:
		if !f.created {
			writeFakeJSON(w, http.StatusNotFound, nil)
			return
		}
		writeFakeJSON(w, http.StatusOK, f.state())
	case r.Method == http.MethodPost && r.URL.Path == recordsPath:
		f.created = true
		writeFakeJSON(w, http.StatusOK, f.state())
	case r.Method == http.MethodPatch && r.URL.Path == recordsPath+"/"+stateRecordID:
		var body struct {
			Counter int `json:"counter"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeFakeJSON(w, http.StatusBadRequest, nil)
			return
		}
		f.counter = body.Counter
		writeFakeJSON(w, http.StatusOK, f.state())
	default:
		writeFakeJSON(w, http.StatusNotFound, nil)
	}
}

func (f *fakeTenant) state() map[string]any {
	return map[string]any{"id": stateRecordID, "counter": f.counter}
}

func (f *fakeTenant) snapshot() (int, int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.counter, f.authCalls, len(f.requests)
}

func writeFakeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if value != nil {
		_ = json.NewEncoder(w).Encode(value)
	}
}

// testTenants starts two fake tenants named a and b and returns the registry
// loadTenants builds from their URLs.
func testTenants(t *testing.T) (*tenantRegistry, *httptest.Server,
	*httptest.Server, *fakeTenant, *fakeTenant) {

	t.Helper()
	stateA, stateB := &fakeTenant{token: "token-a"}, &fakeTenant{token: "token-b"}
	serverA := httptest.NewServer(stateA)
	t.Cleanup(serverA.Close)
	serverB := httptest.NewServer(stateB)
	t.Cleanup(serverB.Close)
	t.Setenv("TEST_TENANT_A_EMAIL", "a@example.test")
	t.Setenv("TEST_TENANT_A_PASSWORD", "tenant-a-password")
	t.Setenv("TEST_TENANT_B_EMAIL", "b@example.test")
	t.Setenv("TEST_TENANT_B_PASSWORD", "tenant-b-password")
	raw := `{"a":{"url":"` + serverA.URL + `","email_env":"TEST_TENANT_A_EMAIL",` +
		`"password_env":"TEST_TENANT_A_PASSWORD"},` +
		`"b":{"url":"` + serverB.URL + `","email_env":"TEST_TENANT_B_EMAIL",` +
		`"password_env":"TEST_TENANT_B_PASSWORD"}}`
	registry, err := loadTenants(raw)
	if err != nil {
		t.Fatalf("load tenants: %v", err)
	}
	return registry, serverA, serverB, stateA, stateB
}

// AC-GEN-202: an unset or blank GENUI_TENANTS is embedded mode, and every
// principal — even one with no tenant — gets the embedded store.
func TestLoadTenantsEmbeddedDefault(t *testing.T) {
	t.Log("AC-GEN-202: GENUI_TENANTS unset means embedded mode")
	for _, raw := range []string{"", "   ", "\n\t"} {
		registry, err := loadTenants(raw)
		if err != nil || registry != nil {
			t.Fatalf("loadTenants(%q) = %v, %v; want nil, nil", raw, registry, err)
		}
		if (*dataPlane)(nil).remote() {
			t.Fatal("a nil plane reported remote mode")
		}
	}
	for _, p := range []*principal{nil,
		{user: user{ID: "u", Tenant: "zzz"}, kind: kindUser}} {
		plane := &dataPlane{embedded: stubStore{}}
		store, err := plane.storeFor(p)
		if err != nil {
			t.Fatalf("embedded storeFor(%v) = %v", p, err)
		}
		if _, ok := store.(stubStore); !ok {
			t.Fatalf("embedded storeFor returned %T", store)
		}
	}
}

// stubStore is the embedded store in tests that only care about resolution.
type stubStore struct{}

func (stubStore) Count(context.Context) (int, error) { return 0, nil }
func (stubStore) Apply(context.Context, map[string]any) (int, error) {
	return 0, nil
}

// AC-GEN-202: a tenant map that cannot be trusted refuses the boot.
func TestLoadTenantsRefusesBadConfig(t *testing.T) {
	t.Log("AC-GEN-202: bad JSON, unknown keys, missing env names, unset env")
	t.Setenv("TEST_TENANT_EMAIL", "a@example.test")
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"truncated json", `{"a":{"url":"https://a.example"`, "valid tenant map"},
		{"not an object", `["a"]`, "valid tenant map"},
		{"two values", `{} {}`, "more than one JSON value"},
		{"empty map", `{}`, "leave it unset"},
		{"inline credential", `{"a":{"url":"https://a.example",` +
			`"email":"a@example.test"}}`, "unknown field"},
		{"bad slug", `{"A!":{"url":"https://a.example","email_env":"X",` +
			`"password_env":"Y"}}`, "not a tenant slug"},
		{"relative url", `{"a":{"url":"a.example","email_env":"TEST_TENANT_EMAIL",` +
			`"password_env":"TEST_TENANT_PASSWORD"}}`, "http(s) url"},
		{"missing env names", `{"a":{"url":"https://a.example"}}`,
			"email_env and password_env"},
		{"unset env var", `{"a":{"url":"https://a.example",` +
			`"email_env":"TEST_TENANT_EMAIL","password_env":"TEST_TENANT_UNSET"}}`,
			"must both be set"},
	}
	for _, tc := range cases {
		registry, err := loadTenants(tc.raw)
		if err == nil {
			t.Errorf("%s: accepted %s", tc.name, tc.raw)
			continue
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %q, want it to name %q", tc.name, err, tc.want)
		}
		if registry != nil {
			t.Errorf("%s: returned a registry beside an error", tc.name)
		}
	}
}

// AC-GEN-202: a valid map builds one store per slug, in slug order, and the
// credentials come from the named env vars — never from the map.
func TestLoadTenantsValid(t *testing.T) {
	t.Log("AC-GEN-202: two tenants parse, slugs sorted, trailing slash trimmed")
	stateA, stateB := &fakeTenant{token: "token-a"}, &fakeTenant{token: "token-b"}
	serverA := httptest.NewServer(stateA)
	t.Cleanup(serverA.Close)
	serverB := httptest.NewServer(stateB)
	t.Cleanup(serverB.Close)
	t.Setenv("TEST_TENANT_A_EMAIL", "a@example.test")
	t.Setenv("TEST_TENANT_A_PASSWORD", "tenant-a-password")
	t.Setenv("TEST_TENANT_B_EMAIL", "b@example.test")
	t.Setenv("TEST_TENANT_B_PASSWORD", "tenant-b-password")
	raw := `{"beta":{"url":"` + serverB.URL + `/","email_env":` +
		`"TEST_TENANT_B_EMAIL","password_env":"TEST_TENANT_B_PASSWORD"},` +
		`"alpha":{"url":"` + serverA.URL + `","email_env":` +
		`"TEST_TENANT_A_EMAIL","password_env":"TEST_TENANT_A_PASSWORD"}}`
	registry, err := loadTenants(raw)
	if err != nil {
		t.Fatalf("load tenants: %v", err)
	}
	if got := strings.Join(registry.Slugs, ","); got != "alpha,beta" {
		t.Fatalf("slugs = %q, want alpha,beta", got)
	}
	alpha, err := registry.store("alpha")
	if err != nil {
		t.Fatalf("store(alpha): %v", err)
	}
	remote, ok := alpha.(*remoteStore)
	if !ok {
		t.Fatalf("store(alpha) = %T, want *remoteStore", alpha)
	}
	if remote.baseURL != serverA.URL {
		t.Fatalf("alpha baseURL = %q, want %q", remote.baseURL, serverA.URL)
	}
	if remote.email != "a@example.test" {
		t.Fatalf("alpha email = %q, want the env value", remote.email)
	}
}

// AC-GEN-202: resolution reads the user record. No tenant denies, a tenant
// resolves, an unknown slug denies, and the service principal answers only
// to GENUI_SERVICE_TENANT.
func TestStoreForResolvesPrincipalTenant(t *testing.T) {
	t.Log("AC-GEN-202: no tenant denies; tenant from the user record")
	registry, _, _, _, _ := testTenants(t)
	plane := &dataPlane{tenants: registry, serviceTenant: "a"}

	cases := []struct {
		name    string
		p       *principal
		wantURL string
		wantErr error
	}{
		{"no tenant", &principal{user: user{ID: "u1"}, kind: kindUser},
			"", errNoTenant},
		{"tenant a", &principal{user: user{ID: "u2", Tenant: "a"}, kind: kindUser},
			"a", nil},
		{"unknown tenant", &principal{user: user{ID: "u3", Tenant: "zzz"}, kind: kindUser},
			"", nil},
		{"nil principal", nil, "", errNoTenant},
		{"service principal", &principal{kind: kindService}, "a", nil},
	}
	for _, tc := range cases {
		store, err := plane.storeFor(tc.p)
		switch {
		case tc.wantErr != nil && err != tc.wantErr:
			t.Errorf("%s: err = %v, want %v", tc.name, err, tc.wantErr)
		case tc.wantErr == nil && tc.wantURL == "" && err == nil:
			t.Errorf("%s: resolved a tenant it should not have", tc.name)
		case tc.wantURL != "":
			remote, ok := store.(*remoteStore)
			if err != nil || !ok {
				t.Fatalf("%s: store = %T, %v", tc.name, store, err)
			}
			if remote.tenant != tc.wantURL {
				t.Errorf("%s: tenant = %q, want %q", tc.name,
					remote.tenant, tc.wantURL)
			}
		}
	}

	// Without GENUI_SERVICE_TENANT the deployment-wide credential is denied.
	bare := &dataPlane{tenants: registry}
	if _, err := bare.storeFor(&principal{kind: kindService}); err != errNoTenant {
		t.Fatalf("service without a tenant: err = %v, want errNoTenant", err)
	}
}

// AC-GEN-201: the client authenticates, creates the collection on first use,
// then reads and writes the one row.
func TestRemoteStoreReadsAndWrites(t *testing.T) {
	t.Log("AC-GEN-201: auth, collection bootstrap, create, increment")
	registry, _, _, stateA, _ := testTenants(t)
	store, err := registry.store("a")
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	ctx := context.Background()
	if count, err := store.Count(ctx); err != nil || count != 0 {
		t.Fatalf("first count = %d, %v; want 0", count, err)
	}
	for want := 1; want <= 2; want++ {
		count, err := store.Apply(ctx, map[string]any{"op": "increment"})
		if err != nil {
			t.Fatalf("apply: %v", err)
		}
		if count != want {
			t.Fatalf("apply count = %d, want %d", count, want)
		}
	}
	if count, err := store.Count(ctx); err != nil || count != 2 {
		t.Fatalf("count after two increments = %d, %v; want 2", count, err)
	}
	if count, err := store.Apply(ctx, map[string]any{"op": "reset"}); err != nil || count != 0 {
		t.Fatalf("reset = %d, %v; want 0", count, err)
	}
	if count, _, _ := stateA.snapshot(); count != 0 {
		t.Fatalf("tenant counter = %d, want the tenant's own 0", count)
	}
	// One auth for the whole run: the token is cached, not re-minted.
	if _, auths, _ := stateA.snapshot(); auths != 1 {
		t.Fatalf("auth calls = %d, want 1 cached token", auths)
	}
}

// AC-GEN-202: a `tenant` key in the arguments is inert. The write lands in
// the principal's tenant and the other tenant is never contacted.
func TestToolArgsCannotSelectTenant(t *testing.T) {
	t.Log("AC-GEN-202: {\"tenant\":\"b\"} in tool args still writes tenant a")
	registry, _, _, stateA, stateB := testTenants(t)
	plane := &dataPlane{tenants: registry}
	p := &principal{user: user{ID: "alice", Tenant: "a"}, kind: kindUser}
	store, err := plane.storeFor(p)
	if err != nil {
		t.Fatalf("store for alice: %v", err)
	}
	count, err := store.Apply(context.Background(), map[string]any{
		"tenant": "b", "op": "increment"})
	if err != nil || count != 1 {
		t.Fatalf("apply = %d, %v; want 1", count, err)
	}
	if a, _, _ := stateA.snapshot(); a != 1 {
		t.Fatalf("tenant a counter = %d, want 1", a)
	}
	if b, auths, requests := stateB.snapshot(); b != 0 || auths != 0 || requests != 0 {
		t.Fatalf("tenant b saw counter=%d auths=%d requests=%d, want none",
			b, auths, requests)
	}
}

// AC-GEN-202: the users update rule refuses a self-service `roles` or
// `tenant` write, and the field exists after bootstrap (idempotently).
func TestTenantGuardRuleAndField(t *testing.T) {
	t.Log("AC-GEN-202: rule refuses body.tenant, field added once")
	for _, want := range []string{"@request.body.roles:isset = false",
		"@request.body.tenant:isset = false"} {
		if !strings.Contains(usersUpdateRule, want) {
			t.Fatalf("usersUpdateRule = %q, missing %q", usersUpdateRule, want)
		}
	}
	identity, _ := testIdentity(t)
	users, err := identity.app.FindCollectionByNameOrId(usersCollection)
	if err != nil {
		t.Fatalf("users collection: %v", err)
	}
	if users.Fields.GetByName(tenantField) == nil {
		t.Fatal("the tenant field was not added to users")
	}
	before := len(users.Fields)
	if err := ensureTenantField(identity.app); err != nil {
		t.Fatalf("second ensureTenantField: %v", err)
	}
	if len(users.Fields) != before {
		t.Fatalf("field count changed: %d -> %d", before, len(users.Fields))
	}

	// tenantChanged is the hook's comparison: an untouched field is not a
	// change, a new value is.
	account, err := identity.createUser("tenant-guard@example.test",
		"tenant-guard-123", []Role{roleViewer})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	record, err := identity.app.FindRecordById(usersCollection, account.ID)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if tenantChanged(record) {
		t.Fatal("an unmodified record reported a tenant change")
	}
	record.Set(tenantField, "a")
	if !tenantChanged(record) {
		t.Fatal("a new tenant value did not report a change")
	}
}
