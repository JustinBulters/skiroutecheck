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
- **Escaped scraped data.** Text taken from the resort pages is always HTML-escaped before it is rendered.
- **Generic error pages.** Errors do not reveal internal details or the server software.
- **No `Server` header** is sent.
- **Hardened container.** The image is distroless, runs as a non-root user, and has a read-only root filesystem.
- **Automated checks in CI.** The pipeline runs `govulncheck`, `gosec`, `gitleaks` and Trivy on every change.
