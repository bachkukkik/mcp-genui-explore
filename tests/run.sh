#!/usr/bin/env bash
# Master test runner — three tiers, per AGENTS.md §5/§6.
#
#   bash tests/run.sh              # unit + integration (no services needed)
#   bash tests/run.sh --with-e2e   # also run E2E against a running container
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"
export PATH="$HOME/.local/go/bin:$PATH"

WITH_E2E=0
[ "${1:-}" = "--with-e2e" ] && WITH_E2E=1

# Set to 1 in a project whose integration tier reaches shared infrastructure — a real
# broker, a shared database, anything another team also uses. The tier then runs only
# with RUN_INTEGRATION_TESTS=1 in the environment, so a routine `bash tests/run.sh`
# cannot write to live state (AGENTS.md §5). This repo's integration tests are
# hermetic, so it ships at 0.
INTEGRATION_NEEDS_OPT_IN=0

fail=0

echo "==> Tier 1/3: unit"
python3 -m pytest tests/unit -v || fail=1

echo
echo "==> Tier 1b: Go (AC-GEN-011, AC-GEN-014 markdown, AC-GEN-017 signing)"
if command -v go >/dev/null 2>&1; then
  # The portable core is Go; its fixtures are shared with the Python tier.
  # ./... rather than ./genui so the Slack signing tests (AC-GEN-017) run too.
  (cd "$ROOT/app" && go test ./...) || fail=1
elif command -v docker >/dev/null 2>&1; then
  docker run --rm -u "$(id -u):$(id -g)" -v "$ROOT:/src" -w /src/app \
    -e GOMODCACHE=/tmp/gomod -e GOCACHE=/tmp/gocache \
    golang:1.27-alpine go test ./... || fail=1
else
  echo "SKIPPED (no Go toolchain and no docker — run 'go test ./...' inside app/)"
fi

echo
echo "==> Tier 2/3: integration"
if [ "$INTEGRATION_NEEDS_OPT_IN" -eq 1 ] && [ "${RUN_INTEGRATION_TESTS:-0}" != "1" ]; then
  echo "SKIPPED (this tier touches shared infrastructure — re-run with"
  echo "         RUN_INTEGRATION_TESTS=1, never against a production stack)"
else
  python3 -m pytest tests/integration -v || fail=1
fi

echo
echo "==> Tier 3/3: e2e"
if [ "$WITH_E2E" -eq 0 ]; then
  echo "SKIPPED (re-run with --with-e2e)"
elif ! command -v docker >/dev/null 2>&1; then
  # admin_e2e.py builds and runs the binary itself, so it needs no Docker —
  # but it does need Go. The container drivers above it need Docker.
  echo "SKIPPED container drivers (docker not available)"
  python3 tests/e2e/admin_e2e.py || fail=1
  # Instances, the mind-link, the web API and SSE; also no container needed.
  python3 tests/e2e/instances_e2e.py || fail=1
else
  # Builds the image, runs one container on :18090 with a token, drives real
  # JSON-RPC, measures image size and idle RSS, then removes the container.
  python3 tests/e2e/genui_e2e.py || fail=1
  # Identity/OAuth/RBAC (PRD 08) reuses the image the first driver built.
  python3 tests/e2e/identity_e2e.py --skip-build || fail=1
  # Role administration (PRD 11); starts its own server, no container needed.
  python3 tests/e2e/admin_e2e.py || fail=1
  # Card instances, the mind-link, the web API and SSE (PRD 02).
  python3 tests/e2e/instances_e2e.py || fail=1
fi

if [ "$WITH_E2E" -eq 1 ]; then
  # genui/1 bundle cases: runs with a built bundle and Chromium, else SKIPPED.
  python3 tests/e2e/render_cases_e2e.py || fail=1
fi

echo
if [ "$fail" -ne 0 ]; then
  echo "RESULT: FAILED"
  exit 1
fi
echo "RESULT: PASSED"
