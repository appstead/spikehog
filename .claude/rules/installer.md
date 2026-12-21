---
paths:
  - "spikehog/install.sh"
  - "spikehog/build-archive.sh"
  - "spikehog/update.sh"
  - "spikehog/macos/**"
  - "spikehog/linux/**"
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
- The release workflow builds the archives with `build-archive.sh`; the installer verifies `SHA256SUMS`.
- Test on a Mac: fresh install, reinstall, busy port 53, `uninstall`, `uninstall --purge`.

## Linux without Docker (`spikehog/linux/`, native mode of `install.sh`)

- Chosen by `SPIKEHOG_NATIVE=1`, by an existing native install, or offered when there is no Docker but
  systemd. Never both modes on one machine: `choose_mode` refuses to switch until `uninstall`.
- Binaries built with `-tags native` (`build-archive.sh`), so `spikehog/layout` gives `/opt/spikehog` and the
  platform `linux`; the units, `install.sh` (`NATIVE_DIR`, `SERVICE_USER`) and `platform.ts` name the same
  paths, account and commands, and `install_test.sh` checks that they agree.
- Two units run as the system account `spikehog`: port 53 through `AmbientCapabilities=CAP_NET_BIND_SERVICE`,
  writes only to `/opt/spikehog/data` (`ProtectSystem=strict`); the panel needs `AF_NETLINK` for MACs.
  Overrides of the user's own belong in `systemctl edit` drop-ins, which a reinstall keeps.
- `uninstall` removes the units and binaries; `--purge` also the data, the account and the drop-ins. Removals
  name literal paths.
- Test in a privileged container with systemd as PID 1 (Debian with `systemd-resolved`): fresh install,
  reinstall, a setting changed in the panel, `kill -9`, a restart, `uninstall`, reinstall, `uninstall --purge`.

## Updater (`spikehog/update.sh`, installed as `bin/spikehog-update`)

- Native installs only. It runs as root, started by `spikehog-update.path` (systemd) or the launchd job
  `io.github.appstead.spikehog.update` when the panel writes `data/panel/update-request`; the panel never
  gains a privilege. The image is updated by the installer: the panel gets no Docker socket.
- The request is untrusted (the service account writes it): moved out of `data/` first (no links), only
  `X.Y.Z` newer than `VERSION` taken, its text never echoed. Downloads come only from the project's
  releases over HTTPS and must match `SHA256SUMS`; `SPIKEHOG_UPDATE_*` overrides exist for tests only.
- Root's own state (`update/status.json`, `update/previous/`, the macOS log) lives in `/opt/spikehog/update`,
  never in `data/`. A release whose health checks fail is replaced by the previous one.
- Gate: `sh spikehog/update_test.sh` (fake releases on disk, stubbed `systemctl`/`launchctl`). `install_test.sh`
  and `macos/install_test.sh` check that the units, the job, the archive and the panel name the same paths.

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
