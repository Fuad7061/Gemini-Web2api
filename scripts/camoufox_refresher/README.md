# On-Demand Camoufox Cookie Refresher (0 MB Idle)

Modeled on `Mag1cFall/AIStudio2API`'s isolated Camoufox profile approach, this optional helper keeps **0 MB RAM / 0% CPU** at idle by running **only** when triggered (e.g. by your n8n `signed_out` webhook).

## Install
```bash
pip install camoufox requests
python3 -m camoufox fetch
```

## 1. One-Time Login Per Account (Desktop / VNC)
```bash
export GEMINI_API_BASE="https://gemini-web2api.n8nbd.publicvm.com"
export ADMIN_PASSWORD="your-admin-password"
python3 refresh.py admin-bakingbakewaresets-com --login --proxy "socks5://vpnproxymanger.n8nbd.publicvm.com:21080"
```

## 2. Automatic Headless Refresh (Triggered by n8n or Cron)
```bash
python3 refresh.py admin-bakingbakewaresets-com --proxy "socks5://vpnproxymanger.n8nbd.publicvm.com:21080"
```
This opens the saved profile headlessly for ~10 seconds, extracts fresh full cookies (`gemini.google.com` + `accounts.google.com`), pushes them via `POST /api/accounts/<account_id>/cookies`, and **exits cleanly**.

## Connecting to n8n
1. Set **Settings → n8n Alert Webhook** to your n8n webhook URL.
2. When n8n receives `{"event": "signed_out", "account_id": "..."}`, run:
   ```bash
   python3 refresh.py {{$json.account_id}}
   ```
