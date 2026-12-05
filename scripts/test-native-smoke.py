#!/usr/bin/env python3
"""Offline smoke harness regression tests; no Docker or production credentials."""
import contextlib
import importlib.util
import io
import json
import os
from pathlib import Path
import subprocess
import tempfile
import threading
import unittest
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("native_smoke", Path(__file__).with_name("native-smoke.py"))
smoke = importlib.util.module_from_spec(spec)
spec.loader.exec_module(smoke)
CODE = "a" * 48
VERSION = "0.2.27-candidate." + "b" * 40


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def reply(self, status, value, headers=None):
        body = value if isinstance(value, bytes) else json.dumps(value).encode()
        self.send_response(status)
        for name, val in (headers or {}).items():
            self.send_header(name, val)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def route(self):
        state = self.server.state
        body = json.loads(self.rfile.read(int(self.headers.get("Content-Length", 0))) or b"{}")
        path = self.path
        method = self.command
        auth = self.headers.get("Cookie") == f"session={state['session']}" and state["session"] != "none"
        ok = lambda data: self.reply(200, {"ok": True, "data": data})
        reject = lambda code: self.reply(code, {"ok": False, "error": "denied"})
        if path == "/healthz":
            return self.reply(200, {"status": state["health"]})
        if path == "/redirect":
            return self.reply(302, b"", {"Location": "/healthz"})
        if path == "/":
            return self.reply(200, b'<script src="/assets/index-test.js"></script>')
        if path == "/fake-rejection":
            return self.reply(401, {"ok": True})
        if method != "GET" and self.headers.get("Origin") != self.server.origin:
            return reject(403)
        if path == "/api/auth/status":
            return ok({"initialized": bool(state["password"]), "setup_available": not state["password"]})
        if path == "/api/auth/setup":
            if state["password"] or body["code"] != CODE or body["password"] != body["confirm_password"]:
                return reject(403)
            state["password"] = body["password"]
            return ok({"initialized": True})
        if path == "/api/auth/login":
            if body["password"] != state["password"]:
                return reject(401)
            state["session"] = "new" if state["restarted"] else "old"
            return self.reply(200, {"ok": True, "data": {"csrf_token": "test-csrf"}},
                              {"Set-Cookie": f"session={state['session']}; Path=/"})
        if not auth:
            return reject(401)
        if method != "GET" and self.headers.get("X-CSRF-Token") != "test-csrf":
            return reject(403)
        if path == "/api/admin/overview":
            return ok({"version": VERSION, "web_bundle": "index-test.js"})
        if path == "/api/admin/config":
            if method == "PUT":
                if body["revision"] != state["revision"]:
                    return reject(409)
                if any("token_configured" in p for p in body["providers"].values() if isinstance(p, dict)):
                    return reject(400)
                state["interval"] = body["settings"]["scan_interval_minutes"]
                state["revision"] += 1
            return ok({"revision": state["revision"], "settings": {"scan_interval_minutes": state["interval"]},
                       "providers": {"subhd": {"enabled": True, "base_url": "https://example.invalid", "mirror_urls": []},
                                     "assrt": {"enabled": False, "base_url": "https://example.invalid", "token_configured": False},
                                     "opensubtitles": {"enabled": False, "base_url": "https://example.invalid"},
                                     "custom": [], "removed_providers": [], "search_order": [], "download_order": []}})
        if path == "/api/auth/logout":
            state["session"] = "none"
            return ok({"authenticated": False})
        return reject(404)

    do_GET = do_POST = do_PUT = route


class SmokeTests(unittest.TestCase):
    def setUp(self):
        self.server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        self.server.origin = f"http://127.0.0.1:{self.server.server_port}"
        self.server.state = {"health": "ok", "password": "", "session": "none", "revision": 1,
                             "interval": 60, "restarted": False}
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.thread.start()
        self.addCleanup(self.server.server_close)
        self.addCleanup(self.server.shutdown)
        self.origin = self.server.origin

    def result(self, output="", code=0):
        return subprocess.CompletedProcess([], code, output, "")

    def test_direct_proxy_bypass(self):
        with patch.dict(os.environ, {"http_proxy": "http://127.0.0.1:1", "no_proxy": "", "NO_PROXY": ""}):
            smoke.request(smoke.client(), self.origin, "/healthz")

    def test_bad_health_body(self):
        self.server.state["health"] = "not-ok"
        with self.assertRaisesRegex(RuntimeError, "status=ok"):
            smoke.request(smoke.client(), self.origin, "/healthz")

    def test_redirect_rejected(self):
        with self.assertRaisesRegex(RuntimeError, "HTTP 302"):
            smoke.request(smoke.client(), self.origin, "/redirect")

    def test_false_rejection_rejected(self):
        with self.assertRaisesRegex(RuntimeError, "expected API rejection"):
            smoke.request(smoke.client(), self.origin, "/fake-rejection", expected=401)

    def test_stopped_container_fails_immediately(self):
        with patch.object(smoke, "docker", return_value=self.result("false\n")) as cmd:
            with self.assertRaisesRegex(RuntimeError, "not running"):
                smoke.ready(smoke.client(), "isolated", self.origin)
            self.assertEqual(cmd.call_count, 1)

    def test_both_health_probes_required(self):
        with patch.object(smoke, "docker", side_effect=[self.result("true\n"), self.result(code=1)]), \
                patch.object(smoke.time, "monotonic", side_effect=[0, 0, 2, 2]), patch.object(smoke.time, "sleep"), \
                contextlib.redirect_stderr(io.StringIO()):
            with self.assertRaisesRegex(RuntimeError, "internal=failed, host=ok"):
                smoke.ready(smoke.client(), "isolated", self.origin, timeout=1)

    def test_diagnostics_redacts_setup_code(self):
        with tempfile.TemporaryDirectory() as directory, patch.object(smoke, "docker", return_value=self.result(
                f"START\nSUBTITLEHUB_SETUP_CODE={CODE} (keep private)\nEND")), contextlib.redirect_stderr(io.StringIO()) as err:
            smoke.diagnose("isolated", Path(directory))
            self.assertEqual(len(list(Path(directory).glob("*.log"))), 3)
            self.assertNotIn(CODE, err.getvalue())
            for file in Path(directory).glob("*.log"):
                self.assertNotIn(CODE, file.read_text())
                self.assertIn("START", file.read_text())

    def test_external_origin_rejected(self):
        with self.assertRaisesRegex(ValueError, "loopback"):
            smoke.run_smoke("isolated", "http://example.invalid:80", VERSION)

    def run_flow(self, persist=True, reset=True, revoke=True):
        def docker(*args, **kwargs):
            if args[0] == "inspect":
                return self.result("true\n")
            if args[0] == "exec":
                return self.result()
            self.fail(f"unexpected Docker probe: {args[0]}")

        def restart(args, **kwargs):
            self.assertEqual(args[:2], ["docker", "restart"])
            state = self.server.state
            state["restarted"] = True
            if reset:
                state["revision"] = 1
            if revoke:
                state["session"] = "none"
            if not persist:
                state["interval"] = 60
            return self.result()

        with patch.object(smoke, "docker", side_effect=docker), \
                patch.object(smoke.subprocess, "check_output", return_value=f"SUBTITLEHUB_SETUP_CODE={CODE}\n"), \
                patch.object(smoke.subprocess, "run", side_effect=restart), contextlib.redirect_stdout(io.StringIO()):
            smoke.run_smoke("isolated", self.origin, VERSION)

    def test_full_flow_process_local_revision(self):
        self.run_flow()
        self.assertEqual(self.server.state["revision"], 1)
        self.assertEqual(self.server.state["interval"], 77)
        self.assertEqual(self.server.state["session"], "none")

    def test_lost_setting_fails(self):
        with self.assertRaisesRegex(SystemExit, "not preserved"):
            self.run_flow(persist=False)

    def test_wrong_revision_after_restart_fails(self):
        with self.assertRaisesRegex(SystemExit, "did not reset"):
            self.run_flow(reset=False)

    def test_stale_session_fails(self):
        with self.assertRaisesRegex(RuntimeError, "returned 200"):
            self.run_flow(revoke=False)


if __name__ == "__main__":
    unittest.main(verbosity=2)
