"""AC-GEN-154 — password administration and its session rule (PRD 11).

Imported by admin_e2e.py so the check shares that driver's server, accounts
and HTTP helpers; the driver passes them in, so this module owns no transport
and no fixtures. Stdlib only.

The rule under test: you keep the session you are using, and anyone else whose
password you reset is signed out. PocketBase rotates the auth token key on a
password change, so both the browser cookie session and the bearer token that
target held before the reset stop resolving.
"""
import json
import re

# Distinct values, so the leak check can name the one that escaped.
NEW_VIEWER = "viewer-password-456"
NEW_ADMIN = "admin-password-456"
NEWER_ADMIN = "admin-password-456-b"
FINAL_ADMIN = "admin-password-789"
API_VIEWER = "viewer-password-789"
FORM = {"content-type": "application/x-www-form-urlencoded"}
JSON = {"content-type": "application/json"}
PASSWORD_FORM = re.compile(
    r'action="/admin/users/(\w+)/password">(.*?)</form>', re.S)


def password_forms(body):
    """Map each user id to the markup of its own set-password form."""
    return dict(PASSWORD_FORM.findall(body))


def check_154(send, form, hidden, client, login, api, rpc, csrf_of, check,
              admin, viewer):
    """Deny a non-admin, then walk every session case on both faces."""
    viewer_id = viewer["id"]
    admin_id = admin["id"]
    bodies = []
    viewer_jar, viewer_opener, _ = login(viewer["email"], viewer["password"])
    status, _, _ = send(viewer_opener, "GET", "/api/admin/users")
    check("AC-GEN-154", status == 403,
          f"target's session before the reset -> {status}")
    status, _ = rpc(viewer["token"], "tools/list")
    check("AC-GEN-154", status == 200,
          f"target's bearer before the reset -> {status}")

    payload = json.dumps({"password": NEW_VIEWER}).encode()
    status, body, _ = send(viewer_opener, "PUT",
                           f"/api/admin/users/{viewer_id}/password", payload,
                           JSON)
    bodies.append(body)
    check("AC-GEN-154", status == 403, f"viewer PUT password -> {status}")

    status, body, _ = send(viewer_opener, "POST",
                           f"/admin/users/{viewer_id}/password", form({
                               "csrf": csrf_of(viewer_jar),
                               "password": NEW_VIEWER,
                               "confirm": NEW_VIEWER}), FORM)
    bodies.append(body)
    check("AC-GEN-154", status == 403,
          f"viewer POST password form -> {status}")

    status, body, _ = send(admin["opener"], "GET", "/admin")
    bodies.append(body)
    forms = password_forms(body)
    own, other = forms.get(admin_id, ""), forms.get(viewer_id, "")
    check("AC-GEN-154",
          'name="confirm"' in other
          and 'autocomplete="new-password"' in other
          and 'name="revoke_sessions"' not in other
          and "Signs this user out everywhere." in other
          and 'name="revoke_sessions"' in own
          and "Sign out all my sessions" in own
          and body.count('name="revoke_sessions"') == 1,
          "console: the sign-out checkbox is on the own row only")
    csrf = hidden(body).get("csrf", "")
    status, _, headers = send(client(admin["jar"], follow=False), "POST",
                              f"/admin/users/{viewer_id}/password", form({
                                  "csrf": csrf,
                                  "password": NEW_VIEWER,
                                  "confirm": NEW_VIEWER}), FORM)
    check("AC-GEN-154", status == 303
          and headers.get("location") == "/admin",
          f"admin sets another user's password -> {status} "
          f"{headers.get('location')!r}")

    status, _, _ = send(viewer_opener, "GET", "/api/admin/users")
    check("AC-GEN-154", status == 401,
          f"target's cookie session after the reset -> {status}")
    status, _ = rpc(viewer["token"], "tools/list")
    check("AC-GEN-154", status == 401,
          f"target's bearer token after the reset -> {status}")
    _, _, new_viewer = login(viewer["email"], NEW_VIEWER)
    _, _, old_viewer = login(viewer["email"], viewer["password"])
    check("AC-GEN-154", new_viewer == 303 and old_viewer == 401,
          f"target new password -> {new_viewer}, old -> {old_viewer}")

    _, viewer_again, _ = login(viewer["email"], NEW_VIEWER)
    status, payload = api(admin["token"], "PUT",
                          f"/api/admin/users/{viewer_id}/password",
                          {"password": API_VIEWER,
                           "revoke_sessions": False})
    bodies.append(json.dumps(payload))
    check("AC-GEN-154", status == 200 and payload.get("id") == viewer_id
          and payload.get("email") == viewer["email"],
          f"admin PUT password -> {status} {payload}")
    status, _, _ = send(viewer_again, "GET", "/api/admin/users")
    check("AC-GEN-154", status == 401,
          f"target's session after the API reset (flag ignored) -> {status}")

    status, body, _ = send(admin["opener"], "GET", "/admin")
    csrf = hidden(body).get("csrf", "")
    status, _, headers = send(client(admin["jar"], follow=False), "POST",
                              f"/admin/users/{admin_id}/password", form({
                                  "csrf": csrf,
                                  "password": NEW_ADMIN,
                                  "confirm": NEW_ADMIN}), FORM)
    check("AC-GEN-154", status == 303, f"admin sets own password -> {status}")
    status, body, _ = send(admin["opener"], "GET", "/admin")
    bodies.append(body)
    check("AC-GEN-154", status == 200 and admin["email"] in body,
          f"own reset keeps the acting session -> {status}")
    _, _, new_admin = login(admin["email"], NEW_ADMIN)
    _, _, old_admin = login(admin["email"], admin["password"])
    check("AC-GEN-154", new_admin == 303 and old_admin == 401,
          f"admin new password -> {new_admin}, old -> {old_admin}")

    status, body, _ = send(admin["opener"], "GET", "/admin")
    csrf = hidden(body).get("csrf", "")
    status, _, headers = send(client(admin["jar"], follow=False), "POST",
                              f"/admin/users/{admin_id}/password", form({
                                  "csrf": csrf,
                                  "password": NEWER_ADMIN,
                                  "confirm": NEWER_ADMIN,
                                  "revoke_sessions": "1"}), FORM)
    check("AC-GEN-154", status == 303,
          f"own reset with the checkbox -> {status}")
    status, _, headers = send(client(admin["jar"], follow=False), "GET",
                              "/admin")
    check("AC-GEN-154", status == 303
          and headers.get("location", "").startswith("/login"),
          f"own session after the checked reset -> {status} "
          f"{headers.get('location')!r}")
    status, _ = rpc(admin["token"], "tools/list")
    check("AC-GEN-154", status == 401,
          f"own bearer token after the checked reset -> {status}")
    admin["jar"], admin["opener"], again = login(admin["email"], NEWER_ADMIN)
    check("AC-GEN-154", again == 303,
          f"admin signs in again with the new password -> {again}")

    status, body, _ = send(admin["opener"], "GET", "/admin")
    csrf = hidden(body).get("csrf", "")
    status, body, _ = send(admin["opener"], "POST",
                           f"/admin/users/{viewer_id}/password", form({
                               "csrf": csrf,
                               "password": NEW_VIEWER,
                               "confirm": "different-password-1"}), FORM)
    bodies.append(body)
    check("AC-GEN-154", status == 400,
          f"mismatched confirmation -> {status}")

    status, body, _ = send(admin["opener"], "POST",
                           f"/admin/users/{viewer_id}/password", form({
                               "csrf": csrf,
                               "password": "short",
                               "confirm": "short"}), FORM)
    bodies.append(body)
    check("AC-GEN-154", status == 400, f"short password -> {status}")

    status, body, _ = send(admin["opener"], "POST",
                           f"/admin/users/{viewer_id}/password", form({
                               "password": NEW_VIEWER,
                               "confirm": NEW_VIEWER}), FORM)
    bodies.append(body)
    check("AC-GEN-154", status == 400, f"form without CSRF -> {status}")

    status, body, _ = send(admin["opener"], "PUT",
                           f"/api/admin/users/{admin_id}/password",
                           json.dumps({
                               "password": FINAL_ADMIN,
                               "revoke_sessions": True}).encode(), JSON)
    bodies.append(body)
    check("AC-GEN-154", status == 200,
          f"own API reset with revoke_sessions -> {status}")
    status, _, headers = send(client(admin["jar"], follow=False), "GET",
                              "/admin")
    check("AC-GEN-154", status == 303,
          f"own session after the API revoke -> {status}")

    leaked = [secret for secret in
              (NEW_VIEWER, NEW_ADMIN, NEWER_ADMIN, FINAL_ADMIN, API_VIEWER)
              if any(secret in text for text in bodies)]
    check("AC-GEN-154", not leaked,
          f"no response body carries a password value (leaked {leaked})")
