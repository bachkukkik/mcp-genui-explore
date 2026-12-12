"""AC-GEN-060 / AC-GEN-201 — a pre-instance genui_state is upgraded in place.

The app has to serve a tenant that ran the single-counter build: its
`genui_state` exists with only `surface_id` and `counter`. The client must add
the instance fields to that collection, not fail on it, and the old row must
not read as a card.

Hermetic: one stock PocketBase tenant and the app, both local, both killed at
the end of the module.
"""
import json

import tenant_harness as harness

EMAIL = "dave-upgrade@example.test"
PASSWORD = "dave-upgrade-123"
LEGACY_FIELDS = [
    {"name": "surface_id", "type": "text", "required": True},
    {"name": "counter", "type": "number", "onlyInt": True},
]
INSTANCE_FIELDS = {"kind", "count", "left", "right", "owner"}


def test_legacy_collection_gains_the_instance_fields():
    with harness.teardown_stack(("a",)) as stack:
        tenant = stack.tenants["a"]
        token = tenant.token()
        status, body = harness.request(tenant.url, "POST", "/api/collections", {
            "name": "genui_state", "type": "base", "fields": LEGACY_FIELDS,
        }, token)
        assert status == 200, f"legacy collection -> {status} {body[:200]}"
        status, body = harness.request(
            tenant.url, "POST", "/api/collections/genui_state/records",
            {"surface_id": "genui_card", "counter": 7}, token)
        assert status == 200, f"legacy row -> {status} {body[:200]}"
        legacy_id = json.loads(body)["id"]

        app = stack.app
        admin = app.admin_token()
        dave = app.create_user(admin, EMAIL, PASSWORD, ["operator"])
        status, assigned = app.assign_tenant(admin, dave, "a")
        assert status == 200, assigned
        user = app.user_token(EMAIL, PASSWORD)

        card = app.instance(user)
        assert card and card != legacy_id, card

        record = tenant.record(card)
        assert record is not None, "the card is not a row on the tenant"
        assert record["kind"] == "counter" and record["count"] == 0, record

        status, body = harness.request(
            tenant.url, "GET", "/api/collections/genui_state", token=token)
        assert status == 200, f"collection read -> {status} {body[:200]}"
        names = {field["name"] for field in json.loads(body)["fields"]}
        assert INSTANCE_FIELDS <= names, names

        # A row from before instances is not a card, and neither id is shared.
        result, text = app.text(user, "show_genui_card", {"instance": legacy_id})
        assert result.get("isError") is True, text
        assert "unknown card instance" in text, text
