# intragate

English | [한국어](README.ko.md)

**A self-hosted app gateway for private networks.** One server gives every internal app its own `https://<name>.<domain>` address, using a DNS zone and a private CA that you run yourself. No public domain and no public certificate are needed.

It is built for intranets and closed networks, where tools that assume a public domain and Let's Encrypt do not fit. Once installed it needs no internet access. Installing it pulls a few container images and builds the console, so on an air-gapped network the server needs a registry mirror for those.

- **Developers** deploy from a web console or with one command. Give it an image, a Git repository, a source archive, or the `IP:PORT` of a service that is already running, and the address and certificate are set up automatically.
- **Users** run one command once on their PC. After that every app address opens without a certificate warning.
- **Operators** run one script that creates the domain settings, the CA, the deploy files and the PC setup scripts.

> The web console is available in English and Korean (it follows the browser language and has a switch). Messages printed by the scripts (`setup.sh`, `app`, onboarding) are still in Korean; the commands and options in this document are language-neutral.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/architecture-dark.png">
  <img src="docs/architecture.png" alt="Architecture: a user PC asks CoreDNS for a name and connects to Traefik over HTTPS. Traefik gets a certificate per app from step-ca and routes by hostname to container apps, which can also forward to services on other VMs by IP and port. Developers deploy and manage through the web console. Kubernetes is planned." width="100%">
</picture>

1. A PC asks for `<name>.<domain>` and CoreDNS answers with the edge IP.
2. The PC connects to Traefik over HTTPS. Traefik answers with a per-app certificate issued by step-ca and routes by hostname.
3. The app is a container on this server, or a small container that forwards to a service on another server or VM.
4. Developers deploy through the web console or the `app` command. Traefik reads the container labels, so the address works right away.

Blue lines are the request path, grey lines are internal connections, dashed lines are deployment and planned items.

<sub>Diagram drawn with [stack-diagram](https://github.com/caru-ini/stack-diagram). Logos are trademarks of their owners (sources: svgl, gilbarbara/logos, CNCF Artwork, Lucide, smallstep).</sub>

| Component | Role |
|---|---|
| CoreDNS | Answers every `*.<domain>` name with the edge IP. Adding an app needs no DNS change |
| step-ca | Private CA constrained to your domain. Issues and renews per-app certificates over ACME |
| Traefik | Routes by hostname and terminates HTTPS |
| Web console | Deploy, edit, logs, monitoring, accounts. `https://console.<domain>` |
| `app` command | CLI that does the same as the console. Used over ssh and by coding agents |

DNS and certificates are pluggable. You can use an existing DNS server, an existing ACME server, or your own wildcard certificate instead.

## How it differs from a self-hosted PaaS

Tools such as Coolify, Dokploy and Dokku are stronger at deployment itself (multiple servers, rollbacks, databases). They expect you to bring a domain and certificates. This project covers the part they leave to you on a private network:

- an internal wildcard DNS zone,
- a private CA with automatic per-app certificates,
- trust and DNS setup on user PCs and inside app containers,
- addresses and HTTPS for services that already run elsewhere (`IP:PORT`).

Deployment here is deliberately small: one server, Docker Compose, no dependencies beyond Docker.

## Quick start

```sh
./setup.sh                                    # 1. enter domain and IPs, creates out/ (operator PC)
scp -r out/deploy <server>:/opt/deploy         # 2. copy to the server
ssh <server> 'cd /opt/deploy && sudo chown -R 1000:1000 step && sudo docker compose up -d --build'
curl -fsS http://<server IP>/onboard/macos | sudo bash   # 3. once on each PC
```

Then open `https://console.<domain>` and deploy an app. You need `openssl` on the operator PC and Docker (with Compose) on the server. The server must be able to pull the images listed in the compose files (CoreDNS, Traefik, step-ca, whoami, and the Go and Docker CLI images used to build the console).

## Contents

0. [Try it locally first](#0-try-it-locally-first)
1. [Configure and generate](#1-configure-and-generate-operator-pc-once)
2. [Deploy the stack](#2-deploy-the-stack)
3. [Deploy apps](#3-deploy-apps): [web console](#web-console), [command line](#command-line), [coding agents](#coding-agents), [plain compose](#plain-compose)
4. [PC onboarding](#4-pc-onboarding)
5. [Roadmap](#5-roadmap)
6. [Security notes](#security-notes)

## 0. Try it locally first

```sh
./test-local.sh                     # run and verify with the private CA mode
TLS_MODE=wildcard ./test-local.sh   # verify with the wildcard certificate mode
./test-local.sh down                # clean up
```

This starts the whole stack on Docker or Podman and checks the points below. It opens no host ports and does not touch your PC's DNS or trust store.

- A container acting as a PC uses only our DNS, trusts only the root CA, and reaches `https://whoami.<domain>`.
- A container acting as an app calls another app over HTTPS using only the `app.yml` settings.
- The `app` command deploys apps, rejects duplicate names, records access logs and enforces the IP allowlist.
- The web console: public app list, onboarding script download, three deploy methods, editing, monitoring and permission separation.

At the end it prints how to open the console in your browser.

## 1. Configure and generate (operator PC, once)

```sh
./setup.sh
```

It asks for the domain first (default `apps.custom.internal`), then the modes and IPs, and writes the result to `out/`. It needs only `openssl`.

| Choice | Value | Behaviour |
|---|---|---|
| DNS mode | `builtin` (default) | Runs CoreDNS and answers the wildcard zone |
| | `external` | Assumes the wildcard record already exists and runs no DNS |
| Certificate mode | `step-ca` (default) | Creates a root and intermediate CA constrained to the domain and runs an internal ACME server |
| | `acme` | Uses an existing ACME server (private or public) by URL |
| | `wildcard` | Uses a wildcard certificate and key that you already have |

With `acme` or `wildcard`, if the certificate comes from a private CA, also provide that root CA certificate. Leave it empty for a public CA.

| Folder | Contents | Goes to |
|---|---|---|
| `out/deploy/` | `.env`, compose files, `app.yml`, `app`, console source, CA and certificates, onboarding scripts | the server |
| `out/onboarding/` | Install scripts per OS | user PCs |
| `out/offline/` | Root key (`step-ca` mode only) | an encrypted USB drive, then delete |

In `step-ca` mode the domain is written into the root CA. To change it, delete `out/`, run the script again and onboard every PC again.

For automation, pass the values as environment variables and nothing is asked. The variables are listed at the top of `setup.sh`.

## 2. Deploy the stack

Copy `out/deploy/` to the server (the examples use `/opt/deploy`). Open ports 80/443 (edge) in the firewall, plus 53 (built-in DNS mode) and 9000 (`step-ca` mode). `COMPOSE_FILE` and `COMPOSE_PROFILES` in `.env` decide which services run, so the command is the same for every mode.

```sh
# VM1
sudo chown -R 1000:1000 step     # step-ca mode only: the container's user
docker compose up -d --build     # always run from this folder (the console uses the current path)

# VM2: second DNS for redundancy
DNS_BIND=<DNS2 IP> docker compose up -d coredns
```

Check:

```sh
dig @<DNS1> foo.<domain> +short                         # must print the edge IP
curl --cacert ca/root_ca.crt https://whoami.<domain> --resolve whoami.<domain>:443:<edge IP>
```

If a public ACME server needs a contact address, add `ACME_EMAIL=` to `.env`.

To remove everything, remove the apps first and then the stack. The same commands are shown to admins in the console. On PCs, use the uninstall command in section 4.

```sh
for a in apps/*/; do sudo ./app remove "$(basename "$a")"; done
sudo docker compose down -v
```

## 3. Deploy apps

### Web console

`https://console.<domain>` comes up with the stack. The initial admin password is printed to the console log once, on first start. Change it under the account page after logging in.

```sh
docker compose logs console | grep admin    # the log line is in Korean: the username is admin, the last hex string is the password
```

| Who | Can do |
|---|---|
| Anyone, not logged in | See the list of app names and addresses. Sharing `https://console.<domain>` is enough |
| Admin | Add and delete users, reset passwords, edit, restart, remove and read logs of every app (including apps deployed from the command line) |
| Developer | Deploy apps; edit, restart, remove and read logs of their own apps; change their own password. Other people's apps are listed only |

| Page | Contents |
|---|---|
| Apps | Address and status of each app, search, open, logs, edit, restart, remove. If the container is up but the service does not answer (502, 504) it is marked as not responding |
| New app | Pick an address and a source. Names already in use are flagged while typing, and build output is shown during the deploy |
| Edit | The deploy form filled with the last values. Change values to replace the app, or deploy unchanged to rebuild from the latest source. Tokens in Git URLs and uploaded archives are not stored and must be given again |
| Monitoring | Server disk, memory and load. Per app: requests per minute (last hour), total requests and errors, error rate over the last 5 minutes, average response time, bytes sent, CPU, memory, restart count and days left on the certificate. Risky values are shown in red. Refreshes every 10 seconds |
| App detail | One-hour trends for requests, errors, response time, CPU and memory; requests per status code; recent logs. App managers also see recent requests (client IP, path, status, duration) and the busiest client IPs. Access logs are read from the proxy log, which is capped at 20 MB |
| Users (admin) | Add and delete accounts, reset passwords |
| Account | Change password |

A deploy needs a name and one of four sources.

| Source | Input | Behaviour |
|---|---|---|
| Running service | `IP:PORT` or `localhost:PORT` | Adds an address and HTTPS to a service that is already running. Use the IP for another server and `localhost` for this server. The service must speak HTTP and listen on all addresses (`0.0.0.0`), not only `127.0.0.1` |
| Git repository | http(s) URL and branch | The server clones and builds it. A Dockerfile must be at the top level |
| Container image | Image name | The server pulls and runs it |
| Archive | zip, tar, tar.gz | The server builds it. A Dockerfile must be at the top level |

The address becomes `https://<name>.<domain>`. A name in use is rejected; reusing the name of your own app replaces it. The optional access restriction field takes IP ranges, and clients outside them get 403.

The console controls Docker on the server, so a console account is close to server admin rights. Accounts and app owners are stored in `console-data/users.json`. Delete that file and restart the console to get a fresh admin account.

Monitoring history is kept in memory and is lost when the console restarts. Traffic numbers come from the proxy and start from zero when the proxy restarts.

### Command line

The `app` command on the server does the same. From a developer PC, call it over ssh. Apps deployed this way have no owner in the console and only admins can manage them there.

```sh
ssh <server> /opt/deploy/app list                                  # apps and addresses
ssh <server> /opt/deploy/app deploy myapp registry/myapp:1.0       # deploy an image
git archive HEAD | ssh <server> /opt/deploy/app deploy myapp -     # send source (with Dockerfile), build on the server
ssh <server> /opt/deploy/app deploy legacy 10.0.0.21:8080          # add an address to a running service
ssh <server> /opt/deploy/app deploy myapp registry/myapp:1.1 --replace
ssh <server> /opt/deploy/app logs myapp
ssh <server> /opt/deploy/app access myapp                          # recent requests with client IPs
ssh <server> /opt/deploy/app restart myapp
ssh <server> /opt/deploy/app stats                                 # CPU and memory per app
ssh <server> /opt/deploy/app remove myapp
```

| Option | Meaning |
|---|---|
| `--port <n>` | Port the app listens on. Not needed if the image exposes exactly one port |
| `-e KEY=value` | Environment variable. Repeatable |
| `--allow <ranges>` | Allow only these IPs or CIDR ranges, comma separated (for example `10.0.0.0/8,192.168.1.7`). Everyone else gets 403 |
| `--replace` | Replace your existing app of the same name with a new version |

An app that exits right after start has its logs printed and its name released.

### Coding agents

Put the following in the agent instruction file of an app repository (`AGENTS.md` or similar) and the agent can go from checking names to deploying. Replace `<server>` with the real ssh address.

```markdown
## Internal deployment
- Deploy command: `ssh <server> /opt/deploy/app` (run `help` for usage)
- Before deploying, run `app list` and pick a name that is not taken.
- New app: `git archive HEAD | ssh <server> /opt/deploy/app deploy <name> - --port <app port>`
- Add `--replace` only for a new version of an app I deployed. Never use it on someone else's app name.
- A Dockerfile must exist at the top of the repository. Create one first if it is missing.
- On success, tell the user the printed `https://<name>.<domain>` address. On failure, read the printed logs and fix the cause.
- Run `app remove` only when the user asks for it.
```

### Plain compose

This is the same shape that `app` generates. `ca`, `whoami` and `console` are reserved names.

```yaml
services:
  myapp:
    extends:
      file: /opt/deploy/app.yml
      service: app
    image: myapp:latest
    labels:
      - traefik.enable=true
      - traefik.http.routers.myapp.rule=Host(`myapp.<domain>`)

networks:
  default:
    name: private-apps
    external: true
```

What `app.yml` adds:

- **DNS**: the container can resolve the addresses of other apps.
- **Trust** (private CA only): mounts a bundle of the public roots plus the private root and sets the variable each runtime reads.

| Runtime | Variable |
|---|---|
| Node | `NODE_EXTRA_CA_CERTS` |
| Python, curl, OpenSSL based | `SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`, `CURL_CA_BUNDLE` |
| Java | `JAVA_TOOL_OPTIONS` (sets the truststore; prints one "Picked up JAVA_TOOL_OPTIONS" line at start) |

The `ca-bundle` service builds the bundle in `ca/` during `docker compose up`. Run `docker compose up ca-bundle` again to refresh the public roots.

## 4. PC onboarding

Once the server is up, a PC needs one command. The same commands are shown in the console.

| OS | Run |
|---|---|
| macOS | `curl -fsS http://<edge IP>/onboard/macos \| sudo bash` |
| Linux (systemd-resolved) | `curl -fsS http://<edge IP>/onboard/linux \| sudo bash` |
| Windows | In an admin PowerShell: `irm http://<edge IP>/onboard/windows \| iex` |

To undo, append `-s uninstall` to the same command (on Windows, prefix it with `$Uninstall = $true;`). With a downloaded file it is `bash install-macos.sh uninstall`. This removes only the DNS setting and the root certificate that the script added.

This path delivers the root CA over unencrypted HTTP. If you cannot trust the internal network, hand out the files in `out/onboarding/` through a channel you already trust, such as an internal Git server.

The script registers a resolver for the domain (built-in DNS mode), installs the root CA and sets the Firefox policy (private CA), then verifies by calling `https://whoami.<domain>`. With external DNS and a public certificate no onboarding is needed and the folder is not created.

| OS | Run |
|---|---|
| macOS | `bash install-macos.sh` |
| Linux (systemd-resolved) | `bash install-linux.sh` |
| Windows | In an admin PowerShell: `powershell -ExecutionPolicy Bypass -File install-windows.ps1` |

## 5. Roadmap

The goal: wherever an app runs, it gets its address and HTTPS from the same DNS, the same CA and the same console.

| Target | Status | How |
|---|---|---|
| Containers | Available | Run on this server from an image, a Git repository or an archive |
| VMs | Available | Connect a service running on a VM or another server by `IP:PORT`. HTTP services only |
| Kubernetes | Planned | In the steps below |

Kubernetes steps:

1. Point the wildcard zone at the cluster's Ingress IP and let cert-manager get certificates from the same step-ca. DNS, CA and PC onboarding stay unchanged.
2. Build a Kubernetes deploy tool that accepts the same commands as `app` (`list`, `deploy`, `logs`, `restart`, `stats`, `remove`). The console only calls these commands, so it works as is. Image deploys and service connections come first.
3. Add in-cluster builds and an image registry for Git and archive deploys.
4. Let the console choose a target (this server or the cluster) per app.

Also planned: monitoring alerts (chat webhooks), HTTPS services on VMs, a deny list for specific IPs, English messages for the scripts.

## Security notes

- **A console account is close to server admin.** The console controls Docker on the server through the Docker socket. Give accounts only to people you would let deploy on that server.
- **The app list is public on the network.** Anyone who can reach `https://console.<domain>` sees app names and addresses without logging in.
- **Onboarding over HTTP is unauthenticated.** `http://<edge IP>/onboard/<os>` delivers the root CA without encryption. On a network you do not trust, hand out the files in `out/onboarding/` yourself.
- **Keep the root key offline.** In `step-ca` mode, move `out/offline/` to encrypted storage and delete it from the operator PC. The root CA is name-constrained to your domain, so it cannot issue certificates for other names.
- **Access logs contain client IPs.** They are kept in the proxy's container log (capped at 20 MB) and shown only to people who can manage the app.
- **The IP allowlist depends on the proxy seeing real client IPs.** Check the recent requests of an app first. If every request shows the same Docker-internal address, do not rely on the allowlist.

## License

[MIT](LICENSE)
