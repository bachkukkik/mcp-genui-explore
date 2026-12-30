// Per-request identity (PRD 08, "Identity per surface"). One resolver reads
// the Authorization header only — never a query string — and returns either a
// PocketBase user, the configured service principal, or nothing. Nothing means
// 401; a resolved principal still has to pass authorize().
package main

import (
	"context"
	"crypto/subtle"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/pocketbase/pocketbase/core"
)

const (
	kindUser    = "user"
	kindService = "service"

	serviceRoleName = "GENUI_SERVICE_ROLE"
)

// principal is the authenticated caller. It embeds the role-carrying user so
// authorize() sees one shape no matter which surface authenticated.
type principal struct {
	user
	kind string
}

func (p *principal) account() *user {
	if p == nil {
		return nil
	}
	return &p.user
}

type principalKey struct{}

func principalFrom(ctx context.Context) *principal {
	value, _ := ctx.Value(principalKey{}).(*principal)
	return value
}

// authenticator holds the deployment's static credential and the resolver.
// MCP_BEARER_TOKEN is header-only: it identifies this deployment (a service
// principal), never a person.
type authenticator struct {
	store        *identityStore
	serviceToken string
	serviceRole  Role
	open         bool
	now          func() time.Time
}

func newAuthenticator(app core.App, store *identityStore) (*authenticator, error) {
	token := strings.TrimSpace(os.Getenv("MCP_BEARER_TOKEN"))
	open := token == "" && os.Getenv("GENUI_DEV_NOAUTH") == "1"
	if token == "" && !open {
		return nil, fmt.Errorf(
			"MCP_BEARER_TOKEN is not set: refusing to expose /mcp and " +
				"/api/genui/* (set GENUI_DEV_NOAUTH=1 for a local no-auth run)")
	}
	role := Role(strings.TrimSpace(os.Getenv(serviceRoleName)))
	switch role {
	case roleViewer, roleOperator:
	case "":
		role = roleOperator
	default:
		// admin is deliberately not reachable from a deployment credential.
		log.Printf("identity: %s=%q is not viewer|operator; using operator",
			serviceRoleName, role)
		role = roleOperator
	}
	return &authenticator{
		store:        store,
		serviceToken: token,
		serviceRole:  role,
		open:         open,
		now:          time.Now,
	}, nil
}

// resolve reads the bearer header, then the browser session cookie. Absent or
// invalid credentials return nil — there is no fallback that trusts a claim.
func (a *authenticator) resolve(r *http.Request) *principal {
	if a.open {
		return a.servicePrincipal()
	}
	if raw := bearerToken(r); raw != "" {
		if a.serviceToken != "" &&
			subtle.ConstantTimeCompare([]byte(raw), []byte(a.serviceToken)) == 1 {
			return a.servicePrincipal()
		}
		if u, err := a.store.accessUser(raw, mcpResource(r), a.now()); err == nil {
			return &principal{user: *u, kind: kindUser}
		}
		if u, err := a.store.userFromToken(raw); err == nil {
			return &principal{user: *u, kind: kindUser}
		}
		return nil
	}
	if u, ok := sessionUser(a.store, r); ok {
		return &principal{user: *u, kind: kindUser}
	}
	return nil
}

func (a *authenticator) servicePrincipal() *principal {
	return &principal{
		user: user{
			ID:    "service",
			Email: "service@local",
			Roles: []Role{a.serviceRole},
		},
		kind: kindService,
	}
}

// requireMCP refuses before the MCP handler sees a byte of JSON-RPC. The 401
// carries RFC 9728 metadata so a real client can start sign-in.
func (a *authenticator) requireMCP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := a.resolve(r)
		if p == nil {
			writeMCPUnauthorized(w, r)
			return
		}
		next.ServeHTTP(w, r.WithContext(
			context.WithValue(r.Context(), principalKey{}, p)))
	})
}

// bearerToken is the only credential transport. A token in the query string
// is ignored by construction; the MCP authorization spec and Claude's docs
// both forbid it, and URLs leak into logs and Referer.
func bearerToken(r *http.Request) string {
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if header == "" {
		return ""
	}
	scheme, value, found := strings.Cut(header, " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(value)
}

// configuredPublicBase is PUBLIC_BASE_URL trimmed, or empty when the operator
// did not configure one. The viewer resource declares CSP domains only then.
func configuredPublicBase() string {
	return strings.TrimRight(strings.TrimSpace(os.Getenv("PUBLIC_BASE_URL")), "/")
}

// publicBase is the public origin: explicit configuration first, request
// scheme+host only as the local-test fallback.
func publicBase(r *http.Request) string {
	if configured := configuredPublicBase(); configured != "" {
		return configured
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// mcpResource is the one audience an access token may carry.
func mcpResource(r *http.Request) string {
	return publicBase(r) + "/mcp"
}

const protectedResourcePath = "/.well-known/oauth-protected-resource"

func writeMCPUnauthorized(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("WWW-Authenticate", fmt.Sprintf(
		`Bearer resource_metadata="%s%s"`, publicBase(r), protectedResourcePath))
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
}

// writeWebUnauthorized is the web API's 401. It is not an OAuth challenge, so
// it carries no WWW-Authenticate.
func writeWebUnauthorized(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
}

func writeForbidden(w http.ResponseWriter, app, action string, required Role) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusForbidden)
	body := fmt.Sprintf(
		`{"error":"not authorized","app":%q,"action":%q,"required_role":%q}`,
		app, action, string(required))
	_, _ = w.Write([]byte(body))
}
