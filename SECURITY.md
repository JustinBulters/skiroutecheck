# Security policy

## Reporting a vulnerability

Please report security issues privately. Do not open a public issue, pull request or discussion for a vulnerability.

1. Open the repository's **Security** tab.
2. Choose **Report a vulnerability** to open a private GitHub security advisory.
3. Describe the problem, the steps to reproduce it, and the version or commit you tested.

You can expect an initial response within a reasonable time. Please allow a fair period to fix the issue before you disclose it publicly.

## Supported versions

Only the latest release receives security fixes. Older releases are not patched; update to the latest release.

## Security design

skiroutecheck is built to expose as little as possible:

- **No cookies.** The language and theme preferences are kept in the browser's `localStorage`.
- **No user input** beyond the `Accept-Language` header, which is matched against a fixed list of languages.
- **Strict Content Security Policy.** Scripts are limited to the app's own files and one inline script that is pinned by hash. Frames, forms and plugins are disabled. Other security headers are also set, including `X-Frame-Options`, `Referrer-Policy` and `Strict-Transport-Security`.
- **Limited outbound requests.** The server contacts only the resort URLs compiled into the binary. Responses have size and time limits.
- **Redirect and SSRF guard.** The scraper follows only HTTPS redirects that stay on the resort's own site (the same host or a subdomain), and refuses to connect to private, loopback, link-local, multicast and other non-public addresses, checked after DNS resolution.
- **Cheap to serve.** The page is rendered and compressed at most once every 30 seconds per language; static assets are compressed once at start-up. Nothing is compressed per request, so a burst of requests costs little. The example reverse proxy config adds a per-client rate limit.
- **Protected data health endpoint.** `/healthz/data` lists route and lift names. With `HEALTH_TOKEN` set it requires a matching `X-Health-Token` header (compared in constant time) and answers 404 otherwise; the proxy example can also limit it to the monitor's IP. `/healthz` stays public for liveness checks.
- **Failure logging without IP addresses.** Requests that fail (status 400 and above) are logged with method, path, status, duration and user agent. Client IP addresses are never logged.
- **Escaped scraped data.** Text taken from the resort pages is always HTML-escaped before it is rendered.
- **Generic error pages.** Errors do not reveal internal details or the server software.
- **No `Server` header** is sent.
- **Hardened container.** The image is distroless, runs as a non-root user, and has a read-only root filesystem.
- **Pinned deployment.** The example Compose file pins the image by version and digest, publishes the port on loopback only, and shows how to verify the build attestation with `gh attestation verify`.
- **Automated checks in CI.** The pipeline runs `govulncheck`, `gosec`, `gitleaks` and Trivy on every change.
- **Go security updates.** A weekly job (`go update`) opens a pull request when a new Go patch release is out. Dependabot covers the Go modules, the GitHub Actions and the base images.
