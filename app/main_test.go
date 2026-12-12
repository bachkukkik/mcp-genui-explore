// Unit coverage for the argv shim the CLI entry point depends on: a bare
// `genui` must reach PocketBase naming `serve`, and a PocketBase command the
// CLI hands through must keep its own subcommand and flags.
package main

import (
	"slices"
	"testing"
)

func TestPocketbaseArgv(t *testing.T) {
	cases := []struct {
		name string
		in   []string
		want []string
	}{
		{"bare", []string{"genui"},
			[]string{"genui", "serve"}},
		{"bare with flags", []string{"genui", "--http=x:1", "--dir=/d"},
			[]string{"genui", "serve", "--http=x:1", "--dir=/d"}},
		{"serve kept", []string{"genui", "serve", "--http=x:1"},
			[]string{"genui", "serve", "--http=x:1"}},
		{"superuser passes through",
			[]string{"genui", "superuser", "upsert", "a@b.c", "pw"},
			[]string{"genui", "superuser", "upsert", "a@b.c", "pw"}},
		{"migrate passes through",
			[]string{"genui", "migrate", "up"},
			[]string{"genui", "migrate", "up"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := pocketbaseArgv(slices.Clone(tc.in))
			if !slices.Equal(got, tc.want) {
				t.Fatalf("pocketbaseArgv(%v) = %v, want %v",
					tc.in, got, tc.want)
			}
		})
	}
}
