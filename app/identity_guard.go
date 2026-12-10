// Role- and tenant-write guard (PRD 08 AC-GEN-137, PRD 02 AC-GEN-202).
// `roles` decides every authorize() gate and `tenant` decides which tenant's
// data a request reads, so the records API must never let a caller grant
// itself either. Two layers: the users collection rules forbid `roles` and
// `tenant` in a self-update, and the request hooks reject any change to
// either that did not come from a superuser.
package main

import "github.com/pocketbase/pocketbase/core"

// usersUpdateRule keeps self-service profile edits working while refusing a
// body that carries `roles` or `tenant`. PocketBase v0.40 resolves `:isset`
// to SQL TRUE/FALSE, so a missing key satisfies `= false` and a present one
// fails.
const usersUpdateRule = "id = @request.auth.id && " +
	"@request.body.roles:isset = false && @request.body.tenant:isset = false"

// ensureUsersRules applies the rules on every boot, idempotently: nil
// CreateRule means only a superuser may create a user, so public signup and
// auth-with-oauth2 createData are both closed. Existing deployments are
// corrected on restart rather than only when the roles field is first added.
func ensureUsersRules(app core.App) error {
	users, err := app.FindCollectionByNameOrId(usersCollection)
	if err != nil {
		return err
	}
	if users.CreateRule == nil && users.UpdateRule != nil &&
		*users.UpdateRule == usersUpdateRule {
		return nil
	}
	users.CreateRule = nil
	rule := usersUpdateRule
	users.UpdateRule = &rule
	return app.Save(users)
}

// bindUsersGuards rejects a `roles` or `tenant` change unless the request is
// a superuser. Direct app.Save calls (the bootstrap seed, the admin API,
// tests) never reach a request hook, so this server's own code keeps writing
// both.
func bindUsersGuards(app core.App) {
	app.OnRecordCreateRequest(usersCollection).BindFunc(
		func(e *core.RecordRequestEvent) error {
			if e.HasSuperuserAuth() {
				return e.Next()
			}
			if len(e.Record.GetStringSlice(rolesField)) > 0 {
				return e.BadRequestError("roles can only be set by a superuser", nil)
			}
			if e.Record.GetString(tenantField) != "" {
				return e.BadRequestError("tenant can only be set by a superuser", nil)
			}
			return e.Next()
		})
	app.OnRecordUpdateRequest(usersCollection).BindFunc(
		func(e *core.RecordRequestEvent) error {
			if e.HasSuperuserAuth() {
				return e.Next()
			}
			if rolesChanged(e.Record) {
				return e.BadRequestError("roles can only be changed by a superuser", nil)
			}
			if tenantChanged(e.Record) {
				return e.BadRequestError("tenant can only be changed by a superuser", nil)
			}
			return e.Next()
		})
}

// rolesChanged compares the submitted roles with the stored ones. Order is
// ignored because the select value is a set, not a sequence.
func rolesChanged(record *core.Record) bool {
	now := record.GetStringSlice(rolesField)
	before := record.Original().GetStringSlice(rolesField)
	if len(now) != len(before) {
		return true
	}
	seen := make(map[string]int, len(before))
	for _, role := range before {
		seen[role]++
	}
	for _, role := range now {
		if seen[role] == 0 {
			return true
		}
		seen[role]--
	}
	return false
}

// tenantChanged compares the submitted tenant with the stored one.
func tenantChanged(record *core.Record) bool {
	return record.GetString(tenantField) != record.Original().GetString(tenantField)
}
