# Deploying apps

[← README](../README.md) · [Setup](setup.md) · [Deploying apps](apps.md) · [PC onboarding](onboarding.md) · [한국어](ko/apps.md)

## Web console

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

## Command line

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

## Coding agents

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

## Plain compose

This is the same shape that `app` generates. `ca`, `whoami`, `console` and `onboard` are reserved names.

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
    name: intragate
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
