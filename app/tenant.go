// Tenant configuration (PRD 02 "Data mode", AC-GEN-202). A deployment that
// serves several tenants names them in one env var:
//
//	GENUI_TENANTS={"acme":{"url":"https://acme.example","email_env":
//	"ACME_PB_EMAIL","password_env":"ACME_PB_PASSWORD"}}
//
// The credentials themselves never appear here — only the names of the env
// vars that hold them. Validation is fail-fast: a bad slug, an unparsable
// URL, a missing env name or an unset env var refuses the boot, because a
// tenant that cannot be reached is worse than a deployment that will not
// start.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	// tenantsEnv names the tenant map. Unset or empty means embedded mode.
	tenantsEnv = "GENUI_TENANTS"

	// serviceTenantEnv optionally assigns a tenant to the static service
	// principal. Unset in remote mode means the service credential is denied
	// app data, which is the safe default for a deployment-wide token.
	serviceTenantEnv = "GENUI_SERVICE_TENANT"

	// tenantField is the users field that carries tenant membership. Like
	// `roles` it is identity data: only a superuser or this server writes it.
	tenantField = "tenant"

	// tenantTimeout bounds every call to a tenant. A tenant that hangs must
	// not hold an MCP request open.
	tenantTimeout = 10 * time.Second
)

// slugPattern is the tenant vocabulary: what may appear in the env map, in
// the users field and in the admin select.
var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// tenantConfig is one parsed entry: where the tenant lives and which env vars
// hold the superuser credentials.
type tenantConfig struct {
	Slug        string
	URL         string
	Email       string
	Password    string
	EmailEnv    string
	PasswordEnv string
}

// tenantRegistry is the configured tenant set, keyed by slug, each with its
// own remote store. Slugs is sorted so the admin select is stable.
type tenantRegistry struct {
	bySlug map[string]*remoteStore
	Slugs  []string
}

// rawTenant is the JSON shape of one entry. The decoder refuses unknown keys,
// so an inline "password" is a boot error rather than a silently ignored
// secret in a tracked file.
type rawTenant struct {
	URL         string `json:"url"`
	EmailEnv    string `json:"email_env"`
	PasswordEnv string `json:"password_env"`
}

// loadTenants parses GENUI_TENANTS. An empty value returns (nil, nil): the
// caller runs embedded mode exactly as it did before tenants existed.
func loadTenants(raw string) (*tenantRegistry, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	var entries map[string]rawTenant
	if err := decoder.Decode(&entries); err != nil {
		return nil, fmt.Errorf("%s is not a valid tenant map: %w",
			tenantsEnv, err)
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, fmt.Errorf("%s carries more than one JSON value",
			tenantsEnv)
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("%s is empty; leave it unset for embedded mode",
			tenantsEnv)
	}

	registry := &tenantRegistry{bySlug: make(map[string]*remoteStore, len(entries))}
	client := &http.Client{Timeout: tenantTimeout}
	for slug, entry := range entries {
		config, err := parseTenant(slug, entry)
		if err != nil {
			return nil, err
		}
		registry.bySlug[config.Slug] = newRemoteStore(config, client)
		registry.Slugs = append(registry.Slugs, config.Slug)
	}
	sort.Strings(registry.Slugs)
	return registry, nil
}

// parseTenant validates one entry and reads its two credential env vars.
func parseTenant(slug string, entry rawTenant) (tenantConfig, error) {
	if !slugPattern.MatchString(slug) {
		return tenantConfig{}, fmt.Errorf(
			"%s: %q is not a tenant slug ([a-z0-9][a-z0-9_-]{0,31})",
			tenantsEnv, slug)
	}
	config := tenantConfig{Slug: slug, EmailEnv: strings.TrimSpace(entry.EmailEnv),
		PasswordEnv: strings.TrimSpace(entry.PasswordEnv)}
	parsed, err := url.Parse(strings.TrimSpace(entry.URL))
	if err != nil || parsed.Host == "" ||
		(parsed.Scheme != "https" && parsed.Scheme != "http") {
		return tenantConfig{}, fmt.Errorf(
			"%s: tenant %q needs an http(s) url", tenantsEnv, slug)
	}
	config.URL = strings.TrimRight(parsed.String(), "/")
	if config.EmailEnv == "" || config.PasswordEnv == "" {
		return tenantConfig{}, fmt.Errorf(
			"%s: tenant %q needs email_env and password_env (the names of "+
				"the env vars, never the credentials)", tenantsEnv, slug)
	}
	config.Email = strings.TrimSpace(os.Getenv(config.EmailEnv))
	config.Password = os.Getenv(config.PasswordEnv)
	if config.Email == "" || config.Password == "" {
		return tenantConfig{}, fmt.Errorf(
			"%s: tenant %q: %s and %s must both be set",
			tenantsEnv, slug, config.EmailEnv, config.PasswordEnv)
	}
	return config, nil
}

func (t *tenantRegistry) empty() bool {
	return t == nil || len(t.bySlug) == 0
}

// configured reports whether slug names a tenant of this deployment.
func (t *tenantRegistry) configured(slug string) bool {
	if t == nil {
		return false
	}
	_, ok := t.bySlug[slug]
	return ok
}

// store resolves a slug to its remote store. An empty slug is the identity
// case — a user with no tenant assignment — and both that and an unknown slug
// deny rather than fall back to another tenant.
func (t *tenantRegistry) store(slug string) (dataStore, error) {
	if slug == "" {
		return nil, errNoTenant
	}
	remote, ok := t.bySlug[slug]
	if !ok {
		return nil, fmt.Errorf("tenant %q is not configured", slug)
	}
	return remote, nil
}

// jsonBody encodes a request body and reports whether there is one.
func jsonBody(value any) ([]byte, error) {
	if value == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return encoded, nil
}

// decodeJSON reads one JSON object from body into target.
func decodeJSON(body []byte, target any) error {
	return json.NewDecoder(bytes.NewReader(body)).Decode(target)
}
