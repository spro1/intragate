# Changelog

Notable changes per release. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and versions follow [Semantic Versioning](https://semver.org/). Until 1.0, a minor version may contain breaking changes; they are listed under **Changed**.

## [Unreleased]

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

[Unreleased]: https://github.com/spro1/intragate/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/spro1/intragate/releases/tag/v0.1.0
