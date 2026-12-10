// Remote data mode (PRD 02 T4, AC-GEN-201). The counter lives in a stock
// PocketBase tenant — the same version this binary embeds — reached over its
// REST API. No custom binary, no shared database: the tenant is a tenant, and
// the app is a client of it.
//
// The client authenticates as a tenant superuser, caches the token and
// re-authenticates when the tenant stops accepting it. The token is the only
// state it keeps; the count always comes from the tenant.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"

	"github.com/bachkukkik/mcp-genui-explorer/genui"
)

const (
	// stateRecordID is the one genui_state row, fixed so a read is one GET
	// and a write is one PATCH — no filter, no list, no ordering.
	stateRecordID = "genuistate00001"

	// authPath is PocketBase's superuser auth endpoint (v0.40).
	authPath = "/api/collections/_superusers/auth-with-password"

	// collectionsPath and recordsPath are the two REST prefixes the client
	// uses: one to ensure the collection, one to read and write the row.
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

// stateRecord is the subset of the genui_state row this app reads.
type stateRecord struct {
	ID      string `json:"id"`
	Counter int    `json:"counter"`
}

// Count reads the tenant's count.
func (r *remoteStore) Count(ctx context.Context) (int, error) {
	record, err := r.record(ctx)
	if err != nil {
		return 0, err
	}
	return record.Counter, nil
}

// Apply runs one card action on the tenant and returns the new count. Only
// `op` and `step` are read (genui.CountFromContext); any other argument —
// including one named `tenant` — is inert by construction.
func (r *remoteStore) Apply(ctx context.Context, args map[string]any) (int, error) {
	record, err := r.record(ctx)
	if err != nil {
		return 0, err
	}
	count := record.Counter
	if op, _ := args["op"].(string); op == "reset" {
		count = 0
	} else {
		count += genui.CountFromContext(args)
	}
	status, body, err := r.do(ctx, http.MethodPatch, r.recordPath(),
		map[string]any{"counter": count})
	if err != nil {
		return 0, err
	}
	if status != http.StatusOK {
		return 0, r.statusError("write state", status, body)
	}
	updated := stateRecord{}
	if err := decodeJSON(body, &updated); err != nil {
		return 0, fmt.Errorf("tenant %s: decode state: %w", r.tenant, err)
	}
	return updated.Counter, nil
}

func (r *remoteStore) recordPath() string {
	return recordsPath + "/" + stateRecordID
}

// record reads the one row, creating it on first use. A concurrent first
// request can race the create; the loser's 400 is answered by re-reading,
// which is cheaper than a lock across two tenants.
func (r *remoteStore) record(ctx context.Context) (*stateRecord, error) {
	if err := r.ensureState(ctx); err != nil {
		return nil, err
	}
	status, body, err := r.do(ctx, http.MethodGet, r.recordPath(), nil)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		status, body, err = r.createRecord(ctx)
		if err != nil {
			return nil, err
		}
	}
	if status != http.StatusOK {
		return nil, r.statusError("read state", status, body)
	}
	record := stateRecord{}
	if err := decodeJSON(body, &record); err != nil {
		return nil, fmt.Errorf("tenant %s: decode state: %w", r.tenant, err)
	}
	return &record, nil
}

// createRecord writes the row at the fixed id. A 400 means someone else
// created it first, so the read is retried once.
func (r *remoteStore) createRecord(ctx context.Context) (int, []byte, error) {
	payload := map[string]any{
		"id":         stateRecordID,
		"surface_id": genui.SurfaceID,
		"counter":    0,
	}
	status, body, err := r.do(ctx, http.MethodPost, recordsPath, payload)
	if err != nil {
		return 0, nil, err
	}
	if status == http.StatusBadRequest {
		return r.do(ctx, http.MethodGet, r.recordPath(), nil)
	}
	return status, body, nil
}

// ensureState makes the tenant carry a genui_state base collection. A stock
// tenant starts with none, so the first data access creates it — once per
// process, and only when the tenant's superuser accepts our credentials.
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
		return r.markReady()
	case http.StatusNotFound:
	default:
		return r.statusError("read collection", status, body)
	}
	payload := map[string]any{
		"name": stateCollection,
		"type": "base",
		"fields": []any{
			map[string]any{"name": surfaceField, "type": "text", "required": true},
			map[string]any{"name": counterField, "type": "number", "onlyInt": true},
		},
	}
	status, body, err = r.do(ctx, http.MethodPost, collectionsPath, payload)
	if err != nil {
		return err
	}
	if status == http.StatusOK {
		return r.markReady()
	}
	if status != http.StatusBadRequest {
		return r.statusError("create collection", status, body)
	}
	// A concurrent create won: the collection exists now, so this is fine.
	return r.markReady()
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
