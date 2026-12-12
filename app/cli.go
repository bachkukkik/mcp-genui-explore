// The genui command tree: one binary that serves the product and also
// answers an agent's questions about it. main.go stays the process entry
// point; it calls runCLI, which builds this tree.
//
// Design rule: every command is a thin shell over an HTTP endpoint or a
// script that already exists. The CLI adds no behaviour of its own, so it
// cannot drift from the server it documents.
package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// serveApp is the seam between the CLI and the server's real entry point.
// main.go owns PocketBase (it parses os.Args itself, including --http and
// --dir), so it installs this hook before calling runCLI:
//
//	serveApp = func() error { return app.Start() }
//
// PocketBase reads os.Args, so the hook must also make argv name `serve`:
// bare `genui` leaves the subcommand implicit, and PocketBase's own root
// prints help instead of starting. A nil hook is a configuration error,
// never a silent no-op: a half-wired binary must fail loudly rather than
// exit 0 having served nothing.
var serveApp func() error

// mutatesAnnotation marks a command that changes server or repository state.
// capabilities publishes it, so an agent can ask before it writes.
const mutatesAnnotation = "genui.mutates"

func mutatesState() map[string]string {
	return map[string]string{mutatesAnnotation: "true"}
}

// runCLI is the entry point main.go calls with os.Args[1:].
func runCLI(args []string) int {
	return runCLIWith(args, os.Stdout, os.Stderr)
}

// runCLIWith is runCLI with explicit streams; the unit tier drives it with
// buffers instead of the process's own file descriptors.
func runCLIWith(args []string, out, errOut io.Writer) int {
	env := newCLIEnv(out, errOut)
	root := newRootCmdWith(env)
	root.SetArgs(args)
	if err := root.Execute(); err != nil {
		return env.finish(err)
	}
	return exitOK
}

// newRootCmd builds the tree bound to the process streams.
func newRootCmd() *cobra.Command {
	return newRootCmdWith(newCLIEnv(os.Stdout, os.Stderr))
}

func newRootCmdWith(env *cliEnv) *cobra.Command {
	root := &cobra.Command{
		Use:   "genui",
		Short: "Operate the genui server from a terminal or an agent",
		Long: "genui is the agent-facing CLI of this binary.\n\n" +
			"stdout carries data, stderr carries diagnostics. " +
			"--json wraps every result in the same envelope; --plain " +
			"emits tab-separated rows. With no subcommand it serves.",
		Version:       version,
		Args:          rootArgs,
		SilenceErrors: true,
		SilenceUsage:  true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runServe()
		},
	}
	root.CompletionOptions.DisableDefaultCmd = true
	// The root is also the serve command: a bare `genui --http=... --dir=...`
	// hands those flags to PocketBase, which owns them, so they must not be
	// rejected here. Only this node is whitelisted; subcommands still exit 2
	// on a flag they do not declare.
	root.FParseErrWhitelist.UnknownFlags = true
	root.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		return usagef("%v", err)
	})
	flags := root.PersistentFlags()
	flags.BoolVar(&env.opts.json, "json", false,
		"write one JSON envelope to stdout")
	flags.BoolVar(&env.opts.plain, "plain", false,
		"write tab-separated rows, no header")
	flags.BoolVar(&env.opts.dryRun, "dry-run", false,
		"print the call a command would make, send nothing")
	flags.BoolVar(&env.opts.yes, "yes", false,
		"assume yes; the CLI never prompts, accepted for symmetry")
	flags.StringVar(&env.opts.baseURL, "base-url", defaultBaseURL,
		"server base URL for HTTP commands")
	root.PersistentPreRunE = func(cmd *cobra.Command, args []string) error {
		if env.opts.json && env.opts.plain {
			return usagef("--json and --plain are mutually exclusive")
		}
		return nil
	}
	root.AddCommand(
		newServeCmd(env),
		newHealthcheckCmd(env),
		newDoctorCmd(env),
		newCardCmd(env),
		newRolesCmd(env),
		newAPICmd(env),
		newTestCmd(env),
		newCapabilitiesCmd(env),
		newTemplateCmd(env),
	)
	return root
}

// pocketbaseCommands are PocketBase's own subcommands, handed straight
// through instead of reimplemented: `genui superuser upsert EMAIL PASS` and
// `genui migrate` are what the integration harness and the deploy playbook
// call. rootArgs lets them past the unknown-command check and main's argv
// shaper leaves them untouched, so the server side parses them itself.
// `serve` is deliberately absent: that one is a CLI command of its own.
var pocketbaseCommands = map[string]bool{
	"migrate":   true,
	"superuser": true,
}

// rootArgs lets a bare `genui` serve, hands PocketBase's own commands
// through, and refuses any other unknown first word. It must stay non-nil:
// cobra skips its own unknown-command check when a command sets Args, and
// this validator is what makes that error typed.
func rootArgs(cmd *cobra.Command, args []string) error {
	if len(args) == 0 || pocketbaseCommands[args[0]] {
		return nil
	}
	return usagef("unknown command %q for %q", args[0], cmd.CommandPath())
}

// noArgs refuses any positional argument on a leaf or group command.
func noArgs(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return nil
	}
	return usagef("unknown command %q for %q", args[0], cmd.CommandPath())
}

func exactArgs(n int, usage string) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) != n {
			return usagef("usage: genui %s", usage)
		}
		return nil
	}
}

func rangeArgs(min, max int, usage string) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) < min || len(args) > max {
			return usagef("usage: genui %s", usage)
		}
		return nil
	}
}

func minArgs(min int, usage string) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) < min {
			return usagef("usage: genui %s", usage)
		}
		return nil
	}
}

// groupRun renders a command group that was called with no subcommand. In
// --json and --plain modes it publishes the group's own subtree, so stdout
// stays one envelope or tab-separated rows instead of help prose.
func groupRun(env *cliEnv, cmd *cobra.Command) error {
	if env.opts.json || env.opts.plain {
		node := capNodeOf(cmd)
		return env.report(node, capRows(node, ""), nil)
	}
	return cmd.Help()
}

// runServe hands control to the hook main.go installs.
func runServe() error {
	if serveApp == nil {
		return failedf("serve is not wired: set serveApp before runCLI")
	}
	return serveApp()
}

func newServeCmd(env *cliEnv) *cobra.Command {
	cmd := &cobra.Command{
		Use:         "serve",
		Short:       "Start the PocketBase server (also the bare default)",
		Args:        noArgs,
		Annotations: mutatesState(),
		RunE: func(cmd *cobra.Command, args []string) error {
			if env.opts.dryRun {
				return env.previewArgv([]string{"genui", "serve"})
			}
			return runServe()
		},
	}
	// serveApp runs PocketBase, which parses os.Args itself, so serve must
	// tolerate the flags this CLI does not declare (--http, --dir, --dev).
	// The whitelist is scoped to this command: every other command still
	// exits 2 on an unknown flag.
	cmd.FParseErrWhitelist.UnknownFlags = true
	return cmd
}

func newHealthcheckCmd(env *cliEnv) *cobra.Command {
	return &cobra.Command{
		Use:   "healthcheck",
		Short: "Exit 0 when /health answers 200, else 1",
		Long: "Probe the health endpoint the image's HEALTHCHECK uses. The " +
			"URL comes from GENUI_HEALTH_URL, defaulting to " +
			"http://127.0.0.1:8090/health, with a 2 second timeout.",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			url := os.Getenv("GENUI_HEALTH_URL")
			if url == "" {
				url = defaultBaseURL + "/health"
			}
			status, err := probe(url)
			if err != nil {
				return failedf("healthcheck: %v", err)
			}
			if status != http.StatusOK {
				return failedf("healthcheck: status %d", status)
			}
			return env.report(
				map[string]any{"url": url, "status": status},
				[][]string{{strconv.Itoa(status), url}},
				nil,
			)
		},
	}
}

// probe performs the bounded GET behind healthcheck, doctor and smoke.
func probe(url string) (int, error) {
	client := &http.Client{Timeout: healthTimeout}
	resp, err := client.Get(url)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBodyBytes))
	return resp.StatusCode, nil
}

// capNode is one command as capabilities publishes it.
type capNode struct {
	Name     string    `json:"name"`
	Use      string    `json:"use"`
	Short    string    `json:"short"`
	Mutates  bool      `json:"mutates"`
	Flags    []capFlag `json:"flags"`
	Commands []capNode `json:"commands,omitempty"`
}

type capFlag struct {
	Name      string `json:"name"`
	Shorthand string `json:"shorthand,omitempty"`
	Type      string `json:"type"`
	Default   string `json:"default"`
	Usage     string `json:"usage"`
}

func newCapabilitiesCmd(env *cliEnv) *cobra.Command {
	return &cobra.Command{
		Use:   "capabilities",
		Short: "Print the whole command tree as machine-readable JSON",
		Long: "The agent-discovery surface: name, use line, flags and whether " +
			"a command mutates state, for every command. An agent learns " +
			"the CLI from this, never by parsing help text.",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			root := cmd.Root()
			node := capNodeOf(root)
			rows := capRows(node, "")
			return env.report(node, rows, func() {
				printCapNode(env, node, "")
			})
		},
	}
}

// capNodeOf walks one command subtree. Hidden commands and help are out:
// they are cobra machinery, not a surface an agent may call.
func capNodeOf(cmd *cobra.Command) capNode {
	node := capNode{
		Name:    cmd.Name(),
		Use:     cmd.Use,
		Short:   cmd.Short,
		Mutates: cmd.Annotations[mutatesAnnotation] == "true",
		Flags:   capFlags(cmd),
	}
	for _, sub := range cmd.Commands() {
		if !sub.IsAvailableCommand() {
			continue
		}
		node.Commands = append(node.Commands, capNodeOf(sub))
	}
	sort.Slice(node.Commands, func(i, j int) bool {
		return node.Commands[i].Name < node.Commands[j].Name
	})
	return node
}

// capFlags lists effective flags: the command's own plus inherited globals.
func capFlags(cmd *cobra.Command) []capFlag {
	seen := make(map[string]bool)
	out := make([]capFlag, 0, 8)
	add := func(flag *pflag.Flag) {
		if seen[flag.Name] {
			return
		}
		seen[flag.Name] = true
		out = append(out, capFlag{
			Name:      flag.Name,
			Shorthand: flag.Shorthand,
			Type:      flag.Value.Type(),
			Default:   flag.DefValue,
			Usage:     flag.Usage,
		})
	}
	cmd.Flags().VisitAll(add)
	cmd.InheritedFlags().VisitAll(add)
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// capRows is the --plain rendering: path, mutates, short description.
func capRows(node capNode, prefix string) [][]string {
	path := node.Name
	if prefix != "" {
		path = prefix + " " + node.Name
	}
	flag := "no"
	if node.Mutates {
		flag = "yes"
	}
	rows := [][]string{{path, flag, node.Short}}
	for _, child := range node.Commands {
		rows = append(rows, capRows(child, path)...)
	}
	return rows
}

func printCapNode(env *cliEnv, node capNode, prefix string) {
	path := node.Name
	if prefix != "" {
		path = prefix + " " + node.Name
	}
	suffix := ""
	if node.Mutates {
		suffix = "  (mutates)"
	}
	if env.colour() {
		mark := "\x1b[36m" + path + "\x1b[0m"
		fmt.Fprintf(env.out, "%s %s%s\n", mark, node.Short, suffix)
	} else {
		fmt.Fprintf(env.out, "%s %s%s\n", path, node.Short, suffix)
	}
	for _, child := range node.Commands {
		printCapNode(env, child, path)
	}
}

func newTemplateCmd(env *cliEnv) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "template",
		Short: "Scaffold a new project from this template",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return groupRun(env, cmd)
		},
	}
	init := &cobra.Command{
		Use:   "init <name> [module]",
		Short: "Copy the template into a new project directory",
		Long: "Runs scripts/init-template.sh with the name and optional " +
			"module path. Nothing is copied by this binary itself; the " +
			"script owns the checklist. --dry-run is forwarded to the " +
			"script's plan mode; a real run passes --yes, because this " +
			"CLI never prompts on stdin.",
		Args:        rangeArgs(1, 2, "template init <name> [module]"),
		Annotations: mutatesState(),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTemplateInit(env, args)
		},
	}
	cmd.AddCommand(init)
	return cmd
}

func runTemplateInit(env *cliEnv, args []string) error {
	root := repoRoot()
	if root == "" {
		return failedf("template init: run inside the repository")
	}
	script := filepath.Join(root, "scripts", "init-template.sh")
	if _, err := os.Stat(script); err != nil {
		return failedf("template init: missing %s", script)
	}
	argv := append([]string{"bash", script}, args...)
	if env.opts.dryRun {
		// The script's own plan mode: it prints every replacement and
		// writes nothing, which is a truer preview than a dry-run banner.
		argv = append(argv, "--dry-run")
	} else {
		// The CLI never prompts on stdin, so the script's confirmation
		// is answered here rather than left to block an agent forever.
		argv = append(argv, "--yes")
	}
	run := exec.Command(argv[0], argv[1:]...)
	run.Stdout = env.out
	run.Stderr = env.err
	return runErr("template init", run.Run())
}

// runErr turns an exec failure into a runtime error. The child already wrote
// its own output to the caller's streams, so the message stays short.
func runErr(label string, err error) error {
	if err == nil {
		return nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return failedf("%s: exit %d", label, exit.ExitCode())
	}
	return failedf("%s: %v", label, err)
}

// repoRoot finds the repository this binary was invoked from, for the two
// commands that run in-repo tooling. GENUI_ROOT overrides the search.
func repoRoot() string {
	if root := os.Getenv("GENUI_ROOT"); root != "" {
		return root
	}
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "app", "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}
