# Security Policy — song

**song** is a static-resource and template-component web server by Azzurro Technology Inc.

## Supported versions

| Version | Supported |
|---|---|
| 0.1.x (latest) | ✅ Yes — security fixes are backported to the latest patch release within 7 days of acknowledgement. |
| < 0.1 | ❌ No. |

## Reporting a vulnerability

We take the security of song seriously. If you believe you have found a security issue, please report it responsibly:

1. **Preferred:** use GitHub's private vulnerability reporting on <https://github.com/azzurrotech/song> (*Report a vulnerability*). This keeps the issue private until a fix ships.
2. **Alternative:** email `security@azzurrotech.dev` with a reproduction and, where possible, a suggested mitigation. Please do **not** include real API keys or customer data in reports.

Please do not open a public issue for security vulnerabilities.

### What to include
- Affected version / commit.
- A minimal reproduction (curl commands or a Go test are ideal).
- Observed vs. expected behavior.

## Response policy

- **Acknowledgement** within 72 hours of receipt.
- **Triage decision** (accepted / duplicate / not-a-vulnerability) within 7 days.
- **Fix + release** as soon as practicable, typically ≤ 14 days for confirmed issues; a coordinated public disclosure follows after the fix is available and users have had a reasonable window to update.

## Built-in security controls

song ships with defense-in-depth defaults, all configurable through the single JSON config file (see README → *Configuration format*):

- **Authentication:** 256-bit auto-generated shared secret (`api_key`), required as the `X-Song-Key` header on all mutating endpoints; compared in constant time; missing vs. wrong keys are indistinguishable to the caller.
- **Path-traversal defense:** every stored path is validated segment-by-segment (`..`, `.`, empty segments, backslashes rejected) and re-checked against the store root before any filesystem access.
- **Input size limits:** `max_upload_bytes` caps every upsert (`413` on violation); request bodies are never read beyond the cap.
- **Rate limiting:** per-client-IP token bucket (`rate_limit.rps`/`burst`) with idle-bucket cleanup; `429` when exhausted.
- **Method allowlist:** only configured HTTP methods are accepted (`405` otherwise).
- **Response hardening headers** on every response: strict Content-Security-Policy, `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`.
- **CORS allowlist:** cross-origin access only for explicitly listed origins (disabled by default).
- **Template safety:** component names are whitelisted (`[A-Za-z0-9][A-Za-z0-9._-]*`), component nesting is depth-capped to break cycles, and template parse/execute errors return `400` without leaking internals.
- **Config hygiene:** config file mode `0600`, unknown fields rejected, all values validated on load; the server fails fast rather than running misconfigured.
- **Server hardening:** read/write/idle timeouts, graceful shutdown, and (in the provided Dockerfile / systemd unit) non-root execution plus OS-level sandboxing (`ProtectSystem=strict`, `PrivateTmp`, `NoNewPrivileges`).

### Known limitations

- song is intended to run behind a TLS-terminating reverse proxy in production; it does not terminate TLS itself. Enable HSTS at the proxy.
- The dashboard stores the API key in browser `localStorage` for convenience; on shared machines prefer using the API directly.
- Stored `.html` templates execute Go template code from the store; treat write access (the API key) as trusted content-management access, and keep the API key secret.
