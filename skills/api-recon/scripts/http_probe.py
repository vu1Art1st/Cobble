#!/usr/bin/env python3
"""One-request HTTP probe for CTF API recon (run via governed Shell/PTY).

Reads a JSON object from stdin: {"url": "...", "method": "GET",
"headers": {...}, "body": "..."}. Honors proxy/CA environment variables set by
the Cobble runtime. Prints status, selected headers and a bounded body preview.
"""
import json
import sys
import urllib.error
import urllib.request

params = json.load(sys.stdin or "{}")
url = params.get("url")
if not url or not url.startswith(("http://", "https://")):
    print("url must start with http:// or https://", file=sys.stderr)
    raise SystemExit(2)
method = str(params.get("method") or "GET").upper()
data = params.get("body")
if isinstance(data, (dict, list)):
    data = json.dumps(data)
data_bytes = data.encode("utf-8") if isinstance(data, str) else None
req = urllib.request.Request(url, data=data_bytes, method=method)
for key, value in (params.get("headers") or {}).items():
    req.add_header(str(key), str(value))
try:
    with urllib.request.urlopen(req, timeout=20) as resp:
        body = resp.read(65536)
        print("status:", resp.status)
        for key, value in resp.headers.items():
            if key.lower() in {"set-cookie", "authorization"}:
                value = "[REDACTED]"
            print(f"header: {key}: {value}")
        print("body_bytes:", len(body))
        print(body.decode("utf-8", "replace")[:8000])
except urllib.error.HTTPError as exc:
    body = exc.read(65536)
    print("status:", exc.code)
    print(body.decode("utf-8", "replace")[:8000])
