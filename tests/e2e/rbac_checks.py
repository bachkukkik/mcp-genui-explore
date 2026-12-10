"""AC-GEN-137 — roles are writable only by a superuser (PRD 08).

Imported by identity_e2e.py so the regression shares its container and
superuser token. Stdlib only.
"""
import json

import pb_auth

PASSWORD = "escalation-123"


def roles_of(base, superuser, record_id):
    """Read one users record's stored roles through the superuser."""
    status, body = pb_auth.request(
        base, "GET", f"/api/collections/users/records/{record_id}",
        token=superuser)
    return json.loads(body).get("roles", []) if status == 200 else None


def check_137(base, superuser, check):
    """Anonymous signup and self-PATCH cannot grant roles; superuser can."""
    status, body = pb_auth.request(base, "GET", "/api/collections/users",
                                   token=superuser)
    check("AC-GEN-137", status == 200
          and json.loads(body).get("createRule") is None,
          f"users createRule -> {json.loads(body).get('createRule')!r}")

    email = "e2e-escalate-anon@example.test"
    status, _ = pb_auth.post(base, "/api/collections/users/records", {
        "email": email, "password": PASSWORD,
        "passwordConfirm": PASSWORD, "roles": ["admin"]})
    check("AC-GEN-137", status in (400, 403, 404)
          and pb_auth.user_id(base, superuser, email) is None,
          f"anonymous signup with roles -> {status}, no record")

    record_id = pb_auth.create_user(base, superuser,
                                    "e2e-escalate-self@example.test",
                                    PASSWORD, ["viewer"])
    status, body = pb_auth.post(
        base, "/api/collections/users/auth-with-password",
        {"identity": "e2e-escalate-self@example.test", "password": PASSWORD})
    token = json.loads(body)["token"] if status == 200 else ""
    status, _ = pb_auth.request(
        base, "PATCH", f"/api/collections/users/records/{record_id}",
        {"roles": ["admin", "operator"]}, token)
    check("AC-GEN-137", status in (400, 403, 404)
          and roles_of(base, superuser, record_id) == ["viewer"],
          f"self-PATCH roles -> {status}, stored roles unchanged")

    status, _ = pb_auth.request(
        base, "PATCH", f"/api/collections/users/records/{record_id}",
        {"roles": ["operator"]}, superuser)
    check("AC-GEN-137", status == 200
          and roles_of(base, superuser, record_id) == ["operator"],
          f"superuser PATCH roles -> {status}, roles updated")
