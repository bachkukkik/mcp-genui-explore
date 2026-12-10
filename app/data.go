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
)

// dataStore is the whole app-data surface. The counter is the only data the
// app has, so the interface is two methods wide and both modes implement it.
type dataStore interface {
	Count(ctx context.Context) (int, error)
	Apply(ctx context.Context, args map[string]any) (int, error)
}

// errNoTenant is the denial a principal with no tenant assignment gets in
// remote mode. It names no tenant, so it leaks nothing.
var errNoTenant = errors.New("no tenant assigned")

// dataPlane holds both modes: the embedded store is always built, because
// embedded mode is the default and the control plane (identity) is embedded
// even when the app data is remote.
type dataPlane struct {
	embedded      dataStore
	tenants       *tenantRegistry
	serviceTenant string
}

// newDataPlane builds the plane. With no tenant configured the plane is
// embedded-only and behaves exactly as before this file existed.
func newDataPlane(app core.App, tenants *tenantRegistry) (*dataPlane, error) {
	embedded, err := newStore(app)
	if err != nil {
		return nil, err
	}
	plane := &dataPlane{embedded: embedded, tenants: tenants}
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
