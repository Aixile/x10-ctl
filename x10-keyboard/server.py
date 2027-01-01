#!/usr/bin/env python3
"""Tiny webapp for keyboard control of the X10 robot.

Serves index.html and proxies /api/* to x10-ctl on the same machine.
Needs only the Python standard library.
"""
import json
import os
import sys
import urllib.error
import urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

HERE = os.path.dirname(os.path.abspath(__file__))
X10 = os.environ.get("X10_CTL", "http://127.0.0.1:8351")
BIND = os.environ.get("BIND", "0.0.0.0:8352")

API_PATHS = ("/api/status", "/api/command", "/api/move", "/api/mqtt", "/api/rooms")


class Handler(BaseHTTPRequestHandler):
    server_version = "x10-keyboard"

    def log_message(self, fmt, *args):
        sys.stderr.write("%s %s\n" % (self.address_string(), fmt % args))

    def _send(self, code, body, ctype="application/json"):
        self.send_response(code)
        self.send_header("Content-Type", ctype + "; charset=utf-8")
        self.send_header("Content-Length", str(len(body)))
        self.send_header("Cache-Control", "no-store")
        self.end_headers()
        self.wfile.write(body)

    def _proxy(self, method):
        path = self.path
        if not path.startswith("/api/") or path.split("?")[0] not in API_PATHS:
            path = "/" + path.lstrip("/")
        url = X10 + path
        body = None
        if method == "POST":
            n = int(self.headers.get("Content-Length") or 0)
            body = self.rfile.read(n) if n else b""
        req = urllib.request.Request(url, data=body, method=method)
        if body is not None:
            req.add_header("Content-Type", self.headers.get("Content-Type", "application/json"))
        try:
            with urllib.request.urlopen(req, timeout=20) as r:
                self._send(r.status, r.read())
        except urllib.error.HTTPError as e:
            self._send(e.code, e.read())
        except Exception as e:
            self._send(502, json.dumps({"ok": False, "error": "x10-ctl: %s" % e}).encode())

    def do_GET(self):
        if self.path in ("/", "/index.html"):
            try:
                with open(os.path.join(HERE, "index.html"), "rb") as f:
                    self._send(200, f.read(), "text/html")
            except OSError as e:
                self._send(200, str(e).encode(), "text/plain")
            return
        if self.path.startswith("/api/"):
            self._proxy("GET")
        else:
            self._send(200, b"ok", "text/plain")

    def do_POST(self):
        if self.path.startswith("/api/"):
            self._proxy("POST")
        else:
            self._send(200, b"ok", "text/plain")


if __name__ == "__main__":
    host, port = BIND.rsplit(":", 1)
    print("x10-keyboard on http://%s:%s -> %s" % (host, port, X10), flush=True)
    ThreadingHTTPServer((host, int(port)), Handler).serve_forever()