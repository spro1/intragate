# Contributing

Thanks for helping. Issues, fixes, docs and translations are all welcome. 한국어로 이슈나 PR을 써도 됩니다.

## Before you start

- For a bug, open an issue with the bug template.
- For a new feature or a bigger change, open an issue first so we can agree on the approach before you write code.
- For a security problem, do not open an issue. See [SECURITY.md](SECURITY.md).

## Development setup

You need Go 1.24 and Docker (or Podman) with Compose.

```sh
cd console && go vet ./... && go test ./...   # console unit tests
./test-local.sh                               # whole stack in local containers: DNS, certificates, HTTPS, CLI, console
./test-local.sh down                          # clean up
```

`test-local.sh` does not touch your PC's DNS or trust store. At the end it prints how to open the console in a browser.
CI runs the same checks plus `shellcheck` on every pull request.

## Project layout

| Path | What it is |
|---|---|
| `setup.sh` | Asks for domain and IPs, writes `out/` (deploy files, CA, PC setup scripts) |
| `app` | Deploy CLI on the server |
| `console/` | Web console (Go, one binary, `page.html` template) |
| `compose*.yml`, `Corefile` | Stack definition per TLS and DNS mode |
| `onboarding/` | One-time PC setup scripts |
| `docs/` | Guides, English and Korean (`docs/ko/`) |

## Conventions

- **Console text:** messages are written in Korean in the code and translated in `console/en.go`. When you add or change a message, add the English entry to `en.go` too.
- **Docs:** if you change behavior, update both `README.md` and `README.ko.md` (and `docs/` if it applies). If you can only write one language, say so in the PR and we will fill in the other.
- **Shell:** bash, `set -euo pipefail`, must pass `shellcheck`.
- **Commits:** short imperative subject in English, for example `Add IP allowlist to console`.
- Keep changes small and focused. One topic per pull request.
