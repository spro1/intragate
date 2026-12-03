# PC onboarding

[← README](../README.md) · [Setup](setup.md) · [Deploying apps](apps.md) · [PC onboarding](onboarding.md) · [한국어](ko/onboarding.md)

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
