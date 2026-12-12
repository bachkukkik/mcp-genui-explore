// Data mode (PRD 02 "Data mode", AC-GEN-201): one interface for the app's
// data, two implementations, and one resolver from identity to store.
// Embedded mode serves it from this process's PocketBase. Remote mode serves
// it from a stock PocketBase tenant over REST. The tenant is read from the
// authenticated principal only — never from a request parameter, header or
// tool argument — so one deployment can serve several tenants without a
// caller being able to name one.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/pocketbase/pocketbase/core"

	"github.com/bachkukkik/mcp-genui-explore/genui"
)

// cardState is one card instance. Its record id IS the instance id, so the id
// is both the handle a placement attaches with and the key the store reads.
type cardState struct {
	ID    string
	Kind  string
	Count int
	Left  int
	Right int
}

// Card is the whole A2UI payload for this instance at its current values.
func (c *cardState) Card() []any {
	if c.Kind == genui.KindMindlink {
		return genui.MindlinkCard(c.ID, c.Left, c.Right)
	}
	return genui.Card(c.ID, c.Count)
}

// Patch is the one-message-list update an action returns: a counter patches
// `/count`, a mind-link patches `/left` and `/right` together.
func (c *cardState) Patch() []any {
	if c.Kind == genui.KindMindlink {
		return genui.MindlinkUpdate(c.Left, c.Right)
	}
	return genui.CountUpdate(c.Count)
}

// dataStore is the whole app-data surface, one card instance at a time. The
// interface is three methods wide and both modes implement it.
type dataStore interface {
	Create(ctx context.Context, kind, owner string) (*cardState, error)
	Get(ctx context.Context, instance string) (*cardState, error)
	Apply(ctx context.Context, instance string, args map[string]any) (*cardState, error)
}

// errUnknownInstance is the one answer for an id the store does not hold. It
// names no record, so a caller cannot probe ids for existence.
var errUnknownInstance = errors.New("unknown card instance")

// errNoTenant is the denial a principal with no tenant assignment gets in
// remote mode. It names no tenant, so it leaks nothing.
var errNoTenant = errors.New("no tenant assigned")

// knownKind reports whether a row's kind is one this app can build. A kind
// doubles as its catalogue slug, so one vocabulary names the card, its row
// and its role gate.
func knownKind(kind string) bool {
	return kind == genui.KindCounter || kind == genui.KindMindlink
}

// applyAction is the whole state machine, shared by both stores so the
// embedded and remote modes cannot drift. The step is clamped 1..100 by
// genui.CountFromContext; a bump moves one half and sets the other equal, so
// the two halves of a mind-link can never disagree after a write.
func applyAction(state *cardState, args map[string]any) (*cardState, error) {
	op, _ := args["op"].(string)
	next := *state
	switch state.Kind {
	case genui.KindCounter:
		if op != genui.OpIncrement {
			return nil, fmt.Errorf("counter does not support op %q", op)
		}
		next.Count = state.Count + genui.CountFromContext(args)
		return &next, nil
	case genui.KindMindlink:
		if op != genui.OpBump {
			return nil, fmt.Errorf("mindlink does not support op %q", op)
		}
		switch side, _ := args["side"].(string); side {
		case "left":
			next.Left = state.Left + 1
			next.Right = next.Left
		case "right":
			next.Right = state.Right + 1
			next.Left = next.Right
		default:
			return nil, fmt.Errorf("mindlink bump needs side left|right")
		}
		return &next, nil
	default:
		return nil, fmt.Errorf("unknown card kind %q", state.Kind)
	}
}

// dataPlane holds both modes: the embedded store is always built, because
// embedded mode is the default and the control plane (identity) is embedded
// even when the app data is remote. It also owns the event hub the standalone
// page subscribes to.
type dataPlane struct {
	embedded      dataStore
	tenants       *tenantRegistry
	serviceTenant string
	events        *hub
}

// newDataPlane builds the plane. With no tenant configured the plane is
// embedded-only and behaves exactly as before this file existed.
func newDataPlane(app core.App, tenants *tenantRegistry) (*dataPlane, error) {
	events := newHub()
	embedded, err := newStore(app, events)
	if err != nil {
		return nil, err
	}
	plane := &dataPlane{embedded: embedded, tenants: tenants, events: events}
	if tenants == nil || tenants.empty() {
		return plane, nil
	}
	plane.serviceTenant = strings.TrimSpace(os.Getenv(serviceTenantEnv))
	if plane.serviceTenant != "" && !tenants.configured(plane.serviceTenant) {
		return nil, fmt.Errorf("%s=%q is not a configured tenant",
			serviceTenantEnv, plane.serviceTenant)
	}
	return plane, nil
}

// remote reports whether the plane serves app data from tenants. The admin
// console asks so it can show the tenant select only where it means anything.
func (d *dataPlane) remote() bool {
	return d != nil && d.tenants != nil && !d.tenants.empty()
}

// tenantSlugs is the admin select's vocabulary. Empty in embedded mode, so
// the console shows no tenant column there.
func (d *dataPlane) tenantSlugs() []string {
	if !d.remote() {
		return nil
	}
	return d.tenants.Slugs
}

// acceptsTenant reports whether slug is a legal assignment: empty (no
// tenant) or one of this deployment's configured tenants.
func (d *dataPlane) acceptsTenant(slug string) bool {
	if slug == "" {
		return true
	}
	return d.remote() && d.tenants.configured(slug)
}

// storeFor is the one principal -> data mapping in the app; every surface
// calls it and nothing else chooses a store. In remote mode the tenant comes
// from the principal's user record, or from GENUI_SERVICE_TENANT for the
// static service principal. A principal that resolves to no configured
// tenant is denied rather than defaulted.
func (d *dataPlane) storeFor(p *principal) (dataStore, error) {
	if !d.remote() {
		return d.embedded, nil
	}
	if p == nil {
		return nil, errNoTenant
	}
	slug := p.Tenant
	if p.kind == kindService {
		slug = d.serviceTenant
	}
	return d.tenants.store(slug)
}
