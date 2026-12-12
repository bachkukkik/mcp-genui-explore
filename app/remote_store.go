// Remote data mode (PRD 02 T4, AC-GEN-201). Card instances live in a stock
// PocketBase tenant — the same version this binary embeds — reached over its
// REST API. No custom binary, no shared database: the tenant is a tenant, and
// the app is a client of it.
//
// The client authenticates as a tenant superuser, caches the token and
// re-authenticates when the tenant stops accepting it. The token is the only
// state it keeps; a card always comes from the tenant.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
)

const (
	// authPath is PocketBase's superuser auth endpoint (v0.40).
	authPath = "/api/collections/_superusers/auth-with-password"

	// collectionsPath and recordsPath are the two REST prefixes the client
	// uses: one to ensure the collection, one to read and write a record.
	collectionsPath = "/api/collections"
	recordsPath     = "/api/collections/" + stateCollection + "/records"

	// tenantBodyLimit caps a tenant response read.
	tenantBodyLimit = 1 << 20
)

// remoteStore is one tenant's data store.
type remoteStore struct {
	baseURL  string
	tenant   string
	email    string
	password string
	client   *http.Client

	mu    sync.Mutex
	token string
	ready bool
}

func newRemoteStore(config tenantConfig, client *http.Client) *remoteStore {
	return &remoteStore{
		baseURL:  config.URL,
		tenant:   config.Slug,
		email:    config.Email,
		password: config.Password,
		client:   client,
	}
}

// Create writes one new card instance to the tenant. The tenant's own id
// generator names the instance, so the id is exactly as unguessable as any
// other PocketBase record id.
func (r *remoteStore) Create(ctx context.Context, kind, owner string) (*cardState, error) {
	if err := r.ensureState(ctx); err != nil {
		return nil, err
	}
	status, body, err := r.do(ctx, http.MethodPost, recordsPath, map[string]any{
		// surface_id is the legacy required field; it names the kind now.
		surfaceField: kind,
		kindField:    kind,
		ownerField:   owner,
		countField:   0,
		leftField:    0,
		rightField:   0,
	})
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, r.statusError("create state", status, body)
	}
	return r.decodeState(body)
}

// Get reads one instance from the tenant. A 404 and a row with no known kind
// are both "unknown card instance": a pre-instance row is not a card.
func (r *remoteStore) Get(ctx context.Context, instance string) (*cardState, error) {
	if instance == "" {
		return nil, errUnknownInstance
	}
	if err := r.ensureState(ctx); err != nil {
		return nil, err
	}
	status, body, err := r.do(ctx, http.MethodGet, r.recordPath(instance), nil)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		return nil, errUnknownInstance
	}
	if status != http.StatusOK {
		return nil, r.statusError("read state", status, body)
	}
	state, err := r.decodeState(body)
	if err != nil {
		return nil, err
	}
	if !knownKind(state.Kind) {
		return nil, errUnknownInstance
	}
	return state, nil
}

// Apply runs one card action on one instance. Only `op`, `step` and `side`
// are read (applyAction); any other argument — including one named `tenant` —
// is inert by construction.
func (r *remoteStore) Apply(ctx context.Context, instance string, args map[string]any) (*cardState, error) {
	current, err := r.Get(ctx, instance)
	if err != nil {
		return nil, err
	}
	next, err := applyAction(current, args)
	if err != nil {
		return nil, err
	}
	status, body, err := r.do(ctx, http.MethodPatch, r.recordPath(instance),
		map[string]any{
			countField: next.Count,
			leftField:  next.Left,
			rightField: next.Right,
		})
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, r.statusError("write state", status, body)
	}
	return r.decodeState(body)
}

func (r *remoteStore) recordPath(instance string) string {
	return recordsPath + "/" + instance
}

// decodeState reads one tenant record into the app's own shape.
func (r *remoteStore) decodeState(body []byte) (*cardState, error) {
	var record struct {
		ID    string `json:"id"`
		Kind  string `json:"kind"`
		Count int    `json:"count"`
		Left  int    `json:"left"`
		Right int    `json:"right"`
	}
	if err := decodeJSON(body, &record); err != nil {
		return nil, fmt.Errorf("tenant %s: decode state: %w", r.tenant, err)
	}
	return &cardState{ID: record.ID, Kind: record.Kind, Count: record.Count,
		Left: record.Left, Right: record.Right}, nil
}

// ensureState makes the tenant carry a genui_state collection with every
// instance field. A stock tenant starts with none, and a tenant created by an
// earlier build lacks the instance fields, so both cases are repaired here —
// once per process, and only when the tenant's superuser accepts our
// credentials.
func (r *remoteStore) ensureState(ctx context.Context) error {
	r.mu.Lock()
	ready := r.ready
	r.mu.Unlock()
	if ready {
		return nil
	}
	status, body, err := r.do(ctx, http.MethodGet,
		collectionsPath+"/"+stateCollection, nil)
	if err != nil {
		return err
	}
	switch status {
	case http.StatusOK:
		if err := r.ensureFields(ctx, body); err != nil {
			return err
		}
		return r.markReady()
	case http.StatusNotFound:
	default:
		return r.statusError("read collection", status, body)
	}
	status, body, err = r.do(ctx, http.MethodPost, collectionsPath, map[string]any{
		"name":   stateCollection,
		"type":   "base",
		"fields": stateFieldPayloads(),
	})
	if err != nil {
		return err
	}
	if status == http.StatusOK {
		return r.markReady()
	}
	if status != http.StatusBadRequest {
		return r.statusError("create collection", status, body)
	}
	// A concurrent create won: the collection exists now, so read it back and
	// repair any field the other writer did not add.
	status, body, err = r.do(ctx, http.MethodGet,
		collectionsPath+"/"+stateCollection, nil)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return r.statusError("read collection", status, body)
	}
	if err := r.ensureFields(ctx, body); err != nil {
		return err
	}
	return r.markReady()
}

// ensureFields adds the instance fields a pre-existing collection lacks. The
// tenant's field list is sent back whole — PocketBase upserts by name — so a
// repair cannot drop a field this build does not know about.
func (r *remoteStore) ensureFields(ctx context.Context, body []byte) error {
	var collection struct {
		Fields []map[string]any `json:"fields"`
	}
	if err := decodeJSON(body, &collection); err != nil {
		return fmt.Errorf("tenant %s: decode collection: %w", r.tenant, err)
	}
	have := map[string]bool{}
	for _, field := range collection.Fields {
		if name, ok := field["name"].(string); ok {
			have[name] = true
		}
	}
	missing := false
	fields := collection.Fields
	for _, spec := range stateFieldPayloads() {
		if !have[spec["name"].(string)] {
			fields = append(fields, spec)
			missing = true
		}
	}
	if !missing {
		return nil
	}
	status, reply, err := r.do(ctx, http.MethodPatch,
		collectionsPath+"/"+stateCollection, map[string]any{"fields": fields})
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return r.statusError("update collection", status, reply)
	}
	return nil
}

// stateFieldPayloads is the REST shape of stateFields(), so the embedded
// collection and the tenant's collection cannot drift.
func stateFieldPayloads() []map[string]any {
	return []map[string]any{
		{"name": surfaceField, "type": "text", "required": true},
		{"name": counterField, "type": "number", "onlyInt": true},
		{"name": kindField, "type": "text"},
		{"name": countField, "type": "number", "onlyInt": true},
		{"name": leftField, "type": "number", "onlyInt": true},
		{"name": rightField, "type": "number", "onlyInt": true},
		{"name": ownerField, "type": "text"},
	}
}

func (r *remoteStore) markReady() error {
	r.mu.Lock()
	r.ready = true
	r.mu.Unlock()
	return nil
}

// do sends one authenticated request. PocketBase answers a stale or unusable
// token with 401 or 403, so either one drops the cached token and retries
// once with a fresh one; a second refusal is the tenant's real answer.
func (r *remoteStore) do(ctx context.Context, method, path string,
	body any) (int, []byte, error) {

	payload, err := jsonBody(body)
	if err != nil {
		return 0, nil, err
	}
	status, raw, err := r.send(ctx, method, path, payload)
	if err != nil {
		return 0, nil, err
	}
	if status != http.StatusUnauthorized && status != http.StatusForbidden {
		return status, raw, nil
	}
	r.forget()
	return r.send(ctx, method, path, payload)
}

func (r *remoteStore) send(ctx context.Context, method, path string,
	payload []byte) (int, []byte, error) {

	token, err := r.authToken(ctx)
	if err != nil {
		return 0, nil, err
	}
	return r.roundTrip(ctx, method, path, payload, token)
}

// roundTrip is the one HTTP call. It takes the token explicitly so the auth
// request itself cannot recurse back into authToken.
func (r *remoteStore) roundTrip(ctx context.Context, method, path string,
	payload []byte, token string) (int, []byte, error) {

	request, err := http.NewRequestWithContext(ctx, method, r.baseURL+path,
		bytes.NewReader(payload))
	if err != nil {
		return 0, nil, err
	}
	if len(payload) > 0 {
		request.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		request.Header.Set("Authorization", token)
	}
	response, err := r.client.Do(request)
	if err != nil {
		return 0, nil, fmt.Errorf("tenant %s: %s %s: %w",
			r.tenant, method, path, err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, tenantBodyLimit))
	if err != nil {
		return 0, nil, fmt.Errorf("tenant %s: read response: %w", r.tenant, err)
	}
	return response.StatusCode, body, nil
}

// authToken returns the cached superuser token or authenticates for one. The
// lock covers the cache only, never the HTTP call.
func (r *remoteStore) authToken(ctx context.Context) (string, error) {
	r.mu.Lock()
	token := r.token
	r.mu.Unlock()
	if token != "" {
		return token, nil
	}
	payload, err := jsonBody(map[string]string{
		"identity": r.email,
		"password": r.password,
	})
	if err != nil {
		return "", err
	}
	status, body, err := r.roundTrip(ctx, http.MethodPost, authPath, payload, "")
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", r.statusError("authenticate", status, body)
	}
	var auth struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(body, &auth); err != nil || auth.Token == "" {
		return "", fmt.Errorf("tenant %s: authenticate: no token in reply",
			r.tenant)
	}
	r.mu.Lock()
	r.token = auth.Token
	r.mu.Unlock()
	return auth.Token, nil
}

func (r *remoteStore) forget() {
	r.mu.Lock()
	r.token = ""
	r.mu.Unlock()
}

// statusError names the shortfall without echoing the tenant's body: the
// body may carry another tenant's field names, and a caller only needs the
// status.
func (r *remoteStore) statusError(step string, status int, body []byte) error {
	message := fmt.Sprintf("tenant %s: %s: status %d", r.tenant, step, status)
	if len(body) > 0 && len(body) < 200 {
		message += ": " + string(bytes.TrimSpace(body))
	}
	return fmt.Errorf("%s", message)
}

// remoteStore implements the same interface as the embedded one.
var _ dataStore = (*remoteStore)(nil)
