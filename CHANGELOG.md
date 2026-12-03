# Changelog

Notable changes per release. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and versions follow [Semantic Versioning](https://semver.org/). Until 1.0, a minor version may contain breaking changes; they are listed under **Changed**.

## [Unreleased]

## [0.1.2] - 2026-12-03

### Security

- step-ca and the `step` CLI are now rebuilt from source (`images/step-ca`) with Go 1.27 and patched libraries (`x/crypto`, `x/net`, gRPC, go-jose, pgx, compress) and published as `ghcr.io/spro1/intragate-step-ca`. Known HIGH and CRITICAL findings drop from 212 in the official 0.30.2 image to 1, which has no fix released yet (go-jose v3, CVE-2026-116587). CI rebuilds the image weekly to pick up Go and Alpine fixes.
- The image includes the license texts of every bundled Go module and a NOTICE with source locations (`/usr/share/licenses/step-ca`), as Apache-2.0 and MPL-2.0 require for redistribution.
- The image behaves like the official one: same entrypoint (including `DOCKER_STEPCA_INIT_*` auto-init), healthcheck, `/home/step` volume and low-port capability. Only the KMS plugin (cloud KMS and HSM keys) is left out.

### Fixed

- The step-ca healthcheck failed in this setup because `config/defaults.json` was missing. `setup.sh` now writes it, and the container resolves `ca.<domain>` to itself. Existing installs: rerun `setup.sh`, or create the file by hand as `setup.sh` does.

To upgrade: copy the new `compose.step-ca.yml` to the server and run `sudo docker compose up -d`. Air-gapped installs need `ghcr.io/spro1/intragate-step-ca` in their registry mirror.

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

[Unreleased]: https://github.com/spro1/intragate/compare/v0.1.2...HEAD
[0.1.2]: https://github.com/spro1/intragate/compare/v0.1.1...v0.1.2
[0.1.1]: https://github.com/spro1/intragate/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/spro1/intragate/releases/tag/v0.1.0
