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

container, origin, version = sys.argv[1:]


def client():
    return urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))


def request(opener, path, method="GET", body=None, csrf=None, expected=200):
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
                return None
            payload = json.load(response)
            if not payload.get("ok"):
                raise RuntimeError(f"{method} {path} reported failure")
            return payload.get("data")
    except urllib.error.HTTPError as error:
        if error.code == expected:
            return None
        raise RuntimeError(f"{method} {path} returned HTTP {error.code}") from None


def ready(opener):
    for _ in range(30):
        try:
            request(opener, "/healthz")
            return
        except OSError:
            time.sleep(1)
    raise SystemExit("container did not become healthy")


def login(opener, password):
    return request(opener, "/api/auth/login", "POST", {"password": password})["csrf_token"]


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


isolated = client()
ready(isolated)
request(isolated, "/")
request(isolated, "/api/admin/config", expected=401)
status = request(isolated, "/api/auth/status")
if status["initialized"]:
    raise SystemExit("native smoke requires a new isolated database")
logs = subprocess.check_output(["docker", "logs", container], stderr=subprocess.STDOUT, text=True)
code = re.search(r"SUBTITLEHUB_SETUP_CODE=([0-9a-f]{48})\b", logs)
if not code:
    raise SystemExit("temporary setup code was unavailable")
password = secrets.token_urlsafe(27)
request(isolated, "/api/auth/setup", "POST", {"code": code[1], "password": password, "confirm_password": password})
del logs, code
csrf = login(isolated, password)
overview = request(isolated, "/api/admin/overview")
if overview["version"] != version or not overview.get("web_bundle"):
    raise SystemExit("served version or embedded UI identity differs")
config = request(isolated, "/api/admin/config")
draft = update(config)
draft["settings"]["scan_interval_minutes"] = 77
request(isolated, "/api/admin/config", "PUT", draft, expected=403)
request(isolated, "/api/admin/config", "PUT", draft, csrf=csrf)
subprocess.run(["docker", "restart", container], check=True, stdout=subprocess.DEVNULL, timeout=45)
fresh = client()
ready(fresh)
request(isolated, "/api/admin/config", expected=401)
csrf = login(fresh, password)
saved = request(fresh, "/api/admin/config")
if saved["settings"]["scan_interval_minutes"] != 77 or saved["revision"] <= config["revision"]:
    raise SystemExit("SQLite setting not preserved across container restart")
request(fresh, "/api/auth/logout", "POST", csrf=csrf)
request(fresh, "/api/admin/config", expected=401)
print("Health, help UI, exact version, CSRF, SQLite persistence, restart and logout verified.")
