"""Unit tier — the Fly deployment contract. IDs: AC-GEN-010.

Hermetic: reads tracked files only. The numbers here are the cost shape the
build spec promises (docs/prd/02-build-spec.md, T3): a stopped 256 MB machine
that costs about a cent a month, never an always-on one.
"""
import tomllib
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parents[2]
FLY = REPO_ROOT / "fly.toml"


def _fly():
    # fly.toml is TOML; tomllib is stdlib since 3.11, so no YAML stand-in.
    with FLY.open("rb") as handle:
        return tomllib.load(handle)


def test_ac_gen_010_fly_pins_the_cheap_vm():
    """AC-GEN-010: shared-cpu-1x, 256 MB, and exactly one vm definition."""
    config = _fly()
    vms = config["vm"]
    assert isinstance(vms, list) and len(vms) == 1, vms
    vm = vms[0]
    assert vm["size"] == "shared-cpu-1x", vm
    assert str(vm["memory"]).lower() == "256mb", vm


def test_ac_gen_010_fly_stops_when_idle():
    """AC-GEN-010: auto-stop on, no always-on machine, port 8090."""
    service = _fly()["http_service"]
    assert service["internal_port"] == 8090
    assert service["auto_stop_machines"] == "stop"
    assert service["auto_start_machines"] is True
    assert service["min_machines_running"] == 0


def test_ac_gen_010_fly_mounts_the_data_volume():
    """AC-GEN-010: SQLite lives on a volume, so a stopped machine keeps state."""
    config = _fly()
    assert config["app"] == "mcp-genui-explorer"
    assert config["build"]["dockerfile"] == "Dockerfile"
    # Fly accepts a single `[mounts]` table; `[[mounts]]` is the list form.
    mounts = config["mounts"]
    if isinstance(mounts, dict):
        mounts = [mounts]
    assert isinstance(mounts, list) and len(mounts) == 1, mounts
    assert mounts[0]["source"] == "pb_data"
    assert mounts[0]["destination"] == "/pb_data"
