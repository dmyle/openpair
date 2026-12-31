# openpair

**Securely pair [OpenCode Mobile](https://opencode.ai/mobile) with your desktop OpenCode instance over Tailscale or your local network.**

Linux only.

## Why openpair?

OpenCode Mobile needs a server to connect to. OpenCode's native remote pairing is designed for access from anywhere, which means exposing your server to the internet.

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
| [Caddy](https://caddyserver.com/docs/install) | Local HTTPS for LAN access |
| [Tailscale](https://tailscale.com/download) | Private network access |

All dependencies must be available in your `PATH`.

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

### 2. Install Caddy

Caddy serves HTTPS on your local network. Follow the official [Caddy installation guide](https://caddyserver.com/docs/install) for your Linux distribution.

**Verify:**

```sh
caddy version
```

### 3. Configure Tailscale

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

### 4. Verify the installation

Check that all required commands are available in your `PATH`:

```sh
command -v opencode caddy tailscale openpair
caddy version
```

### 5. Configure OpenPair

This configures OpenCode, Caddy, and Tailscale as needed for your selected connection method.

```sh
openpair setup
```

## Quick start

```sh
openpair up
openpair pair
```

Scan the QR code using OpenCode Mobile.

## LAN connection (without Tailscale)

OpenPair also supports direct connections over your local network without Tailscale.

Your phone and desktop must be on the same local network, with device-to-device communication enabled.

**1. Install the local certificate on your phone:**

```sh
openpair cert
```

This starts a temporary certificate download page and displays the CA's SHA-256 fingerprint.

Compare the fingerprint before installing and trusting the certificate on your phone.

**2. Generate a LAN pairing QR:**

```sh
openpair pair --target lan
```

Scan the QR using OpenCode Mobile.

**Note:** Some Android apps reject user-installed certificate authorities. If LAN pairing doesn't work, use Tailscale instead.

## Command reference

| Command | Description |
|---|---|
| `setup` | Configure OpenCode, Caddy, and Tailscale |
| `up` | Start the background services |
| `pair` | Generate a pairing QR code |
| `status` | Show service status and uptime |
| `down` | Stop all managed services |
| `cleanup` | Stop services and remove generated files |
| `cert` | Serve, export, or rotate the LAN certificate |


## Troubleshooting

| Problem | Solution |
|---|---|
| Tailscale Serve is not enabled | Open the setup link printed by `openpair` and enable Serve. |
| Serve permission denied | Run `sudo tailscale set --operator=$USER` once. |
| Phone cannot connect over LAN | Check that both devices are on the same Wi-Fi and client isolation is disabled. |
| LAN IP changed | Run `openpair up` again, then generate a new pairing QR. |
| Existing Tailscale Serve configuration | Check `tailscale serve status` and resolve conflicting configuration. |
| CA rotation refused | Check for another running Caddy instance before retrying. |

Logs are available at:

```sh
~/.config/openpair/openpair.log
```

## Security

- OpenCode listens only on `127.0.0.1`.
- Caddy and the certificate server bind only to your LAN IP.
- Tailscale access is restricted to your tailnet. Funnel is never used.
- The certificate download server uses HTTP. Always verify the CA fingerprint before installing it.
- `openpair` does not store or print your OpenCode password. It is briefly visible in the process list during setup.
- `openpair down` does not modify Tailscale Serve configurations it didn't create.

## Development

See [CONTRIBUTING.md](CONTRIBUTING.md) for architecture, project structure, and testing instructions.

## License

[MIT](LICENSE)
