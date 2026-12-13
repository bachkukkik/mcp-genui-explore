// genui roles — user administration over the /api/admin JSON API.
//
// ls reads GET /api/admin/users. grant and revoke read that list, resolve the
// person by id or email, then PUT the full role set to
// /api/admin/users/{id}/roles, because that endpoint replaces roles rather
// than adding one. A missing or rejected credential exits 3 before a write.
package main

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/spf13/cobra"
)

const adminUsersPath = "/api/admin/users"

func newRolesCmd(env *cliEnv) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "roles",
		Short: "List and change user roles",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return groupRun(env, cmd)
		},
	}
	cmd.AddCommand(
		&cobra.Command{
			Use:   "ls",
			Short: "List users with their roles and tenant",
			Args:  noArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				return rolesList(env)
			},
		},
		&cobra.Command{
			Use:         "grant <user> <role>...",
			Short:       "Add one or more roles to a user",
			Args:        minArgs(2, "roles grant <user> <role>..."),
			Annotations: mutatesState(),
			RunE: func(cmd *cobra.Command, args []string) error {
				return roleChange(env, args, true)
			},
		},
		&cobra.Command{
			Use:         "revoke <user> <role>...",
			Short:       "Remove one or more roles from a user",
			Args:        minArgs(2, "roles revoke <user> <role>..."),
			Annotations: mutatesState(),
			RunE: func(cmd *cobra.Command, args []string) error {
				return roleChange(env, args, false)
			},
		},
	)
	return cmd
}

func rolesList(env *cliEnv) error {
	users, err := adminUsers(env)
	if err != nil {
		return err
	}
	rows := make([][]string, 0, len(users))
	for _, u := range users {
		rows = append(rows, roleRow(u))
	}
	return env.report(map[string]any{"users": users}, rows, func() {
		for _, row := range rows {
			fmt.Fprintln(env.out, strings.Join(row, "\t"))
		}
	})
}

func roleRow(u adminUserJSON) []string {
	return []string{u.ID, u.Email, strings.Join(u.Roles, ","), u.Tenant}
}

func adminUsers(env *cliEnv) ([]adminUserJSON, error) {
	if err := env.requireToken(); err != nil {
		return nil, err
	}
	status, raw, err := env.request(http.MethodGet, adminUsersPath, nil)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, statusError(http.MethodGet, adminUsersPath, status, raw)
	}
	var body struct {
		Users []adminUserJSON `json:"users"`
	}
	if err := decodeBody(raw, &body); err != nil {
		return nil, err
	}
	return body.Users, nil
}

// roleChange is grant and revoke: resolve one user, merge the requested
// roles into the current set, and PUT the whole set back.
func roleChange(env *cliEnv, args []string, add bool) error {
	who, wanted := args[0], args[1:]
	if env.opts.dryRun {
		target := adminUsersPath + "/{id}/roles"
		return env.preview(http.MethodPut, target,
			map[string]any{"roles": wanted})
	}
	users, err := adminUsers(env)
	if err != nil {
		return err
	}
	target, err := matchUser(users, who)
	if err != nil {
		return err
	}
	roles := mergeRoles(target.Roles, wanted, add)
	path := adminUsersPath + "/" + url.PathEscape(target.ID) + "/roles"
	status, raw, err := env.request(http.MethodPut, path,
		map[string]any{"roles": roles})
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return statusError(http.MethodPut, path, status, raw)
	}
	var updated adminUserJSON
	if err := decodeBody(raw, &updated); err != nil {
		return err
	}
	return env.report(updated, [][]string{roleRow(updated)}, func() {
		fmt.Fprintln(env.out, strings.Join(roleRow(updated), "\t"))
	})
}

// matchUser resolves an exact id or a case-insensitive email. No guess is
// made from a partial address: ambiguity would write to the wrong person.
func matchUser(users []adminUserJSON, who string) (adminUserJSON, error) {
	needle := strings.TrimSpace(who)
	for _, u := range users {
		if u.ID == needle || strings.EqualFold(u.Email, needle) {
			return u, nil
		}
	}
	return adminUserJSON{}, failedf("no user matches %q", who)
}

// mergeRoles adds or removes roles, preserving the current order and
// appending new roles in the order the caller gave them.
func mergeRoles(current, wanted []string, add bool) []string {
	keep := make(map[string]bool, len(wanted))
	for _, role := range wanted {
		keep[strings.ToLower(role)] = true
	}
	out := make([]string, 0, len(current)+len(wanted))
	seen := make(map[string]bool, len(current)+len(wanted))
	for _, role := range current {
		if !add && keep[strings.ToLower(role)] {
			continue
		}
		if !seen[role] {
			seen[role] = true
			out = append(out, role)
		}
	}
	if add {
		for _, role := range wanted {
			if !seen[role] {
				seen[role] = true
				out = append(out, role)
			}
		}
	}
	return out
}
