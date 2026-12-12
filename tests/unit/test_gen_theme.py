"""Unit tier — gen-theme generator contract. IDs: AC-DS-001, AC-DS-002.

Hermetic: every case copies the script and its single input into tmp_path and
drives the copy with subprocess. The repo's own tracked artifacts are never
written — a concurrent agent may be editing them.
"""
import hashlib
import shutil
import subprocess
import sys
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parents[2]
GENERATOR = REPO_ROOT / "scripts" / "gen-theme.py"
SOURCE = REPO_ROOT / "theme" / "tokens.json"
CSS_OUT = Path("app") / "theme" / "tokens.css"
TS_OUT = Path("ui") / "src" / "tokens.generated.ts"
TIMEOUT = 60


def make_tree(root):
    """Copy the generator and its only input into a throwaway repo root."""
    script = root / "scripts" / "gen-theme.py"
    script.parent.mkdir(parents=True, exist_ok=True)
    shutil.copyfile(GENERATOR, script)
    (root / "theme").mkdir(parents=True, exist_ok=True)
    shutil.copyfile(SOURCE, root / "theme" / "tokens.json")
    return script


def run(script, *args):
    """Run the generator copy with a hard timeout, capturing its output."""
    return subprocess.run(
        [sys.executable, str(script), *args],
        cwd=script.parent.parent,
        stdin=subprocess.DEVNULL,
        capture_output=True,
        text=True,
        timeout=TIMEOUT,
        check=False,
    )


def digest(path):
    """Return the SHA-256 hex digest of one artifact's bytes."""
    return hashlib.sha256(path.read_bytes()).hexdigest()


def test_generator_is_idempotent(tmp_path):
    """AC-DS-001: two consecutive runs exit 0 and hash identically."""
    script = make_tree(tmp_path)

    first = run(script)
    assert first.returncode == 0, first.stderr

    paths = [tmp_path / CSS_OUT, tmp_path / TS_OUT]
    for path in paths:
        assert path.is_file(), path
        assert path.stat().st_size > 0, path

    before = [digest(path) for path in paths]
    second = run(script)
    assert second.returncode == 0, second.stderr
    after = [digest(path) for path in paths]

    assert before == after
    for path in paths:
        assert path.stat().st_size > 0, path


def test_artifacts_carry_the_expected_shape(tmp_path):
    """AC-DS-001: the CSS is a real rule set and the TS is an export."""
    script = make_tree(tmp_path)
    assert run(script).returncode == 0

    css = (tmp_path / CSS_OUT).read_text(encoding="utf-8")
    ts = (tmp_path / TS_OUT).read_text(encoding="utf-8")
    assert ":root {" in css
    assert "prefers-color-scheme: dark" in css
    assert "export const tokensCSS" in ts
    assert css.splitlines()[0] in ts


def test_check_detects_drift(tmp_path):
    """AC-DS-002: --check fails on a mutated or missing output, 0 when true."""
    script = make_tree(tmp_path)
    assert run(script).returncode == 0

    assert run(script, "--check").returncode == 0

    css = tmp_path / CSS_OUT
    original = css.read_bytes()
    css.write_bytes(original + b"/* drifted */\n")
    assert digest(css) != hashlib.sha256(original).hexdigest()

    drifted = run(script, "--check")
    assert drifted.returncode != 0
    assert "stale" in drifted.stderr

    css.write_bytes(original)
    assert digest(css) == hashlib.sha256(original).hexdigest()
    assert run(script, "--check").returncode == 0

    (tmp_path / TS_OUT).unlink()
    missing = run(script, "--check")
    assert missing.returncode != 0
    assert "unreadable" in missing.stderr

    assert run(script).returncode == 0
    assert run(script, "--check").returncode == 0
