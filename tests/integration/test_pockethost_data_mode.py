"""AC-GEN-201 — remote data mode against a stock PocketBase tenant.

The app runs with GENUI_TENANTS pointing at one throwaway tenant, which is a
stock PocketBase process — the same version the app embeds, which is what a
PocketHost instance runs. A user creates a card and increments it through
MCP, and the tenant is read directly with its own superuser token: the
instance's row must be there, not in the app's pb_data.

Hermetic: both processes are local, in a temp dir, on free loopback ports, and
are killed at the end of the module. Skips cleanly without the Go toolchain or
the stock binary.
"""
import pytest

import tenant_harness as harness

ALICE_EMAIL = "alice-data-mode@example.test"
ALICE_PASSWORD = "alice-data-mode-123"


@pytest.fixture(scope="module")
def live():
    with harness.teardown_stack(("a",)) as stack:
        yield stack


def test_remote_mode_reads_and_writes_the_tenant(live):
    """AC-GEN-201: two MCP increments land in the tenant's own row."""
    app, tenant = live.app, live.tenants["a"]
    admin = app.admin_token()
    alice_id = app.create_user(admin, ALICE_EMAIL, ALICE_PASSWORD,
                               ["operator"])
    status, assigned = app.assign_tenant(admin, alice_id, "a")
    assert status == 200 and assigned["tenant"] == "a", assigned

    token = app.user_token(ALICE_EMAIL, ALICE_PASSWORD)

    result, text = app.text(token, "show_genui_card")
    assert result.get("isError") is not True, text
    assert "Count: 0" in text, text
    instance = harness.instance_of(result)
    # Creating the card is a tenant write: the row exists at 0 before any
    # click, and it lives on the tenant, not in the app's pb_data.
    assert harness.count_of(tenant, instance) == 0

    for expected in (1, 2):
        result, text = app.text(token, "genui_action",
                                {"instance": instance, "op": "increment"})
        assert result.get("isError") is not True, text
        assert f"Count: {expected}" in text, text
        assert harness.count_of(tenant, instance) == expected, (
            f"tenant a count = {harness.count_of(tenant, instance)}, "
            f"want {expected}")

    # The app created the collection on the tenant through the superuser API.
    status, body = harness.request(
        tenant.url, "GET", "/api/collections/genui_state",
        token=tenant.token())
    assert status == 200, f"genui_state collection -> {status} {body[:200]}"
    assert '"kind"' in body, body[:400]


def test_embedded_mode_is_unchanged_without_tenants():
    """AC-GEN-201: with GENUI_TENANTS unset the app is embedded, as before."""
    with harness.teardown_stack(()) as stack:
        app = stack.app
        admin = app.admin_token()
        app.create_user(admin, "carol-embedded@example.test",
                        "carol-embedded-123", ["operator"])
        token = app.user_token("carol-embedded@example.test",
                               "carol-embedded-123")
        instance = app.instance(token)
        result, text = app.text(token, "genui_action",
                                {"instance": instance, "op": "increment"})
        assert result.get("isError") is not True, text
        assert "Count: 1" in text, text

        # No tenant configured means no tenant column on the console.
        session = harness.login(app.base, harness.APP_ADMIN_EMAIL,
                                harness.APP_ADMIN_PASSWORD)
        status, body = session.get("/admin")
        assert status == 200, status
        assert 'name="tenant"' not in body, "embedded mode showed a tenant select"
