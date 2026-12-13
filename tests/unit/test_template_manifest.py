"""Unit tier — template.json manifest contract. ID: AC-TPL-001.

The manifest is the single source of truth for what a rename may rewrite, so
the test locks its shape, its placeholder keys, and its file list: every entry
must exist and none may sit in the protected set the script refuses.
"""
import json
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parents[2]
MANIFEST = REPO_ROOT / "template.json"
PROTECTED = (".credentials/", "kb/raw/", "tests/fixtures/", ".git/")
REQUIRED = ("MODULE_PATH", "PROJECT_NAME", "IMAGE_NAME", "FLY_APP")


def load():
    """Return the parsed manifest."""
    return json.loads(MANIFEST.read_text(encoding="utf-8"))


def test_manifest():
    """AC-TPL-001: shape, placeholders, and a files list that exists."""
    assert MANIFEST.is_file()
    manifest = load()

    assert manifest["isTemplate"] is True
    assert isinstance(manifest["name"], str) and manifest["name"].strip()
    assert isinstance(manifest["description"], str)
    assert manifest["description"].strip()

    placeholders = manifest["placeholders"]
    assert isinstance(placeholders, dict)
    for key in REQUIRED:
        assert key in placeholders, key
        assert isinstance(placeholders[key], str), key
        assert placeholders[key].strip(), key

    files = manifest["files"]
    assert isinstance(files, list)
    assert files, "files must not be empty"
    assert len(set(files)) == len(files), "files contains a duplicate"

    for entry in files:
        assert isinstance(entry, str), entry
        assert entry.strip() == entry, entry
        assert not Path(entry).is_absolute(), entry
        assert (REPO_ROOT / entry).exists(), entry


def test_files_avoid_protected_paths():
    """AC-TPL-001: no entry points under the protected set or out of tree."""
    for entry in load()["files"]:
        parts = entry.split("/")
        assert ".." not in parts, entry
        for prefix in PROTECTED:
            assert not entry.startswith(prefix), entry
            assert not entry.startswith(prefix.rstrip("/") + "/"), entry
