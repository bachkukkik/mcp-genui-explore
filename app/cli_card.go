// genui card — the instance API (S5) without a browser.
//
// The routes are the ones app/webapi.go registers: GET /api/genui/apps lists
// the apps a principal may see, GET /api/genui/instances/{id} reads one card,
// and POST /api/genui/instances creates one with {"kind": "..."}. There is no
// "list every instance" endpoint, so `card list` lists apps — claiming
// otherwise would mean inventing a route.
package main

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/spf13/cobra"
)

// cardInstance mirrors instanceBody from app/webapi.go.
type cardInstance struct {
	Instance string `json:"instance"`
	Kind     string `json:"kind"`
	A2UI     []any  `json:"a2ui"`
}

// cardApp is one row of GET /api/genui/apps.
type cardApp struct {
	Slug    string   `json:"slug"`
	Title   string   `json:"title"`
	Actions []string `json:"actions"`
}

func newCardCmd(env *cliEnv) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "card",
		Short: "List, read and create A2UI card instances",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return groupRun(env, cmd)
		},
	}
	cmd.AddCommand(
		&cobra.Command{
			Use:   "list",
			Short: "List the apps this principal may open",
			Args:  noArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				return cardList(env)
			},
		},
		&cobra.Command{
			Use:   "show <id>",
			Short: "Read one instance by id",
			Args:  exactArgs(1, "card show <id>"),
			RunE: func(cmd *cobra.Command, args []string) error {
				return cardShow(env, args[0])
			},
		},
		&cobra.Command{
			Use:   "send [kind]",
			Short: "Create one instance of a card kind",
			Long: "POSTs /api/genui/instances with {\"kind\": \"<kind>\"}. The " +
				"kind defaults to the counter card when omitted, exactly as " +
				"the web API does. --dry-run prints the call instead.",
			Args:        rangeArgs(0, 1, "card send [kind]"),
			Annotations: mutatesState(),
			RunE: func(cmd *cobra.Command, args []string) error {
				return cardSend(env, args)
			},
		},
	)
	return cmd
}

func cardList(env *cliEnv) error {
	const path = "/api/genui/apps"
	status, raw, err := env.request(http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return statusError(http.MethodGet, path, status, raw)
	}
	var body struct {
		Apps []cardApp `json:"apps"`
	}
	if err := decodeBody(raw, &body); err != nil {
		return err
	}
	rows := make([][]string, 0, len(body.Apps))
	for _, app := range body.Apps {
		rows = append(rows, []string{
			app.Slug, app.Title, strings.Join(app.Actions, ","),
		})
	}
	return env.report(body, rows, func() {
		for _, row := range rows {
			fmt.Fprintln(env.out, strings.Join(row, "\t"))
		}
	})
}

func cardShow(env *cliEnv, id string) error {
	path := instancesPath + "/" + url.PathEscape(id)
	status, raw, err := env.request(http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return statusError(http.MethodGet, path, status, raw)
	}
	var body cardInstance
	if err := decodeBody(raw, &body); err != nil {
		return err
	}
	rows := [][]string{{body.Instance, body.Kind}}
	return env.report(body, rows, func() {
		fmt.Fprintf(env.out, "instance\t%s\nkind\t%s\n",
			body.Instance, body.Kind)
		printJSON(env.out, body.A2UI)
	})
}

func cardSend(env *cliEnv, args []string) error {
	kind := cardKindDefault
	if len(args) == 1 {
		kind = args[0]
	}
	if !knownKind(kind) {
		return usagef("unknown card kind %q", kind)
	}
	payload := map[string]any{"kind": kind}
	if env.opts.dryRun {
		return env.preview(http.MethodPost, instancesPath, payload)
	}
	status, raw, err := env.request(http.MethodPost, instancesPath, payload)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return statusError(http.MethodPost, instancesPath, status, raw)
	}
	var body cardInstance
	if err := decodeBody(raw, &body); err != nil {
		return err
	}
	return env.report(body, [][]string{{body.Instance, body.Kind}},
		func() {
			fmt.Fprintf(env.out, "%s\t%s\n", body.Instance, body.Kind)
		})
}
