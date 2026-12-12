#!/usr/bin/env bash
# init-template.sh — rename this template into your own project.
# Run with --help for usage. template.json is the single source of truth:
# it holds the placeholder defaults and the exact file list a rename may
# rewrite. Nothing outside that list is touched — no walk, no glob.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
MANIFEST="$ROOT/template.json"
NEW_NAME=""
MODULE_PATH=""
DRY_RUN=0
ASSUME_YES=0
FORCE=0

usage() {
  cat <<'TEXT'
init-template.sh — rename this template into your own project

Usage:
  scripts/init-template.sh NEW_NAME [MODULE_PATH] [flags]

  NEW_NAME      lowercase [a-z0-9-]+, 3 to 40 characters.
  MODULE_PATH   Go module path. Default: example.com/NEW_NAME.
                Pass yours, e.g. github.com/you/NEW_NAME.

Flags:
  --dry-run   Print the planned replacements per file, write nothing.
  --yes       Skip the interactive y/N prompt.
  --force     Run even when the working tree has uncommitted changes.
  --help      Show this text.

Replaces MODULE_PATH, PROJECT_NAME, IMAGE_NAME and FLY_APP with values
derived from NEW_NAME, in the files template.json lists. Protected paths
(.credentials/, kb/raw/, tests/fixtures/, .git/) are refused outright.

A second run does not rename twice. template.json keeps the original
defaults on purpose and the first run leaves the tree dirty, so a repeat
run refuses rather than rewriting what it cannot recognise. Commit the
rename first; edit template.json by hand for a different target.

Exit codes: 0 done or dry run, 1 refused or aborted, 2 bad arguments,
3 unsafe manifest, 4 nothing to replace.
TEXT
}

for arg in "$@"; do
  case "$arg" in
    --dry-run) DRY_RUN=1 ;;
    --yes|-y) ASSUME_YES=1 ;;
    --force) FORCE=1 ;;
    --help|-h) usage; exit 0 ;;
    --*)
      echo "error: unknown flag: $arg" >&2
      usage >&2
      exit 2
      ;;
    *)
      if [ -z "$NEW_NAME" ]; then
        NEW_NAME="$arg"
      elif [ -z "$MODULE_PATH" ]; then
        MODULE_PATH="$arg"
      else
        echo "error: too many arguments" >&2
        usage >&2
        exit 2
      fi
      ;;
  esac
done

if [ -z "$NEW_NAME" ]; then
  echo "error: NEW_NAME is required" >&2
  usage >&2
  exit 2
fi

case "$NEW_NAME" in
  *[!a-z0-9-]*)
    echo "error: NEW_NAME must match [a-z0-9-]+ (got: $NEW_NAME)" >&2
    exit 2
    ;;
esac

name_length="${#NEW_NAME}"
if [ "$name_length" -lt 3 ] || [ "$name_length" -gt 40 ]; then
  echo "error: NEW_NAME must be 3 to 40 characters" >&2
  echo "error: got $name_length characters: $NEW_NAME" >&2
  exit 2
fi

if [ -z "$MODULE_PATH" ]; then
  MODULE_PATH="example.com/$NEW_NAME"
fi

case "$MODULE_PATH" in
  *[[:space:]]*|"")
    echo "error: MODULE_PATH must not be empty or contain spaces" >&2
    exit 2
    ;;
esac

if [ ! -f "$MANIFEST" ]; then
  echo "error: missing manifest: $MANIFEST" >&2
  exit 1
fi

# --- dirty-tree gate -------------------------------------------------------
# A dry run loses nothing, so local changes are reported but never block it;
# a real run refuses, because a rename on top of uncommitted work hides the
# user's own edits inside the diff.
dirty=""
if git -C "$ROOT" rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  dirty="$(git -C "$ROOT" status --porcelain)"
else
  echo "note: not a git work tree — skipping the dirty-tree check" >&2
fi

if [ -n "$dirty" ]; then
  if [ "$DRY_RUN" -eq 1 ]; then
    echo "note: the working tree has local changes (dry run writes nothing):"
    printf '%s\n' "$dirty"
  elif [ "$FORCE" -eq 0 ]; then
    echo "refusing to run: the working tree has uncommitted changes" >&2
    printf '%s\n' "$dirty" >&2
    echo "commit, stash or discard them, or pass --force" >&2
    exit 1
  else
    echo "note: --force given, running over a dirty tree:" >&2
    printf '%s\n' "$dirty" >&2
  fi
fi

echo "project: $NEW_NAME"
echo "module:  $MODULE_PATH"
echo "image:   $NEW_NAME"
echo "fly app: $NEW_NAME"
echo ""

if [ "$DRY_RUN" -eq 1 ]; then
  echo "dry run — no files will be written"
  echo ""
fi

# --- manifest engine -------------------------------------------------------
# One python3 body, two modes: plan prints the replacements, apply writes
# them. The manifest is parsed with stdlib json, never grep or jq, so the
# file list stays in exactly one place.
run_helper() {
  python3 - "$1" "$MANIFEST" "$NEW_NAME" "$MODULE_PATH" <<'PY'
import json
import os
import sys

MODE, MANIFEST, NEW_NAME, MODULE_PATH = sys.argv[1:5]
PROTECTED = (".credentials/", "kb/raw/", "tests/fixtures/", ".git/")
DERIVED = {
    "MODULE_PATH": MODULE_PATH,
    "PROJECT_NAME": NEW_NAME,
    "IMAGE_NAME": NEW_NAME,
    "FLY_APP": NEW_NAME,
}


def fail(message, code):
    print("error: " + message, file=sys.stderr)
    sys.exit(code)


try:
    with open(MANIFEST, encoding="utf-8") as handle:
        manifest = json.load(handle)
except (OSError, ValueError) as error:
    fail("cannot read " + MANIFEST + ": " + str(error), 1)

files = manifest.get("files")
placeholders = manifest.get("placeholders")
if not isinstance(files, list) or not files:
    fail("template.json has no 'files' array", 3)
if not isinstance(placeholders, dict):
    fail("template.json has no 'placeholders' object", 3)

unsafe = []
for entry in files:
    name = str(entry).strip()
    parts = name.split("/")
    if not name or name.startswith("/") or ".." in parts:
        unsafe.append(name)
        continue
    for prefix in PROTECTED:
        if name == prefix.rstrip("/") or name.startswith(prefix):
            unsafe.append(name)
if unsafe:
    for name in unsafe:
        print("error: manifest lists a protected path: " + name,
              file=sys.stderr)
    fail("refusing to run; fix template.json first", 3)

pairs = {}
for key, new in DERIVED.items():
    old = placeholders.get(key)
    if not isinstance(old, str) or not old:
        fail("template.json has no default for " + key, 3)
    if old != new:
        pairs[old] = new
# Longest first: MODULE_PATH contains PROJECT_NAME inside it.
ordered = sorted(pairs.items(), key=lambda pair: len(pair[0]), reverse=True)

root = os.path.dirname(os.path.abspath(MANIFEST))
changed = 0
hits = 0
missing = []

for entry in files:
    name = str(entry).strip()
    path = os.path.join(root, name)
    if not os.path.isfile(path):
        missing.append(name)
        continue
    with open(path, encoding="utf-8") as handle:
        before = handle.read()
    after = before
    found = []
    for old, new in ordered:
        count = after.count(old)
        if count:
            after = after.replace(old, new)
            found.append((old, new, count))
    if not found:
        continue
    if MODE == "apply":
        with open(path, "w", encoding="utf-8") as handle:
            handle.write(after)
    total = sum(count for _, _, count in found)
    changed += 1
    hits += total
    if MODE == "plan":
        print("--- " + name)
        for old, new, count in found:
            print("- " + old)
            print("+ " + new + "   (" + str(count) + ")")
    else:
        print("rewrote " + name + " (" + str(total) + ")")

print("")
print(str(changed) + " file(s), " + str(hits) + " replacement(s)")
if missing:
    print("not present, skipped: " + ", ".join(missing))
if hits == 0:
    print("nothing to replace — this tree may already be renamed")
    if MODE == "plan":
        sys.exit(4)
PY
}

status=0
run_helper plan || status=$?
if [ "$status" -eq 4 ]; then
  exit 0
fi
if [ "$status" -ne 0 ]; then
  exit "$status"
fi

if [ "$DRY_RUN" -eq 1 ]; then
  echo ""
  echo "dry run: nothing written"
  exit 0
fi

if [ "$ASSUME_YES" -eq 0 ]; then
  printf 'Apply these replacements? [y/N] '
  answer=""
  read -r answer || true
  case "$answer" in
    y|Y|yes|Yes|YES) ;;
    *)
      echo "aborted — nothing written"
      exit 1
      ;;
  esac
fi

status=0
report="$(run_helper apply)" || status=$?
if [ "$status" -ne 0 ]; then
  printf '%s\n' "$report"
  echo "error: rename failed, see the output above" >&2
  exit "$status"
fi
printf '%s\n' "$report"

echo ""
echo "done: $NEW_NAME is in place"
echo "changed:"
printf '%s\n' "$report" | sed -n 's/^rewrote \([^ ]*\) .*/  \1/p'
echo ""
echo "next:"
echo "  (cd ui && npm install && npm run build)"
echo "  (cd app && go vet ./... && go test ./...)"
echo "  docker compose up -d --build"
