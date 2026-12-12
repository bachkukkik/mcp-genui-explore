"""Shared harness for the remote data mode tests (AC-GEN-201, AC-GEN-202).

Hermetic: every process this starts is a local throwaway in a temp dir on a
free loopback port, and every one of them is killed and deleted on the way
out. Nothing here reaches shared infrastructure, so the tier needs no opt-in.

The tenants are a stock PocketBase binary — the same version the app embeds,
which is what a PocketHost tenant runs — so the app's REST client is proved
against the real API, not a mock.
"""
import http.cookiejar
import json
import os
import re
import shutil
import socket
import subprocess
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
APP_DIR = os.path.join(ROOT, "app")
PB_BIN = os.path.expanduser(os.environ.get(
    "GENUI_PB_BIN", "~/.local/pb/pocketbase"))

# The app's own superuser auth needs a token file; these are throwaway
# test-only values created inside a temp dir, never a real account.
TENANT_PASSWORD = "tenant-superuser-123"
APP_ADMIN_EMAIL = "tenant-admin@example.test"
APP_ADMIN_PASSWORD = "tenant-admin-12345"
STATIC_TOKEN = "tenant-test-static-token"
MCP_HEADERS = {"accept": "application/json, text/event-stream"}


def require_tools():
    """Skip the module cleanly when the Go toolchain or PocketBase is absent."""
    env_path = os.path.expanduser("~/.local/go/bin") + ":" + os.environ.get(
        "PATH", "")
    go = shutil.which("go", path=env_path)
    if go is None:
        import pytest
        pytest.skip("go toolchain is not installed")
    if not os.path.isfile(PB_BIN) or not os.access(PB_BIN, os.X_OK):
        import pytest
        pytest.skip(f"stock pocketbase binary not found at {PB_BIN}")
    return go, env_path


def free_port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def request(base, method, path, payload=None, token=None, timeout=30,
            headers=None):
    """One JSON request; a 4xx is returned, not raised."""
    data = json.dumps(payload).encode() if payload is not None else None
    req = urllib.request.Request(base + path, data=data, method=method)
    if data is not None:
        req.add_header("content-type", "application/json")
    if token:
        req.add_header("authorization", f"Bearer {token}")
    for name, value in (headers or {}).items():
        req.add_header(name, value)
    try:
        with urllib.request.urlopen(req, timeout=timeout) as response:
            return response.status, response.read().decode()
    except urllib.error.HTTPError as error:
        return error.code, error.read().decode()


def post(base, path, payload=None, token=None):
    return request(base, "POST", path, payload, token)


def wait_until(probe, timeout, label, log=None):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        try:
            if probe():
                return
        except (urllib.error.URLError, ConnectionError, OSError):
            pass
        time.sleep(0.2)
    detail = ""
    if log is not None:
        log.seek(0)
        detail = "\n" + log.read()[-2000:]
    raise AssertionError(f"{label} did not come up within {timeout}s{detail}")


class Tenant:
    """One stock PocketBase tenant with its own data dir and superuser."""

    def __init__(self, slug, url, email, proc, log):
        self.slug = slug
        self.url = url
        self.email = email
        self.proc = proc
        self.log = log

    def token(self):
        status, body = post(
            self.url, "/api/collections/_superusers/auth-with-password",
            {"identity": self.email, "password": TENANT_PASSWORD})
        assert status == 200, f"tenant {self.slug} auth -> {status} {body[:200]}"
        return json.loads(body)["token"]

    def record(self, instance):
        """One instance's row, read directly — or None when the collection or
        the row does not exist yet."""
        token = self.token()
        status, body = request(
            self.url, "GET",
            f"/api/collections/genui_state/records/{instance}",
            token=token)
        if status == 404:
            return None
        assert status == 200, f"tenant {self.slug} read -> {status} {body[:200]}"
        return json.loads(body)


class App:
    """The app binary in remote data mode, with its own pb_data."""

    def __init__(self, base, proc, log, binary, directory):
        self.base = base
        self.proc = proc
        self.log = log
        self.binary = binary
        self.dir = directory

    def superuser_token(self):
        """A superuser for the app's own pb_data, so a test can read the
        deployed collection rules the way PocketBase stores them."""
        subprocess.run(
            [self.binary, "superuser", "upsert", APP_ADMIN_EMAIL,
             APP_ADMIN_PASSWORD, "--dir=" + self.dir],
            check=True, capture_output=True)
        status, body = post(
            self.base, "/api/collections/_superusers/auth-with-password",
            {"identity": APP_ADMIN_EMAIL, "password": APP_ADMIN_PASSWORD})
        assert status == 200, f"app superuser auth -> {status} {body[:200]}"
        return json.loads(body)["token"]

    def admin_token(self):
        status, body = post(
            self.base, "/api/collections/users/auth-with-password",
            {"identity": APP_ADMIN_EMAIL, "password": APP_ADMIN_PASSWORD})
        assert status == 200, f"admin auth -> {status} {body[:200]}"
        return json.loads(body)["token"]

    def user_token(self, email, password):
        status, body = post(
            self.base, "/api/collections/users/auth-with-password",
            {"identity": email, "password": password})
        assert status == 200, f"users auth {email} -> {status} {body[:200]}"
        return json.loads(body)["token"]

    def admin(self, token, method, path, payload=None):
        status, body = request(self.base, method, "/api/admin" + path,
                               payload, token)
        return status, (json.loads(body) if body.strip() else {})

    def create_user(self, admin_token, email, password, roles):
        status, created = self.admin(admin_token, "POST", "/users", {
            "email": email, "password": password, "roles": roles})
        assert status == 201, f"create {email} -> {status} {created}"
        return created["id"]

    def assign_tenant(self, admin_token, user_id, slug):
        return self.admin(admin_token, "PUT", f"/users/{user_id}/tenant",
                          {"tenant": slug})

    def call(self, token, name, arguments=None):
        payload = {"jsonrpc": "2.0", "id": 1, "method": "tools/call",
                   "params": {"name": name, "arguments": arguments or {}}}
        # The MCP streamable transport requires both types in Accept.
        status, body = request(self.base, "POST", "/mcp", payload, token,
                               headers=MCP_HEADERS)
        assert status == 200, f"tools/call {name} -> {status} {body[:300]}"
        return json.loads(body).get("result", {})

    def text(self, token, name, arguments=None):
        result = self.call(token, name, arguments)
        joined = " ".join(item.get("text", "")
                          for item in result.get("content", []))
        return result, joined

    def instance(self, token, tool="show_genui_card"):
        """Create a card and return the instance id its context carries."""
        result = self.call(token, tool)
        assert result.get("isError") is not True, result
        return instance_of(result)


def instance_of(result):
    """The instance id a card carries in its button context.

    Every card names its instance in the A2UI action context, which is the
    same value a click sends back, so a test reads the id the way a host does.
    """
    for message in result.get("structuredContent", {}).get("a2ui", []):
        update = message.get("updateComponents") or {}
        for component in update.get("components", []):
            context = component.get("action", {}).get("event", {}).get("context", {})
            if context.get("instance"):
                return context["instance"]
    raise AssertionError(f"card carries no instance: {result}")


def count_of(tenant, instance):
    """One instance's count on a tenant, with a missing row read as zero."""
    record = tenant.record(instance)
    return (record or {}).get("count", 0)


HIDDEN = re.compile(r'<input type="hidden" name="([^"]+)" value="([^"]*)"')


class Session:
    """A cookie session for the browser-facing pages (/login, /admin)."""

    def __init__(self, base):
        self.base = base
        self.jar = http.cookiejar.CookieJar()
        self.opener = urllib.request.build_opener(
            urllib.request.HTTPCookieProcessor(self.jar))

    def get(self, path):
        with self.opener.open(self.base + path, timeout=30) as response:
            return response.status, response.read().decode()

    def post(self, path, fields):
        data = urllib.parse.urlencode(fields, doseq=True).encode()
        req = urllib.request.Request(self.base + path, data=data,
                                     method="POST")
        req.add_header("content-type", "application/x-www-form-urlencoded")
        try:
            with self.opener.open(req, timeout=30) as response:
                return response.status, response.read().decode()
        except urllib.error.HTTPError as error:
            return error.code, error.read().decode()


def login(base, email, password):
    """Sign in through /login and return the session."""
    session = Session(base)
    status, body = session.get("/login?next=/admin")
    assert status == 200, f"login page -> {status}"
    csrf = dict(HIDDEN.findall(body)).get("csrf", "")
    session.post("/login", {"csrf": csrf, "next": "/admin",
                            "email": email, "password": password})
    return session


class Stack:
    """The running set: tenants by slug, plus the app in front of them."""

    def __init__(self, tmp, tenants, app):
        self.tmp = tmp
        self.tenants = tenants
        self.app = app


def _start_tenant(tmp, go_env_path, slug):
    directory = os.path.join(tmp, "tenant-" + slug)
    os.makedirs(directory, exist_ok=True)
    email = f"tenant-{slug}@example.test"
    subprocess.run(
        [PB_BIN, "superuser", "upsert", email, TENANT_PASSWORD,
         "--dir=" + directory],
        check=True, capture_output=True, env={**os.environ,
                                              "PATH": go_env_path},
    )
    port = free_port()
    log = open(os.path.join(tmp, f"tenant-{slug}.log"), "w+")
    proc = subprocess.Popen(
        [PB_BIN, "serve", f"--http=127.0.0.1:{port}", "--dir=" + directory],
        stdout=log, stderr=subprocess.STDOUT)
    url = f"http://127.0.0.1:{port}"
    wait_until(lambda: request(url, "GET", "/api/health")[0] == 200,
               30, f"tenant {slug}", log)
    return Tenant(slug, url, email, proc, log)


def _start_app(tmp, go, go_env_path, tenants, extra_env=None):
    binary = os.path.join(tmp, "genui")
    subprocess.run([go, "build", "-o", binary, "."], cwd=APP_DIR, check=True,
                   env={**os.environ, "PATH": go_env_path})
    port = free_port()
    base = f"http://127.0.0.1:{port}"
    env = {**os.environ, "PATH": go_env_path}
    env.update({
        "PUBLIC_BASE_URL": base,
        "MCP_BEARER_TOKEN": STATIC_TOKEN,
        "GENUI_BOOTSTRAP_ADMIN_EMAIL": APP_ADMIN_EMAIL,
        "GENUI_BOOTSTRAP_ADMIN_PASSWORD": APP_ADMIN_PASSWORD,
    })
    # An empty stack is the embedded-mode control: leave GENUI_TENANTS unset
    # rather than set to "{}", which the app refuses on purpose.
    if tenants:
        env["GENUI_TENANTS"] = json.dumps({
            tenant.slug: {
                "url": tenant.url,
                "email_env": f"GENUI_TENANT_{tenant.slug.upper()}_EMAIL",
                "password_env": f"GENUI_TENANT_{tenant.slug.upper()}_PASSWORD",
            } for tenant in tenants
        })
    for tenant in tenants:
        env[f"GENUI_TENANT_{tenant.slug.upper()}_EMAIL"] = tenant.email
        env[f"GENUI_TENANT_{tenant.slug.upper()}_PASSWORD"] = TENANT_PASSWORD
    env.update(extra_env or {})
    data_dir = os.path.join(tmp, "pbdata")
    log = open(os.path.join(tmp, "app.log"), "w+")
    proc = subprocess.Popen(
        [binary, "serve", f"--http=127.0.0.1:{port}", "--dir=" + data_dir],
        cwd=APP_DIR, env=env, stdout=log, stderr=subprocess.STDOUT)
    wait_until(lambda: request(base, "GET", "/health")[0] == 200,
               60, "app", log)
    return App(base, proc, log, binary, data_dir)


def _stop(proc):
    if proc.poll() is not None:
        return
    proc.terminate()
    try:
        proc.wait(timeout=10)
    except subprocess.TimeoutExpired:
        proc.kill()
        proc.wait(timeout=5)


class teardown_stack:
    """Context manager: start N tenants and the app, always clean both up."""

    def __init__(self, slugs=("a", "b"), extra_env=None):
        self.slugs = slugs
        self.extra_env = extra_env

    def __enter__(self):
        go, go_env_path = require_tools()
        self.tmp = tempfile.mkdtemp(prefix="genui-tenants-")
        self.procs = []
        try:
            tenants = []
            for slug in self.slugs:
                tenant = _start_tenant(self.tmp, go_env_path, slug)
                self.procs.append(tenant.proc)
                tenants.append(tenant)
            app = _start_app(self.tmp, go, go_env_path, tenants,
                             self.extra_env)
            self.procs.append(app.proc)
        except BaseException:
            for proc in self.procs:
                _stop(proc)
            shutil.rmtree(self.tmp, ignore_errors=True)
            raise
        return Stack(self.tmp, {t.slug: t for t in tenants}, app)

    def __exit__(self, *exc):
        for proc in self.procs:
            _stop(proc)
        shutil.rmtree(self.tmp, ignore_errors=True)
        return False
