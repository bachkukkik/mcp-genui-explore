// genui doctor — five checks a support call would ask for first.
//
// Each check is one row: name, ok/fail, and a one-line detail. Doctor never
// changes state beyond a temporary file it removes, so it is safe to run
// against a live deployment.
package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
)

// doctorCheck is one row of the report, and one element of its JSON payload.
type doctorCheck struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

func newDoctorCmd(env *cliEnv) *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Check version, health, data dir, tenants and users",
		Long: "Runs five read-only checks: the binary version, whether the " +
			"health endpoint answers, whether the data directory is " +
			"writable, whether GENUI_TENANTS is set, and whether the users " +
			"collection is reachable with " + tokenEnv + ". One bad check " +
			"exits 1.",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runDoctor(env)
		},
	}
}

func runDoctor(env *cliEnv) error {
	checks := []doctorCheck{
		{Name: "version", OK: true, Detail: version},
		doctorHealth(env),
		doctorDataDir(),
		doctorTenants(),
		doctorUsers(env),
	}
	failed := 0
	rows := make([][]string, 0, len(checks))
	for _, check := range checks {
		if !check.OK {
			failed++
		}
		rows = append(rows, []string{check.Name, okWord(check.OK),
			check.Detail})
	}
	payload := map[string]any{"version": version, "checks": checks}
	if env.opts.json {
		message := "one or more checks failed"
		if failed > 0 {
			if err := env.emitFail("doctor-failed", message,
				payload); err != nil {
				return err
			}
		} else if err := env.emitOK(payload); err != nil {
			return err
		}
	} else if env.opts.plain {
		env.writeRows(rows)
	} else {
		for _, check := range checks {
			fmt.Fprintf(env.out, "%-10s %s  %s\n", check.Name,
				okMark(env, check.OK), check.Detail)
		}
	}
	if failed == 0 {
		return nil
	}
	return &cliError{Code: exitFailure, ID: "doctor-failed",
		Message: "one or more checks failed", Reported: true}
}

// okWord is the plain rendering of a check result: no symbols, no colour.
func okWord(ok bool) string {
	if ok {
		return "ok"
	}
	return "fail"
}

func okMark(env *cliEnv, ok bool) string {
	word := okWord(ok)
	if !env.colour() {
		return word
	}
	if ok {
		return "\x1b[32m" + word + "\x1b[0m"
	}
	return "\x1b[31m" + word + "\x1b[0m"
}

func doctorHealth(env *cliEnv) doctorCheck {
	url := env.url("/health")
	status, err := probe(url)
	if err != nil {
		return doctorCheck{Name: "health", Detail: err.Error()}
	}
	detail := fmt.Sprintf("%s: HTTP %d", url, status)
	return doctorCheck{Name: "health", OK: status == http.StatusOK,
		Detail: detail}
}

// doctorDataDir probes the PocketBase data directory. A missing directory is
// not a failure: serve creates it. What matters is that its parent is
// writable, which is exactly what the first start needs.
func doctorDataDir() doctorCheck {
	dir := os.Getenv("GENUI_DATA_DIR")
	if dir == "" {
		dir = "pb_data"
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return doctorCheck{Name: "data-dir", Detail: err.Error()}
	}
	target, note := abs, "writable"
	if info, err := os.Stat(abs); err != nil || !info.IsDir() {
		target = filepath.Dir(abs)
		note = "missing; parent writable (serve creates it)"
	}
	file, err := os.CreateTemp(target, ".genui-doctor-*")
	if err != nil {
		return doctorCheck{Name: "data-dir",
			Detail: "not writable: " + abs + ": " + err.Error()}
	}
	name := file.Name()
	_ = file.Close()
	_ = os.Remove(name)
	return doctorCheck{Name: "data-dir", OK: true,
		Detail: note + ": " + abs}
}

// doctorTenants reports the data mode. Both modes are valid, so this check
// is informational: an agent learns which mode the deployment runs.
func doctorTenants() doctorCheck {
	if os.Getenv(tenantsEnv) == "" {
		return doctorCheck{Name: "tenants", OK: true,
			Detail: tenantsEnv + " unset (embedded mode)"}
	}
	return doctorCheck{Name: "tenants", OK: true,
		Detail: tenantsEnv + " set (remote mode)"}
}

// doctorUsers asks for the users collection schema. PocketBase answers 200
// with a superuser token, 401 or 403 without one; either way the check tells
// a caller whether the collection exists and what stands in the way.
func doctorUsers(env *cliEnv) doctorCheck {
	const path = "/api/collections/users"
	status, _, err := env.request(http.MethodGet, path, nil)
	if err != nil {
		return doctorCheck{Name: "users", Detail: err.Error()}
	}
	switch status {
	case http.StatusOK:
		return doctorCheck{Name: "users", OK: true,
			Detail: "collection reachable"}
	case http.StatusUnauthorized, http.StatusForbidden:
		// Reachable, just not with this token: the collection exists, and
		// the row says what the caller would need to see its schema.
		return doctorCheck{Name: "users", OK: true,
			Detail: fmt.Sprintf("reachable; HTTP %d needs a "+
				"superuser token", status)}
	case http.StatusNotFound:
		return doctorCheck{Name: "users",
			Detail: "collection missing (HTTP 404)"}
	}
	return doctorCheck{Name: "users",
		Detail: fmt.Sprintf("unexpected HTTP %d", status)}
}
