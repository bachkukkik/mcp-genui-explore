#!/usr/bin/env python3
"""Bundle test for the genui/1 render contract. IDs: AC-GEN-306, 307, 308.

Loads the built ui/dist/index.html inside a parent host frame, performs the
MCP Apps `ui/initialize` / `ui/notifications/initialized` handshake, then
delivers each fixture as `ui/notifications/tool-result`. It reads the tracked
cases from tests/fixtures/render-cases/valid and invalid; the over-cap markdown
case is generated in a temp directory.

Prints a visible SKIPPED line and exits 0 when the bundle or browser is absent.
"""
import contextlib
import json
import os
import sys
import tempfile
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parents[2]
FIXTURE_ROOT = REPO_ROOT / "tests" / "fixtures" / "render-cases"
BUNDLE = REPO_ROOT / "ui" / "dist" / "index.html"
E2E_PYTHON = os.environ.get("GENUI_E2E_PYTHON",
                            "/opt/camoufox/venv/bin/python")
E2E_CHROMIUM = os.environ.get("GENUI_E2E_CHROMIUM", "/usr/bin/chromium")
KINDS = ("a2ui", "html", "image", "media", "model", "markdown")
INVALID_FIELDS = {
    "a2ui_missing.json": "a2ui",
    "unknown_kind.json": "kind",
    "wrong_genui.json": "genui",
    "javascript_url.json": "src",
    "data_text_html_url.json": "src",
    "svg_data_url_media.json": "src",
    "html_both.json": "html",
    "media_bad_type.json": "type",
    "model_zero_previews.json": "previews",
    "markdown_too_long.json": "markdown",
    "markdown_missing.json": "markdown",
}
failures = []


def check(ac_id, ok, detail):
    print(f"{'PASS' if ok else 'FAIL'} {ac_id}: {detail}")
    if not ok:
        failures.append(ac_id)


def ensure_large_markdown_fixture(tmpdir):
    """Materialize the 100,001-char case in a temp dir, past the 20 KB cap."""
    path = Path(tmpdir) / "markdown_too_long.json"
    case = {"genui": 1, "kind": "markdown",
            "data": {"markdown": "x" * 100001}}
    path.write_text(json.dumps(case), encoding="utf-8")
    return path


def load_cases():
    valid, invalid = [], []
    for path in sorted((FIXTURE_ROOT / "valid").glob("*.json")):
        valid.append((path.name, json.loads(path.read_text(encoding="utf-8"))))
    invalid_paths = sorted((FIXTURE_ROOT / "invalid").glob("*.json"))
    with tempfile.TemporaryDirectory() as tmpdir:
        invalid_paths.append(ensure_large_markdown_fixture(tmpdir))
        for path in sorted(invalid_paths, key=lambda p: p.name):
            invalid.append((path.name,
                            json.loads(path.read_text(encoding="utf-8"))))
    return valid, invalid


def walk_strings(value):
    if isinstance(value, str):
        yield value
    elif isinstance(value, dict):
        for item in value.values():
            yield from walk_strings(item)
    elif isinstance(value, list):
        for item in value:
            yield from walk_strings(item)


def inventory(valid, invalid):
    valid_kinds = {case.get("kind") for _, case in valid}
    invalid_kinds = {case.get("kind") for _, case in invalid}
    missing = [kind for kind in KINDS
               if kind not in valid_kinds or kind not in invalid_kinds]
    check("AC-GEN-308", not missing,
          f"each kind has a valid and an invalid case; missing={missing}")
    coverage = {
        "unknown kind": any(case.get("kind") not in KINDS
                            for _, case in invalid),
        "wrong genui": any(case.get("genui") != 1 for _, case in invalid),
        "javascript URL": any(s.startswith("javascript:")
                              for _, case in invalid
                              for s in walk_strings(case)),
        "data:text/html URL": any(s.startswith("data:text/html")
                                  for _, case in invalid
                                  for s in walk_strings(case)),
        "html both": any(case.get("kind") == "html"
                         and "html" in case.get("data", {})
                         and "src" in case.get("data", {})
                         for _, case in invalid),
        "media bad type": any(case.get("kind") == "media"
                              and case.get("data", {}).get("type")
                              not in ("video", "audio")
                              for _, case in invalid),
        "model zero previews": any(case.get("kind") == "model"
                                   and case.get("data", {}).get("previews") == []
                                   for _, case in invalid),
        "markdown over bound": any(
            case.get("kind") == "markdown"
            and isinstance(case.get("data", {}).get("markdown"), str)
            and len(case["data"]["markdown"]) > 100000
            for _, case in invalid),
    }
    uncovered = [name for name, ok in coverage.items() if not ok]
    check("AC-GEN-308", not uncovered,
          f"required invalid cases present; uncovered={uncovered}")


HOST_HTML = """<!doctype html>
<html><head><meta charset="utf-8"><title>render e2e host</title></head>
<body>
<iframe id="app" src="/index.html" style="width:800px;height:600px"></iframe>
<script>
window.__appInitialized = false;
const frame = document.getElementById('app');
window.addEventListener('message', (event) => {
  if (event.source !== frame.contentWindow) return;
  const msg = event.data;
  if (!msg || typeof msg !== 'object') return;
  if (msg.method === 'ui/initialize' && msg.id !== undefined) {
    frame.contentWindow.postMessage({
      jsonrpc: '2.0', id: msg.id,
      result: {
        protocolVersion: '2026-01-26',
        hostInfo: {name: 'render-e2e', version: '1'},
        hostCapabilities: {},
        hostContext: {}
      }
    }, '*');
  } else if (msg.method === 'ui/notifications/initialized') {
    window.__appInitialized = true;
  }
});
window.__sendResult = (result) => {
  frame.contentWindow.postMessage({
    jsonrpc: '2.0',
    method: 'ui/notifications/tool-result',
    params: result
  }, '*');
};
</script>
</body></html>
"""


def serve_bundle():
    bundle = BUNDLE.read_bytes()

    class Handler(BaseHTTPRequestHandler):
        def do_GET(self):
            if self.path in ("/", "/host"):
                body = HOST_HTML.encode("utf-8")
                kind = "text/html; charset=utf-8"
            elif self.path.split("?", 1)[0] == "/index.html":
                body = bundle
                kind = "text/html; charset=utf-8"
            else:
                self.send_response(404)
                self.end_headers()
                return
            self.send_response(200)
            self.send_header("Content-Type", kind)
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def log_message(self, format, *args):
            return

    server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    return server, f"http://127.0.0.1:{server.server_address[1]}"


def open_host(browser, base):
    page = browser.new_page(viewport={"width": 1000, "height": 800})
    page.goto(base + "/", wait_until="load")
    page.wait_for_function("() => window.__appInitialized === true", timeout=15000)
    frame = None
    for candidate in page.frames:
        if candidate.url.startswith(base + "/index.html"):
            frame = candidate
            break
    if frame is None:
        raise AssertionError("app iframe not found")
    return page, frame


def deliver(page, frame, result, selector):
    page.evaluate("(result) => window.__sendResult(result)", result)
    try:
        frame.wait_for_selector(selector, timeout=8000)
        return True
    except Exception:
        return False


def check_valid_kind(page, frame, env):
    kind = env["kind"]
    data = env["data"]
    if kind == "a2ui":
        if not deliver(page, frame, {"content": [], "structuredContent": env},
                       "a2ui-surface"):
            return False, "a2ui-surface not drawn"
        ok = frame.evaluate("() => document.querySelectorAll('a2ui-surface').length === 1")
        return ok, "a2ui-surface drawn"
    if kind == "html":
        if not deliver(page, frame, {"content": [], "structuredContent": env},
                       "iframe.genui-viewer-html"):
            return False, "html iframe not drawn"
        info = frame.evaluate("""() => {
          const f = document.querySelector('iframe.genui-viewer-html');
          return {sandbox: f.getAttribute('sandbox') || '',
                  srcdoc: f.getAttribute('srcdoc') || '',
                  height: f.style.height};
        }""")
        ok = (info["sandbox"] == "allow-scripts"
              and "allow-same-origin" not in info["sandbox"]
              and "allow-top-navigation" not in info["sandbox"]
              and "Hello HTML" in info["srcdoc"]
              and info["height"] == f"{data.get('height', 420)}px")
        return ok, info
    if kind == "image":
        if not deliver(page, frame, {"content": [], "structuredContent": env},
                       "img.genui-viewer-image"):
            return False, "image not drawn"
        info = frame.evaluate("""() => {
          const i = document.querySelector('img.genui-viewer-image');
          return {src: i.getAttribute('src'), alt: i.alt,
                  fit: i.style.objectFit};
        }""")
        ok = (info["src"] == data["src"] and info["alt"] == data.get("alt", "")
              and info["fit"] == data.get("fit", "contain"))
        return ok, {"alt": info["alt"], "fit": info["fit"]}
    if kind == "media":
        if not deliver(page, frame, {"content": [], "structuredContent": env},
                       ".genui-viewer-media"):
            return False, "media not drawn"
        info = frame.evaluate("""() => {
          const m = document.querySelector('.genui-viewer-media');
          return {tag: m.tagName.toLowerCase(),
                  controls: m.hasAttribute('controls'),
                  autoplay: m.hasAttribute('autoplay'),
                  src: m.getAttribute('src'),
                  poster: m.getAttribute('poster')};
        }""")
        ok = (info["tag"] == data["type"] and info["controls"] is True
              and info["autoplay"] is False and info["src"] == data["src"]
              and info["poster"] == data.get("poster"))
        return ok, info
    if kind == "model":
        if not deliver(page, frame, {"content": [], "structuredContent": env},
                       ".genui-viewer-model"):
            return False, "model not drawn"
        info = frame.evaluate("""() => {
          const root = document.querySelector('.genui-viewer-model');
          return {
            previews: root.querySelectorAll('.genui-viewer-preview').length,
            labels: [...root.querySelectorAll('figcaption')].map((n) => n.textContent),
            facts: root.querySelectorAll('.genui-viewer-facts tr').length,
            factsText: (root.querySelector('.genui-viewer-facts') || {}).textContent || '',
            href: (root.querySelector('.genui-viewer-download') || {getAttribute: () => null}).getAttribute('href'),
            link: (root.querySelector('.genui-viewer-download') || {}).textContent || ''
          };
        }""")
        ok = (info["previews"] == len(data["previews"])
              and info["labels"] == [p.get("label", "") for p in data["previews"] if "label" in p]
              and info["facts"] == len(data.get("facts", {}))
              and "Faces" in info["factsText"] and "12" in info["factsText"]
              and info["href"] == data["download"]["href"]
              and info["link"] == data["download"]["label"])
        return ok, info
    if kind == "markdown":
        if not deliver(page, frame, {"content": [], "structuredContent": env},
                       ".genui-viewer-markdown"):
            return False, "markdown not drawn"
        info = frame.evaluate("""() => {
          const root = document.querySelector('.genui-viewer-markdown');
          return {text: root.textContent,
                  scripts: root.querySelectorAll('script').length,
                  bold: root.querySelectorAll('b').length,
                  strong: root.querySelectorAll('strong').length,
                  xss: window.__xss === undefined ? null : window.__xss};
        }""")
        ok = ("Hello Markdown" in info["text"] and "item one" in info["text"]
              and "<b>raw</b>" in info["text"]
              and "<script>" in info["text"]
              and info["scripts"] == 0 and info["bold"] == 0
              and info["strong"] >= 1 and info["xss"] is None)
        return ok, {"bold": info["bold"], "scripts": info["scripts"]}
    return False, f"unknown kind {kind}"


def check_invalid_case(page, frame, name, env):
    if not deliver(page, frame, {"content": [], "structuredContent": env},
                   ".genui-viewer-error"):
        return False, {"text": ""}
    info = frame.evaluate("""() => {
      const card = document.querySelector('.genui-viewer-error');
      const root = document.querySelector('#surface-root');
      return {text: card ? card.textContent : '',
              iframes: root.querySelectorAll('iframe').length,
              images: root.querySelectorAll('img').length,
              media: root.querySelectorAll('video,audio').length,
              surfaces: root.querySelectorAll('a2ui-surface').length,
              envelopes: root.querySelectorAll('.genui-viewer-envelope').length};
    }""")
    expected = INVALID_FIELDS.get(name)
    named = True if expected is None else expected in info["text"]
    ok = (bool(info["text"]) and named and info["iframes"] == 0
          and info["images"] == 0 and info["media"] == 0
          and info["surfaces"] == 0 and info["envelopes"] == 0)
    return ok, info


def check_carriers(browser, base, html_env, a2ui_messages):
    envelope_json = json.dumps(html_env)
    carriers = {
        "structuredContent": {"content": [], "structuredContent": html_env},
        "resource": {"content": [{"type": "resource", "resource": {
            "uri": "ui://genui/viewer", "mimeType": "application/json",
            "text": envelope_json}}]},
        "text": {"content": [{"type": "text", "text": envelope_json}]},
        "prefixed text": {"content": [{"type": "text", "text":
            "[Resource from host at ui://genui/viewer] " + envelope_json}]},
    }
    for name, result in carriers.items():
        page, frame = open_host(browser, base)
        try:
            if not deliver(page, frame, result, "iframe.genui-viewer-html"):
                check("AC-GEN-306", False, f"carrier {name}: iframe not drawn")
                continue
            sandbox = frame.evaluate(
                "() => document.querySelector('iframe.genui-viewer-html').getAttribute('sandbox')")
            check("AC-GEN-306", sandbox == "allow-scripts",
                  f"carrier {name}: html iframe drawn with sandbox={sandbox}")
        finally:
            page.close()

    page, frame = open_host(browser, base)
    try:
        legacy = {
            "structuredContent": {"a2ui": a2ui_messages},
            "content": [
                {"type": "text", "text": "### Render contract\n\nCount: 0"},
                {"type": "resource", "resource": {
                    "uri": "a2ui://genui/card",
                    "mimeType": "application/a2ui+json",
                    "text": json.dumps(a2ui_messages)}},
            ],
        }
        if not deliver(page, frame, legacy, "a2ui-surface"):
            check("AC-GEN-306", False, "legacy card payload did not draw")
        else:
            drawn = frame.evaluate(
                "() => document.querySelectorAll('a2ui-surface').length === 1")
            check("AC-GEN-306", drawn,
                  "legacy card payload still draws the A2UI card")
    finally:
        page.close()


def main():
    if not BUNDLE.is_file():
        print("SKIPPED AC-GEN-306..308: ui/dist/index.html not built "
              "(run `cd ui && npm run build`)")
        return 0
    try:
        from playwright.sync_api import sync_playwright
    except Exception:
        venv = Path(E2E_PYTHON)
        if (os.environ.get("RENDER_E2E_REEXEC") != "1" and venv.is_file()
                and str(venv) != sys.executable):
            os.environ["RENDER_E2E_REEXEC"] = "1"
            os.execv(str(venv), [str(venv), *sys.argv])
        print("SKIPPED AC-GEN-306..308: Python playwright is not installed")
        return 0

    valid, invalid = load_cases()
    inventory(valid, invalid)
    server, base = serve_bundle()
    try:
        with contextlib.ExitStack() as stack:
            try:
                playwright = stack.enter_context(sync_playwright())
                try:
                    browser = playwright.chromium.launch(headless=True)
                except Exception:
                    browser = playwright.chromium.launch(
                        headless=True, executable_path=E2E_CHROMIUM)
            except Exception as exc:
                print("SKIPPED AC-GEN-306..308: no Chromium browser could be "
                      f"launched ({exc})")
                return 0
            stack.callback(browser.close)
            for name, env in valid:
                page, frame = open_host(browser, base)
                try:
                    ok, detail = check_valid_kind(page, frame, env)
                    check("AC-GEN-306", ok,
                          f"valid/{name} drawn: {detail}")
                    if env["kind"] in ("html", "media", "markdown"):
                        label = {
                            "html": "html iframe sandbox allow-scripts only",
                            "media": "media controls on, no autoplay",
                            "markdown": "markdown raw HTML shown as text",
                        }[env["kind"]]
                        check("AC-GEN-307", ok, f"valid/{name}: {label}")
                finally:
                    page.close()

            for name, env in invalid:
                page, frame = open_host(browser, base)
                try:
                    ok, info = check_invalid_case(page, frame, name, env)
                    field = INVALID_FIELDS.get(name, "")
                    check("AC-GEN-306", ok,
                          f"invalid/{name} error card names {field or 'field'}: "
                          f"{info['text'][:80]!r}")
                    if name in ("javascript_url.json",
                                "data_text_html_url.json"):
                        check("AC-GEN-307", ok,
                              f"invalid/{name} refused, no frame drawn")
                finally:
                    page.close()

            html_env = next(env for _, env in valid if env["kind"] == "html")
            a2ui_messages = next(env["data"]["a2ui"] for _, env in valid
                                 if env["kind"] == "a2ui")
            check_carriers(browser, base, html_env, a2ui_messages)
    finally:
        server.shutdown()
        server.server_close()

    if failures:
        print(f"RESULT: FAILED ({len(failures)} checks: {sorted(set(failures))})")
        return 1
    print("RESULT: PASSED")
    return 0


if __name__ == "__main__":
    sys.exit(main())
