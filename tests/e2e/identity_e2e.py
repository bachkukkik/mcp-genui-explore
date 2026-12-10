#!/usr/bin/env python3
"""E2E — identity, OAuth 2.1 and RBAC (PRD 08, AC-GEN-130..137).

Discovery, login, consent, token, /mcp, Slack link and the web API.

    python3 tests/e2e/identity_e2e.py [--skip-build]
"""
import argparse
import base64
import hashlib
import http.cookiejar
import json
import os
import re
import subprocess
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
from datetime import datetime, timedelta, timezone

import pb_auth
import rbac_checks
import slack_helpers

REPO_ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
IMAGE = os.environ.get("GENUI_IMAGE", "mcp-genui-explorer:e2e")
CONTAINER = os.environ.get("GENUI_IDENTITY_CONTAINER", "genui-identity-e2e")
BASE = os.environ.get("GENUI_IDENTITY_BASE_URL", "http://127.0.0.1:18091")
STATIC_TOKEN = "identity-e2e-token"
SLACK_SECRET = "identity-e2e-signing-secret"
ADMIN_EMAIL = "identity-admin@example.test"
ADMIN_PASSWORD = "identity-admin-123"
VIEWER_EMAIL = "identity-viewer@example.test"
VIEWER_PASSWORD = "identity-viewer-123"
OPERATOR_EMAIL = "identity-operator@example.test"
OPERATOR_PASSWORD = "identity-operator-123"
REDIRECT = "https://claude.ai/api/mcp/auth_callback"
FORM = {"content-type": "application/x-www-form-urlencoded"}
HIDDEN = re.compile(r'<input type="hidden" name="([^"]+)" value="([^"]*)"')
LINK = re.compile(r"/link\?nonce=([A-Za-z0-9_-]+)")

failures = []


def check(ac_id, ok, detail):
    print(f"{'PASS' if ok else 'FAIL'} {ac_id}: {detail}")
    if not ok:
        failures.append(ac_id)


def build():
    print(f"==> docker build -t {IMAGE}")
    subprocess.run(["docker", "build", "-q", "-t", IMAGE, "."],
                   cwd=REPO_ROOT, check=True, stdout=subprocess.DEVNULL)


def start():
    subprocess.run(["docker", "rm", "-f", CONTAINER], capture_output=True)
    env = [
        "-e", f"MCP_BEARER_TOKEN={STATIC_TOKEN}",
        "-e", f"PUBLIC_BASE_URL={BASE}",
        "-e", f"SLACK_SIGNING_SECRET={SLACK_SECRET}",
        "-e", f"GENUI_BOOTSTRAP_ADMIN_EMAIL={ADMIN_EMAIL}",
        "-e", f"GENUI_BOOTSTRAP_ADMIN_PASSWORD={ADMIN_PASSWORD}",
    ]
    subprocess.run(["docker", "run", "-d", "--name", CONTAINER,
                    "-p", "18091:8090", *env, IMAGE], check=True,
                   capture_output=True)
    deadline = time.time() + 60
    while time.time() < deadline:
        try:
            status, body, _ = send(anon(), "GET", "/health")
            if status == 200 and body.strip() == "ok":
                return
        except (urllib.error.URLError, ConnectionError):
            pass
        time.sleep(1)
    raise SystemExit(f"{CONTAINER} never became healthy:\n{logs()}")


def logs():
    return subprocess.run(["docker", "logs", "--tail", "60", CONTAINER],
                          capture_output=True, text=True).stdout


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def anon():
    return urllib.request.build_opener()


def new_client():
    jar = http.cookiejar.CookieJar()
    return jar, urllib.request.build_opener(
        urllib.request.HTTPCookieProcessor(jar))


def send(opener, method, path, data=None, headers=None):
    request = urllib.request.Request(BASE + path, data=data, method=method)
    for key, value in (headers or {}).items():
        request.add_header(key, value)
    try:
        with opener.open(request, timeout=30) as response:
            return (response.status, response.read().decode(),
                    {key.lower(): value for key, value in response.headers.items()})
    except urllib.error.HTTPError as error:
        return (error.code, error.read().decode(),
                {key.lower(): value for key, value in error.headers.items()})


def form(values):
    return urllib.parse.urlencode(values).encode()


def hidden(body):
    return dict(HIDDEN.findall(body))


def pkce():
    verifier = base64.urlsafe_b64encode(os.urandom(32)).rstrip(b"=").decode()
    challenge = base64.urlsafe_b64encode(
        hashlib.sha256(verifier.encode()).digest()).rstrip(b"=").decode()
    return verifier, challenge


def register_client(redirect=REDIRECT):
    body = json.dumps({"client_name": "identity e2e",
                       "redirect_uris": [redirect]}).encode()
    status, text, _ = send(anon(), "POST", "/oauth/register", body,
                           {"content-type": "application/json"})
    if status != 201:
        raise SystemExit(f"register -> {status} {text[:200]}")
    return json.loads(text)


def login(email, password):
    jar, opener = new_client()
    status, body, _ = send(opener, "GET", "/login?next=/")
    if status != 200:
        raise SystemExit(f"login page -> {status}")
    fields = hidden(body)
    status, body, _ = send(opener, "POST", "/login", form({
        "csrf": fields.get("csrf", ""), "next": "/",
        "email": email, "password": password}), FORM)
    return jar, opener, status


def oauth_flow(email, password):
    """DCR -> login -> PKCE authorize -> consent -> code -> token."""
    jar, opener, login_status = login(email, password)
    client = register_client()
    verifier, challenge = pkce()
    query = urllib.parse.urlencode({
        "response_type": "code", "client_id": client["client_id"],
        "redirect_uri": REDIRECT, "code_challenge": challenge,
        "code_challenge_method": "S256", "state": "e2e-state",
        "resource": BASE + "/mcp"})
    status, body, _ = send(opener, "GET", "/oauth/authorize?" + query)
    if status != 200:
        raise SystemExit(f"authorize -> {status} {body[:300]}")
    fields = hidden(body)
    fields["decision"] = "allow"
    redirecting = urllib.request.build_opener(
        urllib.request.HTTPCookieProcessor(jar), NoRedirect())
    status, body, headers = send(redirecting, "POST", "/oauth/authorize",
                                 form(fields), FORM)
    location = headers.get("location", "")
    code = urllib.parse.parse_qs(urllib.parse.urlparse(location).query).get("code")
    if not code:
        raise SystemExit(f"consent -> {status} {location} {body[:300]}")
    status, body, _ = send(opener, "POST", "/oauth/token", form({
        "grant_type": "authorization_code",
        "client_id": client["client_id"], "code": code[0],
        "redirect_uri": REDIRECT, "code_verifier": verifier,
        "resource": BASE + "/mcp"}), FORM)
    if status != 200:
        raise SystemExit(f"token -> {status} {body[:300]}")
    return {"jar": jar, "opener": opener, "client": client["client_id"],
            "tokens": json.loads(body), "login": login_status}


def rpc(token, method, params=None):
    payload = {"jsonrpc": "2.0", "id": 1, "method": method}
    if params is not None:
        payload["params"] = params
    status, body, headers = send(anon(), "POST", "/mcp",
                                 json.dumps(payload).encode(), {
                                     "content-type": "application/json",
                                     "accept": "application/json, text/event-stream",
                                     "authorization": f"Bearer {token}"})
    return status, headers, json.loads(body) if body.strip() else {}


def names(token):
    status, _, document = rpc(token, "tools/list")
    if status != 200:
        return set()
    return {tool["name"] for tool in document.get("result", {}).get("tools", [])}


def call(token, name, arguments=None):
    _, _, document = rpc(token, "tools/call",
                         {"name": name, "arguments": arguments or {}})
    return document.get("result", {})


def text_of(result):
    return " ".join(item.get("text", "") for item in result.get("content", []))


def count():
    status, body, _ = send(anon(), "GET", "/api/genui/card", headers={
        "authorization": f"Bearer {STATIC_TOKEN}"})
    if status != 200:
        raise SystemExit(f"count -> {status} {body[:200]}")
    for message in json.loads(body)["messages"]:
        update = message.get("updateDataModel", {})
        if update.get("path") == "/":
            return update["value"]["count"]
    raise SystemExit("count: no root updateDataModel")


def bind(browser, nonce):
    """Complete /link behind the browser session; returns the POST status."""
    jar, opener = browser["jar"], browser["opener"]
    status, body, _ = send(opener, "GET", "/link?nonce=" + urllib.parse.quote(nonce))
    if status != 200:
        return status
    redirecting = urllib.request.build_opener(
        urllib.request.HTTPCookieProcessor(jar), NoRedirect())
    status, _, _ = send(redirecting, "POST", "/link", form(hidden(body)), FORM)
    return status


def stamp(delta):
    return (datetime.now(timezone.utc) + delta).strftime("%Y-%m-%d %H:%M:%S.000Z")


def seed_token(superuser, record_id, raw, audience, expires):
    status, body = pb_auth.request(BASE, "POST",
                                   "/api/collections/oauth_tokens/records", {
                                       "user": record_id, "client": "e2e-seed",
                                       "audience": audience, "expires_at": expires,
                                       "token_sha256": hashlib.sha256(
                                           raw.encode()).hexdigest(),
                                       "refresh_sha256": hashlib.sha256(
                                           (raw + "-r").encode()).hexdigest(),
                                       "refresh_expires_at": stamp(timedelta(days=1)),
                                   }, superuser)
    if status != 200:
        raise SystemExit(f"seed token -> {status} {body[:200]!r}")


def ac_gen_130():
    status, body, _ = send(anon(), "GET", "/.well-known/oauth-protected-resource")
    resource = json.loads(body)
    check("AC-GEN-130",
          status == 200 and resource.get("resource") == BASE + "/mcp"
          and resource.get("authorization_servers") == [BASE],
          f"protected-resource -> {status} {resource}")

    status, body, _ = send(anon(), "GET", "/.well-known/oauth-authorization-server")
    server = json.loads(body)
    check("AC-GEN-130",
          status == 200 and server.get("issuer") == BASE
          and server.get("authorization_endpoint") == BASE + "/oauth/authorize"
          and server.get("token_endpoint") == BASE + "/oauth/token"
          and server.get("registration_endpoint") == BASE + "/oauth/register"
          and server.get("code_challenge_methods_supported") == ["S256"],
          f"authorization-server -> {status} "
          f"pkce={server.get('code_challenge_methods_supported')}")

    flow = oauth_flow(ADMIN_EMAIL, ADMIN_PASSWORD)
    token = flow["tokens"]["access_token"]
    listed = names(token)
    check("AC-GEN-130",
          flow["login"] == 200 and {"show_genui_card", "genui_action",
                                    "show_ops_card"} <= listed,
          f"login+DCR+PKCE+consent+token -> tools {sorted(listed)}")

    result = call(token, "show_genui_card")
    kinds = [item.get("type") for item in result.get("content", [])]
    check("AC-GEN-130",
          result.get("isError") is not True and kinds == ["text", "resource"],
          f"tools/call show_genui_card as admin -> {kinds}")

    status, body, _ = send(flow["opener"], "POST", "/oauth/token", form({
        "grant_type": "refresh_token", "client_id": flow["client"],
        "refresh_token": flow["tokens"]["refresh_token"]}), FORM)
    rotated = json.loads(body) if status == 200 else {}
    replay, _, _ = send(flow["opener"], "POST", "/oauth/token", form({
        "grant_type": "refresh_token", "client_id": flow["client"],
        "refresh_token": flow["tokens"]["refresh_token"]}), FORM)
    new_status, _, _ = rpc(rotated.get("access_token", ""), "tools/list")
    check("AC-GEN-130",
          status == 200 and rotated.get("refresh_token") and replay == 400
          and new_status == 200,
          f"refresh rotation -> 200, replay -> {replay}, new access -> {new_status}")
    return flow


def ac_gen_131(superuser, admin_id):
    wrong, expired = "e2e-wrong-audience", "e2e-expired"
    seed_token(superuser, admin_id, wrong, BASE + "/other", stamp(timedelta(hours=1)))
    seed_token(superuser, admin_id, expired, BASE + "/mcp", stamp(timedelta(hours=-1)))
    want = f'Bearer resource_metadata="{BASE}/.well-known/oauth-protected-resource"'
    for name, token in (("wrong audience", wrong), ("expired", expired)):
        status, headers, _ = rpc(token, "tools/list")
        check("AC-GEN-131",
              status == 401 and headers.get("www-authenticate") == want,
              f"{name} token -> {status} "
              f"{headers.get('www-authenticate')!r}")


def ac_gen_132():
    body = json.dumps({"jsonrpc": "2.0", "id": 1, "method": "tools/list"}).encode()
    headers = {**FORM, "content-type": "application/json",
               "accept": "application/json, text/event-stream"}
    no_token, _, _ = send(anon(), "POST", "/mcp", body, headers)
    with_key, _, _ = send(anon(), "POST", "/mcp?key=" + STATIC_TOKEN, body, headers)
    unknown, _, _ = rpc("not-a-real-token", "tools/list")
    check("AC-GEN-132",
          no_token == 401 and with_key == 401 and unknown == 401,
          f"no token -> {no_token}, ?key=<static> -> {with_key}, "
          f"unknown bearer -> {unknown}")

    before = count()
    status, response_headers, _ = rpc(STATIC_TOKEN, "tools/list")
    result = call(STATIC_TOKEN, "genui_action", {"op": "increment"})
    check("AC-GEN-132",
          status == 200 and response_headers.get("www-authenticate") is None
          and result.get("isError") is not True and count() == before + 1,
          f"static header -> {status}, service role operates, "
          f"count {before} -> {count()}")


def ac_gen_133():
    flow = oauth_flow(VIEWER_EMAIL, VIEWER_PASSWORD)
    token = flow["tokens"]["access_token"]
    listed = names(token)
    view = call(token, "show_genui_card")
    check("AC-GEN-133",
          view.get("isError") is not True and "show_ops_card" not in listed,
          f"viewer views counter, tools {sorted(listed)}")

    denied = call(token, "genui_action", {"op": "increment"})
    text = text_of(denied)
    check("AC-GEN-133",
          denied.get("isError") is True and "not authorized" in text
          and "operator" in text and "structuredContent" not in denied,
          f"viewer increment -> isError={denied.get('isError')} text={text!r}")

    hidden_ops = call(token, "show_ops_card")
    check("AC-GEN-133",
          hidden_ops.get("isError") is True and "admin" in text_of(hidden_ops),
          f"viewer ops call -> {text_of(hidden_ops)!r}")
    return flow


def ac_gen_134():
    flow = oauth_flow(OPERATOR_EMAIL, OPERATOR_PASSWORD)
    before = count()
    result = call(flow["tokens"]["access_token"], "genui_action", {"op": "increment"})
    check("AC-GEN-134",
          result.get("isError") is not True and count() == before + 1,
          f"operator increment, count {before} -> {count()}")
    return flow


def ac_gen_135(viewer, operator):
    status, body = slack_helpers.command(BASE, SLACK_SECRET, "T-ORG", "U-VIEWER")
    document = json.loads(body) if status == 200 else {}
    nonce = LINK.search(document.get("text", ""))
    check("AC-GEN-135",
          status == 200 and document.get("response_type") == "ephemeral"
          and nonce is not None,
          f"unlinked command -> {status} "
          f"response_type={document.get('response_type')} link={bool(nonce)}")
    if nonce is None:
        return

    linked_status = bind(viewer, nonce.group(1))
    replay = bind(viewer, nonce.group(1))
    check("AC-GEN-135",
          linked_status == 200 and replay == 410,
          f"/link binds -> {linked_status}, replay -> {replay}")

    status, body = slack_helpers.command(BASE, SLACK_SECRET, "T-ORG", "U-VIEWER")
    document = json.loads(body) if status == 200 else {}
    check("AC-GEN-135",
          document.get("response_type") == "in_channel" and document.get("blocks"),
          f"linked viewer command -> {status} "
          f"response_type={document.get('response_type')}")

    status, body = slack_helpers.action(BASE, SLACK_SECRET, "T-ORG", "U-VIEWER")
    denial = json.loads(body) if status == 200 else {}
    check("AC-GEN-135",
          status == 200 and denial.get("response_type") == "ephemeral"
          and "not authorized" in denial.get("text", ""),
          f"viewer interaction -> {status} {denial.get('text')!r}")

    status, body = slack_helpers.command(BASE, SLACK_SECRET, "T-ORG", "U-OPERATOR")
    operator_nonce = LINK.search(json.loads(body).get("text", ""))
    if operator_nonce:
        bind(operator, operator_nonce.group(1))
    before = count()
    status, _ = slack_helpers.action(BASE, SLACK_SECRET, "T-ORG", "U-OPERATOR")
    check("AC-GEN-135",
          status == 200 and count() == before + 1,
          f"operator interaction -> {status}, count {before} -> {count()}")

    status, body = slack_helpers.command(BASE, SLACK_SECRET, "T-OTHER", "U-VIEWER")
    other = json.loads(body) if status == 200 else {}
    check("AC-GEN-135",
          other.get("response_type") == "ephemeral"
          and "/link?nonce=" in other.get("text", ""),
          f"same user id in another team -> {other.get('response_type')}")


def ac_gen_136(viewer, operator, admin):
    status, _, _ = send(anon(), "GET", "/api/genui/card")
    check("AC-GEN-136", status == 401, f"web without a session -> {status}")

    body = json.dumps({"name": "genui_action",
                       "context": {"op": "increment"}}).encode()
    status, _, _ = send(viewer["opener"], "GET", "/api/genui/card")
    action_status, action, _ = send(viewer["opener"], "POST", "/api/genui/action",
                                    body, {"content-type": "application/json"})
    apps_status, apps, _ = send(viewer["opener"], "GET", "/api/genui/apps")
    slugs = [app["slug"] for app in json.loads(apps)["apps"]]
    ops_status, _, _ = send(viewer["opener"], "GET", "/api/genui/card?app=ops")
    check("AC-GEN-136",
          status == 200 and action_status == 403
          and json.loads(action).get("action") == "act"
          and "counter" in slugs and "ops" not in slugs and ops_status == 403,
          f"viewer web: card {status}, action {action_status}, apps {slugs}, "
          f"ops {ops_status}")

    before = count()
    status, _, _ = send(operator["opener"], "POST", "/api/genui/action", body,
                        {"content-type": "application/json"})
    check("AC-GEN-136",
          status == 200 and count() == before + 1,
          f"operator web action -> {status}, count {before} -> {count()}")

    apps_status, apps, _ = send(admin["opener"], "GET", "/api/genui/apps")
    ops_status, ops, _ = send(admin["opener"], "GET", "/api/genui/card?app=ops")
    admin_slugs = [app["slug"] for app in json.loads(apps)["apps"]]
    check("AC-GEN-136",
          apps_status == 200 and "ops" in admin_slugs and ops_status == 200
          and "GenUI Ops" in ops,
          f"admin web: apps {admin_slugs}, ops card {ops_status}")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--skip-build", action="store_true")
    args = parser.parse_args()

    try:
        if not args.skip_build:
            build()
        start()
        superuser = pb_auth.superuser_token(BASE, CONTAINER)
        admin_id = pb_auth.create_user(BASE, superuser, ADMIN_EMAIL,
                                       ADMIN_PASSWORD, ["admin"])
        pb_auth.create_user(BASE, superuser, VIEWER_EMAIL, VIEWER_PASSWORD, ["viewer"])
        pb_auth.create_user(BASE, superuser, OPERATOR_EMAIL,
                            OPERATOR_PASSWORD, ["operator"])

        admin = ac_gen_130()
        ac_gen_131(superuser, admin_id)
        ac_gen_132()
        viewer = ac_gen_133()
        operator = ac_gen_134()
        ac_gen_135(viewer, operator)
        ac_gen_136(viewer, operator, admin)
        rbac_checks.check_137(BASE, superuser, check)
    finally:
        if failures:
            print("---- container logs ----")
            print(logs())
        subprocess.run(["docker", "rm", "-f", CONTAINER], capture_output=True)

    if failures:
        print(f"RESULT: FAILED ({', '.join(sorted(set(failures)))})")
        return 1
    print("RESULT: PASSED")
    return 0


if __name__ == "__main__":
    sys.exit(main())
