#!/usr/bin/env python3
"""E2E — in-app role administration (PRD 11, AC-GEN-150..154).

The /admin console, its CSRF forms, the /api/admin JSON API and the
`set_user_roles` MCP tool, driven against a real server.

    python3 tests/e2e/admin_e2e.py

With GENUI_E2E_BASE_URL unset the driver builds and runs the binary itself on
a free loopback port with a throwaway data dir — no Docker and no external
service. Pointed at an existing base, set GENUI_E2E_ADMIN_EMAIL,
GENUI_E2E_ADMIN_PASSWORD and GENUI_E2E_STATIC_TOKEN to that deployment's
bootstrap admin and `MCP_BEARER_TOKEN`; the driver then creates only the users
this run needs.
"""
import http.cookiejar
import json
import os
import re
import shutil
import socket
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request

import pb_auth
from admin_password_checks import check_154
from instance_helpers import instance_of

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
APP = os.path.join(ROOT, "app")
FORM = {"content-type": "application/x-www-form-urlencoded"}
RUN = os.environ.get("GENUI_E2E_RUN_ID", str(int(time.time())))

ADMIN_EMAIL = os.environ.get("GENUI_E2E_ADMIN_EMAIL", "admin-e2e@example.test")
ADMIN_PASSWORD = os.environ.get("GENUI_E2E_ADMIN_PASSWORD", "admin-password-123")
STATIC_TOKEN = os.environ.get("GENUI_E2E_STATIC_TOKEN", "admin-e2e-service-token")
VIEWER_EMAIL = f"admin-e2e-viewer-{RUN}@example.test"
VIEWER_PASSWORD = "viewer-password-123"

BASE = os.environ.get("GENUI_E2E_BASE_URL", "").rstrip("/")
HIDDEN = re.compile(r'<input type="hidden" name="([^"]+)" value="([^"]*)"')
failures = []


def check(ac_id, ok, detail):
    print(f"{'PASS' if ok else 'FAIL'} {ac_id}: {detail}")
    if not ok:
        failures.append(ac_id)


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def anon():
    return urllib.request.build_opener()


def client(jar, follow=True):
    handlers = [urllib.request.HTTPCookieProcessor(jar)]
    if not follow:
        handlers.append(NoRedirect())
    return urllib.request.build_opener(*handlers)


def blunt():
    """A session-less opener that reports a 3xx instead of following it."""
    return urllib.request.build_opener(NoRedirect())


def send(opener, method, path, data=None, headers=None):
    request = urllib.request.Request(BASE + path, data=data, method=method)
    for key, value in (headers or {}).items():
        request.add_header(key, value)
    try:
        with opener.open(request, timeout=30) as response:
            return (response.status, response.read().decode(),
                    {k.lower(): v for k, v in response.headers.items()})
    except urllib.error.HTTPError as error:
        return (error.code, error.read().decode(),
                {k.lower(): v for k, v in error.headers.items()})


def form(values):
    return urllib.parse.urlencode(values, doseq=True).encode()


def hidden(body):
    return dict(HIDDEN.findall(body))


def csrf_of(jar):
    """The double-submit token this browser already holds."""
    return next((c.value for c in jar if c.name == "genui_csrf"), "")


def login(email, password):
    """Log in through /login; returns (jar, opener, status of the POST)."""
    jar = http.cookiejar.CookieJar()
    opener = client(jar)
    status, body, _ = send(opener, "GET", "/login?next=/admin")
    if status != 200:
        raise SystemExit(f"login page -> {status}")
    status, _, _ = send(client(jar, follow=False), "POST", "/login", form({
        "csrf": hidden(body).get("csrf", ""), "next": "/admin",
        "email": email, "password": password}), FORM)
    return jar, opener, status


def users_token(email, password):
    """A PocketBase users token: the MCP and JSON-API bearer for one person."""
    status, body = pb_auth.post(BASE, "/api/collections/users/auth-with-password",
                                {"identity": email, "password": password})
    if status != 200:
        raise SystemExit(f"users auth {email} -> {status} {body[:200]!r}")
    return json.loads(body)["token"]


def api(token, method, path, payload=None):
    status, body = pb_auth.request(BASE, method, path, payload, token)
    return status, (json.loads(body) if body.strip() else {})


def rpc(token, method, params=None):
    payload = {"jsonrpc": "2.0", "id": 1, "method": method}
    if params is not None:
        payload["params"] = params
    status, body, _ = send(anon(), "POST", "/mcp", json.dumps(payload).encode(), {
        "content-type": "application/json",
        "accept": "application/json, text/event-stream",
        "authorization": f"Bearer {token}"})
    return status, (json.loads(body) if body.strip() else {})


def tool_names(token):
    status, document = rpc(token, "tools/list")
    if status != 200:
        return set()
    return {tool["name"] for tool in document.get("result", {}).get("tools", [])}


def call(token, name, arguments=None):
    _, document = rpc(token, "tools/call",
                      {"name": name, "arguments": arguments or {}})
    return document.get("result", {})


def text_of(result):
    return " ".join(item.get("text", "") for item in result.get("content", []))


def user_id(admin_token, email):
    _, listing = api(admin_token, "GET", "/api/admin/users")
    return next((u["id"] for u in listing.get("users", [])
                 if u["email"] == email), "")


def start_server():
    """Build and run the binary; returns (base, (process, data dir, log))."""
    global BASE
    env = os.environ.copy()
    env["PATH"] = os.path.expanduser("~/.local/go/bin") + ":" + env.get("PATH", "")
    go = shutil.which("go", path=env["PATH"])
    if go is None:
        raise SystemExit("go is not installed; set GENUI_E2E_BASE_URL instead")
    tmp = tempfile.mkdtemp(prefix="genui-admin-e2e-")
    binary = os.path.join(tmp, "genui")
    subprocess.run([go, "build", "-o", binary, "."], cwd=APP, check=True, env=env)
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    base = BASE = f"http://127.0.0.1:{port}"
    env.update({
        "PUBLIC_BASE_URL": base,
        "MCP_BEARER_TOKEN": STATIC_TOKEN,
        "GENUI_BOOTSTRAP_ADMIN_EMAIL": ADMIN_EMAIL,
        "GENUI_BOOTSTRAP_ADMIN_PASSWORD": ADMIN_PASSWORD,
    })
    log = open(os.path.join(tmp, "server.log"), "w+")
    proc = subprocess.Popen(
        [binary, "serve", f"--http=127.0.0.1:{port}",
         "--dir=" + os.path.join(tmp, "pbdata")],
        cwd=APP, env=env, stdout=log, stderr=subprocess.STDOUT)
    deadline = time.time() + 60
    while time.time() < deadline:
        if proc.poll() is not None:
            log.seek(0)
            raise SystemExit(f"server exited:\n{log.read()}")
        try:
            status, body, _ = send(anon(), "GET", "/health")
            if status == 200 and body.strip() == "ok":
                return base, (proc, tmp, log)
        except (urllib.error.URLError, ConnectionError):
            pass
        time.sleep(0.5)
    proc.terminate()
    raise SystemExit("server never became healthy")


def ac_gen_150(admin_opener, admin_token):
    status, _, headers = send(blunt(), "GET", "/admin")
    check("AC-GEN-150", status == 303
          and headers.get("location", "").startswith("/login"),
          f"signed-out /admin -> {status} {headers.get('location')!r}")

    status, body, _ = send(admin_opener, "GET", "/admin")
    check("AC-GEN-150", status == 200 and ADMIN_EMAIL in body
          and VIEWER_EMAIL in body,
          f"admin cookie GET /admin -> {status}, lists both users")

    status, listing = api(admin_token, "GET", "/api/admin/users")
    emails = [u["email"] for u in listing.get("users", [])]
    check("AC-GEN-150", status == 200 and VIEWER_EMAIL in emails,
          f"admin API user list -> {status} {emails}")

    _, viewer_opener, login_status = login(VIEWER_EMAIL, VIEWER_PASSWORD)
    status, _, _ = send(viewer_opener, "GET", "/admin")
    check("AC-GEN-150", login_status == 303 and status == 403,
          f"viewer login -> {login_status}, GET /admin -> {status}")


def ac_gen_151(admin_opener, admin_token, viewer_token):
    status, _, _ = send(admin_opener, "POST", "/admin/users", form({
        "email": "csrf-probe@example.test", "password": VIEWER_PASSWORD}),
        FORM)
    check("AC-GEN-151", status == 400, f"form without CSRF -> {status}")

    shown = call(viewer_token, "show_genui_card")
    instance = instance_of(shown)
    denied = call(viewer_token, "genui_action",
                  {"instance": instance, "op": "increment"})
    check("AC-GEN-151", shown.get("isError") is not True
          and denied.get("isError") is True,
          f"viewer views card, increment denied -> "
          f"{shown.get('isError')}, {text_of(denied)!r}")

    viewer_id = user_id(admin_token, VIEWER_EMAIL)
    status, promoted = api(admin_token, "PUT",
                           f"/api/admin/users/{viewer_id}/roles",
                           {"roles": ["operator"]})
    check("AC-GEN-151", status == 200 and promoted.get("roles") == ["operator"],
          f"admin PUT operator -> {status} {promoted.get('roles')}")

    result = call(viewer_token, "genui_action",
                  {"instance": instance, "op": "increment"})
    check("AC-GEN-151", result.get("isError") is not True,
          f"promoted viewer increment -> isError={result.get('isError')}")


def ac_gen_152(admin_token, viewer_token, admin_id):
    status, _ = api(admin_token, "PUT", f"/api/admin/users/{admin_id}/roles",
                    {"roles": ["viewer"]})
    check("AC-GEN-152", status == 400, f"self-demotion -> {status}")

    status, _ = api(admin_token, "POST", "/api/admin/users", {
        "email": VIEWER_EMAIL, "password": VIEWER_PASSWORD,
        "roles": ["viewer"]})
    check("AC-GEN-152", status == 409, f"duplicate email -> {status}")

    status, _ = api(viewer_token, "GET", "/api/admin/users")
    check("AC-GEN-152", status == 403, f"viewer GET /api/admin/users -> {status}")

    status, _ = api(STATIC_TOKEN, "GET", "/api/admin/users")
    check("AC-GEN-152", status == 403,
          f"static service token GET /api/admin/users -> {status}")


def ac_gen_153(admin_token, viewer_token):
    listed = tool_names(viewer_token)
    check("AC-GEN-153", "set_user_roles" not in listed,
          f"viewer tools/list -> {sorted(listed)}")

    denied = call(viewer_token, "set_user_roles",
                  {"email": VIEWER_EMAIL, "roles": ["admin"]})
    check("AC-GEN-153",
          denied.get("isError") is True and "not authorized" in text_of(denied)
          and "admin" in text_of(denied),
          f"viewer direct set_user_roles -> {text_of(denied)!r}")

    admin_listed = tool_names(admin_token)
    result = call(admin_token, "set_user_roles",
                  {"email": VIEWER_EMAIL, "roles": ["operator"]})
    check("AC-GEN-153", "set_user_roles" in admin_listed
          and result.get("isError") is not True
          and f"roles for {VIEWER_EMAIL}: operator" in text_of(result),
          f"admin tools include set_user_roles, call -> {text_of(result)!r}")


def ac_gen_154(admin_opener, admin_jar, admin_token, viewer_token):
    """Password administration; the cases live in a module for the size cap."""
    admin_id = user_id(admin_token, ADMIN_EMAIL)
    viewer_id = user_id(admin_token, VIEWER_EMAIL)
    check_154(send, form, hidden, client, login, api, rpc, csrf_of, check,
              admin={"id": admin_id, "email": ADMIN_EMAIL,
                     "password": ADMIN_PASSWORD, "token": admin_token,
                     "opener": admin_opener, "jar": admin_jar},
              viewer={"id": viewer_id, "email": VIEWER_EMAIL,
                      "password": VIEWER_PASSWORD, "token": viewer_token})


def stop(server):
    """Terminate the driver's own server and delete its throwaway data dir."""
    proc, tmp, log = server
    proc.terminate()
    try:
        proc.wait(timeout=15)
    except subprocess.TimeoutExpired:
        proc.kill()
    log.close()
    shutil.rmtree(tmp, ignore_errors=True)


def main():
    global BASE
    server = None
    try:
        if not BASE:
            BASE, server = start_server()

        admin_token = users_token(ADMIN_EMAIL, ADMIN_PASSWORD)
        admin_id = user_id(admin_token, ADMIN_EMAIL)
        if not admin_id:
            raise SystemExit(f"admin {ADMIN_EMAIL} is not in the user list")

        admin_jar, admin_opener, login_status = login(ADMIN_EMAIL,
                                                      ADMIN_PASSWORD)
        check("AC-GEN-150", login_status == 303, f"admin login -> {login_status}")

        status, body, _ = send(admin_opener, "GET", "/admin")
        status, _, headers = send(client(admin_jar, follow=False), "POST",
                                  "/admin/users", form({
            "csrf": hidden(body).get("csrf", ""), "email": VIEWER_EMAIL,
            "password": VIEWER_PASSWORD, "roles": "viewer"}), FORM)
        check("AC-GEN-151", status == 303
              and headers.get("location") == "/admin",
              f"admin form create viewer -> {status} "
              f"{headers.get('location')!r}")

        viewer_token = users_token(VIEWER_EMAIL, VIEWER_PASSWORD)
        ac_gen_150(admin_opener, admin_token)
        ac_gen_151(admin_opener, admin_token, viewer_token)
        ac_gen_152(admin_token, viewer_token, admin_id)
        ac_gen_153(admin_token, viewer_token)
        ac_gen_154(admin_opener, admin_jar, admin_token, viewer_token)
    finally:
        if server is not None:
            stop(server)

    if failures:
        print(f"RESULT: FAILED ({', '.join(sorted(set(failures)))})")
        return 1
    print("RESULT: PASSED")
    return 0


if __name__ == "__main__":
    sys.exit(main())