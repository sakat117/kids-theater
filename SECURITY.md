# Security Policy

## Threat Model & Scope

**Kids Theater** is a self-hosted, parental-curated video portal designed to reduce distraction for young children by presenting only parent-selected videos through the official YouTube Embedded Player.

- **Parental Settings PIN (`frontend/`)**: Intended as a lightweight UI gate against accidental changes by young children on a shared family desktop. It is stored in local `localStorage` and is **not** a cryptographic boundary against a technically sophisticated local user. Change the default PIN (`0000`) immediately upon first launch, and pair the app with standard OS-level parental controls / separate user accounts where strict isolation is required.
- **Local Loopback Server (`main.go`)**: Binds strictly to `127.0.0.1` (`localhost`) and enforces `Origin` and `Sec-Fetch-Site` validation on all state-changing `/api/*` endpoints to block drive-by cross-origin requests from external websites opened in a local browser.
- **Mobile Web Admin (`web-app/`)**: Designed for personal self-hosting on Google Cloud Run. Always enable `ACCESS_TOKEN` in production (`make gen-token` / `terraform.tfvars`) so only devices carrying the `HttpOnly` access cookie may view or modify Firestore data.
  - Failed login guesses are throttled per caller IP (reading the rightmost proxy-appended `X-Forwarded-For` entry on Cloud Run so client-supplied headers cannot spoof the rate limiter).
  - Never commit `.env`, `gcp-bq-key.json`, `terraform/terraform.tfvars`, or `terraform/*.tfstate*`.

## Security Scanning

Before opening a pull request or deploying, run the built-in scanners:

```bash
make test   # Go unit tests (auth, rate-limiting, CSRF guard, YouTube ID validation)
make scan   # Trivy filesystem scan (dependency CVEs, secrets, IaC misconfigurations)
make sast   # Semgrep SAST over Go and TypeScript sources
```

## Reporting a Vulnerability

Please report security vulnerabilities privately via **GitHub Security Advisories** ("Report a vulnerability" in the repository's **Security** tab) rather than opening a public issue.
