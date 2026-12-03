# Changelog

Notable changes per release. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and versions follow [Semantic Versioning](https://semver.org/). Until 1.0, a minor version may contain breaking changes; they are listed under **Changed**.

## [Unreleased]

## [0.1.1] - 2026-12-03

### Security

- step-ca 0.28.4 → 0.30.2: fixes CVE-2026-30836 (unauthenticated certificate issuance) and CVE-2025-44005. **Upgrade if you use `TLS_MODE=step-ca`.**
- Traefik v3.6 → v3.8 (CVE-2026-88007), CoreDNS 1.12.0 → 1.15.0 (gRPC CVE-2026-33186, Go `crypto/tls` CVE-2025-68121)
- Console image: Go 1.27 and Docker 29 CLI
- Traefik, step-ca and the console are now built on the server from the official image plus current Alpine security updates (`images/`), so OS package fixes do not wait for upstream rebuilds
- whoami v1.10 → v1.12, curl 8.11.1 → 8.23.0 (test only)

To upgrade a running server: copy the new compose files, `console/` and `images/` to the server, then `sudo docker compose up -d --build`. The server needs access to the Alpine package mirror while building, as it already does for the console.

## [0.1.0] - 2026-12-03

First public release.

### Added

- Stack: CoreDNS for an internal domain, step-ca as a private ACME CA (name-constrained to your domain), Traefik as the HTTPS edge with a certificate per app
- Pluggable modes: existing DNS instead of CoreDNS; an existing ACME server or your own wildcard certificate instead of step-ca
- `setup.sh`: asks for domain and IPs, creates the CA, deploy files and PC setup scripts
- PC onboarding in one command for macOS, Linux and Windows (DNS and root CA trust, with uninstall)
- Root CA injected into app containers automatically (Node, Python, curl, Java)
- `app` CLI: deploy an image, Git repository, source archive or an existing `IP:PORT`; replace, restart, logs, access log, stats, remove
- Web console: deploy and edit, restart, logs, per-app monitoring (requests, error rate, response time, CPU, memory, restarts, certificate expiry, recent requests), IP allowlist, admin and developer roles, English and Korean
- Public app list page with onboarding links
- Contributing guide, security policy, issue and PR templates, CI (unit tests, shellcheck, full-stack test)

### Changed

- Renamed internal names from `private-apps` to `intragate`: Docker network, console image, `intragate.target` label, CA mount path `/etc/intragate` in apps, PC setup file names. Deployments made before this release must redeploy their apps and rerun PC onboarding. The Linux uninstall removes files under both names.

[Unreleased]: https://github.com/spro1/intragate/compare/v0.1.1...HEAD
[0.1.1]: https://github.com/spro1/intragate/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/spro1/intragate/releases/tag/v0.1.0
