// The standalone renderer's JSON API (S5). Every handler is a plain
// http.HandlerFunc — PocketBase supplies the path values, and the unit tier
// drives it with httptest — and every one resolves identity from the browser
// session cookie or a bearer token.
//
// The routes are instance-scoped: POST /api/genui/instances makes a card,
// GET /api/genui/instances/{id} reads one, POST .../action moves one, and
// GET .../events holds a server-sent-event stream open on one. Knowing an id
// is what lets a principal reach it; the role gate is still per kind.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/pocketbase/pocketbase/core"
)

const (
	instancesPath = "/api/genui/instances"

	// streamPing keeps an idle stream alive through a proxy that drops a
	// connection carrying no bytes for 30 s.
	streamPing = 25 * time.Second

	// maxStreams caps the concurrent streams of one process. A browser tab is
	// one stream, so 64 is far above a demo's fan-out and far below a socket
	// problem.
	maxStreams = 64
)

// webAPI holds the three collaborators every handler needs.
type webAPI struct {
	auth *authenticator
	ids  *identityStore
	data *dataPlane
}

func registerWebAPI(se *core.ServeEvent, auth *authenticator,
	ids *identityStore, data *dataPlane) {

	api := &webAPI{auth: auth, ids: ids, data: data}
	se.Router.POST(instancesPath, serve(api.create))
	se.Router.GET(instancesPath+"/{id}", serve(api.get))
	se.Router.POST(instancesPath+"/{id}/action", serve(api.action))
	se.Router.GET(instancesPath+"/{id}/events", serve(api.events))
	se.Router.GET("/api/genui/apps", serve(api.apps))
}

// create makes one new card instance of the requested kind.
func (a *webAPI) create(w http.ResponseWriter, r *http.Request) {
	p := a.auth.resolve(r)
	if p == nil {
		writeWebUnauthorized(w)
		return
	}
	var body struct {
		Kind string `json:"kind"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil &&
		!errors.Is(err, io.EOF) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json body"})
		return
	}
	kind := body.Kind
	if kind == "" {
		kind = cardKindDefault
	}
	if !knownKind(kind) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "unknown card kind"})
		return
	}
	// View, not act: opening the page is how a viewer gets a card to look at.
	// The buttons inside it still pass the act gate on every action.
	if allow, required := a.ids.authorize(p.account(), kind, actionView); !allow {
		writeForbidden(w, kind, actionView, required)
		return
	}
	store, ok := storeForWeb(w, a.data, p)
	if !ok {
		return
	}
	state, err := store.Create(r.Context(), kind, p.ID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError,
			map[string]any{"error": "state write failed"})
		return
	}
	writeJSON(w, http.StatusOK, instanceBody(state, state.Card()))
}

// get reads one instance. The store is asked before the gate because the
// card's kind decides which app gates it; an unknown id leaks nothing.
func (a *webAPI) get(w http.ResponseWriter, r *http.Request) {
	p := a.auth.resolve(r)
	if p == nil {
		writeWebUnauthorized(w)
		return
	}
	store, ok := storeForWeb(w, a.data, p)
	if !ok {
		return
	}
	state, err := store.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		instanceMissing(w, err)
		return
	}
	if allow, required := a.ids.authorize(p.account(), state.Kind, actionView); !allow {
		writeForbidden(w, state.Kind, actionView, required)
		return
	}
	writeJSON(w, http.StatusOK, instanceBody(state, state.Card()))
}

// action applies one button action to one instance.
func (a *webAPI) action(w http.ResponseWriter, r *http.Request) {
	p := a.auth.resolve(r)
	if p == nil {
		writeWebUnauthorized(w)
		return
	}
	var body struct {
		Op   string `json:"op"`
		Side string `json:"side"`
		Step *int   `json:"step"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json body"})
		return
	}
	store, ok := storeForWeb(w, a.data, p)
	if !ok {
		return
	}
	id := r.PathValue("id")
	state, err := store.Get(r.Context(), id)
	if err != nil {
		instanceMissing(w, err)
		return
	}
	if allow, required := a.ids.authorize(p.account(), state.Kind, actionAct); !allow {
		writeForbidden(w, state.Kind, actionAct, required)
		return
	}
	args := map[string]any{"op": body.Op}
	if body.Step != nil {
		args["step"] = *body.Step
	}
	if body.Side != "" {
		args["side"] = body.Side
	}
	next, err := store.Apply(r.Context(), id, args)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, instanceBody(next, next.Patch()))
}

// events holds one server-sent-event stream open on one instance. The
// connection is authorised before a byte of the stream is written.
func (a *webAPI) events(w http.ResponseWriter, r *http.Request) {
	p := a.auth.resolve(r)
	if p == nil {
		writeWebUnauthorized(w)
		return
	}
	store, ok := storeForWeb(w, a.data, p)
	if !ok {
		return
	}
	id := r.PathValue("id")
	state, err := store.Get(r.Context(), id)
	if err != nil {
		instanceMissing(w, err)
		return
	}
	if allow, required := a.ids.authorize(p.account(), state.Kind, actionView); !allow {
		writeForbidden(w, state.Kind, actionView, required)
		return
	}
	channel, cancel, ok := a.data.events.subscribe(id)
	if !ok {
		writeJSON(w, http.StatusServiceUnavailable,
			map[string]any{"error": "too many event streams"})
		return
	}
	defer cancel()

	header := w.Header()
	header.Set("Content-Type", "text/event-stream")
	header.Set("Cache-Control", "no-store")
	header.Set("Connection", "keep-alive")
	// A reverse proxy that buffers would hold every event until the stream
	// closed, which is never: ask nginx not to.
	header.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	flush := func() {
		if flusher != nil {
			flusher.Flush()
		}
	}
	flush()

	ping := time.NewTicker(streamPing)
	defer ping.Stop()
	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ping.C:
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
				return
			}
			flush()
		case payload, open := <-channel:
			if !open {
				return
			}
			if _, err := fmt.Fprintf(w, "event: a2ui\ndata: %s\n\n", payload); err != nil {
				return
			}
			flush()
		}
	}
}

// apps lists the apps the principal may see, which the page's toolbar does
// not use yet but the console and the tests do.
func (a *webAPI) apps(w http.ResponseWriter, r *http.Request) {
	p := a.auth.resolve(r)
	if p == nil {
		writeWebUnauthorized(w)
		return
	}
	apps, err := a.ids.visibleApps(p.account())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError,
			map[string]any{"error": "app list failed"})
		return
	}
	rows := make([]map[string]any, 0, len(apps))
	for _, app := range apps {
		actions := []string{actionView}
		if allow, _ := a.ids.authorize(p.account(), app.Slug, actionAct); allow {
			actions = append(actions, actionAct)
		}
		rows = append(rows, map[string]any{
			"slug": app.Slug, "title": app.Title, "actions": actions,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"apps": rows})
}

// instanceBody is the one JSON shape the page reads: the id it attaches
// with, the kind it renders and the A2UI messages to apply.
func instanceBody(state *cardState, messages []any) map[string]any {
	return map[string]any{
		"instance": state.ID,
		"kind":     state.Kind,
		"a2ui":     messages,
	}
}

// instanceMissing answers an unknown id as 404 with the store's own wording.
func instanceMissing(w http.ResponseWriter, err error) {
	if errors.Is(err, errUnknownInstance) {
		writeJSON(w, http.StatusNotFound,
			map[string]any{"error": errUnknownInstance.Error()})
		return
	}
	writeJSON(w, http.StatusInternalServerError,
		map[string]any{"error": "state read failed"})
}

// storeForWeb resolves the request's data store and, in remote mode without
// an assignment, answers 403 itself with the resolver's denial.
func storeForWeb(w http.ResponseWriter, data *dataPlane,
	p *principal) (dataStore, bool) {

	store, err := data.storeFor(p)
	if err != nil {
		writeJSONError(w, http.StatusForbidden, err.Error())
		return nil, false
	}
	return store, true
}
