"""PocketBase credentials for the e2e tier (AC-GEN-013).

The built-in `users` collection allows no public create, so the image's own
superuser CLI seeds a superuser, that token opens the create, and the user then
authenticates with its password. Stdlib only, like the driver that imports it.

The credentials are test-only values created inside a throwaway container;
they are never a real account.
"""
import json
import subprocess
import urllib.error
import urllib.request

SUPERUSER_EMAIL = "e2e-superuser@example.com"
USER_EMAIL = "e2e-user@example.com"
USER_PASSWORD = "e2e-password-123"


def post(base, path, payload, token=None):
    """POST one JSON body to the container's REST API; return (status, body)."""
    request = urllib.request.Request(
        base + path, data=json.dumps(payload).encode(), method="POST"
    )
    request.add_header("content-type", "application/json")
    if token:
        request.add_header("authorization", f"Bearer {token}")
    try:
        with urllib.request.urlopen(request, timeout=30) as response:
            return response.status, response.read()
    except urllib.error.HTTPError as error:
        return error.code, error.read()


def mint_tokens(base, container):
    """Return (users token, superuser token) for the running container."""
    subprocess.run(
        ["docker", "exec", container, "/genui", "superuser", "upsert",
         SUPERUSER_EMAIL, USER_PASSWORD],
        check=True, capture_output=True,
    )
    status, body = post(
        base, "/api/collections/_superusers/auth-with-password",
        {"identity": SUPERUSER_EMAIL, "password": USER_PASSWORD},
    )
    if status != 200:
        raise SystemExit(f"superuser auth -> {status} {body[:200]!r}")
    superuser_token = json.loads(body)["token"]

    status, body = post(
        base, "/api/collections/users/records",
        {
            "email": USER_EMAIL,
            "password": USER_PASSWORD,
            "passwordConfirm": USER_PASSWORD,
            "verified": True,
        },
        token=superuser_token,
    )
    if status != 200:
        raise SystemExit(f"create users record -> {status} {body[:200]!r}")

    status, body = post(
        base, "/api/collections/users/auth-with-password",
        {"identity": USER_EMAIL, "password": USER_PASSWORD},
    )
    if status != 200:
        raise SystemExit(f"users auth -> {status} {body[:200]!r}")
    return json.loads(body)["token"], superuser_token
