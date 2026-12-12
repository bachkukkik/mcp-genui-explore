"""Signed Slack requests for the e2e tier (AC-GEN-017, AC-GEN-135).

Slack signs the raw body with the signing secret; these helpers produce the
same v0 header a real workspace sends. Stdlib only.
"""
import hashlib
import hmac
import json
import time
import urllib.error
import urllib.parse
import urllib.request

FORM = {"content-type": "application/x-www-form-urlencoded"}


def headers(secret, body, timestamp=None):
    stamp = str(int(time.time()) if timestamp is None else timestamp)
    base = b"v0:" + stamp.encode() + b":" + body
    signature = "v0=" + hmac.new(
        secret.encode(), base, hashlib.sha256).hexdigest()
    return {"X-Slack-Request-Timestamp": stamp,
            "X-Slack-Signature": signature}


def post(base, path, body, secret):
    request = urllib.request.Request(base + path, data=body, method="POST")
    for key, value in {**FORM, **headers(secret, body)}.items():
        request.add_header(key, value)
    try:
        with urllib.request.urlopen(request, timeout=30) as response:
            return response.status, response.read().decode()
    except urllib.error.HTTPError as error:
        return error.code, error.read().decode()


def command(base, secret, team, user, text=""):
    body = urllib.parse.urlencode({
        "command": "/genui", "text": text,
        "team_id": team, "user_id": user,
    }).encode()
    return post(base, "/slack/commands", body, secret)


def instance_of(document):
    """The instance a Block Kit reply's button carries."""
    for block in document.get("blocks", []):
        for element in block.get("elements", []):
            if element.get("action_id") == "genui_action":
                return json.loads(element.get("value", "{}")).get("instance", "")
    return ""


def action(base, secret, team, user, instance, op="increment", side="left"):
    context = {"instance": instance, "op": op, "step": 1}
    if op == "bump":
        context["side"] = side
    payload = json.dumps({
        "type": "block_actions",
        "team": {"id": team},
        "user": {"id": user},
        "actions": [{"action_id": "genui_action",
                     "value": json.dumps(context)}],
    })
    body = urllib.parse.urlencode({"payload": payload}).encode()
    return post(base, "/slack/interactions", body, secret)
