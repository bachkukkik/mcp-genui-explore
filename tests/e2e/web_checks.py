"""AC-GEN-136 — the web API is instance-scoped and role-gated.

Imported by identity_e2e.py so the web tier shares its server and sessions.
The driver passes its own HTTP helpers in, so this module owns no transport.
Stdlib only.
"""
import json

JSON_TYPE = {"content-type": "application/json"}


def web_count(send, anon, token, instance):
    """One instance's count, read through the web API with a bearer token."""
    status, body, _ = send(anon(), "GET", f"/api/genui/instances/{instance}",
                           headers={"authorization": f"Bearer {token}"})
    if status != 200:
        raise SystemExit(f"web card {instance} -> {status} {body[:200]}")
    for message in json.loads(body)["a2ui"]:
        update = message.get("updateDataModel", {})
        if update.get("path") == "/":
            return update["value"]["count"]
    raise SystemExit("web card: no root updateDataModel")


def check_136(send, anon, call, text_of, check, static_token,
              viewer, operator, admin):
    """A viewer makes and reads a card but cannot act; an operator can."""
    kind = json.dumps({"kind": "counter"}).encode()
    action = json.dumps({"op": "increment"}).encode()
    status, _, _ = send(anon(), "GET", "/api/genui/instances/instnotthere001")
    check("AC-GEN-136", status == 401, f"web without a session -> {status}")

    status, body, _ = send(viewer["opener"], "POST", "/api/genui/instances",
                           kind, JSON_TYPE)
    instance = json.loads(body)["instance"] if status == 200 else ""
    action_status, reply, _ = send(
        viewer["opener"], "POST", f"/api/genui/instances/{instance}/action",
        action, JSON_TYPE)
    apps_status, apps, _ = send(viewer["opener"], "GET", "/api/genui/apps")
    slugs = [app["slug"] for app in json.loads(apps)["apps"]]
    check("AC-GEN-136",
          status == 200 and bool(instance) and action_status == 403
          and json.loads(reply).get("action") == "act"
          and "counter" in slugs and "ops" not in slugs,
          f"viewer web: card {status}, action {action_status}, apps {slugs}")

    before = web_count(send, anon, static_token, instance)
    status, _, _ = send(operator["opener"], "POST",
                        f"/api/genui/instances/{instance}/action",
                        action, JSON_TYPE)
    after = web_count(send, anon, static_token, instance)
    check("AC-GEN-136", status == 200 and after == before + 1,
          f"operator web action -> {status}, count {before} -> {after}")

    apps_status, apps, _ = send(admin["opener"], "GET", "/api/genui/apps")
    admin_slugs = [app["slug"] for app in json.loads(apps)["apps"]]
    ops = call(admin["tokens"]["access_token"], "show_ops_card")
    check("AC-GEN-136",
          apps_status == 200 and "ops" in admin_slugs
          and ops.get("isError") is not True and "GenUI Ops" in text_of(ops),
          f"admin web: apps {admin_slugs}, ops card over MCP")
