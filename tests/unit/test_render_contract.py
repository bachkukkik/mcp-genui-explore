"""Unit tier — the render contract documentation contract. ID: AC-GEN-309.

The template must tell a cloner where a new render modality touches the tree:
the schema, the adapter directory, and the command that re-runs the cases.
"""
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parents[2]
TEMPLATE = REPO_ROOT / "docs" / "TEMPLATE.md"


def test_ac_gen_309_add_a_modality_section():
    """AC-GEN-309: docs/TEMPLATE.md names schema, adapters and re-run command."""
    text = TEMPLATE.read_text(encoding="utf-8")
    assert "Add a modality" in text
    section = text.split("Add a modality", 1)[1]
    assert "docs/api/render-contract.schema.json" in section
    assert "ui/src/render/" in section
    assert "python3 tests/e2e/render_cases_e2e.py" in section
