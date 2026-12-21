#!/usr/bin/env python3
"""
Lightweight HTTP listener (stdlib only, 0 browser RAM at idle) that triggers
scripts/camoufox_refresher/refresh.py on demand when Gemini-Web2API posts a
`signed_out` event to COOKIE_REFRESH_WEBHOOK_URL — no n8n required.
"""
import json
import os
import subprocess
import sys
import threading
from http.server import BaseHTTPRequestHandler, HTTPServer

PORT = int(os.environ.get("PORT", "8088"))
SCRIPT = os.path.join(os.path.dirname(os.path.abspath(__file__)), "refresh.py")
lock = threading.Lock()


def run_refresh(account_id: str) -> None:
    if not lock.acquire(blocking=False):
        print(f"[skip] Refresh already running; skipping '{account_id}'")
        return
    try:
        cmd = [sys.executable, SCRIPT, account_id]
        subprocess.run(cmd, check=False, timeout=120)
    except Exception as exc:
        print(f"[error] Refresh failed for '{account_id}': {exc}")
    finally:
        lock.release()


class Handler(BaseHTTPRequestHandler):
    def do_POST(self):
        length = int(self.headers.get("Content-Length", "0"))
        body = self.rfile.read(length) if length > 0 else b"{}"
        try:
            payload = json.loads(body.decode("utf-8"))
        except Exception:
            payload = {}
        account_id = str(payload.get("account_id", "")).strip()
        if not account_id:
            self.send_response(400)
            self.end_headers()
            self.wfile.write(b'{"error":"account_id required"}')
            return
        threading.Thread(target=run_refresh, args=(account_id,), daemon=True).start()
        self.send_response(202)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(b'{"ok":true,"status":"refresh_started"}')

    def log_message(self, format, *args):
        print(f"[refresher] {format % args}")


if __name__ == "__main__":
    print(f"Camoufox on-demand refresher listening on 0.0.0.0:{PORT}")
    HTTPServer(("0.0.0.0", PORT), Handler).serve_forever()
