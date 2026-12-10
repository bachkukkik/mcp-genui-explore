"""PocketBase credentials and records for the e2e tier (AC-GEN-013, 130-136).

The built-in `users` collection allows no public create, so the image's own
superuser CLI seeds a superuser, that token opens the writes, and the user then
authenticates with its password. Stdlib only, like the drivers that import it.

The credentials are test-only values created inside a throwaway container;
they are never a real account.
"""
import json
import subprocess
import urllib.error
import urllib.parse
import urllib.request

SUPERUSER_EMAIL = "e2e-superuser@example.com"
USER_EMAIL = "e2e-user@example.com"
USER_PASSWORD = "e2e-password-123"


def request(base, method, path, payload=None, token=None):
    """Send one JSON request to the container's REST API.

    Returns (status, body bytes). A 4xx is returned, not raised, so callers can
    assert the refusal.
    """
    data = json.dumps(payload).encode() if payload is not None else None
    req = urllib.request.Request(base + path, data=data, method=method)
    if data is not None:
        req.add_header("content-type", "application/json")
    if token:
        req.add_header("authorization", f"Bearer {token}")
    try:
        with urllib.request.urlopen(req, timeout=30) as response:
            return response.status, response.read()
    except urllib.error.HTTPError as error:
        return error.code, error.read()


def post(base, path, payload, token=None):
    """Backwards-compatible POST helper; returns (status, body)."""
    return request(base, "POST", path, payload, token)


def superuser_token(base, container):
    """Upsert the throwaway superuser and return its auth token."""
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
    return json.loads(body)["token"]


def user_id(base, superuser, email):
    """Return one users record id, or None."""
    query = "/api/collections/users/records?perPage=1&filter=" + \
        urllib.parse.quote(f'email="{email}"')
    status, body = request(base, "GET", query, token=superuser)
    if status != 200:
        return None
    items = json.loads(body).get("items", [])
    return items[0]["id"] if items else None


def create_user(base, superuser, email, password, roles=()):
    """Create a user (or update its roles) and return the record id."""
    status, body = post(
        base, "/api/collections/users/records",
        {
            "email": email,
            "password": password,
            "passwordConfirm": password,
            "verified": True,
            "roles": list(roles),
        },
        token=superuser,
    )
    if status == 200:
        return json.loads(body)["id"]
    existing = user_id(base, superuser, email)
    if existing is None:
        raise SystemExit(f"create users record -> {status} {body[:200]!r}")
    status, body = request(
        base, "PATCH", f"/api/collections/users/records/{existing}",
        {"roles": list(roles)}, superuser,
    )
    if status != 200:
        raise SystemExit(f"update roles -> {status} {body[:200]!r}")
    return existing


def add_identity(base, superuser, provider, subject, record_id):
    """Write one identities row through the superuser (a seed, not the /link
    flow — identity_e2e exercises /link itself)."""
    status, body = post(
        base, "/api/collections/identities/records",
        {"provider": provider, "subject": subject, "user": record_id},
        token=superuser,
    )
    if status != 200:
        raise SystemExit(f"create identity -> {status} {body[:200]!r}")


def mint_tokens(base, container):
    """Return (users token, superuser token) for the running container."""
    superuser = superuser_token(base, container)
    create_user(base, superuser, USER_EMAIL, USER_PASSWORD)
    status, body = post(
        base, "/api/collections/users/auth-with-password",
        {"identity": USER_EMAIL, "password": USER_PASSWORD},
    )
    if status != 200:
        raise SystemExit(f"users auth -> {status} {body[:200]!r}")
    return json.loads(body)["token"], superuser
