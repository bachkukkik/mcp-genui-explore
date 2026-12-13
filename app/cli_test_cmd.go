// genui test — the tiers, wrapped rather than reimplemented.
//
// The runners are the repository's own: pytest under tests/, `go test ./...`
// in app/, the e2e drivers in the order tests/run.sh documents, and a /health
// smoke probe. A failing tier does not stop the next one, so one red tier
// never hides another.
package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

const (
	// stepTimeout bounds one subprocess, so a hung runner cannot wedge an
	// agent that is waiting on the CLI.
	stepTimeout = 15 * time.Minute
	// maxFailureLines keeps a failure record short enough to read.
	maxFailureLines = 4
)

// tierRecord is one tier's result, and one element of the JSON payload.
type tierRecord struct {
	Tier       string   `json:"tier"`
	Status     string   `json:"status"`
	DurationMS int64    `json:"duration_ms"`
	Failures   []string `json:"failures"`
}

// tierStep is one subprocess: a label for the report, a directory, argv.
type tierStep struct {
	label string
	dir   string
	argv  []string
}

func newTestCmd(env *cliEnv) *cobra.Command {
	return &cobra.Command{
		Use:   "test <tier>",
		Short: "Run unit, integration, e2e, smoke or all",
		Long: "Wraps the existing runners: unit is pytest tests/unit plus " +
			"`go test ./...` in app/, integration is pytest " +
			"tests/integration, e2e is the four drivers from tests/run.sh " +
			"in order, smoke is GET /health on --base-url, and all is " +
			"unit, integration, smoke.",
		Args: exactArgs(1, "test <unit|integration|e2e|smoke|all>"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTiers(env, args[0])
		},
	}
}

func runTiers(env *cliEnv, tier string) error {
	var order []string
	switch tier {
	case "all":
		order = []string{"unit", "integration", "smoke"}
	case "unit", "integration", "e2e", "smoke":
		order = []string{tier}
	default:
		return usagef("unknown tier %q (unit, integration, e2e, "+
			"smoke, all)", tier)
	}
	root := repoRoot()
	if root == "" {
		return failedf("test: run inside the repository")
	}
	records := make([]tierRecord, 0, len(order))
	for _, name := range order {
		records = append(records, runTier(env, root, name))
	}
	return env.tierReport(records)
}

func runTier(env *cliEnv, root, name string) tierRecord {
	start := time.Now()
	var failures []string
	switch name {
	case "unit":
		failures = runSteps(env, unitSteps(root))
	case "integration":
		failures = runSteps(env, integrationSteps(root))
	case "e2e":
		failures = runSteps(env, e2eSteps(root))
	case "smoke":
		failures = smokeCheck(env)
	}
	record := tierRecord{
		Tier:       name,
		Status:     "ok",
		DurationMS: time.Since(start).Milliseconds(),
		Failures:   failures,
	}
	if len(failures) > 0 {
		record.Status = "fail"
	}
	return record
}

func unitSteps(root string) []tierStep {
	return []tierStep{
		{label: "pytest tests/unit", dir: root,
			argv: []string{"python3", "-m", "pytest", "tests/unit"}},
		{label: "go test ./...", dir: filepath.Join(root, "app"),
			argv: []string{goCommand(), "test", "./..."}},
	}
}

func integrationSteps(root string) []tierStep {
	return []tierStep{
		{label: "pytest tests/integration", dir: root,
			argv: []string{"python3", "-m", "pytest",
				"tests/integration"}},
	}
}

// e2eSteps is tests/run.sh's order. identity_e2e reuses the image genui_e2e
// builds, hence --skip-build.
func e2eSteps(root string) []tierStep {
	return []tierStep{
		{label: "genui_e2e", dir: root,
			argv: []string{"python3", "tests/e2e/genui_e2e.py"}},
		{label: "identity_e2e", dir: root,
			argv: []string{"python3", "tests/e2e/identity_e2e.py",
				"--skip-build"}},
		{label: "admin_e2e", dir: root,
			argv: []string{"python3", "tests/e2e/admin_e2e.py"}},
		{label: "instances_e2e", dir: root,
			argv: []string{"python3", "tests/e2e/instances_e2e.py"}},
	}
}

// goCommand prefers PATH, then the toolchain location the README exports.
// A CLI invoked from a minimal environment must still find go.
func goCommand() string {
	if path, err := exec.LookPath("go"); err == nil {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "go"
	}
	candidate := filepath.Join(home, ".local", "go", "bin", "go")
	if _, err := os.Stat(candidate); err == nil {
		return candidate
	}
	return "go"
}

// runSteps runs every step of one tier and collects failures instead of
// stopping at the first: the later steps are independent runners.
func runSteps(env *cliEnv, steps []tierStep) []string {
	failures := make([]string, 0)
	for _, step := range steps {
		output, err := runStep(env, step)
		if err != nil {
			failures = append(failures,
				describeFailure(step, output, err)...)
		}
	}
	return failures
}

func runStep(env *cliEnv, step tierStep) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), stepTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, step.argv[0], step.argv[1:]...)
	cmd.Dir = step.dir
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	err := cmd.Run()
	// Progress belongs on stderr in every output mode; stdout stays data.
	fmt.Fprint(env.err, output.String())
	if ctx.Err() == context.DeadlineExceeded {
		return output.String(),
			fmt.Errorf("timed out after %s", stepTimeout)
	}
	return output.String(), err
}

func describeFailure(step tierStep, output string, err error) []string {
	detail := err.Error()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		detail = "exit " + strconv.Itoa(exit.ExitCode())
	}
	lines := []string{step.label + ": " + detail}
	return append(lines, tailLines(output, maxFailureLines)...)
}

// tailLines returns the last n non-empty lines, trimmed to a readable width.
func tailLines(output string, n int) []string {
	all := strings.Split(strings.TrimRight(output, "\n"), "\n")
	kept := make([]string, 0, n)
	for i := len(all) - 1; i >= 0 && len(kept) < n; i-- {
		line := strings.TrimSpace(all[i])
		if line == "" {
			continue
		}
		if len(line) > 200 {
			line = line[:200]
		}
		kept = append(kept, line)
	}
	for i, j := 0, len(kept)-1; i < j; i, j = i+1, j-1 {
		kept[i], kept[j] = kept[j], kept[i]
	}
	return kept
}

// smokeCheck is the one tier that talks HTTP instead of running a runner.
func smokeCheck(env *cliEnv) []string {
	status, _, err := env.request(http.MethodGet, "/health", nil)
	if err != nil {
		return []string{err.Error()}
	}
	if status != http.StatusOK {
		return []string{fmt.Sprintf("GET /health: HTTP %d", status)}
	}
	return []string{}
}

// tierReport writes the records and returns the exit status: one failed tier
// means exit 1, and the Reported flag keeps the entry point quiet because
// this method already wrote the result.
func (e *cliEnv) tierReport(records []tierRecord) error {
	failed := false
	rows := make([][]string, 0, len(records))
	for _, record := range records {
		if record.Status != "ok" {
			failed = true
		}
		rows = append(rows, []string{
			record.Tier, record.Status,
			strconv.FormatInt(record.DurationMS, 10),
			strings.Join(record.Failures, "; "),
		})
	}
	payload := map[string]any{"tiers": records}
	if e.opts.json {
		if failed {
			if err := e.emitFail("tier-failed", "one or more tiers failed",
				payload); err != nil {
				return err
			}
		} else if err := e.emitOK(payload); err != nil {
			return err
		}
	} else if e.opts.plain {
		e.writeRows(rows)
	} else {
		for _, record := range records {
			fmt.Fprintf(e.out, "%s\t%s\t%dms\n", record.Tier,
				record.Status, record.DurationMS)
		}
		for _, record := range records {
			for _, line := range record.Failures {
				fmt.Fprintf(e.err, "%s: %s\n", record.Tier, line)
			}
		}
	}
	if failed {
		return &cliError{Code: exitFailure, ID: "tier-failed",
			Message: "one or more tiers failed", Reported: true}
	}
	return nil
}
