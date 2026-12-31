# Contributing to openpair

Linux only. Go 1.24+ plus `opencode` and `tailscale` for manual testing; `caddy` too when testing LAN.

Agent-specific rules live in [AGENTS.md](AGENTS.md).

## Build and checks

```sh
make build    # go build -o bin/openpair ./cmd/openpair
make run help  # build, then run: ./bin/openpair help
make run setup  # build, then run: ./bin/openpair setup
make vet      # go vet ./...
make fmt      # gofmt -w cmd internal
make test     # go test ./...
make install  # go install ./cmd/openpair
make clean    # rm -rf bin
```

## Project layout

### `cmd/openpair/`

| File | Contents |
|---|---|
| `main.go` | CLI definitions (help text, flags, hidden commands) |
| `setup.go` | `runSetup`, LAN opt-in (`--lan`), OpenCode bind, Caddyfile, LAN IP resolution |
| `doctor.go` | `runDoctor`, read-only preflight checks (binaries incl. optional Caddy, OpenCode bind, Tailscale, LAN when enabled) |
| `up.go` | `runUp`, live checks, up footer, ensure OpenCode running |
| `status.go` | `runStatus`, `--verbose` details |
| `down.go` | `runDown` (stops cert server, proxies, OpenCode) |
| `cleanup.go` | `runCleanup` (stops services and removes openpair files) |
| `pair.go` | `runPair`, link extraction, URLs |
| `cert.go` | `runCert`, `runCertChild`, fingerprint, state, `stopCertServer`, `--out`, `runCertRotate` (`--rotate`) |
| `version.go` | `versionCommand`, `Version` derived from the Go build info (no version constant) |
| `output.go` | `✓`/`✗`, QR drawing, shared live status lines |

### `internal/`

| Package | Purpose |
|---|---|
| `config` | `~/.config/openpair/config.json`, state dir, PID path |
| `caddy` | run/validate Caddy with the generated Caddyfile; local CA data dir and `--rotate` storage backups |
| `opencode` | service `set/start/stop/status`, `pair --url` capture (password redaction) |
| `tailscale` | self status, Serve capability, operator check, `serve` command capture, JSON target parsing, scoped `Clear` |
| `netinfo` | LAN IPv4 detection (skips Tailscale/virtual interfaces), Tailscale DNS name |
| `supervisor` | spawn/readiness pipe, PID files and process checks, foreign-Caddy detection, background supervisor for `up` |
| `certserver` | HTTP handler and embedded `cert.html` install page |

## Design notes

- **OpenCode stays on `127.0.0.1`.** Tailscale uses `tailscale serve` (tailnet-only, no Funnel, no `--bg`); when LAN is enabled, Caddy binds only the LAN IP (`tls internal`).
- **LAN is opt-in.** Fresh configs start with LAN disabled. `setup` is Tailscale-only and does not require Caddy; `setup --lan` enables LAN, `setup --lan=false` disables it, and setup without the flag keeps the current choice. Legacy configs (no `lan_enabled` key) with a Caddyfile load as enabled. `pair --target lan`, `cert`, and `cert --rotate` refuse with a next step when LAN is disabled.
- **Non-blocking commands.** `up` spawns a detached `__supervise` child with a readiness pipe; `supervise` owns `tailscale serve` plus Caddy when LAN is enabled, and shuts them down on `SIGTERM`/child exit. `up` returns once they are verified ready.
- **Real checks only.** `status`, `up`, and `pair` dial ports / read `tailscale serve status --json`; nothing is inferred from config. Component lines are only printed for enabled paths.
- **Up reuse/restart.** A second `up` verifies all enabled components are live and the LAN IP matches; otherwise it stops the old supervisor/proxies and starts fresh. OpenCode is not restarted in that path. Disabling LAN leaves any running Caddy until the next `up`/`down`; `up` detects it and restarts without Caddy.
- **Tailscale safety.** `tailscale.Clear` only runs `--https=443 off` when every `https:443` handler proxies to our OpenCode port; foreign/mixed configs are left untouched and reported. `up` refuses existing serve config; `serve reset` is never run.
- **Setup is configure-only.** It writes OpenCode bind/port/password (password generated with `rand.Text()`, never stored/printed), checks Tailscale prerequisites, and when LAN is enabled writes/validates the Caddyfile, then saves config. `up` starts OpenCode if needed.
- **Doctor is read-only.** It reports each unmet prerequisite with a fix, exits non-zero if any required check fails, and never starts, stops, or reconfigures anything. Caddy is always checked and reported as optional unless LAN is enabled.
- **Down stops everything.** Caddy (when it was configured), Tailscale serve (scoped), OpenCode (`opencode service stop`), and the background cert server. Each result is verified; failures don't skip later steps.
- **CA rotation is rename-only and refuses strangers.** `cert --rotate` renames Caddy's local authority/leaf storage (`pki/authorities/local`, `certificates/local`) to timestamped `.pre-rotate-` backups instead of deleting, refuses when a Caddy openpair didn't start may share the default data dir, requires `--yes` on non-interactive stdin, never stops the OpenCode service, and restores the backups if the stack fails to come back.
- **Linux-only pieces.** `/proc` inspection for PID validation/orphan cleanup/foreign-Caddy detection and the Caddy CA path (`~/.local/share/caddy/pki/authorities/local/root.crt`, honoring `XDG_DATA_HOME`).
- **Versioning is derived, never hardcoded.** There is no version constant to bump. `openpair version` (and `--version`) reports the release tag when installed with one (`go install ...@v1.2.3`), otherwise Odin-style `dev-YYYY-MM:<short commit>` built from the Go build info, with `-dirty` when built with uncommitted changes. Cut a release by tagging a commit; `-ldflags "-X main.version=..."` can override the string.

## Testing

Focused unit tests cover config persistence, supervisor readiness/PID/orphan/foreign-Caddy behavior, Tailscale serve scoping, certserver HTTP behavior, CA rotation primitives, LAN IP helpers, and important CLI helpers:

```sh
make test
```

End-to-end behavior still needs manual verification. Be careful not to disrupt your live environment:

- `openpair status` / `status --verbose` are read-only and safe against the real config.
- `down` stops the live OpenCode service (including the server running this session). Test it in isolation instead:
  - use a temp `HOME`, `XDG_CONFIG_HOME`, `XDG_STATE_HOME`;
  - put a stub `opencode` first in `PATH` that manages a dummy listener on an alternate port (e.g. `18096`);
  - use alternate ports (`--port 18096 --lan-port 18443`, cert `:18444`);
  - real `caddy` and `tailscale` can still be used for the proxy path, but only when you don't have another serve config active.
- Tailscale-only sequence (no `caddy` in `PATH`): `setup` → `status` (OpenCode + Tailscale only) → `up` → `pair --target ts --link` → `pair --target lan` and `cert` both refuse with a next step → `down`.
- LAN sequence: `setup --lan` → `up` → `status` (three lines) → `up` again (`Already running`, one Caddy) → `pair --target lan --link` → `cert` → `down` → `status` (all ✗) and confirm `pgrep caddy` / `tailscale serve status` are empty.
