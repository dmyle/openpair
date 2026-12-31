# openpair

Use [OpenCode Mobile](https://opencode.ai/mobile) securely with your desktop OpenCode, over Tailscale or your LAN. Linux only.

## Why openpair

OpenCode Mobile needs a server to pair with. Desktop OpenCode's native remote path (`opencode pair --remote`, OpenTunnel) is designed to reach your machine from anywhere — which means exposing the server to the internet. That's the opposite of what `openpair` wants.

`openpair` keeps the desktop OpenCode service on `127.0.0.1` and exposes it only where you choose:

- **LAN** — Caddy HTTPS on your LAN IP
- **Tailscale** — tailnet-only via `tailscale serve`

No Funnel, no public internet. Secure by default:

- OpenCode listens only on `127.0.0.1`
- Caddy and the cert server bind only your LAN IP
- Tailscale access is limited to your tailnet

This is essentially automating a secure tunnel from your PC to your phone: TLS on the LAN, and `tailscale serve` for tailnet-only access.

## Install

With Go 1.24+:

```sh
go install github.com/dmyle/openpair/cmd/openpair@latest
```

Make sure `$(go env GOPATH)/bin` is in your `PATH`.

Or from source:

```sh
git clone git@github.com:dmyle/openpair.git
cd openpair
make build        # builds ./bin/openpair
```

### Requirements

- `opencode`, `caddy`, and `tailscale` (logged in) in your `PATH`
- Tailscale Serve enabled on your tailnet
- Permission to run Serve without sudo (once):
  ```sh
  sudo tailscale set --operator=$USER
  ```

## Set up Tailscale first

`openpair` does **not** install or log you into Tailscale. Do this once on both devices:

### 1. Desktop (Linux)

```sh
# install
curl -fsSL https://tailscale.com/install.sh | sh

# start and log in
sudo tailscale up

# allow openpair to run `tailscale serve` without sudo
sudo tailscale set --operator=$USER
```

### 2. Phone

- Install **Tailscale** from the App Store or Play Store
- Sign in with the **same tailnet account** as the desktop
- Turn the VPN **on**

### 3. Check both devices see each other

On the desktop:

```sh
tailscale status
```

You should see the desktop and the phone listed. `openpair pair` (Tailscale) only works when both devices are on the same tailnet.

## Quick start

```sh
bin/openpair setup   # once: configure OpenCode, Caddy, check Tailscale
bin/openpair up      # start everything in the background
bin/openpair pair    # scan the QR with OpenCode mobile
bin/openpair status  # see what's running, when it started, and how long
bin/openpair down    # stop everything
```

`up` starts Caddy and `tailscale serve` in the background (and starts the OpenCode service if it is stopped), then returns to your shell. Running `up` again says `Already running`; if the LAN IP changed or something died, it restarts. `down` stops Caddy, Tailscale serve, the OpenCode service and the certificate server.

`pair` uses Tailscale by default, so your phone needs to be on the same tailnet. Pairing QRs are one-time links that expire in 5 minutes.

Example status:

```text
✓ OpenCode     running on 127.0.0.1:4096
✓ Caddy        https://192.168.1.21:8443
✓ Tailscale    https://your-machine.your-tailnet.ts.net

Started      2026-12-31 15:04:13 PST
Running for  52m58s
```

## Demo

A safe terminal walkthrough is available as a VHS tape. It only shows help and status output; it does not run `setup`, `up`, `down`, or `cleanup`.

![openpair terminal walkthrough](docs/screenshots/demo.gif)

To regenerate it:

```sh
go install github.com/charmbracelet/vhs@latest
make build
vhs docs/demo.tape
```

The generated GIF is written to `docs/screenshots/demo.gif`.

## LAN instead of Tailscale

Your phone must be on the same Wi-Fi/LAN (and the router must allow client-to-client traffic). With `up` running:

```sh
bin/openpair cert                 # install the LAN certificate, once (5 min page)
bin/openpair pair --target lan    # show the LAN pairing QR
```

`cert` binds `<LAN IP>:8444`, prints the CA's SHA-256 fingerprint, and serves Android + iPhone install steps. Compare the fingerprint before trusting it.

Some Android apps reject user-installed CAs. If OpenCode does, use Tailscale instead.

### Rotating the CA

Replace the Caddy local CA when its key may have leaked or you want a fresh one:

```sh
bin/openpair cert --rotate            # confirm in the terminal, then re-opens the download page
bin/openpair cert --rotate --yes      # skip the prompt (required when stdin is not a terminal)
bin/openpair cert --rotate --yes --no-serve
```

Rotation briefly stops the openpair background stack (Caddy + Tailscale serve — **never the OpenCode service**), renames the old CA storage to timestamped `.pre-rotate-*` backups next to the originals, and lets Caddy create a new CA on the next `up`. Unless `--no-serve` is given, the cert download page re-opens so your phone can install the new CA — compare the new fingerprint before trusting it. If a Caddy that `openpair` did not start is running, rotation refuses rather than risk touching shared storage. Nothing is deleted: the old CA stays as a backup until you remove it yourself.

## Commands

| Command | What it does |
|---|---|
| `setup` | Configure once. `--reset-password` signs out all paired phones |
| `up` | Start everything in the background |
| `pair` | Show a pairing QR. `--target ts` (default) or `lan`; `--link` also prints the link |
| `status` | Show what's running, when it started, and how long. `--verbose` shows paths, config and raw serve status |
| `down` | Stop everything, including the OpenCode service and certificate server |
| `cleanup` | Stop everything and remove the files `openpair` created (`--all` also removes the Caddy local CA) |
| `cert` | Serve the LAN certificate for 5 minutes and print its SHA-256 fingerprint. `--rotate` replaces the local CA |

Useful flags:

```sh
bin/openpair setup [--lan-ip IP] [--port 4096] [--lan-port 8443] [--reset-password]
bin/openpair up    [--lan-ip IP]
bin/openpair pair  [--target ts|lan] [--lan-ip IP] [--link]
bin/openpair status [--verbose]
bin/openpair cert  [--listen :8444] [--timeout 5m] [--no-qr] [--lan-ip IP] [--out FILE]
                   [--rotate] [--yes] [--no-serve]
```

Run `openpair <command> --help` for details.

`status` exits non-zero if anything is down. `cert --out ./caddy-local-ca.crt` exports the CA file without starting the web server. `--rotate` is mutually exclusive with `--out`.

## Troubleshooting

| Problem | Fix |
|---|---|
| Serve is not enabled | Open the link `openpair` prints, then retry |
| Serve permission denied | Run once: `sudo tailscale set --operator=$USER` |
| Existing serve config | Check `tailscale serve status` and remove what you don't need |
| Phone can't reach the LAN address | Same Wi-Fi and same band; disable AP/client isolation on the router. Check for guest SSID isolation |
| LAN IP changed | Run `up` again (it restarts automatically), then `pair` again |
| `cert --rotate` says another Caddy may share Caddy's data | Stop the other Caddy (check `pgrep caddy`), then rerun |
| Anything else | See `~/.config/openpair/openpair.log` |

## Security

- OpenCode listens only on `127.0.0.1`.
- Caddy and the certificate server listen only on your LAN IP. The certificate server uses plain HTTP, so compare the fingerprint before trusting it.
- Tailscale access is limited to your tailnet. Funnel is never used.
- `openpair` doesn't store or print the OpenCode password. It is briefly visible in the process list during `setup`.
- `openpair down` never touches a Tailscale serve config that wasn't created by `openpair`.
- `cert --rotate` only renames Caddy's local CA storage to `.pre-rotate-*` backups; it never deletes CA data and never stops the OpenCode service.

## Libraries

Direct dependencies (see `go.mod`):

- [urfave/cli/v2 v2.27.7](https://pkg.go.dev/github.com/urfave/cli/v2) — CLI framework
- [skip2/go-qrcode](https://pkg.go.dev/github.com/skip2/go-qrcode) — QR rendering
- Go standard library — crypto, `net/http`, `os/exec`, `encoding/pem`, `html/template`, etc.

Transitive dependencies pulled in by `urfave/cli/v2`:

- `cpuguy83/go-md2man/v2 v2.0.7`
- `russross/blackfriday/v2 v2.1.0`
- `xrash/smetrics`

## Project structure

`cmd/` handles commands and output. `internal/` does the work and returns errors.

| Path | Responsibility |
|---|---|
| `cmd/openpair/` | Commands, flags, output and hidden background commands |
| `internal/supervisor/` | Background processes, PID files and readiness |
| `internal/certserver/` | LAN certificate download page |
| `internal/caddy/` | Running and validating Caddy |
| `internal/tailscale/` | Status and Serve |
| `internal/opencode/` | OpenCode service and pairing |
| `internal/config/` | Saved settings and state paths |
| `internal/netinfo/` | LAN IP detection |

See [CONTRIBUTING.md](CONTRIBUTING.md) for architecture and testing details.

## Development

```sh
make build   # build ./bin/openpair
make vet     # go vet ./...
make fmt     # gofmt cmd and internal
make test    # go test ./...
make install # go install ./cmd/openpair
make clean   # remove ./bin
```

See [CONTRIBUTING.md](CONTRIBUTING.md) for project layout, architecture notes and testing.

## License

MIT. See [LICENSE](LICENSE).

## Author

John Kyle J. Desamparo ([dmyle](https://github.com/dmyle))
