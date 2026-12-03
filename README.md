<div align="center">

# intragate

**A self-hosted app gateway for private networks.**<br>
Internal DNS, a private CA and automatic HTTPS for every app, on one server.

[![CI](https://github.com/spro1/intragate/actions/workflows/ci.yml/badge.svg)](https://github.com/spro1/intragate/actions/workflows/ci.yml)
![License: MIT](https://img.shields.io/badge/license-MIT-blue)
![Runs on Docker Compose](https://img.shields.io/badge/runs%20on-Docker%20Compose-2496ED)
![Console: English and Korean](https://img.shields.io/badge/console-English%20%7C%20한국어-6f42c1)

English · [한국어](README.ko.md) · [Website](https://spro1.github.io/intragate/)

[Quick start](#quick-start) · [How it works](#how-it-works) · [Documentation](#documentation) · [Roadmap](#roadmap)

</div>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/architecture-dark.png">
  <img src="docs/architecture.png" alt="Architecture: a user PC asks CoreDNS for a name and connects to Traefik over HTTPS. Traefik gets a certificate per app from step-ca and routes by hostname to container apps, which can also forward to services on other VMs by IP and port. Developers deploy and manage through the web console. Kubernetes is planned." width="100%">
</picture>

## Why

On an intranet or a closed network you have no public domain and cannot use Let's Encrypt. Apps end up on `http://10.0.0.21:8080`, and browsers warn about every self-signed certificate.

intragate gives each app an address like `https://wiki.apps.example.internal` with a certificate that browsers trust, using a DNS zone and a certificate authority that you run yourself. Once installed, it needs no internet access.

## Features

**For developers**

- Deploy from a web console or one command: a container image, a Git repository, a source archive, or the `IP:PORT` of a service that is already running
- The address and certificate are ready as soon as the deploy finishes
- Edit and redeploy, restart, read logs, restrict access by IP range

**For users**

- One command, run once per PC, sets up DNS and trust on macOS, Linux and Windows
- A public page lists every app and its address

**For operators**

- One script creates the CA, the deploy files and the PC setup scripts
- Monitoring per app: requests, error rate, response time, CPU, memory, restarts, certificate expiry, recent requests with client IPs
- Pluggable parts: use your existing DNS, an existing ACME server or your own wildcard certificate instead
- Accounts with admin and developer roles; console in English and Korean

<p align="center">
  <img src="docs/console-home.png" alt="The console's public app list: each app's address and whether it is running or not responding, with a guide for setting up a new PC" width="100%">
  <img src="docs/console.png" alt="The console's detail page for one app: current requests per minute, error rate, response time, CPU, memory and certificate expiry, with one-hour trend graphs" width="100%">
</p>

## Quick start

```sh
./setup.sh                                    # 1. enter domain and IPs, creates out/ (operator PC)
scp -r out/deploy <server>:/opt/deploy         # 2. copy to the server
ssh <server> 'cd /opt/deploy && sudo chown -R 1000:1000 step && sudo docker compose up -d --build'
curl -fsS http://<server IP>/onboard/macos | sudo bash   # 3. once on each PC
```

Then open `https://console.<domain>` and deploy an app.

**Requirements:** `openssl` on the operator PC; Docker with Compose on the server. The server must be able to pull the images in the compose files when installing, so an air-gapped network needs a registry mirror.

Want to try it without a server? `./test-local.sh` runs the whole stack in local containers and checks it end to end. See [Setup](docs/setup.md).

> Messages printed by the scripts (`setup.sh`, `app`, onboarding) are still in Korean. The commands and options are language-neutral, and the console is fully translated.

## How it works

1. A PC asks for `<name>.<domain>` and CoreDNS answers with the edge IP.
2. The PC connects to Traefik over HTTPS. Traefik answers with a per-app certificate from step-ca and routes by hostname.
3. The app is a container on this server, or a small container that forwards to a service on another server or VM.
4. Developers deploy through the web console or the `app` command. Traefik reads the container labels, so the address works right away.

| Component | Role |
|---|---|
| [CoreDNS](https://coredns.io) | Answers every `*.<domain>` name with the edge IP. Adding an app needs no DNS change |
| [step-ca](https://smallstep.com/docs/step-ca/) | Private CA constrained to your domain. Issues and renews per-app certificates over ACME |
| [Traefik](https://traefik.io/traefik/) | Routes by hostname and terminates HTTPS |
| Web console | Deploy, edit, logs, monitoring, accounts. A single Go binary with no dependencies |
| `app` command | CLI that does the same as the console. Used over ssh and by coding agents |

## How it compares

Self-hosted PaaS tools such as Coolify, Dokploy and Dokku are stronger at deployment itself. They expect you to bring a domain and certificates. intragate covers the part they leave to you on a private network, and keeps deployment deliberately small.

| | intragate | Typical self-hosted PaaS |
|---|---|---|
| Internal wildcard DNS zone | Built in | Bring your own |
| Private CA with automatic per-app certificates | Built in | Upload certificates by hand |
| DNS and trust setup on user PCs | One command per PC | Not covered |
| Address and HTTPS for a service running elsewhere | `IP:PORT` | Varies |
| Multiple servers, rollbacks, managed databases | No | Yes |

## Documentation

| Guide | Contents |
|---|---|
| [Setup](docs/setup.md) | Local trial, configuration choices (DNS and certificate modes), deploying the stack, removal |
| [Deploying apps](docs/apps.md) | Web console, `app` command and options, coding agents, plain compose |
| [PC onboarding](docs/onboarding.md) | Install and uninstall commands per OS |

## Roadmap

| Target | Status | How |
|---|---|---|
| Containers | Available | Run on this server from an image, a Git repository or an archive |
| VMs | Available | Connect a service on a VM or another server by `IP:PORT` (HTTP services) |
| Kubernetes | Planned | Same DNS, CA and console; cert-manager gets certificates from the same step-ca |

<details>
<summary>Kubernetes steps and other planned items</summary>

1. Point the wildcard zone at the cluster's Ingress IP and let cert-manager get certificates from the same step-ca. DNS, CA and PC onboarding stay unchanged.
2. Build a Kubernetes deploy tool that accepts the same commands as `app` (`list`, `deploy`, `logs`, `restart`, `stats`, `remove`). The console only calls these commands, so it works as is.
3. Add in-cluster builds and an image registry for Git and archive deploys.
4. Let the console choose a target (this server or the cluster) per app.

Also planned: monitoring alerts (chat webhooks), HTTPS services on VMs, a deny list for specific IPs, English messages for the scripts.

</details>

## Security notes

- **A console account is close to server admin.** The console controls Docker on the server through the Docker socket. Give accounts only to people you would let deploy on that server.
- **The app list is public on the network.** Anyone who can reach `https://console.<domain>` sees app names and addresses without logging in.
- **Onboarding over HTTP is unauthenticated.** `http://<edge IP>/onboard/<os>` delivers the root CA without encryption. On a network you do not trust, hand out the files in `out/onboarding/` yourself.
- **Keep the root key offline.** In `step-ca` mode, move `out/offline/` to encrypted storage and delete it from the operator PC. The root CA is name-constrained to your domain, so it cannot issue certificates for other names.
- **Access logs contain client IPs.** They are kept in the proxy's container log (capped at 20 MB) and shown only to people who can manage the app.
- **The IP allowlist depends on the proxy seeing real client IPs.** Check an app's recent requests first. If every request shows the same Docker-internal address, do not rely on the allowlist.

## Contributing

Issues and pull requests are welcome. See [CONTRIBUTING.md](CONTRIBUTING.md). Report security problems privately as described in [SECURITY.md](SECURITY.md).

## License

[MIT](LICENSE). The stack runs third-party software under its own licenses: CoreDNS, step-ca, whoami and Docker (Apache-2.0), Traefik (MIT). The `ghcr.io/spro1/intragate-step-ca` image redistributes step-ca with its dependencies; their license texts are in the image under `/usr/share/licenses/step-ca`.

<sub>Diagram drawn with [stack-diagram](https://github.com/caru-ini/stack-diagram). Logos are trademarks of their owners (sources: svgl, gilbarbara/logos, CNCF Artwork, Lucide, smallstep).</sub>
