---
paths:
  - "spikehog/install.sh"
  - "spikehog/macos/**"
  - "spikehog/Dockerfile"
  - "spikehog/docker-compose.yml"
  - "spikehog/config/**"
---

# Installer, image and compose

## `install.sh`

- POSIX `sh` only — no bash arrays, `[[ ]]`, `local`-dependent logic, `function`, `$'…'`, process
  substitution. It runs as `curl … | sh` on BusyBox, dash and NAS shells. Gate: `sh -n` + `shellcheck -s sh`.
- Idempotent: running it again keeps the user's `config/` and data, and does not duplicate config lines.
- `ROOT` (sudo for system changes) and `SUDO` (empty when docker works without it) stay separate; never
  run the whole script as root implicitly.
- Every system change (systemd-resolved drop-in, resolv.conf) is backed up and undone by `uninstall`.
- Messages tell the user what to do next in plain words; errors name the cause (e.g. who holds port 53).
- Test on Linux, e.g. inside a privileged `docker:dind` container: fresh install, reinstall, busy port
  53, `uninstall`, `uninstall --purge`.

## macOS (`spikehog/macos/`)

- `install.sh` on Darwin hands over to `macos/install.sh` of the same ref; `SPIKEHOG_FORCE=1` keeps Docker.
- Native, no Docker: two launchd daemons running as the hidden `_spikehog` account (macOS lets any user
  bind port 53). Paths are fixed: `/opt/spikehog/{bin,config,data}` (`spikehog/layout`), logs in
  `/Library/Logs/spikehog`; the UI's commands (`panel/web/src/lib/platform.ts`) name the same paths and
  labels, and `macos/install_test.sh` checks that they agree.
- Every system change (service account, firewall entries, `pmset` sleep and autorestart) is undone by
  `uninstall`; the old `pmset` values are kept in `/opt/spikehog/.pmset-backup`.
- The release workflow builds the archives with `macos/build.sh`; the installer verifies `SHA256SUMS`.
- Test on a Mac: fresh install, reinstall, busy port 53, `uninstall`, `uninstall --purge`.

## Image (`spikehog/Dockerfile`)

- Final stage is `scratch`, user `100`, no shell. Binaries are CGO-free and cross-compiled from
  `$BUILDPLATFORM`.
- `COPY --from` resets ownership: writable directories need `--chown=100:100`.
- Supported platforms: `linux/amd64`, `linux/arm64`, `linux/arm/v7`, `linux/arm/v6` — check a change on
  at least amd64 and arm64.

## Compose and config

- `network_mode: host`, so Blocky sees each device's real IP. Port 53 must be free on the host.
- `config/` is mounted read-only; anything the panel writes lives in the data volume.
- The image's entrypoint is `spikehog-dns`, which runs Blocky (`/app/spikehog serve`) as its child;
  other Blocky commands (`healthcheck`, `version`) call `/app/spikehog` directly.
- Blocky's HTTP API binds to `127.0.0.1` only; the LAN reaches the panel.
- A new `config.yml` key is checked against `config/*.go` of this Blocky version, and against
  `docs/config.yml`.
