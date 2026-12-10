#!/usr/bin/env python3
"""E2E tier — the real container, real JSON-RPC.
IDs: AC-GEN-012, 013, 014, 017, 101, 102.

Stdlib only, no bats: the MCP surface is JSON-RPC over HTTP, which a shell
assertion reads badly. The script builds the image, runs one container on
:18090 with a token and a Slack signing secret, drives the protocol the way a
host would, measures the image size and idle RSS, and removes the container on
the way out.

    python3 tests/e2e/genui_e2e.py              # build + run everything
    python3 tests/e2e/genui_e2e.py --skip-build # reuse GENUI_IMAGE
    python3 tests/e2e/genui_e2e.py --skip-rss   # skip the 60 s idle window

Exit 0 only when every check passes.
"""
import argparse
import hashlib
import hmac
import json
import os
import re
import subprocess
import sys
import tempfile
import threading
import time
import urllib.error
import urllib.parse
import urllib.request
from http.server import BaseHTTPRequestHandler, HTTPServer

from pb_auth import (
    add_identity,
    create_user,
    mint_tokens,
    superuser_token,
)

REPO_ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
IMAGE = os.environ.get("GENUI_IMAGE", "mcp-genui-explorer:e2e")
CONTAINER = os.environ.get("GENUI_CONTAINER", "genui-e2e")
BASE = os.environ.get("GENUI_BASE_URL", "http://127.0.0.1:18090")
TOKEN = "e2e-token"
# Test-only signing secret: the container gets it by name, the test signs with
# the same value. Never a real Slack secret — CI has no workspace anyway.
SLACK_SECRET = "e2e-signing-secret"
# A well-formed JWT that no key signed: the header and payload decode, the
# signature does not verify.
GARBAGE_JWT = (
    "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9"
    ".eyJpZCI6Imdvb2QiLCJjb2xsZWN0aW9uSWQiOiJ4In0"
    ".AAAA-bad-signature"
)
A2UI_MIME = "application/a2ui+json"
APP_MIME = "text/html;profile=mcp-app"
APP_URI = "ui://genui/card"
IMAGE_MAX_MB = 50.0
RSS_MAX_MB = 64.0
IDLE_SECONDS = 60

failures = []


def check(ac_id, ok, detail):
    print(f"{'PASS' if ok else 'FAIL'} {ac_id}: {detail}")
    if not ok:
        failures.append(ac_id)


def run(*args, **kwargs):
    return subprocess.run(args, check=True, capture_output=True, text=True, **kwargs).stdout


def http(path, token=TOKEN, payload=None, method=None):
    data = json.dumps(payload).encode() if payload is not None else None
    request = urllib.request.Request(
        BASE + path, data=data, method=method or ("POST" if data else "GET")
    )
    if data is not None:
        request.add_header("content-type", "application/json")
        request.add_header("accept", "application/json, text/event-stream")
    if token:
        request.add_header("authorization", f"Bearer {token}")
    try:
        with urllib.request.urlopen(request, timeout=30) as response:
            return response.status, response.read(), response.headers
    except urllib.error.HTTPError as error:
        return error.code, error.read(), error.headers


_next_id = [0]


def rpc(method, params=None, token=TOKEN):
    _next_id[0] += 1
    payload = {"jsonrpc": "2.0", "id": _next_id[0], "method": method}
    if params is not None:
        payload["params"] = params
    status, body, _ = http("/mcp", token=token, payload=payload)
    assert status == 200, f"{method}: HTTP {status} {body[:200]!r}"
    document = json.loads(body)
    assert "result" in document, f"{method}: {document}"
    return document["result"]


def build():
    print(f"==> docker build -t {IMAGE}")
    subprocess.run(
        ["docker", "build", "-q", "-t", IMAGE, "."],
        cwd=REPO_ROOT,
        check=True,
        stdout=subprocess.DEVNULL,
    )


def start(extra_env=()):
    subprocess.run(["docker", "rm", "-f", CONTAINER], capture_output=True)
    env = ["-e", f"MCP_BEARER_TOKEN={TOKEN}"]
    for item in extra_env:
        env += ["-e", item]
    run(
        "docker", "run", "-d", "--name", CONTAINER,
        "-p", "18090:8090", *env, IMAGE,
    )
    deadline = time.time() + 60
    while time.time() < deadline:
        try:
            status, body, _ = http("/health", token=None)
            if status == 200 and body.strip() == b"ok":
                return
        except (urllib.error.URLError, ConnectionError):
            pass
        time.sleep(1)
    raise SystemExit(f"{CONTAINER} never became healthy:\n{logs()}")


def logs():
    return subprocess.run(
        ["docker", "logs", "--tail", "40", CONTAINER], capture_output=True, text=True
    ).stdout


def mb(text):
    """'39.1MB' / '12.3MiB / 7.7GiB' -> the first number, in megabytes."""
    match = re.search(r"([\d.]+)\s*(B|kB|KB|MiB|MB|GiB|GB)", text)
    if not match:
        raise ValueError(f"unparsable size: {text!r}")
    value, unit = float(match.group(1)), match.group(2)
    factor = {
        "B": 1 / 1e6, "kB": 1e-3, "KB": 1e-3,
        "MiB": 1.048576, "MB": 1.0, "GiB": 1073.741824, "GB": 1000.0,
    }[unit]
    return value * factor


def ac_gen_101_image():
    size_text = run("docker", "images", IMAGE, "--format", "{{.Size}}").strip()
    size = mb(size_text)
    check("AC-GEN-101", size <= IMAGE_MAX_MB, f"image {size:.1f} MB (cap {IMAGE_MAX_MB})")

    status, body, headers = http("/health", token=None)
    check("AC-GEN-101", status == 200 and body == b"ok", f"/health -> {status} {body!r}")

    status, body, headers = http("/", token=None)
    page = body.decode()
    check(
        "AC-GEN-101",
        status == 200
        and "text/html" in headers.get("Content-Type", "")
        and "a2ui-surface" in page,
        f"/ -> {status}, {len(page)} bytes, renderer={'a2ui-surface' in page}",
    )


def ac_gen_012_surface():
    initialized = rpc(
        "initialize",
        {
            "protocolVersion": "2025-06-18",
            "capabilities": {},
            "clientInfo": {"name": "genui-e2e", "version": "0"},
        },
    )
    check(
        "AC-GEN-012",
        initialized["serverInfo"]["name"] == "mcp-genui-explorer",
        f"initialize -> {initialized['protocolVersion']} "
        f"({initialized['serverInfo']['name']} {initialized['serverInfo']['version']})",
    )

    tools = {tool["name"]: tool for tool in rpc("tools/list")["tools"]}
    card_tool = tools.get("show_genui_card", {})
    meta = card_tool.get("_meta", {})
    resource_uri = meta.get("ui", {}).get("resourceUri")
    check(
        "AC-GEN-012",
        resource_uri == APP_URI and meta.get("ui", {}).get("visibility") == ["model"],
        f"show_genui_card _meta.ui.resourceUri={resource_uri} "
        f"visibility={meta.get('ui', {}).get('visibility')}",
    )
    action_meta = tools.get("genui_action", {}).get("_meta", {})
    check(
        "AC-GEN-012",
        action_meta.get("ui", {}).get("visibility") == ["app"],
        f"genui_action _meta.ui.visibility={action_meta.get('ui', {}).get('visibility')}",
    )

    resources = {item["uri"]: item for item in rpc("resources/list")["resources"]}
    app = resources.get(APP_URI, {})
    check(
        "AC-GEN-012",
        app.get("mimeType") == APP_MIME,
        f"resources/list {APP_URI} mimeType={app.get('mimeType')}",
    )

    contents = rpc("resources/read", {"uri": APP_URI})["contents"][0]
    check(
        "AC-GEN-012",
        contents["mimeType"] == APP_MIME and "a2ui-surface" in contents["text"],
        f"resources/read -> {contents['mimeType']}, {len(contents['text'])} bytes",
    )

    result = rpc("tools/call", {"name": "show_genui_card", "arguments": {}})
    kinds = [item["type"] for item in result["content"]]
    embedded = result["content"][1]["resource"]
    messages = json.loads(embedded["text"])
    check(
        "AC-GEN-012",
        kinds == ["text", "resource"]
        and embedded["mimeType"] == A2UI_MIME
        and any("createSurface" in message for message in messages)
        and any("updateComponents" in message for message in messages),
        f"tools/call show_genui_card -> {kinds}, {len(messages)} A2UI messages, "
        f"mime={embedded['mimeType']}",
    )

    # The text item is the Markdown degrade path (AC-GEN-014): a host that
    # cannot render the app still shows the heading, the bound count and the
    # action hint.
    text = result["content"][0].get("text", "")
    check(
        "AC-GEN-014",
        "### GenUI Explorer" in text
        and "Count: " in text
        and "_Action: Increase counter (use the genui_action tool)_" in text,
        f"tools/call show_genui_card text -> {text!r}",
    )

    # claude.ai forwards no resource item: it flattens it into text, so the
    # structured copy is the shape its app frame can still read.
    structured = result.get("structuredContent", {}).get("a2ui", [])
    check(
        "AC-GEN-012",
        isinstance(structured, list)
        and len(structured) == 3
        and any("createSurface" in message for message in structured)
        and any("updateComponents" in message for message in structured),
        f"tools/call show_genui_card structuredContent.a2ui -> {len(structured)} messages",
    )

    before = next(
        message["updateDataModel"]["value"]
        for message in messages
        if "updateDataModel" in message
    )["count"]
    update = rpc("tools/call", {"name": "genui_action", "arguments": {"op": "increment", "step": 2}})
    patch = json.loads(update["content"][1]["resource"]["text"])[0]["updateDataModel"]
    check(
        "AC-GEN-012",
        patch["path"] == "/count" and patch["value"] == before + 2,
        f"tools/call genui_action -> {patch['path']}={patch['value']} (was {before})",
    )

    structured_update = update.get("structuredContent", {}).get("a2ui", [])
    check(
        "AC-GEN-012",
        isinstance(structured_update, list)
        and len(structured_update) == 1
        and structured_update[0].get("updateDataModel", {}).get("path") == patch["path"]
        and structured_update[0]["updateDataModel"].get("value") == patch["value"],
        f"tools/call genui_action structuredContent.a2ui -> {len(structured_update)} "
        f"message(s)",
    )


def ac_gen_013_auth():
    status, body, headers = http("/mcp", token=None, payload={"jsonrpc": "2.0", "id": 1, "method": "tools/list"})
    challenge = headers.get("WWW-Authenticate", "")
    check(
        "AC-GEN-013",
        status == 401 and "Bearer" in challenge,
        f"/mcp without a token -> {status} ({challenge})",
    )
    status, _, _ = http("/mcp", token="wrong-token", payload={"jsonrpc": "2.0", "id": 1, "method": "tools/list"})
    check("AC-GEN-013", status == 401, f"/mcp with a bad token -> {status}")

    # `?key=` is removed (PRD 08): a credential in the query string gets the
    # same 401 as no token at all.
    status, _, _ = http(
        f"/mcp?key={TOKEN}", token=None,
        payload={"jsonrpc": "2.0", "id": 1, "method": "tools/list"},
    )
    check("AC-GEN-013", status == 401, f"POST /mcp?key=<token> -> {status}")
    status, _, _ = http(
        "/mcp?key=wrong", token=None,
        payload={"jsonrpc": "2.0", "id": 1, "method": "tools/list"},
    )
    check("AC-GEN-013", status == 401, f"POST /mcp?key=wrong -> {status}")

    status, body, _ = http("/api/genui/card", token=None)
    check("AC-GEN-013", status == 401, f"GET /api/genui/card without a token -> {status} {body!r}")
    status, _, _ = http("/api/genui/card", token="wrong-token")
    check("AC-GEN-013", status == 401, f"GET /api/genui/card with a bad token -> {status}")

    status, _, _ = http(
        "/api/genui/action", token=None,
        payload={"name": "genui_action", "context": {"op": "increment"}},
    )
    check("AC-GEN-013", status == 401, f"POST /api/genui/action without a token -> {status}")

    status, body, _ = http("/api/genui/card", token=TOKEN)
    check(
        "AC-GEN-013",
        status == 200 and "createSurface" in body.decode(),
        f"GET /api/genui/card with the token -> {status}",
    )

    # The second credential: a PocketBase auth token for a `users` record.
    user_token, superuser_token = mint_tokens(BASE, CONTAINER)
    status, _, _ = http(
        "/mcp", token=user_token,
        payload={"jsonrpc": "2.0", "id": 1, "method": "tools/list"},
    )
    check("AC-GEN-013", status == 200, f"/mcp with a `users` auth token -> {status}")

    status, _, _ = http(
        "/mcp", token=superuser_token,
        payload={"jsonrpc": "2.0", "id": 1, "method": "tools/list"},
    )
    check(
        "AC-GEN-013",
        status == 401,
        f"/mcp with a `_superusers` auth token -> {status} (only `users` counts)",
    )

    status, _, _ = http(
        "/mcp", token=GARBAGE_JWT,
        payload={"jsonrpc": "2.0", "id": 1, "method": "tools/list"},
    )
    check("AC-GEN-013", status == 401, f"/mcp with an unsigned JWT -> {status}")


def ac_gen_017_ca_bundle():
    """AC-GEN-017 (image half): the scratch image ships a CA bundle.

    The `response_url` POST is outbound HTTPS. Without a trust store every call
    dies with `x509: certificate signed by unknown authority`, and the Slack
    checks stop at our endpoints, so the bundle is read from the image.
    """
    with tempfile.TemporaryDirectory() as tmp:
        bundle = os.path.join(tmp, "ca-certificates.crt")
        subprocess.run(
            ["docker", "cp", f"{CONTAINER}:/etc/ssl/certs/ca-certificates.crt", bundle],
            check=True, capture_output=True,
        )
        with open(bundle, "rb") as handle:
            certificates = handle.read().count(b"BEGIN CERTIFICATE")
    check(
        "AC-GEN-017",
        certificates >= 50,
        f"image /etc/ssl/certs/ca-certificates.crt -> {certificates} "
        "certificates (>= 50)",
    )


def post_form(path, body, headers=None):
    """POST a form-encoded body — Slack's shape — and keep the raw reply."""
    request = urllib.request.Request(BASE + path, data=body, method="POST")
    request.add_header("content-type", "application/x-www-form-urlencoded")
    for key, value in (headers or {}).items():
        request.add_header(key, value)
    try:
        with urllib.request.urlopen(request, timeout=30) as response:
            return response.status, response.read()
    except urllib.error.HTTPError as error:
        return error.code, error.read()


def slack_headers(body, secret=SLACK_SECRET, timestamp=None):
    """Sign one request the way Slack does: v0 over the timestamp and body."""
    stamp = str(timestamp if timestamp is not None else int(time.time()))
    base = f"v0:{stamp}:".encode() + body
    signature = "v0=" + hmac.new(secret.encode(), base, hashlib.sha256).hexdigest()
    return {"X-Slack-Request-Timestamp": stamp, "X-Slack-Signature": signature}


def current_count():
    status, body, _ = http("/api/genui/card", token=TOKEN)
    assert status == 200, f"/api/genui/card -> {status} {body[:200]!r}"
    messages = json.loads(body)["messages"]
    return next(
        message["updateDataModel"]["value"]
        for message in messages
        if message.get("updateDataModel", {}).get("path") == "/"
    )["count"]


class Recorder(BaseHTTPRequestHandler):
    """Local hook target: proves the SSRF guard dialled nothing."""

    hits = []

    def do_POST(self):  # noqa: N802 — the stdlib hands us this name
        Recorder.hits.append(self.path)
        self.send_response(200)
        self.end_headers()

    def log_message(self, *args):
        pass


def ac_gen_017_slack():
    """AC-GEN-017: a signed slash command renders the card, a signed block
    action moves the count, and a non-Slack response_url is never called."""
    # ACL 08: Slack identity is a bound mapping. Seed one operator identity so
    # this test still covers the card and the button, not the link flow.
    superuser = superuser_token(BASE, CONTAINER)
    slack_user = create_user(BASE, superuser, "e2e-slack@example.com",
                             "e2e-slack-password-123", ["operator"])
    add_identity(BASE, superuser, "slack", "T-E2E:U1", slack_user)

    body = b"command=%2Fgenui&text=show&team_id=T-E2E&user_id=U1"
    status, reply = post_form("/slack/commands", body, slack_headers(body))
    document = json.loads(reply) if status == 200 else {}
    blocks = json.dumps(document.get("blocks", []))
    check(
        "AC-GEN-017",
        status == 200
        and document.get("response_type") == "in_channel"
        and "GenUI Explorer" in blocks
        and document.get("text"),
        f"POST /slack/commands signed -> {status}, "
        f"response_type={document.get('response_type')}, "
        f"{len(document.get('blocks', []))} blocks, "
        f"text={document.get('text')!r}",
    )

    status, _ = post_form("/slack/commands", body)
    check("AC-GEN-017", status == 401, f"POST /slack/commands unsigned -> {status}")

    stale = slack_headers(body, timestamp=int(time.time()) - 10 * 60)
    status, _ = post_form("/slack/commands", body, stale)
    check(
        "AC-GEN-017",
        status == 401,
        f"POST /slack/commands with a 10-minute-old timestamp -> {status}",
    )

    before = current_count()
    listener = HTTPServer(("127.0.0.1", 0), Recorder)
    threading.Thread(target=listener.serve_forever, daemon=True).start()
    port = listener.server_address[1]
    payload = json.dumps(
        {
            "type": "block_actions",
            "trigger_id": "e2e-trigger",
            "team": {"id": "T-E2E"},
            "user": {"id": "U1"},
            "response_url": f"https://127.0.0.1:{port}/hook",
            "actions": [
                {"action_id": "genui_action", "value": json.dumps({"op": "increment", "step": 1})}
            ],
        }
    )
    action_body = urllib.parse.urlencode({"payload": payload}).encode()
    status, reply = post_form("/slack/interactions", action_body, slack_headers(action_body))
    after = current_count()
    time.sleep(0.5)
    listener.shutdown()
    check(
        "AC-GEN-017",
        status == 200 and reply == b"",
        f"POST /slack/interactions signed -> {status}, ack body={reply!r}",
    )
    check(
        "AC-GEN-017",
        after == before + 1,
        f"counter {before} -> {after} after the button action",
    )
    check(
        "AC-GEN-017",
        Recorder.hits == [],
        f"outbound POSTs to the non-Slack response_url -> {len(Recorder.hits)}",
    )

    # No secret means no Slack: the surface refuses rather than trusts.
    start()
    status, reply = post_form("/slack/commands", body, slack_headers(body))
    check(
        "AC-GEN-017",
        status == 503 and b"slack not configured" in reply,
        f"POST /slack/commands with no SLACK_SIGNING_SECRET -> {status} {reply!r}",
    )


def ac_gen_102_idle():
    print(f"==> idling {IDLE_SECONDS}s for the RSS measurement")
    time.sleep(IDLE_SECONDS)
    stats = run("docker", "stats", "--no-stream", "--format", "{{.MemUsage}}", CONTAINER).strip()
    if stats.startswith("0B"):
        # Some daemons (nested docker, cgroup v2 without the memory controller
        # exposed) report 0B for every container. Fall back to the number the
        # process reports for itself, and say so.
        _, body, _ = http("/health?verbose=1", token=None)
        rss = json.loads(body)["rss_mb"]
        source = f"/health?verbose=1 (docker stats reported {stats})"
    else:
        rss = mb(stats)
        source = f"docker stats: {stats}"
    check(
        "AC-GEN-102",
        rss <= RSS_MAX_MB,
        f"idle RSS {rss:.1f} MB after {IDLE_SECONDS}s, from {source} (cap {RSS_MAX_MB})",
    )


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--skip-build", action="store_true")
    parser.add_argument("--skip-rss", action="store_true")
    args = parser.parse_args()

    try:
        if not args.skip_build:
            build()
        start([f"SLACK_SIGNING_SECRET={SLACK_SECRET}"])
        ac_gen_101_image()
        ac_gen_012_surface()
        ac_gen_013_auth()
        ac_gen_017_ca_bundle()
        ac_gen_017_slack()
        if not args.skip_rss:
            ac_gen_102_idle()
        else:
            print("SKIP AC-GEN-102: --skip-rss")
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
