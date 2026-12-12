"""AC-GEN-017 (Slack half) — signed commands and a button on a real container.

Imported by genui_e2e.py so the checks share its container and image. The
driver passes its own HTTP helper in. Stdlib only.
"""
import hashlib
import hmac
import json
import threading
import time
import urllib.error
import urllib.parse
import urllib.request
from http.server import BaseHTTPRequestHandler, HTTPServer

import pb_auth
from instance_helpers import instance_of


class Recorder(BaseHTTPRequestHandler):
    """Local hook target: proves the SSRF guard dialled nothing."""

    hits = []

    def do_POST(self):  # noqa: N802 — the stdlib hands us this name
        Recorder.hits.append(self.path)
        self.send_response(200)
        self.end_headers()

    def log_message(self, *args):
        pass


def post_form(base, path, body, headers=None):
    """POST a form-encoded body — Slack's shape — and keep the raw reply."""
    request = urllib.request.Request(base + path, data=body, method="POST")
    request.add_header("content-type", "application/x-www-form-urlencoded")
    for key, value in (headers or {}).items():
        request.add_header(key, value)
    try:
        with urllib.request.urlopen(request, timeout=30) as response:
            return response.status, response.read()
    except urllib.error.HTTPError as error:
        return error.code, error.read()


def slack_headers(secret, body, timestamp=None):
    """Sign one request the way Slack does: v0 over the timestamp and body."""
    stamp = str(timestamp if timestamp is not None else int(time.time()))
    base = f"v0:{stamp}:".encode() + body
    signature = "v0=" + hmac.new(secret.encode(), base, hashlib.sha256).hexdigest()
    return {"X-Slack-Request-Timestamp": stamp, "X-Slack-Signature": signature}


def board_instance(document):
    """The instance the reply's button carries."""
    for block in document.get("blocks", []):
        for element in block.get("elements", []):
            if element.get("action_id") == "genui_action":
                return json.loads(element.get("value", "{}")).get("instance", "")
    return ""


def instance_count(http, token, instance):
    status, body, _ = http(f"/api/genui/instances/{instance}", token=token)
    if status != 200:
        raise SystemExit(f"/api/genui/instances/{instance} -> {status} {body[:200]!r}")
    return instance_count_of(json.loads(body))


def instance_count_of(payload):
    for message in payload["a2ui"]:
        update = message.get("updateDataModel", {})
        if update.get("path") == "/":
            return update["value"]["count"]
    raise SystemExit("instance payload has no root count")


def check_017(base, container, secret, token, check, http, start):
    """AC-GEN-017: a signed slash command renders the card, a signed block
    action moves THAT instance, and a non-Slack response_url is never called."""
    # ACL 08: Slack identity is a bound mapping. Seed one operator identity so
    # this test still covers the card and the button, not the link flow.
    superuser = pb_auth.superuser_token(base, container)
    slack_user = pb_auth.create_user(base, superuser, "e2e-slack@example.com",
                                     "e2e-slack-password-123", ["operator"])
    pb_auth.add_identity(base, superuser, "slack", "T-E2E:U1", slack_user)

    body = b"command=%2Fgenui&text=&team_id=T-E2E&user_id=U1"
    status, reply = post_form(base, "/slack/commands", body,
                              slack_headers(secret, body))
    document = json.loads(reply) if status == 200 else {}
    instance = board_instance(document)
    check("AC-GEN-017",
          status == 200
          and document.get("response_type") == "in_channel"
          and "GenUI Explorer" in json.dumps(document.get("blocks", []))
          and bool(instance) and document.get("text"),
          f"POST /slack/commands signed -> {status}, "
          f"response_type={document.get('response_type')}, "
          f"{len(document.get('blocks', []))} blocks, instance {instance}")

    status, _ = post_form(base, "/slack/commands", body)
    check("AC-GEN-017", status == 401, f"POST /slack/commands unsigned -> {status}")

    stale = slack_headers(secret, body, timestamp=int(time.time()) - 10 * 60)
    status, _ = post_form(base, "/slack/commands", body, stale)
    check("AC-GEN-017", status == 401,
          f"POST /slack/commands with a 10-minute-old timestamp -> {status}")

    before = instance_count(http, token, instance)
    listener = HTTPServer(("127.0.0.1", 0), Recorder)
    threading.Thread(target=listener.serve_forever, daemon=True).start()
    port = listener.server_address[1]
    payload = json.dumps({
        "type": "block_actions",
        "trigger_id": "e2e-trigger",
        "team": {"id": "T-E2E"},
        "user": {"id": "U1"},
        "response_url": f"https://127.0.0.1:{port}/hook",
        "actions": [{"action_id": "genui_action",
                     "value": json.dumps({"instance": instance,
                                          "op": "increment", "step": 1})}],
    })
    action_body = urllib.parse.urlencode({"payload": payload}).encode()
    status, reply = post_form(base, "/slack/interactions", action_body,
                              slack_headers(secret, action_body))
    after = instance_count(http, token, instance)
    time.sleep(0.5)
    listener.shutdown()
    check("AC-GEN-017", status == 200 and reply == b"",
          f"POST /slack/interactions signed -> {status}, ack body={reply!r}")
    check("AC-GEN-017", after == before + 1,
          f"count {before} -> {after} on instance {instance} after the button")
    check("AC-GEN-017", Recorder.hits == [],
          f"outbound POSTs to the non-Slack response_url -> {len(Recorder.hits)}")

    # No secret means no Slack: the surface refuses rather than trusts.
    start()
    status, reply = post_form(base, "/slack/commands", body,
                              slack_headers(secret, body))
    check("AC-GEN-017",
          status == 503 and b"slack not configured" in reply,
          f"POST /slack/commands with no SLACK_SIGNING_SECRET -> {status} {reply!r}")
