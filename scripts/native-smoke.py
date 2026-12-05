#!/usr/bin/env python3
"""Probe a fresh loopback container, then confirm its SQLite-backed settings survived restart."""
import http.cookiejar
import json
import re
import secrets
import subprocess
import sys
import time
import urllib.error
import urllib.request
from pathlib import Path


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def client():
    # A local smoke probe must not use runner proxy settings or follow redirects.
    return urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect(),
                                       urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))


def request(opener, origin, path, method="GET", body=None, csrf=None, expected=200):
    headers = {"Origin": origin}
    if csrf:
        headers["X-CSRF-Token"] = csrf
    if body is not None:
        headers["Content-Type"] = "application/json"
    query = urllib.request.Request(origin + path, method=method, headers=headers,
                                   data=json.dumps(body).encode() if body is not None else None)
    try:
        with opener.open(query, timeout=4) as response:
            if response.status != expected:
                raise RuntimeError(f"{method} {path} returned {response.status}")
            if path == "/":
                if b"/assets/" not in response.read():
                    raise RuntimeError("front-end assets missing")
                return None
            if path == "/healthz":
                if json.load(response).get("status") != "ok":
                    raise RuntimeError("health endpoint did not report status=ok")
                return None
            payload = json.load(response)
            if not payload.get("ok"):
                raise RuntimeError(f"{method} {path} reported failure")
            return payload.get("data")
    except urllib.error.HTTPError as error:
        if error.code == expected and expected in (401, 403):
            if json.load(error).get("ok") is not False:
                raise RuntimeError(f"{method} {path} did not return the expected API rejection") from None
            return None
        raise RuntimeError(f"{method} {path} returned HTTP {error.code}") from None


def docker(*args, timeout=5):
    return subprocess.run(["docker", *args], capture_output=True, text=True, timeout=timeout)


def ready(opener, container, origin, timeout=90):
    deadline = time.monotonic() + timeout
    last = None
    while time.monotonic() < deadline:
        state = docker("inspect", "--format", "{{.State.Running}}", container)
        if state.returncode or state.stdout.strip() != "true":
            raise RuntimeError("smoke container is not running")
        try:
            internal = docker("exec", container, "/usr/local/bin/healthcheck.sh").returncode == 0
        except subprocess.TimeoutExpired:
            internal = False
        try:
            request(opener, origin, "/healthz")
            external = "ok"
        except (OSError, RuntimeError, ValueError) as error:
            external = f"{type(error).__name__}: {error}"
        if internal and external == "ok":
            print("Container and host health probes passed.", flush=True)
            return
        report = f"internal={'ok' if internal else 'failed'}, host={external}"
        if report != last:
            print(report, file=sys.stderr, flush=True)
            last = report
        time.sleep(min(2, max(0, deadline - time.monotonic())))
    raise RuntimeError(f"container did not become healthy within {timeout}s: {last}")


def redact(text):
    return re.sub(r"(?im)^.*SUBTITLEHUB_SETUP_CODE=.*$", "[setup code redacted]", text)


def diagnose(container, output):
    output.mkdir(parents=True, exist_ok=True)
    commands = {"state": ("inspect", "--format", "{{json .State}}", container),
                "ports": ("port", container), "container": ("logs", "--tail", "100", container)}
    for name, args in commands.items():
        try:
            result = docker(*args, timeout=10)
            message = f"exit={result.returncode}\n{result.stdout}\n{result.stderr}"
        except (OSError, subprocess.TimeoutExpired) as error:
            message = f"diagnostic failed: {type(error).__name__}"
        message = redact(message)
        (output / (name + ".log")).write_text(message, encoding="utf-8")
        print(f"--- {name} ---\n{message}", file=sys.stderr)


def login(opener, origin, password):
    return request(opener, origin, "/api/auth/login", "POST", {"password": password})["csrf_token"]


def endpoint(row):
    return {name: row[name] for name in ("enabled", "base_url") if name in row}


def update(config):
    providers = config["providers"]
    changed = {name: endpoint(providers[name]) for name in ("subhd", "assrt", "opensubtitles")}
    for key in ("mirror_urls", "request_interval_seconds", "timeout_seconds", "cooldown_seconds"):
        if key in providers["subhd"]:
            changed["subhd"][key] = providers["subhd"][key]
    changed.update({name: providers.get(name) or [] for name in ("custom", "removed_providers", "search_order", "download_order")})
    if changed["custom"]:
        raise RuntimeError("expected an isolated empty provider configuration")
    return {"revision": config["revision"], "settings": config["settings"], "providers": changed}


def run_smoke(container, origin, version):
    if not re.fullmatch(r"http://127\.0\.0\.1:[1-9][0-9]{0,4}", origin):
        raise ValueError("smoke origin must be IPv4 loopback with explicit port")
    isolated = client()
    ready(isolated, container, origin)
    request(isolated, origin, "/")
    request(isolated, origin, "/api/admin/config", expected=401)
    status = request(isolated, origin, "/api/auth/status")
    if status["initialized"] or not status["setup_available"]:
        raise SystemExit("native smoke requires a new isolated database")
    logs = subprocess.check_output(["docker", "logs", container], stderr=subprocess.STDOUT, text=True, timeout=10)
    code = re.search(r"SUBTITLEHUB_SETUP_CODE=([0-9a-f]{48})\b", logs)
    if not code:
        raise SystemExit("temporary setup code was unavailable")
    password = secrets.token_urlsafe(27)
    request(isolated, origin, "/api/auth/setup", "POST", {"code": code[1], "password": password, "confirm_password": password})
    del logs, code
    csrf = login(isolated, origin, password)
    overview = request(isolated, origin, "/api/admin/overview")
    if overview["version"] != version or not overview.get("web_bundle"):
        raise SystemExit("served version or embedded UI identity differs")
    config = request(isolated, origin, "/api/admin/config")
    if config["revision"] != 1:
        raise SystemExit("fresh isolated configuration revision is not 1")
    draft = update(config)
    draft["settings"]["scan_interval_minutes"] = 77
    request(isolated, origin, "/api/admin/config", "PUT", draft, expected=403)
    updated = request(isolated, origin, "/api/admin/config", "PUT", draft, csrf=csrf)
    if updated["settings"]["scan_interval_minutes"] != 77 or updated["revision"] <= config["revision"]:
        raise RuntimeError("setting update did not advance revision")
    subprocess.run(["docker", "restart", container], check=True, stdout=subprocess.DEVNULL, timeout=45)
    fresh = client()
    ready(fresh, container, origin)
    request(isolated, origin, "/api/admin/config", expected=401)
    csrf = login(fresh, origin, password)
    saved = request(fresh, origin, "/api/admin/config")
    if saved["settings"]["scan_interval_minutes"] != 77:
        raise SystemExit("SQLite setting not preserved across container restart")
    # configRevision is process-local; App.Open initializes it to 1 on every boot.
    if saved["revision"] != 1:
        raise SystemExit("configuration revision did not reset after restart")
    request(fresh, origin, "/api/auth/logout", "POST", csrf=csrf)
    request(fresh, origin, "/api/admin/config", expected=401)
    print("Health, help UI, exact version, CSRF, SQLite persistence, restart and logout verified.")


if __name__ == "__main__":
    if len(sys.argv) == 4 and sys.argv[1] == "--diagnose":
        diagnose(sys.argv[2], Path(sys.argv[3]))
    else:
        run_smoke(*sys.argv[1:])
