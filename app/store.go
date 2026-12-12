// The embedded data store: one PocketBase collection where every shown card
// is one record, and the record id is the instance id. This is the default
// data mode (PRD 02), and the only mode that publishes live updates — a
// remote tenant is read and written through REST and pushes nothing (docs/13).
package main

import (
	"context"
	"fmt"

	"github.com/pocketbase/pocketbase/core"

	"github.com/bachkukkik/mcp-genui-explore/genui"
)

const (
	// stateCollection holds one record per card instance. PocketBase owns the
	// storage (PRD 01 P3): a card's state lives in a collection, not in a Go
	// variable.
	stateCollection = "genui_state"

	// surfaceField and counterField are the legacy single-counter fields. They
	// stay (the collection is additive, and the field is required) but are
	// never read or written as state again.
	surfaceField = "surface_id"
	counterField = "counter"

	kindField  = "kind"
	countField = "count"
	leftField  = "left"
	rightField = "right"
	ownerField = "owner"
)

// stateFields is the whole collection shape. One list feeds both the create
// path and the upgrade path, so an existing collection and a fresh one can
// never disagree.
func stateFields() []core.Field {
	return []core.Field{
		&core.TextField{Name: surfaceField, Required: true},
		&core.NumberField{Name: counterField, OnlyInt: true},
		&core.TextField{Name: kindField},
		&core.NumberField{Name: countField, OnlyInt: true},
		&core.NumberField{Name: leftField, OnlyInt: true},
		&core.NumberField{Name: rightField, OnlyInt: true},
		&core.TextField{Name: ownerField},
	}
}

// store keeps card instances in this process's PocketBase: embedded data
// mode, the default and the only mode before tenants existed.
type store struct {
	app    core.App
	events *hub
}

// newStore creates the collection, or adds the instance fields to one that
// predates them, idempotently.
func newStore(app core.App, events *hub) (*store, error) {
	if _, err := ensureState(app); err != nil {
		return nil, err
	}
	return &store{app: app, events: events}, nil
}

// ensureState creates genui_state when missing and adds any field an older
// collection lacks. A second call changes nothing.
func ensureState(app core.App) (*core.Collection, error) {
	collection, err := app.FindCollectionByNameOrId(stateCollection)
	if err != nil {
		collection = core.NewBaseCollection(stateCollection)
		collection.Fields.Add(stateFields()...)
		if err := app.Save(collection); err != nil {
			return nil, fmt.Errorf("create %s collection: %w", stateCollection, err)
		}
		return collection, nil
	}
	added := false
	for _, field := range stateFields() {
		if collection.Fields.GetByName(field.GetName()) == nil {
			collection.Fields.Add(field)
			added = true
		}
	}
	if added {
		if err := app.Save(collection); err != nil {
			return nil, fmt.Errorf("add fields to %s: %w", stateCollection, err)
		}
	}
	return collection, nil
}

// Create writes one new card instance and publishes it, so a stream already
// open on that id sees the card without a reload.
func (s *store) Create(_ context.Context, kind, owner string) (*cardState, error) {
	collection, err := ensureState(s.app)
	if err != nil {
		return nil, err
	}
	record := core.NewRecord(collection)
	// surface_id is the legacy required field: it names the card kind now,
	// which keeps a record valid for a reader that still looks at it.
	record.Set(surfaceField, kind)
	record.Set(kindField, kind)
	record.Set(ownerField, owner)
	record.Set(countField, 0)
	record.Set(leftField, 0)
	record.Set(rightField, 0)
	if err := s.app.Save(record); err != nil {
		return nil, err
	}
	state := stateFromRecord(record)
	s.events.publish(state.ID, state.Card())
	return state, nil
}

// Get reads one instance. The legacy single-counter row carries no kind and
// is therefore not an instance: it answers exactly like an unknown id.
func (s *store) Get(_ context.Context, instance string) (*cardState, error) {
	if instance == "" {
		return nil, errUnknownInstance
	}
	record, err := s.app.FindRecordById(stateCollection, instance)
	if err != nil {
		return nil, errUnknownInstance
	}
	state := stateFromRecord(record)
	if !knownKind(state.Kind) {
		return nil, errUnknownInstance
	}
	return state, nil
}

// Apply runs one card action on one instance and returns the new state.
func (s *store) Apply(ctx context.Context, instance string, args map[string]any) (*cardState, error) {
	record, err := s.app.FindRecordById(stateCollection, instance)
	if err != nil {
		return nil, errUnknownInstance
	}
	next, err := applyAction(stateFromRecord(record), args)
	if err != nil {
		return nil, err
	}
	record.Set(countField, next.Count)
	record.Set(leftField, next.Left)
	record.Set(rightField, next.Right)
	if err := s.app.Save(record); err != nil {
		return nil, err
	}
	s.events.publish(instance, next.Patch())
	return next, nil
}

func stateFromRecord(record *core.Record) *cardState {
	return &cardState{
		ID:    record.Id,
		Kind:  record.GetString(kindField),
		Count: record.GetInt(countField),
		Left:  record.GetInt(leftField),
		Right: record.GetInt(rightField),
	}
}

// backendOf is a compile-time assertion that the embedded store is a
// dataStore, so a signature change breaks the build here rather than at a
// call site.
var _ dataStore = (*store)(nil)

// cardKindDefault is the kind a fresh instance gets when a caller names none.
const cardKindDefault = genui.KindCounter
