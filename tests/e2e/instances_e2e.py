#!/usr/bin/env python3
"""E2E — card instances, the mind-link, the web API and SSE (AC-GEN-160..166).

Every check drives a real server over MCP JSON-RPC, the instance-scoped web
API, a server-sent-event stream and the Slack endpoints, so the claims are
about the wire.

    python3 tests/e2e/instances_e2e.py

With GENUI_E2E_BASE_URL unset the driver builds and runs the binary itself on
a free loopback port with a throwaway data dir — no Docker and no external
service. Pointed at an existing base, set GENUI_E2E_ADMIN_EMAIL,
GENUI_E2E_ADMIN_PASSWORD and GENUI_E2E_STATIC_TOKEN to that deployment's
bootstrap admin and `MCP_BEARER_TOKEN`, plus GENUI_E2E_SLACK_SECRET for its
signing secret.
"""
import hashlib
import hmac
import json
import os
import re
import shutil
import socket
import subprocess
import sys
import tempfile
import threading
import time
import urllib.error
import urllib.parse
import urllib.request

from instance_helpers import count_of, halves_of, instance_of

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
APP = os.path.join(ROOT, "app")

RUN = os.environ.get("GENUI_E2E_RUN_ID", str(int(time.time())))
ADMIN_EMAIL = os.environ.get("GENUI_E2E_ADMIN_EMAIL", "instances-admin@example.test")
ADMIN_PASSWORD = os.environ.get("GENUI_E2E_ADMIN_PASSWORD", "instances-admin-123")
STATIC_TOKEN = os.environ.get("GENUI_E2E_STATIC_TOKEN", "instances-e2e-token")
SLACK_SECRET = os.environ.get("GENUI_E2E_SLACK_SECRET", "instances-e2e-secret")
VIEWER_EMAIL = f"instances-viewer-{RUN}@example.test"
VIEWER_PASSWORD = "instances-viewer-123"
TEAM = f"T-INST-{RUN}"

BASE = os.environ.get("GENUI_E2E_BASE_URL", "").rstrip("/")
failures = []


def check(ac_id, ok, detail):
    print(f"{'PASS' if ok else 'FAIL'} {ac_id}: {detail}")
    if not ok:
        failures.append(ac_id)


def send(path, method="GET", payload=None, token=STATIC_TOKEN, headers=None):
    """One JSON request; a 4xx is returned, not raised."""
    data = json.dumps(payload).encode() if payload is not None else None
    request = urllib.request.Request(BASE + path, data=data, method=method)
    if data is not None:
        request.add_header("content-type", "application/json")
    if token:
        request.add_header("authorization", f"Bearer {token}")
    for key, value in (headers or {}).items():
        request.add_header(key, value)
    try:
        with urllib.request.urlopen(request, timeout=30) as response:
            return response.status, response.read().decode()
    except urllib.error.HTTPError as error:
        return error.code, error.read().decode()


def rpc(token, method, params=None):
    payload = {"jsonrpc": "2.0", "id": 1, "method": method}
    if params is not None:
        payload["params"] = params
    status, body = send("/mcp", "POST", payload, token,
                        {"accept": "application/json, text/event-stream"})
    if status != 200:
        raise SystemExit(f"{method} -> {status} {body[:200]}")
    return json.loads(body).get("result", {})


def call(token, name, arguments=None):
    return rpc(token, "tools/call", {"name": name, "arguments": arguments or {}})


def text_of(result):
    return " ".join(item.get("text", "") for item in result.get("content", []))


def create_user(admin_token, email, password, roles):
    status, body = send("/api/admin/users", "POST",
                        {"email": email, "password": password, "roles": roles},
                        admin_token)
    if status == 201:
        return json.loads(body)["id"]
    status, body = send("/api/admin/users", "GET", token=admin_token)
    for row in json.loads(body).get("users", []):
        if row["email"] == email:
            return row["id"]
    raise SystemExit(f"cannot create {email}: {status} {body[:200]}")


def user_token(email, password):
    status, body = send("/api/collections/users/auth-with-password", "POST",
                        {"identity": email, "password": password}, token=None)
    if status != 200:
        raise SystemExit(f"users auth {email} -> {status} {body[:200]}")
    return json.loads(body)["token"]


def slack_headers(body, timestamp=None):
    stamp = str(int(time.time()) if timestamp is None else timestamp)
    digest = hmac.new(SLACK_SECRET.encode(), b"v0:" + stamp.encode() + b":" + body,
                      hashlib.sha256).hexdigest()
    return {"X-Slack-Request-Timestamp": stamp,
            "X-Slack-Signature": "v0=" + digest}


def slack(path, fields):
    body = urllib.parse.urlencode(fields).encode()
    request = urllib.request.Request(BASE + path, data=body, method="POST")
    request.add_header("content-type", "application/x-www-form-urlencoded")
    for key, value in slack_headers(body).items():
        request.add_header(key, value)
    try:
        with urllib.request.urlopen(request, timeout=30) as response:
            return response.status, response.read().decode()
    except urllib.error.HTTPError as error:
        return error.code, error.read().decode()


def slack_instance(document):
    for block in document.get("blocks", []):
        for element in block.get("elements", []):
            if element.get("action_id") != "genui_action":
                continue
            return json.loads(element.get("value", "{}")).get("instance", "")
    return ""


def stream_open(instance, token=STATIC_TOKEN):
    request = urllib.request.Request(
        f"{BASE}/api/genui/instances/{instance}/events")
    request.add_header("authorization", f"Bearer {token}")
    return urllib.request.urlopen(request, timeout=10)


def read_event(stream, deadline):
    """Read one `event: a2ui` frame; returns its JSON payload or None."""
    event, payload = "", ""
    while time.time() < deadline:
        line = stream.readline().decode().rstrip("\n")
        if line.startswith("event:"):
            event = line.split(":", 1)[1].strip()
        elif line.startswith("data:"):
            payload = line.split(":", 1)[1].strip()
        elif line == "" and payload:
            if event == "a2ui":
                return json.loads(payload)
            event, payload = "", ""
    return None


def ac_gen_160(token):
    """Two cards are two instances; a click moves only its own card."""
    first = call(token, "show_genui_card")
    second = call(token, "show_genui_card")
    a, b = instance_of(first), instance_of(second)
    check("AC-GEN-160", a and b and a != b and count_of(first) == 0
          and count_of(second) == 0,
          f"two show calls -> {a}, {b}, both Count 0")

    for expected in (1, 2):
        call(token, "genui_action", {"instance": a, "op": "increment"})
    after_a = call(token, "show_genui_card", {"instance": a})
    after_b = call(token, "show_genui_card", {"instance": b})
    check("AC-GEN-160", count_of(after_a) == 2 and count_of(after_b) == 0,
          f"card A = {count_of(after_a)}, card B = {count_of(after_b)}")
    return a, b


def ac_gen_161(token, counter, mindlink):
    wrong = call(token, "show_genui_card", {"instance": mindlink})
    check("AC-GEN-161", wrong.get("isError") is True
          and "show_mindlink_card" in text_of(wrong),
          f"counter tool on a mind-link -> {text_of(wrong)!r}")

    wrong = call(token, "show_mindlink_card", {"instance": counter})
    check("AC-GEN-161", wrong.get("isError") is True
          and "show_genui_card" in text_of(wrong),
          f"mind-link tool on a counter -> {text_of(wrong)!r}")


def ac_gen_162(token):
    """One bump moves one half and sets the other equal, both directions."""
    card = call(token, "show_mindlink_card")
    instance = instance_of(card)
    left, right = halves_of(card)
    check("AC-GEN-162", left == 0 and right == 0,
          f"new mind-link {instance} -> left {left}, right {right}")

    bumped = call(token, "genui_action",
                  {"instance": instance, "op": "bump", "side": "left"})
    left, right = halves_of(bumped)
    check("AC-GEN-162", left == 1 and right == 1,
          f"bump left -> left {left}, right {right}")

    bumped = call(token, "genui_action",
                  {"instance": instance, "op": "bump", "side": "right"})
    left, right = halves_of(bumped)
    check("AC-GEN-162", left == 2 and right == 2,
          f"bump right -> left {left}, right {right}")

    # Both halves ride in ONE payload, which is the realtime mind-link.
    messages = bumped.get("structuredContent", {}).get("a2ui", [])
    paths = [m.get("updateDataModel", {}).get("path") for m in messages]
    check("AC-GEN-162", paths == ["/left", "/right"],
          f"one update payload patches {paths}")
    return instance


def ac_gen_163(token, viewer, counter, mindlink):
    unknown = call(token, "show_genui_card", {"instance": "instnotthere001"})
    check("AC-GEN-163", unknown.get("isError") is True
          and "unknown card instance" in text_of(unknown),
          f"unknown instance -> {text_of(unknown)!r}")

    # A card shown before instances carries no id, so its click has none.
    missing = call(token, "genui_action", {"op": "increment", "step": 1})
    check("AC-GEN-163", missing.get("isError") is True
          and "instance is required" in text_of(missing),
          f"click with no instance -> {text_of(missing)!r}")

    viewed = call(viewer, "show_genui_card")
    viewed_link = call(viewer, "show_mindlink_card")
    denied = call(viewer, "genui_action", {"instance": counter, "op": "increment"})
    denied_link = call(viewer, "genui_action",
                       {"instance": mindlink, "op": "bump", "side": "left"})
    check("AC-GEN-163",
          viewed.get("isError") is not True
          and viewed_link.get("isError") is not True
          and denied.get("isError") is True and "counter.act" in text_of(denied)
          and denied_link.get("isError") is True
          and "mindlink.act" in text_of(denied_link),
          f"viewer views both, acts on neither: {text_of(denied)!r} / "
          f"{text_of(denied_link)!r}")


def ac_gen_164(token):
    """The web API makes, reads and moves one instance by its id."""
    status, body = send("/api/genui/instances", "POST", {"kind": "mindlink"}, token)
    created = json.loads(body) if status == 200 else {}
    instance = created.get("instance", "")
    check("AC-GEN-164", status == 200 and instance and created.get("kind") == "mindlink"
          and created.get("a2ui"),
          f"POST /api/genui/instances kind=mindlink -> {status} {instance}")

    status, body = send(f"/api/genui/instances/{instance}", token=token)
    fetched = json.loads(body) if status == 200 else {}
    check("AC-GEN-164", status == 200 and fetched.get("instance") == instance
          and fetched.get("a2ui"),
          f"GET one instance -> {status}, {len(fetched.get('a2ui', []))} messages")

    status, body = send(f"/api/genui/instances/{instance}/action", "POST",
                        {"op": "bump", "side": "left"}, token)
    acted = json.loads(body) if status == 200 else {}
    paths = [m.get("updateDataModel", {}).get("path")
             for m in acted.get("a2ui", [])]
    check("AC-GEN-164", status == 200 and paths == ["/left", "/right"],
          f"POST action -> {status}, patches {paths}")

    status, body = send("/api/genui/instances/instnotthere001", token=token)
    check("AC-GEN-164", status == 404 and "unknown card instance" in body,
          f"GET unknown instance -> {status} {body.strip()[:80]!r}")
    return instance


def ac_gen_165(token):
    """An open stream receives the change another client makes, live."""
    status, body = send("/api/genui/instances", "POST", {"kind": "counter"}, token)
    instance = (json.loads(body) if status == 200 else {}).get("instance", "")
    if status != 200 or not instance:
        check("AC-GEN-165", False, f"cannot make the stream's card: {status}")
        return

    stream = stream_open(instance, token)
    try:
        # Apply from a second client only after the stream is connected: the
        # subscribe happens before the response headers, so one short sleep is
        # enough for the hub to hold this subscriber.
        time.sleep(0.3)
        send(f"/api/genui/instances/{instance}/action", "POST",
             {"op": "increment", "step": 3}, token)
        payload = read_event(stream, time.time() + 5)
    finally:
        stream.close()
    value = None
    for message in payload or []:
        update = message.get("updateDataModel", {})
        if update.get("path") == "/count":
            value = update.get("value")
    check("AC-GEN-165", value == 3,
          f"stream delivered count {value} within 5 s of the second client")


def ac_gen_166(admin_token):
    """The three Slack forms each address one instance, and a click moves it."""
    # Bind the admin as the Slack user: the app's own superuser CLI seeds the
    # identity row, exactly as the /link flow would.
    superuser = superuser_token()
    admin_id = identity_target(admin_token)
    status, body = send("/api/collections/identities/records", "POST",
                        {"provider": "slack", "subject": f"{TEAM}:U1",
                         "user": admin_id}, superuser)
    if status != 200:
        raise SystemExit(f"seed slack identity -> {status} {body[:200]}")

    status, body = slack("/slack/commands",
                         {"command": "/genui", "text": "", "team_id": TEAM,
                          "user_id": "U1"})
    document = json.loads(body) if status == 200 else {}
    counter = slack_instance(document)
    check("AC-GEN-166", status == 200 and counter
          and document.get("response_type") == "in_channel"
          and "GenUI Explorer" in json.dumps(document.get("blocks", [])),
          f"/genui -> {status}, instance {counter}")

    status, body = slack("/slack/commands",
                         {"command": "/genui", "text": "link", "team_id": TEAM,
                          "user_id": "U1"})
    document = json.loads(body) if status == 200 else {}
    linked = slack_instance(document)
    check("AC-GEN-166", status == 200 and linked and linked != counter
          and "Mind-link" in document.get("text", ""),
          f"/genui link -> {status}, message {document.get('text')!r}")

    status, body = slack("/slack/commands",
                         {"command": "/genui", "text": f"show {counter}",
                          "team_id": TEAM, "user_id": "U1"})
    document = json.loads(body) if status == 200 else {}
    check("AC-GEN-166", status == 200 and slack_instance(document) == counter,
          f"/genui show {counter} -> {status}")

    payload = json.dumps({"type": "block_actions", "team": {"id": TEAM},
                          "user": {"id": "U1"},
                          "actions": [{"action_id": "genui_action",
                                       "value": json.dumps({"instance": linked,
                                                            "op": "bump",
                                                            "side": "left"})}]})
    status, _ = slack("/slack/interactions", {"payload": payload})
    bumped = call(admin_token, "show_mindlink_card", {"instance": linked})
    left, right = halves_of(bumped)
    check("AC-GEN-166", status == 200 and left == 1 and right == 1,
          f"Slack click on {linked} -> {status}, left {left}, right {right}")


def identity_target(admin_token):
    """The admin's own record id, which the Slack identity binds to."""
    status, body = send("/api/admin/users", "GET", token=admin_token)
    for row in json.loads(body).get("users", []):
        if row["email"] == ADMIN_EMAIL:
            return row["id"]
    raise SystemExit(f"{ADMIN_EMAIL} is not in the user list")


def start_server():
    global BASE
    env = os.environ.copy()
    env["PATH"] = os.path.expanduser("~/.local/go/bin") + ":" + env.get("PATH", "")
    go = shutil.which("go", path=env["PATH"])
    if go is None:
        raise SystemExit("go is not installed; set GENUI_E2E_BASE_URL instead")
    tmp = tempfile.mkdtemp(prefix="genui-instances-e2e-")
    binary = os.path.join(tmp, "genui")
    subprocess.run([go, "build", "-o", binary, "."], cwd=APP, check=True, env=env)
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    base = BASE = f"http://127.0.0.1:{port}"
    env.update({
        "PUBLIC_BASE_URL": base,
        "MCP_BEARER_TOKEN": STATIC_TOKEN,
        "SLACK_SIGNING_SECRET": SLACK_SECRET,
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
            status, body = send("/health", token=None)
            if status == 200 and body.strip() == "ok":
                return (proc, tmp, log, binary)
        except (urllib.error.URLError, ConnectionError):
            pass
        time.sleep(0.5)
    proc.terminate()
    raise SystemExit("server never became healthy")


def superuser_token():
    """A `_superusers` token from this run's own binary, so the identity row
    can be seeded without the /link browser flow."""
    if SERVER is None:
        raise SystemExit("the Slack check needs the driver's own server")
    proc, tmp, log, binary = SERVER
    subprocess.run([binary, "superuser", "upsert", ADMIN_EMAIL, ADMIN_PASSWORD,
                    "--dir=" + os.path.join(tmp, "pbdata")],
                   check=True, capture_output=True)
    status, body = send("/api/collections/_superusers/auth-with-password", "POST",
                        {"identity": ADMIN_EMAIL, "password": ADMIN_PASSWORD},
                        token=None)
    if status != 200:
        raise SystemExit(f"superuser auth -> {status} {body[:200]}")
    return json.loads(body)["token"]


def stop(server):
    proc, tmp, log = server[:3]
    proc.terminate()
    try:
        proc.wait(timeout=15)
    except subprocess.TimeoutExpired:
        proc.kill()
    log.close()
    shutil.rmtree(tmp, ignore_errors=True)


SERVER = None


def main():
    global BASE, SERVER
    server = None
    try:
        if not BASE:
            server = SERVER = start_server()
        admin_token = user_token(ADMIN_EMAIL, ADMIN_PASSWORD)
        create_user(admin_token, VIEWER_EMAIL, VIEWER_PASSWORD, ["viewer"])
        viewer = user_token(VIEWER_EMAIL, VIEWER_PASSWORD)
        # The static token is the operator service principal: it creates, it
        # acts, and its cards are separate from the admin's.
        operator = STATIC_TOKEN

        counter, other = ac_gen_160(operator)
        mindlink = ac_gen_162(operator)
        ac_gen_161(operator, counter, mindlink)
        ac_gen_163(operator, viewer, counter, mindlink)
        ac_gen_164(operator)
        ac_gen_165(operator)
        ac_gen_166(admin_token)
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