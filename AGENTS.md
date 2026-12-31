# AGENTS.md — openpair

Instructions for coding agents working in this repository.

## What this is

`openpair` is an on-demand helper for pairing **OpenCode Mobile** with the desktop OpenCode service:

- OpenCode always stays on `127.0.0.1` (managed by `opencode service`).
- Tailscale path (default): `tailscale serve` (tailnet-only, no Funnel, no `--bg`) -> the same local port.
- LAN path (optional opt-in): Caddy HTTPS (`tls internal`) on `<LAN IP>:8443` -> `127.0.0.1:<OpenCode port>`.
- Commands are non-blocking: `up`, `down`, and `cert` run work in the background and return.

## Build and verify

```sh
make build    # builds ./bin/openpair
make run help  # builds, then runs ./bin/openpair help
make run -- setup --lan  # pass flags after -- (or use ARGS="...")
make vet      # go vet ./...
make fmt      # gofmt -w cmd internal
make test     # go test ./...
make install  # go install ./cmd/openpair
make clean    # rm -rf bin
```

Run `make fmt && make vet && make test && make build` after code changes. Automated tests cover focused units; end-to-end behavior still needs manual verification.

## Layout

- `cmd/openpair/` is for the CLI: one file per user command (`setup`, `doctor`, `up`, `status`, `down`, `cleanup`, `pair`, `cert`, `version`), plus `main.go` for command definitions and `output.go` for shared `✓`/`✗` and QR output.
- Everything else lives in `internal/` and returns errors instead of printing. Background supervision belongs in `internal/supervisor`; the cert download page belongs in `internal/certserver`.
- Keep the tree lean: don't copy it here verbatim; treat the layout as a rule, not a checklist.

## Design rules (do not break)

- **Ask when unsure.** If requirements, scope, or existing behavior are ambiguous, ask the user before guessing or making assumptions.
- **Keep documentation in sync.** Any behavior, command, flag, default, safety rule, layout, or test-workflow change must update the relevant docs in the same change: `README.md` for users, `CONTRIBUTING.md` for contributors, and `AGENTS.md` for agent rules. Prefer durable rules over per-file trees so docs don't drift.
- **Be conservative with comments.** Prefer readable code and meaningful names. Add comments rarely, only for non-obvious intent, constraints, or safety decisions—not to narrate what the code does.

- **OpenCode is never restarted by `up`.** `setup` only calls `opencode service set` when the bind/port actually differs. `up` starts the service only if it is not reachable.
- **`down` stops everything by design**, including the OpenCode service, enabled proxies, and the background cert server. Each stop is verified and failures don't skip later steps.
- **`up` is non-blocking.** It spawns a detached `__supervise` child that owns `tailscale serve` and, when LAN is enabled, Caddy; the foreground command returns once they are verified ready.
- **Status checks are real.** Check TCP ports and `tailscale serve status --json`; never infer state from the config file.
- **Tailscale serve is scoped.** Never use `tailscale serve reset`. `tailscale.Clear` only turns off `https:443` when it points at our OpenCode port; foreign configs are left untouched and reported.
- **`setup` is configure-only.** It does not start proxies and never shows QRs.
- **`doctor` is read-only.** It checks prerequisites only (binaries, with Caddy reported as optional unless LAN is enabled; OpenCode bind; Tailscale connection/Serve/operator; LAN IP and Caddyfile when LAN is enabled), prints one fix per failure, exits non-zero on any required-check failure, and never starts, stops, or reconfigures anything.
- **LAN is opt-in.** `setup` configures Tailscale only by default and does not require Caddy; `setup --lan` enables Caddy/LAN. The choice is sticky (`setup --lan=false` disables), legacy configs with a Caddyfile load as enabled, and `pair --target lan`/`cert` refuse with a next step when LAN is disabled.
- **Cert binds the LAN IP only** (never `*`), prints the CA fingerprint, and runs in the background with a 5-minute timer by default. It requires LAN to be enabled.
- **`cert --rotate` is rename-only and never stops OpenCode.** It backs up Caddy's local authority/leaf storage to `.pre-rotate-` names (no deletion), refuses while a Caddy openpair didn't start may share the default data dir, requires `--yes` when stdin is not a terminal, and restores the backup on failure.
- **Output format.** `✓`/`✗` status lines, at most one next step. Use `printOK`/`printFail`; child process logs go to `~/.config/openpair/openpair.log`.
- **Linux-only** pieces (`/proc`, Caddy data path, POSIX signals) are assumed.
- **Versioning is derived, never hardcoded.** There is no version constant to bump on changes. `openpair version` reports the release tag when installed with one, otherwise Odin-style `dev-YYYY-MM:<short commit>` from the Go build info (`-dirty` for uncommitted changes). Cut a release by tagging a commit; never add a manual version bump.

## Safety when testing

The user's live environment matters:

- Do **not** run `openpair down` against the real config unless the user explicitly asks — it stops the live OpenCode service (and can end an OpenCode session running on it).
- Do **not** call `opencode service set`/`restart`/`stop` against the live service during testing.
- For end-to-end tests, use a temporary `HOME`, `XDG_CONFIG_HOME`, and `XDG_STATE_HOME`, put a stub `opencode` first in `PATH`, and use alternate ports (e.g. `--port 18096 --lan-port 18443`, cert `:18444`).
- `status` and `status --verbose` are read-only and safe against the real config.
