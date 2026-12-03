# Setup

[← README](../README.md) · [Setup](setup.md) · [Deploying apps](apps.md) · [PC onboarding](onboarding.md) · [한국어](ko/setup.md)

## Try it locally first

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

## Configure and generate (operator PC, once)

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

## Deploy the stack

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

To remove everything, remove the apps first and then the stack. The same commands are shown to admins in the console. On PCs, use the uninstall command in [PC onboarding](onboarding.md).

```sh
for a in apps/*/; do sudo ./app remove "$(basename "$a")"; done
sudo docker compose down -v
```
