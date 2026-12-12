"""Unit tier — init-template.sh refusal contract. AC-TPL-002/003/004.

Hermetic: the script derives its root from its own path, so each case copies
it plus a tiny manifest into tmp_path and runs the copy. The real working tree
is never renamed and never mutated.
"""
import hashlib
import json
import shutil
import subprocess
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parents[2]
SCRIPT = REPO_ROOT / "scripts" / "init-template.sh"
TIMEOUT = 60
NEW_NAME = "acme-widget"
MODULE = "github.com/bachkukkik/mcp-genui-explore"
PLACEHOLDERS = {
    "MODULE_PATH": MODULE,
    "PROJECT_NAME": "mcp-genui-explore",
    "IMAGE_NAME": "genui-explorer",
    "FLY_APP": "mcp-genui-explore",
}
BODY = (
    "# mcp-genui-explore\n"
    "module " + MODULE + "\n"
    "image genui-explorer\n"
)
PROTECTED_ENTRIES = (
    ".credentials/id_rsa",
    "kb/raw/spec.md",
    "tests/fixtures/sample.json",
    ".git/config",
    "../escape.md",
)


def copy_script(root):
    """Copy the script alone into root/scripts and return its new path."""
    script = root / "scripts" / "init-template.sh"
    script.parent.mkdir(parents=True, exist_ok=True)
    shutil.copyfile(SCRIPT, script)
    return script


def write_manifest(root, entries, placeholders=None):
    """Write a manifest naming exactly these files, with the real defaults."""
    manifest = {
        "name": "mcp-genui-explore",
        "isTemplate": True,
        "placeholders": dict(placeholders or PLACEHOLDERS),
        "files": list(entries),
    }
    path = root / "template.json"
    path.write_text(json.dumps(manifest, indent=2) + "\n", encoding="utf-8")
    return path


def make_tree(root, entries=("README.md",)):
    """Copy the script plus a tiny manifest and placeholder files into root."""
    script = copy_script(root)
    for entry in entries:
        path = root / entry
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(BODY, encoding="utf-8")
    write_manifest(root, entries)
    return script


def run(script, *args):
    """Run the script copy with a hard timeout and no interactive stdin."""
    return subprocess.run(
        ["bash", str(script), *args],
        cwd=script.parent.parent,
        stdin=subprocess.DEVNULL,
        capture_output=True,
        text=True,
        timeout=TIMEOUT,
        check=False,
    )


def digests(root, entries):
    """Return {entry: sha256} so a no-write run can be proven byte-exact."""
    return {
        entry: hashlib.sha256((root / entry).read_bytes()).hexdigest()
        for entry in entries
    }


def test_refusals(tmp_path):
    """AC-TPL-002: bad names exit 2; a dirty tree refuses without --force."""
    root = tmp_path / "names"
    script = make_tree(root)

    for bad in ("INVALID_NAME", "ab", "has space", "a" * 41):
        result = run(script, bad, "--dry-run")
        assert result.returncode == 2, (bad, result.stderr)
        assert "error:" in result.stderr, bad

    for entry in ("README.md",):
        assert (root / entry).read_text(encoding="utf-8") == BODY

    dirty = tmp_path / "dirty"
    dirty_script = make_tree(dirty)
    subprocess.run(
        ["git", "init", "-q"], cwd=dirty, check=True, timeout=TIMEOUT,
    )
    (dirty / "notes.txt").write_text("scratch\n", encoding="utf-8")
    before = digests(dirty, ["README.md"])

    refused = run(dirty_script, NEW_NAME)
    assert refused.returncode == 1, refused.stderr
    assert "refusing to run" in refused.stderr
    assert "uncommitted changes" in refused.stderr
    assert "--force" in refused.stderr
    assert digests(dirty, ["README.md"]) == before

    forced = run(dirty_script, NEW_NAME, "--force", "--yes")
    assert forced.returncode == 0, forced.stderr
    rewritten = (dirty / "README.md").read_text(encoding="utf-8")
    assert NEW_NAME in rewritten
    assert MODULE not in rewritten


def test_dry_run(tmp_path):
    """AC-TPL-003: --dry-run exits 0 and leaves every file byte-identical."""
    entries = ("README.md", "app/go.mod")
    root = tmp_path / "dry"
    script = make_tree(root, entries)
    before = digests(root, entries)

    result = run(script, NEW_NAME, "--dry-run")
    assert result.returncode == 0, result.stderr
    assert "dry run: nothing written" in result.stdout
    assert NEW_NAME in result.stdout
    assert "--- README.md" in result.stdout
    assert MODULE in result.stdout

    assert digests(root, entries) == before


def test_protected_paths(tmp_path):
    """AC-TPL-004: a manifest naming a protected path exits 3, writes none."""
    for index, entry in enumerate(PROTECTED_ENTRIES):
        root = tmp_path / ("case%d" % index)
        script = copy_script(root)
        write_manifest(root, [entry])
        target = root / entry
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_text("protected\n", encoding="utf-8")
        before = target.read_bytes()

        result = run(script, NEW_NAME, "--dry-run")
        assert result.returncode == 3, (entry, result.stderr)
        assert "protected path" in result.stderr, entry
        assert "refusing to run" in result.stderr, entry
        assert target.read_bytes() == before, entry

    missing = tmp_path / "nofiles"
    script = copy_script(missing)
    write_manifest(missing, [])
    result = run(script, NEW_NAME, "--dry-run")
    assert result.returncode == 3, result.stderr
    assert "no 'files' array" in result.stderr
