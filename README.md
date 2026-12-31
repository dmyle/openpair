# OpenPair

Securely pair [OpenCode Mobile](https://opencode.ai/mobile) with your desktop OpenCode instance over Tailscale or your local network.

Linux only.

## Why OpenPair?

OpenCode Mobile needs a server to connect to. OpenCode's native remote pairing is designed for access from anywhere, which means exposing your server to the internet. LAN access is optional; install Caddy only if you want it.

`openpair` takes a different approach: keep OpenCode private and expose it only to devices you trust.

- **Tailscale:** Access OpenCode through your private tailnet.
- **LAN:** Access OpenCode over your local network with HTTPS.

No public endpoints. No Tailscale Funnel.

OpenCode listens exclusively on `127.0.0.1`. Caddy handles LAN HTTPS, while Tailscale Serve provides private remote access.

## Demo

![openpair terminal walkthrough](docs/screenshots/demo.gif)

## Installation

### Requirements

Before installing `openpair`, make sure you have:

| Dependency | Purpose |
|---|---|
| [Go 1.24+](https://go.dev/doc/install) | Install or build openpair |
| [OpenCode](https://opencode.ai/) | Desktop coding agent |
| [Caddy](https://caddyserver.com/docs/install) | Local HTTPS for LAN access (optional) |
| [Tailscale](https://tailscale.com/download) | Private network access |

All required dependencies must be available in your `PATH`.

### 1. Install openpair

**Using Go:**

```sh
go install github.com/dmyle/openpair/cmd/openpair@latest
```

**Or build from source:**

```sh
git clone https://github.com/dmyle/openpair.git
cd openpair
make build
```

The binary will be available at `./bin/openpair`.

### 2. Configure Tailscale

Install Tailscale on your desktop and phone, then sign in to the same tailnet

**Desktop (Linux):**

```sh
curl -fsSL https://tailscale.com/install.sh | sh
sudo tailscale up
sudo tailscale set --operator=$USER
```

**Phone:**

1. Install Tailscale from the App Store.
2. Sign in using the same account.
3. Enable the Tailscale VPN.

**Verify the connection:**

```sh
tailscale status
```

### 3. Verify the installation

Check that all required commands are available in your `PATH`:

```sh
command -v opencode tailscale openpair
```

After setup, `openpair doctor` re-checks every prerequisite (binaries, OpenCode bind, Tailscale connection/Serve/operator, and Caddy + LAN IP when LAN is enabled) without changing anything. Caddy is reported as optional unless LAN is enabled.

`openpair version` reports the release tag, or `dev-YYYY-MM:<commit>` for the commit the binary was built from (`-dirty` when built with uncommitted changes).

### 4. Configure OpenPair

This configures OpenCode and Tailscale. Add `--lan` if you also want LAN access (requires Caddy).

```sh
openpair setup
```

## Quick start

```sh
openpair up
openpair pair
```

Scan the QR code using OpenCode Mobile.

## LAN connection

OpenPair also supports direct connections over your local network, alongside or instead of Tailscale.

Your phone and desktop must be on the same local network, with device-to-device communication enabled.

**1. Install Caddy:**

Caddy serves HTTPS on your local network. Follow the official [Caddy installation guide](https://caddyserver.com/docs/install) for your Linux distribution, then verify:

```sh
caddy version
```

**2. Enable LAN support:**

```sh
openpair setup --lan
```

This configures Caddy and saves your LAN address. Disable it later with `openpair setup --lan=false`.

**3. Install the local certificate on your phone:**

```sh
openpair cert
```

This starts a temporary certificate download page and displays the CA's SHA-256 fingerprint.

Compare the fingerprint before installing and trusting the certificate on your phone.

**4. Generate a LAN pairing QR:**

```sh
openpair pair --target lan
```

Scan the QR using OpenCode Mobile. The default `openpair pair` also uses the Tailscale address.

**Note:** Some Android apps reject user-installed certificate authorities. If LAN pairing doesn't work, use Tailscale instead.

## Command reference

| Command | Description |
|---|---|
| `setup` | Configure OpenCode and Tailscale (add `--lan` for Caddy/LAN) |
| `doctor` | Check prerequisites without changing anything |
| `up` | Start the background services |
| `pair` | Generate a pairing QR code |
| `status` | Show service status and uptime |
| `down` | Stop all managed services |
| `cleanup` | Stop services and remove generated files |
| `cert` | Serve, export, or rotate the LAN certificate |
| `version` | Print the version |


## Troubleshooting

| Problem | Solution |
|---|---|
| Tailscale Serve is not enabled | Open the setup link printed by `openpair` and enable Serve. |
| Serve permission denied | Run `sudo tailscale set --operator=$USER` once. |
| Phone cannot connect over LAN | Check that both devices are on the same Wi-Fi and client isolation is disabled. |
| LAN IP changed | Run `openpair up` again, then generate a new pairing QR. |
| Existing Tailscale Serve configuration | Check `tailscale serve status` and resolve conflicting configuration. |
| LAN pairing says not enabled | Run `openpair setup --lan` (requires Caddy). |
| CA rotation refused | Check for another running Caddy instance before retrying. |

Logs are available at:

```sh
~/.config/openpair/openpair.log
```

## Security

- OpenCode listens only on `127.0.0.1`.
- Caddy and the certificate server bind only to your LAN IP (when LAN is enabled).
- Tailscale access is restricted to your tailnet. Funnel is never used.
- The certificate download server uses HTTP. Always verify the CA fingerprint before installing it.
- `openpair` does not store or print your OpenCode password. It is briefly visible in the process list during setup.
- `openpair down` does not modify Tailscale Serve configurations it didn't create.

## Development

See [CONTRIBUTING.md](CONTRIBUTING.md) for architecture, project structure, and testing instructions.

## License

[MIT](LICENSE)
