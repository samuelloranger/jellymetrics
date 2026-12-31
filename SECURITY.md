# Security policy

## Supported versions

Security fixes land on the latest release (`:latest` or the newest version tag).
Older tags are not maintained.

## Reporting a vulnerability

Use GitHub's private vulnerability reporting:
**Security → Report a vulnerability** on this repository (Security advisories).
Please do not open a public issue, pull request, or discussion for a security
problem.

Include the affected version/commit, the steps to reproduce, the impact you
expect, and any proof-of-concept. Reports are handled on a best-effort basis by
the maintainer; there is no bounty or guaranteed response time.

## Threat model and scope

JellyMetrics is a single-user, LAN/VPN-only app with a deliberate design:

- **No app login after one-time setup.** Network isolation is the access
  control. The app is not meant to be exposed directly to the public internet;
  it assumes a trusted network, VPN, or authenticating reverse proxy.
- The Jellyfin API key is admin-scoped, stored server-side in
  `/data/secrets.json` (mode 0600), and never sent to the browser or logs.
- CORS is disabled; Host is validated and Origin is checked on state-changing
  requests.
- The service worker never caches `/api/*` responses.

Areas worth reporting:

- Jellyfin API key disclosure in responses, logs, errors, or static assets.
- Authentication, Host-header, or Origin/CSRF bypasses on state-changing
  endpoints.
- Path traversal or SSRF in the image proxy or Jellyfin URL handling.
- Cross-site scripting (XSS) in the Svelte frontend or API responses.
- Service worker caching private or `/api/*` paths.
- Setup/bootstrap-code bypass or replay after setup is complete.

Out of scope:

- Anyone with network access to the app reading data by design (that is the
  trust model; use a VPN or authenticating proxy if you need per-user access).
- Missing hardening on a deployment that publishes the port to the public
  internet.
- Issues in Jellyfin, the reverse proxy, or Docker itself.

When in doubt, report privately and let the maintainer decide.
