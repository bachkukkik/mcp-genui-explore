"""AC-GEN-202 — tenant isolation: identity chooses the tenant, nothing else.

Two stock PocketBase tenants, two users, one app. Every assertion reads the
tenants directly with their own superuser tokens, so the claim is about where
the data landed, not about what the app said.

Hermetic: local processes in a temp dir on free loopback ports, killed at the
end of the module. Skips cleanly without the Go toolchain or the binary.
"""
import json

import pytest

import tenant_harness as harness

ALICE_EMAIL = "alice-tenant-a@example.test"
BOB_EMAIL = "bob-tenant-b@example.test"
CAROL_EMAIL = "carol-no-tenant@example.test"
PASSWORD = "tenant-isolation-123"


@pytest.fixture(scope="module")
def live():
    with harness.teardown_stack(("a", "b")) as stack:
        admin = stack.app.admin_token()
        app = stack.app
        alice = app.create_user(admin, ALICE_EMAIL, PASSWORD, ["operator"])
        bob = app.create_user(admin, BOB_EMAIL, PASSWORD, ["operator"])
        carol = app.create_user(admin, CAROL_EMAIL, PASSWORD, ["operator"])
        assert app.assign_tenant(admin, alice, "a")[0] == 200
        assert app.assign_tenant(admin, bob, "b")[0] == 200
        stack.admin = admin
        stack.alice = app.user_token(ALICE_EMAIL, PASSWORD)
        stack.bob = app.user_token(BOB_EMAIL, PASSWORD)
        stack.carol = app.user_token(CAROL_EMAIL, PASSWORD)
        stack.ids = {"alice": alice, "bob": bob, "carol": carol}
        yield stack


def test_each_user_writes_only_its_tenant(live):
    """AC-GEN-202: alice's card moves in A, bob's card is a separate row in B."""
    app, tenant_a, tenant_b = live.app, live.tenants["a"], live.tenants["b"]

    alice_card = app.instance(live.alice)
    for expected in (1, 2):
        result, text = app.text(live.alice, "genui_action",
                                {"instance": alice_card, "op": "increment"})
        assert result.get("isError") is not True, text
        assert f"Count: {expected}" in text, text

    assert harness.count_of(tenant_a, alice_card) == 2
    bob_card = app.instance(live.bob)
    assert bob_card != alice_card, "two placements share one instance"
    assert harness.count_of(tenant_b, bob_card) == 0, "tenant b saw alice's writes"
    assert tenant_b.record(alice_card) is None, "tenant b holds a row for A's card"

    result, text = app.text(live.bob, "genui_action",
                            {"instance": bob_card, "op": "increment"})
    assert result.get("isError") is not True, text
    assert "Count: 1" in text, text
    assert harness.count_of(tenant_b, bob_card) == 1
    assert harness.count_of(tenant_a, alice_card) == 2, "tenant a moved when bob wrote"

    # The tenant that holds a card resolves it; the other cannot.
    result, text = app.text(live.bob, "show_genui_card",
                            {"instance": alice_card})
    assert result.get("isError") is True, text
    assert "unknown card instance" in text, text

    live.alice_card = alice_card
    live.bob_card = bob_card


def test_tool_argument_cannot_select_a_tenant(live):
    """AC-GEN-202: {"tenant": "b"} in the arguments still writes A."""
    app, tenant_a, tenant_b = live.app, live.tenants["a"], live.tenants["b"]
    result, text = app.text(live.alice, "genui_action",
                            {"instance": live.alice_card, "op": "increment",
                             "tenant": "b"})
    assert result.get("isError") is not True, text
    assert harness.count_of(tenant_a, live.alice_card) == 3, (
        "the argument did not reach A")
    assert harness.count_of(tenant_b, live.bob_card) == 1, (
        "the argument selected tenant B")


def test_user_with_no_tenant_is_denied(live):
    """AC-GEN-202: no assignment means the denial, not a default tenant."""
    app = live.app
    for tool, arguments in (("show_genui_card", {}),
                            ("genui_action", {"instance": live.alice_card,
                                              "op": "increment"})):
        result, text = app.text(live.carol, tool, arguments)
        assert result.get("isError") is True, f"{tool} was not denied: {text}"
        assert "no tenant assigned" in text, text

    # The static service principal is denied too, unless GENUI_SERVICE_TENANT
    # names one: a deployment-wide token must not pick a tenant by accident.
    result, text = app.text(harness.STATIC_TOKEN, "show_genui_card")
    assert result.get("isError") is True, text
    assert "no tenant assigned" in text, text

    assert harness.count_of(live.tenants["a"], live.alice_card) == 3
    assert harness.count_of(live.tenants["b"], live.bob_card) == 1


def test_non_superuser_cannot_write_own_tenant(live):
    """AC-GEN-202: the users rules and hooks refuse a self-service tenant."""
    app = live.app
    status, body = harness.request(
        app.base, "PATCH",
        f"/api/collections/users/records/{live.ids['alice']}",
        {"tenant": "b"}, live.alice)
    # 404 is PocketBase's own refusal: with no view rule the record is not
    # even visible to its owner. The rule below is the layer that still holds
    # if a deployment later opens self-service profile edits.
    assert status in (400, 403, 404), (
        f"a non-superuser tenant write -> {status} {body[:200]}")

    superuser = app.superuser_token()
    status, body = harness.request(
        app.base, "GET", "/api/collections/users", token=superuser)
    assert status == 200, f"collection read -> {status} {body[:200]}"
    rule = json.loads(body).get("updateRule") or ""
    assert "@request.body.tenant:isset = false" in rule, rule
    assert "@request.body.roles:isset = false" in rule, rule

    status, listing = app.admin(live.admin, "GET", "/users")
    assert status == 200
    tenants = {row["email"]: row["tenant"] for row in listing["users"]}
    assert tenants[ALICE_EMAIL] == "a", tenants
    assert tenants[BOB_EMAIL] == "b", tenants
    assert tenants[CAROL_EMAIL] == "", tenants


def test_admin_console_assigns_a_tenant(live):
    """AC-GEN-202: the console offers the configured slugs and saves one."""
    app = live.app
    session = harness.login(app.base, harness.APP_ADMIN_EMAIL,
                            harness.APP_ADMIN_PASSWORD)
    status, body = session.get("/admin")
    assert status == 200, status
    assert 'name="tenant"' in body, "the console has no tenant select"
    assert '<option value="a"' in body and '<option value="b"' in body, body

    csrf = dict(harness.HIDDEN.findall(body)).get("csrf", "")
    carol = live.ids["carol"]
    status, _ = session.post(f"/admin/users/{carol}/tenant",
                             {"csrf": csrf, "tenant": "b"})
    assert status == 200, f"console tenant save -> {status}"
    _, listing = app.admin(live.admin, "GET", "/users")
    tenants = {row["email"]: row["tenant"] for row in listing["users"]}
    assert tenants[CAROL_EMAIL] == "b", tenants

    # An unconfigured slug is refused, and the assignment is unchanged.
    status, _ = session.post(f"/admin/users/{carol}/tenant",
                             {"csrf": csrf, "tenant": "zzz"})
    assert status == 400, f"unconfigured tenant -> {status}"
    _, listing = app.admin(live.admin, "GET", "/users")
    tenants = {row["email"]: row["tenant"] for row in listing["users"]}
    assert tenants[CAROL_EMAIL] == "b", tenants

    session.post(f"/admin/users/{carol}/tenant", {"csrf": csrf, "tenant": ""})
