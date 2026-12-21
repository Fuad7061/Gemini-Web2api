#!/usr/bin/env python3
"""
On-demand Camoufox cookie refresher modeled on Mag1cFall/AIStudio2API.

Runs ONLY when invoked (e.g. triggered by an n8n webhook on `signed_out`),
extracts fresh full Google/Gemini cookies from an isolated persistent profile,
pushes them to Gemini-Web2API via POST /api/accounts/<id>/cookies, and exits
immediately so idle CPU and RAM usage stay at 0.
"""
import argparse
import os
import sys

import requests
from camoufox.sync_api import Camoufox


def collect_cookie_header(browser) -> str:
    cookies = browser.cookies()
    pairs = []
    for c in cookies:
        domain = c.get("domain", "")
        if "google.com" in domain:
            pairs.append(f"{c['name']}={c['value']}")
    return "; ".join(pairs)


def push_cookies(base_url: str, admin_user: str, admin_pass: str, account_id: str, cookie_header: str) -> None:
    session = requests.Session()
    base = base_url.rstrip("/")
    if admin_pass:
        resp = session.post(
            f"{base}/api/auth/login",
            json={"username": admin_user, "password": admin_pass},
            timeout=20,
        )
        resp.raise_for_status()
    resp = session.post(
        f"{base}/api/accounts/{account_id}/cookies",
        json={"cookie": cookie_header},
        timeout=30,
    )
    resp.raise_for_status()
    print(f"[ok] Pushed fresh cookies for '{account_id}' (HTTP {resp.status_code})")


def main() -> int:
    parser = argparse.ArgumentParser(description="On-demand Camoufox cookie refresher for Gemini-Web2API")
    parser.add_argument("account_id", help="Account ID in Gemini-Web2API (e.g. admin-bakingbakewaresets-com)")
    parser.add_argument("--login", action="store_true", help="Open visible browser to sign in and save profile")
    parser.add_argument("--profiles-dir", default="./profiles", help="Directory storing isolated Camoufox profiles")
    parser.add_argument("--proxy", default=os.environ.get("PROXY_URL", ""), help="Optional egress proxy URL")
    parser.add_argument("--locale", default="", help="Optional browser locale (e.g. en-US)")
    parser.add_argument("--base-url", default=os.environ.get("GEMINI_API_BASE", ""), help="Gemini-Web2API URL")
    parser.add_argument("--admin-user", default=os.environ.get("ADMIN_USERNAME", "admin"), help="Admin username")
    parser.add_argument("--admin-pass", default=os.environ.get("ADMIN_PASSWORD", ""), help="Admin password")
    args = parser.parse_args()

    profile_dir = os.path.join(args.profiles_dir, args.account_id)
    os.makedirs(profile_dir, exist_ok=True)

    kwargs = {
        "headless": not args.login,
        "persistent_context": True,
        "user_data_dir": profile_dir,
    }
    if args.proxy:
        kwargs["proxy"] = {"server": args.proxy}
    if args.locale:
        kwargs["locale"] = args.locale

    with Camoufox(**kwargs) as browser:
        page = browser.new_page()
        page.goto("https://gemini.google.com/app", wait_until="domcontentloaded", timeout=60000)
        if args.login:
            input("Sign into Google Gemini in the browser window, then press ENTER here to save & push... ")
        else:
            page.wait_for_timeout(4000)
        cookie_header = collect_cookie_header(browser)

    if "__Secure-1PSID" not in cookie_header:
        print(f"[error] Profile '{args.account_id}' is not signed in. Run again with --login.", file=sys.stderr)
        return 1

    if not args.base_url:
        print("[warn] --base-url / GEMINI_API_BASE not set; skipping upload.")
        return 0

    push_cookies(args.base_url, args.admin_user, args.admin_pass, args.account_id, cookie_header)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
