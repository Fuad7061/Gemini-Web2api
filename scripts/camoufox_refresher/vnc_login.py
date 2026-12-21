#!/usr/bin/env python3
"""
Minimal Camoufox launcher for Gemini-Web2API's built-in noVNC Sign in with browser modal.
Runs visibly on DISPLAY=:99 (Xvfb) only while the user signs in, polls cookies until both
__Secure-1PSID and SAPISID appear on google.com, writes the full cookie header to --out,
and exits cleanly so idle CPU and RAM return to 0.
"""
import argparse
import os
import sys
import time

from camoufox.sync_api import Camoufox


def collect_google_cookies(browser) -> tuple[str, bool]:
    cookies = browser.cookies()
    pairs = []
    has_psid = False
    has_sapisid = False
    for c in cookies:
        domain = c.get("domain", "")
        name = c.get("name", "")
        value = c.get("value", "")
        if "google.com" in domain and name and value:
            pairs.append(f"{name}={value}")
            if name == "__Secure-1PSID":
                has_psid = True
            elif name == "SAPISID":
                has_sapisid = True
    return "; ".join(pairs), (has_psid and has_sapisid)


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--out", required=True, help="Output file path for captured cookie header")
    parser.add_argument("--proxy", default="", help="Optional proxy server URL")
    parser.add_argument("--timeout", type=int, default=300, help="Max wait seconds")
    args = parser.parse_args()

    kwargs = {
        "headless": False,
        "window": (1280, 800),
    }
    if args.proxy:
        kwargs["proxy"] = {"server": args.proxy}

    deadline = time.time() + args.timeout
    with Camoufox(**kwargs) as browser:
        page = browser.new_page()
        page.goto(
            "https://accounts.google.com/ServiceLogin?continue=https%3A%2F%2Fgemini.google.com%2Fapp",
            wait_until="domcontentloaded",
            timeout=60000,
        )
        while time.time() < deadline:
            cookie_header, ready = collect_google_cookies(browser)
            if ready:
                tmp_path = args.out + ".tmp"
                with open(tmp_path, "w", encoding="utf-8") as f:
                    f.write(cookie_header)
                os.replace(tmp_path, args.out)
                return 0
            time.sleep(2)
    return 1


if __name__ == "__main__":
    raise SystemExit(main())
