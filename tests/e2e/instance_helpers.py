"""Card-instance helpers for the e2e tier (AC-GEN-160..166).

A card names its instance in its button context, and a payload states its
value in a root data-model update or a patch. These helpers read both shapes,
so a driver can follow the instance a click belongs to. Stdlib only.
"""
import json


def a2ui_of(payload):
    """The A2UI message list of a tool result or a web API body."""
    if isinstance(payload, list):
        return payload
    if isinstance(payload.get("a2ui"), list):
        return payload["a2ui"]
    return payload.get("structuredContent", {}).get("a2ui", [])


def instance_of(payload):
    """The instance id a card carries in its button context."""
    for message in a2ui_of(payload):
        for component in message.get("updateComponents", {}).get("components", []):
            context = component.get("action", {}).get("event", {}).get("context", {})
            if context.get("instance"):
                return context["instance"]
    raise AssertionError(f"card carries no instance: {payload}")


def count_of(payload):
    """The counter value a payload states (a root update or a /count patch)."""
    value = None
    for message in a2ui_of(payload):
        update = message.get("updateDataModel", {})
        if update.get("path") == "/":
            value = update["value"]["count"]
        elif update.get("path") == "/count":
            value = update["value"]
    if value is None:
        raise AssertionError(f"no counter value in {payload}")
    return value


def halves_of(payload):
    """The (left, right) pair a mind-link payload states."""
    values = {}
    for message in a2ui_of(payload):
        update = message.get("updateDataModel", {})
        if update.get("path") == "/":
            values = {"left": update["value"]["left"],
                      "right": update["value"]["right"]}
        elif update.get("path") in ("/left", "/right"):
            values[update["path"][1:]] = update["value"]
    return values.get("left"), values.get("right")
