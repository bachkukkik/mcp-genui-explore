// Unit coverage for the one page frame (PRD 14, AC-DS-006 and AC-DS-007)
// and for the fragment script the admin console loads (PRD 16, AC-HTM-001).
package main

import (
	"bytes"
	"html/template"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// AC-DS-006: every server page wears the layout — the stylesheet link, the
// product mark, the nav — into which its own section is inserted. The nav
// marks exactly one link current, and only where the page is a destination.
func TestEveryPageUsesLayout(t *testing.T) {
	pages := []struct {
		name  string
		title string
		nav   string
		tmpl  *template.Template
		data  any
		keeps string
	}{
		{"login", "Sign in", "", loginTemplate,
			loginData{Next: "/admin", CSRF: "token"},
			`name="password"`},
		{"consent", "Authorize", "", consentTemplate,
			consentData{Client: "unit client", Email: "user@example.test",
				Fields: []hiddenField{{Name: "csrf", Value: "token"}}},
			`value="deny"`},
		{"link", "Link Slack", "", linkTemplate,
			linkData{Email: "user@example.test", Subject: "U123",
				Nonce: "nonce", CSRF: "token"},
			`name="nonce"`},
		{"message", "Link expired", "", messageTemplate,
			messageData{Title: "Link expired", Body: "Ask the bot again."},
			"Ask the bot again."},
		{"admin", "Users", "admin", adminTemplate,
			adminData{CSRF: "token",
				Users: []adminRow{{ID: "u1", Email: "a@example.test",
					Roles: "viewer"}},
				RoleNames: roleValues()},
			"Create user"},
	}
	chrome := []string{
		"<!doctype html>",
		`<html lang="en">`,
		`<link rel="stylesheet" href="/theme.css">`,
		`class="mark" href="/">GenUI Explorer</a>`,
		`href="/gallery"`,
		`href="/admin"`,
		`href="/api"`,
		`id="theme-toggle"`,
		`src="` + livePath + `"`,
		`<meta name="viewport"`,
		"</html>",
	}
	for _, page := range pages {
		recorder := httptest.NewRecorder()
		renderPage(recorder, http.StatusOK, page.tmpl, page.data)
		body := recorder.Body.String()
		if got := recorder.Header().Get("Content-Type"); got !=
			"text/html; charset=utf-8" {
			t.Fatalf("%s: content type = %q", page.name, got)
		}
		for _, want := range chrome {
			if !strings.Contains(body, want) {
				t.Fatalf("%s: layout lacks %q", page.name, want)
			}
		}
		title := "<title>" + page.title + " — GenUI Explorer</title>"
		if !strings.Contains(body, title) {
			t.Fatalf("%s: document title is not %q", page.name, title)
		}
		if !strings.Contains(body, page.keeps) {
			t.Fatalf("%s: page lost %q", page.name, page.keeps)
		}
		if page.nav == "" {
			if strings.Contains(body, `aria-current="page"`) {
				t.Fatalf("%s: marks a nav link current", page.name)
			}
			continue
		}
		current := `href="/` + page.nav + `" aria-current="page"`
		if !strings.Contains(body, current) {
			t.Fatalf("%s: nav does not mark %q", page.name, page.nav)
		}
	}
}

// AC-DS-007: the old inline style constant is gone from every Go file. The
// name is assembled here so this test cannot match itself.
func TestNoLegacyInlineStyle(t *testing.T) {
	legacy := "page" + "Style"
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	if len(files) == 0 {
		t.Fatal("no Go files found to scan")
	}
	for _, name := range files {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if bytes.Contains(raw, []byte(legacy)) {
			t.Errorf("%s still carries the legacy %s constant", name, legacy)
		}
	}
}

// AC-HTM-001: the console loads the fragment script, its markup carries the
// two patterns' hooks, and the script itself speaks htmx's wire contract.
func TestAdminLoadsHTMX(t *testing.T) {
	h := newAdminHarness(t)
	request := h.get(t, "/admin", h.adminC, false)
	recorder := call(h.server.page, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("admin page -> %d", recorder.Code)
	}
	body := recorder.Body.String()
	for _, want := range []string{`src="` + livePath + `"`,
		"data-live-search", `data-live-target="admin-rows"`,
		`id="admin-rows"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("admin page lacks %q", want)
		}
	}
	if liveType != "application/javascript; charset=utf-8" {
		t.Fatalf("script content type = %q", liveType)
	}
	if len(liveJS) == 0 {
		t.Fatal("embedded script is empty")
	}
	script := string(liveJS)
	for _, want := range []string{"HX-Request", "same-origin",
		"[data-live-search]", "[data-live-edit]", "[data-live-form]",
		"data-live-pending", "outerHTML"} {
		if !strings.Contains(script, want) {
			t.Fatalf("script lacks %q", want)
		}
	}
}
