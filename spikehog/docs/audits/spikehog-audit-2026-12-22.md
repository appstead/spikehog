# spikehog code audit — 2026-12-22

Scope: `spikehog/` (the fork's own code), `.github/workflows/spikehog-image.yml`, `README.md`'s commands, and
the spikehog edit in `server/server.go`. Branch `feat/roadmap-2` at `2ee5e0fa`. Blocky's upstream code is out
of scope. Card ids start with `SA`, so they do not collide with the `SH` cards of 2026-12-18.

## Summary

"0.5.0" marks a defect in code that no release has yet (DHCP, standby, Telegram buttons), or one that can only
be fixed before the 0.5.0 tag.

| Id | Title | Priority | Type | Estimate | 0.5.0 |
|----|-------|----------|------|----------|-------|
| SA-H1 | Keep the panel's CA when the host's public IPv6 address changes | High | Bug | M | |
| SA-H2 | Give the HTTP and HTTPS sessions different cookie names | High | Bug | S | |
| SA-H3 | Send approved and paused devices to a standby, not only customised ones | High | Bug | M | yes |
| SA-H4 | Let the DHCP probe hear routers that ping before they offer | High | Bug | S | yes |
| SA-H5 | Make DHCP offers and acks agree when a reserved address is taken | High | Bug | M | yes |
| SA-H6 | Stop stale neighbour entries from using up the DHCP range | High | Bug | M | yes |
| SA-H7 | Keep DNS up, or roll back, when a native reinstall fails | High | Bug | L | |
| SA-H8 | Stop the poll from overwriting the IoT allow-list being edited | High | Bug | S | |
| SA-M1 | Install `spikehog-dhcp` on a panel update from 0.4.0 | Medium | Bug | M | yes |
| SA-M2 | Confirm the primary's fingerprint before sending it the sync token | Medium | Security | M | yes |
| SA-M3 | Keep threat notifications working after the journal is cleared | Medium | Bug | S | |
| SA-M4 | Deliver the "DNS stopped" message when the system DNS hangs | Medium | Bug | M | |
| SA-M5 | Write the profiles before sending notifications | Medium | Bug | S | |
| SA-M6 | Close the unfiltered window for a kids device's parallel first queries | Medium | Security | S | |
| SA-M7 | Kill a Blocky that does not stop for a settings change | Medium | Bug | S | |
| SA-M8 | Roll back settings that crash Blocky after the first 30 seconds | Medium | Bug | M | |
| SA-M9 | Reopen the DHCP socket when the interface or its address changes | Medium | Bug | S | yes |
| SA-M10 | Show "starting" instead of a failure after turning DHCP on | Medium | Bug | S | yes |
| SA-M11 | Read the query log's bounds without scanning an index | Medium | Performance | S | |
| SA-M12 | Stop polls from cancelling the request still in flight | Medium | Bug | M | |
| SA-M13 | Open a device's journal with all its addresses | Medium | Bug | M | |
| SA-M14 | Diff the device form against what it opened with | Medium | Bug | S | |
| SA-M15 | Refresh the standby state on an open Overview | Medium | Bug | S | yes |
| SA-M16 | Keep the "reload the page" prompt across the login after an update | Medium | Bug | S | |
| SA-M17 | Run the web, shell and Go checks before a release | Medium | Tech debt | M | |
| SA-M18 | Make uninstall and update work with a custom `SPIKEHOG_DIR` | Medium | Bug | S | |
| SA-M19 | Make switching between Docker and native work as documented | Medium | Bug | M | |
| SA-M20 | Recover from an update request nobody picked up | Medium | Bug | S | |
| SA-M21 | Count only DNS servers in the macOS port 53 check | Medium | Bug | S | |
| SA-M22 | Keep the user's `TZ` on a Docker update | Medium | Bug | S | |
| SA-M23 | Back off when the Telegram offset cannot be saved | Medium | Bug | S | yes |
| SA-L1 | Accept a DHCPDECLINE only from the address's own device | Low | Bug | S | yes |
| SA-L2 | Check that an address is free before acking a remembered one | Low | Bug | S | yes |
| SA-L3 | Tell a timed-out settings check from bad settings | Low | Bug | S | |
| SA-L4 | Mark a threat as told only once it is delivered | Low | Bug | S | |
| SA-L5 | Report a DHCP conflict once, not every hour | Low | Bug | S | yes |
| SA-L6 | Build the Lists screen from the merged config | Low | Bug | S | |
| SA-L7 | Never shorten extra time with "+30 min" in Telegram | Low | Bug | S | yes |
| SA-L8 | Claim the weekly report only once it is built | Low | Bug | S | |
| SA-L9 | Keep "Show again" when every anomaly is muted | Low | Bug | S | |
| SA-L10 | Show errors inside the open dialog | Low | Bug | S | |
| SA-L11 | Confirm before removing a notification channel | Low | Bug | S | |
| SA-L12 | Reload the journal with the current filter after a rule change | Low | Bug | S | |
| SA-L13 | Name the wrong field for a mistyped DHCP address | Low | Bug | S | yes |
| SA-L14 | Let `SPIKEHOG_PANEL_TLS_LISTEN` survive on Docker and macOS | Low | Bug | S | |
| SA-L15 | Check the panel's real port on a native Linux update | Low | Bug | S | |
| SA-L16 | Sign the releases the root updater installs | Low | Security | M | |
| SA-L17 | Restore the "Bypass protection" heading in the README | Low | Tech debt | S | |
| SA-L18 | Make the documented shellcheck gate pass | Low | Tech debt | S | |
| SA-L19 | Check the macOS firewall after a panel update | Low | Bug | S | |

Counts: Critical 0 · High 8 · Medium 23 · Low 19.

## Scope and method

**Read.** `CLAUDE.md`, the rules in `.claude/rules/`, the audit of 2026-12-18. The panel's security core was
read in full by the author of this report: `server.go`, `auth.go`, `sessions.go`, `limiter.go`, `hosts.go`,
`https.go`, `tlscert.go`, `setup_code.go`, `tokens*.go`, `passkeys*.go`, `mcp*.go` except the prompts,
`sync.go`, `standby*.go`, `backup.go`, `nightly_backup.go`, `update.go`, `system_handler.go`,
`preferences.go`, `ops.go`, `cmd/spikehog-panel/main.go`.

Four parallel read-only passes covered the rest: the DNS and DHCP path, the panel's features, the web UI, and
the installers with the image and CI. The code behind their cards was re-read before the card was written.
Where a card says "ran", a pass or the author reproduced it with a throwaway test or a local fake; "traced"
means the code path was read only.

**Tools run.**

| Check | Result |
|-------|--------|
| `golangci-lint run ./spikehog/...` | 0 issues |
| `go build ./...`, `go vet ./spikehog/...` | clean |
| `go test -race ./spikehog/...` | pass |
| `npm run check` (tsc, eslint, vitest) | pass, 286 tests |
| `npm audit` | 5 moderate, one chain: `css-what` under `@preact/preset-vite`, a build-time dependency |
| `govulncheck ./spikehog/...` | 16 reachable in the standard library of the local go1.27.1; all fixed by 1.27.5, which `spikehog/Dockerfile` pins and releases use |
| `sh -n`, the four shell test files | pass |
| `shellcheck -s sh` | clean but for `macos/install_test.sh` (SA-L18) |

**Not run or not covered.**
- No image was built and no installer was run. Nothing ran on Linux, in a container, or on ARM. Kernel,
  dnsmasq, systemd and launchd behaviour comes from source or documentation, and the cards say so.
- The UI was not opened in a browser.
- SA-H2 was reproduced with curl, which follows the same cookie rule as browsers.
- Blocky's own packages were not audited.

**Checked and found sound.**
- **Panel access:** every route but the documented ones needs a session; `checkHost` covers all but
  `/healthz`; writes need JSON and a matching `Origin`. No state change on `GET` was found.
- **Tokens:** a `sync` token is refused by `/mcp`, and `/api/sync` accepts no other scope. MCP writes check
  the scope and the standby state.
- **Passkeys:** challenges are single use, bound to the host and bounded in number; registration asks for the
  password again.
- **Notifications:** ntfy reaches public addresses only, without redirects. Telegram presses are checked by
  chat and user. Errors carry no token.
- **Update request:** the root updater takes only a version from it, and links or odd files are refused.
- **DNS path:** rule swaps are atomic, the kids filter sits above the shared cache, and DST and midnight
  windows are correct.
- **Workflow:** actions are pinned by SHA, token permissions are minimal per job, and the image runs as
  `USER 100`.
- **Earlier cards:** no regression found. SH-M1, SH-M9, SH-M12 and SH-M15 were only partly closed: see SA-M6,
  SA-M18, SA-M12 and SA-M14.

---

## High

#### [SA-H1] Keep the panel's CA when the host's public IPv6 address changes

- **Type:** Bug
- **Priority:** High
- **Labels:** `audit`, `spikehog`, `panel`, `https`
- **Estimate:** M

**Problem.** The CA's name constraints list every address the host has when the CA is made, and a public
address goes in as a single `/128`. When the host gets another public IPv6 address, `permits` fails and
`Refresh` replaces the CA. IPv6 privacy addresses, on by default on macOS, change about daily, and a provider
can change the prefix.

Each time, every device that trusted the CA shows a certificate warning. With HSTS on, the browser offers no
way past it. A paired standby stops syncing with `primary_changed`, because it pinned the old CA. Going back
to the earlier address makes a third CA.

Ran: with the same `/64` and a new interface part, the fingerprint changed.

**Locations**
- `spikehog/panel/tlscert.go:81-108`: `SystemHostNames` takes every address but link-local ones.
- `spikehog/panel/tlscert.go:135-164`: `Refresh` makes a new CA when `permits` is false.
- `spikehog/panel/tlscert.go:331-346`: `permittedRanges` adds a public address as `/128`.
- `spikehog/panel/tlscert.go:194-210`: an unreadable CA file is also replaced, with only a warning.

**Suggested fix**
1. Leave public IPv6 addresses out of the certificate and of `permits`. Nobody types a temporary address, and
   names, IPv4 and `fd…` addresses still work.
2. Never replace an existing CA in the background. When a name cannot be signed, issue the certificate without
   it, log that, and let the user renew the CA from Settings.
3. On a read error other than "not found", keep HTTPS off instead of overwriting the CA.

**Acceptance criteria**
- [ ] A test that changes the public IPv6 address and calls `Refresh` sees the same fingerprint.
- [ ] A test with an unreadable `ca.pem` leaves the file untouched.

#### [SA-H2] Give the HTTP and HTTPS sessions different cookie names

- **Type:** Bug
- **Priority:** High
- **Labels:** `audit`, `spikehog`, `panel`, `auth`
- **Estimate:** S

**Problem.** Both servers set `spikehog_session`; over HTTPS it is `Secure`. Cookies ignore the port, and a
browser refuses to let a plain HTTP answer replace a `Secure` cookie of the same name. So after one login on
`https://<host>:8443`, a login on `http://<host>:8080` answers 200 with the right password, the cookie is
dropped, and the next request is 401. The user sees the login form again, with no reason, for up to 30 days.

The panel invites this: it offers HTTPS while the bookmark is still HTTP.

Ran against a local panel: `cookie 'spikehog_session' for domain 'pi.lan' dropped, would overlay an existing
cookie`, then `authenticated: false`. With an empty cookie jar the same login works.

**Locations**
- `spikehog/panel/server.go:24`: the one name.
- `spikehog/panel/server.go:443-457`: `Secure` follows the connection.
- `spikehog/panel/server.go:471-478`: `sessionToken` reads that name.

**Suggested fix.** Use `__Host-spikehog_session` over TLS and `spikehog_session` over HTTP, chosen from
`r.TLS` both when writing and when reading. Existing HTTPS sessions end once.

**Acceptance criteria**
- [ ] A test logs in over TLS, then over HTTP, and each connection reads its own cookie name.
- [ ] Logging out clears the cookie of the connection it came over.

#### [SA-H3] Send approved and paused devices to a standby, not only customised ones

- **Type:** Bug
- **Priority:** High
- **Labels:** `audit`, `spikehog`, `standby`, `quarantine`
- **Estimate:** M

**Problem.** The backup document, which a standby copies, carries the quarantine mode but only the devices the
user named, typed, gave a profile, a schedule or categories. Two states are lost:
- **Approved devices.** A device approved with "Allow", or known before quarantine went on, and never named, is
  unknown to the standby, which quarantines it. In `block` mode it gets no answers at all, exactly when the
  primary is down and the standby matters. Approving it on the standby answers 409 `standby_managed`, and
  approving it again on the primary changes nothing in the document.
- **Paused devices.** Any device can be paused now, but `customized` does not look at the override, so a pause
  of an unnamed device does not reach the standby. The device keeps the internet through it.

Restoring a backup on a new install loses the same approvals. Ran for quarantine with a primary and a standby;
traced for the pause.

**Locations**
- `spikehog/panel/devices.go:146-150`: `customized`.
- `spikehog/panel/devices.go:715-739`: `Customized` leaves the rest out.
- `spikehog/panel/backup.go:81-117`: the document has the mode without the devices it spares.
- `spikehog/panel/quarantine.go:70-88`: `known`, computed from the local devices only.
- `spikehog/rulefile/rulefile.go:413`: whoever is not known is quarantined.

**Suggested fix**
1. Put a device in the document when it is customised, has an active override, or quarantine is on and the
   device is approved.
2. Carry "approved" explicitly, and raise `backupVersion`; version 2 has not shipped with standbys yet.

**Acceptance criteria**
- [ ] A primary/standby test: an approved device without a name gets the same verdict on both.
- [ ] The same for a paused device without a name.
- [ ] A restore on an empty install keeps the approvals.

#### [SA-H4] Let the DHCP probe hear routers that ping before they offer

- **Type:** Bug
- **Priority:** High
- **Labels:** `audit`, `spikehog`, `dhcp`
- **Estimate:** S

**Problem.** The probe sends one DISCOVER and listens for 3 seconds. dnsmasq, which many home routers run,
pings a fresh address before offering it and waits about 3 seconds for an answer. The probe uses a random MAC
address, so it normally gets a fresh address and the full wait: the offer arrives just after the probe has
said "no other server".

The panel then allows DHCP on, and two servers hand out addresses. The hourly conflict check uses the same
probe and misses it the same way. This defeats the invariant "off until a probe finds no other DHCP server".

Ran with a fake connection: an offer at 2.9 s is found, one at 3.01 s is not. The dnsmasq timing was read in
its source (`PING_WAIT 3`), not observed on a router.

**Locations**
- `spikehog/dhcpd/probe.go:17-18`: `probeWait = 3 * time.Second`, "home routers answer within a second".
- `spikehog/dhcpd/probe.go:29-46`: one DISCOVER, one deadline.
- `spikehog/dhcpd/server.go:380-403,406-424`: both users of the probe.
- `spikehog/panel/dhcp.go:21-23,276-294`: the panel's 20 s limit, and the gate the probe feeds.

**Suggested fix.** Listen for 10 seconds and send the same DISCOVER again after about 3 and 6 seconds. Raise
`dhcpProbeWait` to match, since start-up polling already uses up to 7 of its 20 seconds.

**Acceptance criteria**
- [ ] A probe test finds a server that offers after 3.5 s.
- [ ] A probe against a real dnsmasq with default settings finds it.

#### [SA-H5] Make DHCP offers and acks agree when a reserved address is taken

- **Type:** Bug
- **Priority:** High
- **Labels:** `audit`, `spikehog`, `dhcp`
- **Estimate:** M

**Problem.** `pick` and `Allowed` follow different rules for a device with a fixed address:
- **Held by another lease.** The user gives the printer `.105`, which a phone leases now. `pick` offers the
  printer another address, `Allowed` accepts only `.105`, so the request is refused. Offer and refusal repeat,
  and the printer has no address until the phone's lease ends: up to 12 hours by default, 7 days at most.
- **Declined.** A device with a hand-set address already uses `.105`. The printer declines it, and `pick`
  offers `.105` again at once, because `heldByOther` ignores declined addresses. This never ends, and no log
  line says why.

Ran: three identical rounds for each case. The existing test checks the offer but not the ack.

**Locations**
- `spikehog/dhcpd/pool.go:86-100`: `pick`.
- `spikehog/dhcpd/pool.go:192-199`: `Allowed`.
- `spikehog/dhcpd/pool.go:175-190`: `heldByOther` ignores `declined`.
- `spikehog/dhcpd/handler.go:63-66`: a decline is not logged.
- `spikehog/panel/dhcp.go:307-323`: the panel accepts a fixed address without looking at leases.

**Suggested fix**
1. Decide in one function whether the reservation can be used now, and use it in both places. While it cannot,
   accept an address from the range, with a short lease so the device moves soon.
2. Log a declined reservation and put it in the status, so the device card can say the address is in use.

**Acceptance criteria**
- [ ] `TestAReservationOverAnotherDevicesLeaseWaitsForIt` goes on through `Ack` and gets a lease.
- [ ] A test with a declined reservation gets a working address in the next round.
- [ ] Once the address is free, the device's next request moves it there.

#### [SA-H6] Stop stale neighbour entries from using up the DHCP range

- **Type:** Bug
- **Priority:** High
- **Labels:** `audit`, `spikehog`, `dhcp`
- **Estimate:** M

**Problem.** An address counts as taken when the host's neighbour table has it with another MAC address, and
stale entries count too. Linux does not clean the table below 128 entries, so in a home it keeps devices that
left long ago.
- **Devices that left:** an expired address is never given to a new device. Once each address of the range was
  used once (100 by default), a new device gets "no free address".
- **Repeaters that rewrite MAC addresses:** the table shows the repeater's address, so a device's own address
  looks taken, and each reconnect uses up one more.

Ran with a 5-address range: with five old entries a new device got nothing 60 days later, and one device
behind a simulated repeater used the range up in 5 reconnects. The kernel's threshold was read in its source.

**Locations**
- `spikehog/dhcpd/server.go:312-339`: any entry with another MAC means "in use".
- `spikehog/dhcpd/pool.go:117-127,170-173`: such an address is put aside for an hour, again and again.
- `spikehog/neigh/neigh.go:145-148`: stale entries are kept.

**Suggested fix**
1. For DHCP, count only entries the kernel has confirmed lately (REACHABLE, DELAY, PROBE, PERMANENT), or check
   a stale one with a ping before believing it.
2. Do not count an entry whose MAC address is the one that held the expired lease.
3. When nothing else is free, offer the address that expired longest ago: the device's own check and DECLINE
   still protect it.

**Acceptance criteria**
- [ ] With stale entries for the whole range, a new device gets an address.
- [ ] A device whose address shows the repeater's MAC keeps its address across reconnects.
- [ ] An address a live device answers on is still skipped.

#### [SA-H7] Keep DNS up, or roll back, when a native reinstall fails

- **Type:** Bug
- **Priority:** High
- **Labels:** `audit`, `spikehog`, `installer`
- **Estimate:** L

**Problem.** The documented update command stops the services first and then replaces the files. Any failure
after that (a full disk, a config migration, a release that does not come up) ends the installer with DNS down
and no copy of the old programs. The whole network loses the internet. `update.sh` already keeps the previous
release and rolls back; the installers do not.

Three details make it worse:
- `upgrade_lists` and `upgrade_doh` rewrite the user's `config.yml` in place with `tee`. A full disk leaves it
  cut short, with no backup.
- On macOS a failed `launchctl bootout` is only a warning; if the old job is still ending, the next
  `bootstrap` can fail and stop the installer. That race is traced, not observed.
- `update.sh` has no recovery when power is lost while it copies files; the previous release stays in
  `update/previous`, unused.

Traced.

**Locations**
- `spikehog/install.sh:705-743`: `install_native` stops the units, then copies.
- `spikehog/install.sh:361-394`: both migrations write with `tee`.
- `spikehog/install.sh:766-783`: `wait_native` exits 1 without a rollback.
- `spikehog/macos/install.sh:243-250,279-311,366-377,408-425,544-550`: the same on macOS.
- `spikehog/update.sh:135-142,198-215`: `put` and the rollback to share.

**Suggested fix**
1. Copy each file next to its target and rename it while the old services run, then restart once.
2. Keep the previous release and put it back when the new one does not come up, with the functions
   `update.sh` has.
3. Write `config.yml` through a temporary file and a rename, and keep one backup.
4. On macOS wait until `launchctl print` fails before `bootstrap`.

**Acceptance criteria**
- [ ] With a stubbed copy that fails, the services were never stopped.
- [ ] With a stubbed health check that fails, the previous programs are back and running.
- [ ] A failed write leaves `config.yml` as it was.

#### [SA-H8] Stop the poll from overwriting the IoT allow-list being edited

- **Type:** Bug
- **Priority:** High
- **Labels:** `audit`, `spikehog`, `web`, `devices`
- **Estimate:** S

**Problem.** The dialog loads the learned list in an effect that depends on `d.iotAllow`. The devices screen
polls every 30 seconds and parses a new array each time, so the effect runs again and `setText` replaces what
the user typed. Domains just removed come back without a word, and "Save and limit" then allows them for the
device. Anyone who reviews the list for more than half a minute hits this.

Traced.

**Locations**
- `spikehog/panel/web/src/screens/devices/DeviceIoT.tsx:111-132`: the effect, with `[d.id, d.iotAllow]`.
- `spikehog/panel/web/src/api/devices.ts:223`: a new array on every parse.
- `spikehog/panel/web/src/screens/devices/Devices.tsx:59`: the poll.

**Suggested fix.** Load once when the dialog opens: depend on `d.id` alone and keep the fallback list in a ref.

**Acceptance criteria**
- [ ] A test edits the text, lets a devices poll pass, and still sees the edit.

---

## Medium

#### [SA-M1] Install `spikehog-dhcp` on a panel update from 0.4.0

- **Type:** Bug
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `update`, `dhcp`
- **Estimate:** M

**Problem.** A panel update is done by the updater already installed. The one in 0.4.0 copies a fixed list of
files without `bin/spikehog-dhcp`. A native Linux install updated from the panel therefore reports `done` at
0.5.0, but turning DHCP on fails, because `spikehog-dns` finds no DHCP program and stops looking. Running the
installer fixes it; nothing says so. **This can be fixed only before the 0.5.0 tag.**

More generally, `update.sh` never updates systemd units, launchd plists, the saved `install.sh`, or the
migrations of `config.yml`. The first release that changes one of them will be half installed.

Ran the 0.4.0 updater on a fake 0.5.0 archive: `done`, and no `spikehog-dhcp`.

**Locations**
- `spikehog-v0.4.0:spikehog/update.sh`: `FILES` without `spikehog-dhcp`.
- `spikehog/update.sh:33-34,135-142`: the list now has it, one release too late.
- `spikehog/cmd/spikehog-dns/dhcp.go:52-56`: a missing program ends the supervisor.

**Suggested fix**
1. For 0.5.0, run the DHCP server from a program the old updater does copy (for example
   `spikehog-dns dhcp`), or have the panel show the installer command when the program is missing.
2. After that, let the new release's own script do the installing, so an old updater cannot miss a file.

**Acceptance criteria**
- [ ] A test runs the 0.4.0 updater on the new archive, and DHCP can start afterwards.

#### [SA-M2] Confirm the primary's fingerprint before sending it the sync token

- **Type:** Security
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `standby`, `security`
- **Estimate:** M

**Problem.** Pairing reads the primary's CA from whoever answers at the address, pins it, and in the same step
sends the access token and applies the answer. The user sees the fingerprint only afterwards, with a note
that it must match. Someone on the network who answers in the primary's place gets a token that reads the
whole backup (device names, MAC addresses, rules, settings), and the standby filters by rules and upstream
servers of the attacker's choice.

The attacker must be on the network at the moment of pairing, so the priority is Medium. Traced.

**Locations**
- `spikehog/panel/standby.go:213-250`: `PairStandby` calls `primaryCA`, then `syncOnce` at once.
- `spikehog/panel/standby.go:452-470`: `fetchSyncDoc` sends the token.
- `spikehog/panel/web/src/screens/settings/StandbyCard.tsx:74-89,204-205`: the fingerprint is shown after.

**Suggested fix.** Pair in two steps. The first returns the fingerprint and sends no token. The second carries
the fingerprint the user confirmed, and `PairStandby` refuses another one.

**Acceptance criteria**
- [ ] A test server that records requests sees no `Authorization` header before the confirmation.
- [ ] Pairing with a fingerprint that does not match fails, and nothing is restored.

#### [SA-M3] Keep threat notifications working after the journal is cleared

- **Type:** Bug
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `notifications`
- **Estimate:** S

**Problem.** The notifier remembers the highest row id it looked at. Clearing the journal makes SQLite count
from 1 again, so every new threat looks old until the ids pass the former maximum, which can take days, or the
panel restarts. Threats are still blocked, but nobody is told, and nothing is logged.

Ran: three threats gave three messages; after `DELETE /api/queries` the next one gave none.

**Locations**
- `spikehog/panel/notify_events.go:259-268`: `e.ID <= n.threatLastID`.
- `spikehog/panel/queries_handler.go:100-123`: `handleClearQueries` does not reset it.

**Suggested fix.** Reset `threatLastID` when the journal is cleared, under `n.mu`.

**Acceptance criteria**
- [ ] A test clears the journal between two threats and gets both messages.

#### [SA-M4] Deliver the "DNS stopped" message when the system DNS hangs

- **Type:** Bug
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `notifications`
- **Estimate:** M

**Problem.** The README promises that the message about a stopped DNS server still goes out. Two flaws break
that:
- **The fallback is not reached.** The system lookup has no time limit of its own. When the system DNS hangs
  instead of refusing, the lookup uses up the 10 seconds of the whole request, and the fallback servers are
  never asked. Ran: they were asked 0 times. The existing test covers only a closed port.
- **There is one attempt.** The message is sent only in the round where the failures reach the limit. If that
  send fails, nothing is sent however long DNS stays down.

Also, with two channels, one failing makes `notify` return false. "Stopped" then arrives on the working
channel, but "answers again" never does.

**Locations**
- `spikehog/panel/notify.go:255-280`: the lookup without a limit.
- `spikehog/panel/notify.go:397-409`: errors of both channels joined into one.
- `spikehog/panel/notify_events.go:102-114,314-331`: one result, one attempt.

**Suggested fix**
1. Give the system lookup about 2 seconds before the fallback.
2. Keep trying the "stopped" message, with a growing pause, until a channel takes it.
3. Report "some channel took it" apart from the errors.

**Acceptance criteria**
- [ ] A test with a system DNS that never answers still delivers.
- [ ] A test whose first send fails delivers in a later round.
- [ ] With one broken channel, the other gets both messages.

#### [SA-M5] Write the profiles before sending notifications

- **Type:** Bug
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `devices`, `kids`
- **Estimate:** S

**Problem.** The minute round sends notifications one by one and only then writes the profiles. When Telegram
or ntfy hangs, each message costs up to 10 seconds per channel, and a round can send 16 messages: about 5
minutes with two channels. Meanwhile a kids device at a new address, whose MAC address the DNS server cannot
see, is unfiltered. The comment promises "up to this long", which is one minute.

Ran: with 1 second per send, the profile arrived after all six sends.

**Locations**
- `spikehog/panel/devices_sync.go:69-85`: `notifyNewDevices` and `notifyThreats` before `syncProfiles`.
- `spikehog/panel/devices_sync.go:9-11`: the promise.

**Suggested fix.** Call `syncProfiles` and `syncCategories` right after `Observe`, and notify last.

**Acceptance criteria**
- [ ] A test with a channel that hangs sees the profile file written first.

#### [SA-M6] Close the unfiltered window for a kids device's parallel first queries

- **Type:** Security
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `kids`, `dns`
- **Estimate:** S

**Problem.** When an address is not in the cached neighbour table, one lookup reads the table and the others,
instead of waiting, answer "unknown". A browser asks for A and AAAA together, so from a new address (an IPv6
privacy address, say) one query is filtered and the other is not: no adult lists, no safe search, no
schedule, no pause. The device may keep that answer for up to 15 minutes. SH-M1 closed the longer window but
not this one.

Ran: four parallel lookups of an address in the table gave three empty answers.

**Locations**
- `spikehog/neigh/cache.go:55-61`: a lookup that loses `TryLock` returns what the old table has.
- `spikehog/rulesresolver/resolver.go:145-148`: an empty MAC means the default profile.

**Suggested fix.** On a miss, wait for the read in progress, up to about 50 ms. Lookups that find their address
keep the path without a lock. Update the comment "lookups never wait for it".

**Acceptance criteria**
- [ ] A test with parallel first lookups gives every one the MAC address.
- [ ] A read that hangs delays a lookup by no more than the limit.

#### [SA-M7] Kill a Blocky that does not stop for a settings change

- **Type:** Bug
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `dns`
- **Estimate:** S

**Problem.** The comment on `stopTimeout` says Blocky is killed past it, but `cmd.WaitDelay` counts only once
the context has ended. A settings change sends SIGTERM with a live context and then waits without a limit. If
Blocky closes its ports and then hangs, DNS stays down until someone restarts it: Docker does not restart an
unhealthy container.

Ran with a child that ignores SIGTERM: still alive after 45 seconds on this path, killed at 30 on shutdown. No
real hang in Blocky was found.

**Locations**
- `spikehog/blockyconf/supervise.go:105-112,151-160`: the wait without a limit.
- `spikehog/cmd/spikehog-dns/main.go`: `stopTimeout`, `blockyRunner.start`, `blockyProcess.Stop`.

**Suggested fix.** In `Stop`, start a timer that kills the process after `stopTimeout` unless `Wait` has
returned.

**Acceptance criteria**
- [ ] A test with a child that ignores SIGTERM sees the restart finish within the limit.

#### [SA-M8] Roll back settings that crash Blocky after the first 30 seconds

- **Type:** Bug
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `dns`
- **Estimate:** M
- **Confidence:** low. Traced; running the image with a memory limit and every newly registered domain blocked
  would settle it.

**Problem.** Settings are given up only when Blocky ends within 30 seconds. Lists load in the background, so a
large one (all newly registered domains: +40–70 MiB) can exhaust a small board's memory later than that. The
container then restarts with the same settings, and it can go on without end. Nothing counts crashes across
restarts.

**Locations**
- `spikehog/blockyconf/supervise.go:114-131`: the rule by time.
- `spikehog/cmd/spikehog-dns/main.go`: `quickExit = 30 * time.Second`.
- `spikehog/panel/nrd.go:16-17`: the estimate.

**Suggested fix.** Keep a small record in the data directory: settings hash, unexpected exits, time. After
three within 15 minutes, reject the settings and run on `config.yml` alone.

**Acceptance criteria**
- [ ] A test with three late exits on the same settings starts the fourth time on `config.yml`.
- [ ] One late exit still changes nothing.

#### [SA-M9] Reopen the DHCP socket when the interface or its address changes

- **Type:** Bug
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `dhcp`
- **Estimate:** S

**Problem.** The server opens its socket once and drops packets whose interface index is not the one from then.
When a USB network adapter is plugged in again, or a bridge is rebuilt, the interface returns with another
index: every request is dropped while the status says `serving`. Devices lose their addresses as leases end.
When the machine's own address changes, the old one is still given out as the DNS server.

Ran with a fake network whose index changed: no new socket in 10 simulated hours. Not observed on Linux.

**Locations**
- `spikehog/dhcpd/server.go:147-154`: opens only without a socket; `Serving` means "has a socket".
- `spikehog/dhcpd/server.go:251,277-279`: the index fixed at open.

**Suggested fix.** Every 30 seconds, look the interface up again. If the index changed or `ServerIP` is gone,
close the socket and go through `open`.

**Acceptance criteria**
- [ ] A test changes the index, and the server serves on the new one.
- [ ] A test removes the address, and the status says so.

#### [SA-M10] Show "starting" instead of a failure after turning DHCP on

- **Type:** Bug
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `web`, `dhcp`
- **Estimate:** S

**Problem.** Saving answers at once with the status from before the change: running, not serving, no error.
The card takes that for a failure and shows a red alert next to "DHCP is on". The card does not poll, so the
alert stays until the screen is opened again. The user has just turned the router's DHCP off, and is told
the replacement did not start.

Traced through both programs. The test's fake answers `serving: true`, which hides it.

**Locations**
- `spikehog/panel/web/src/screens/settings/DhcpCard.tsx:61`: `useLoad` without a poll.
- `spikehog/panel/web/src/screens/settings/DhcpCard.tsx:171-172`: "not serving" is an error.
- `spikehog/panel/dhcp.go:238-274`: `SetDHCP` returns the old status.
- `spikehog/dhcpd/server.go:23`: a change is seen within 2 seconds.

**Suggested fix.** Treat "not serving, no error" as starting, and poll until it serves or gives an error.

**Acceptance criteria**
- [ ] A test whose PUT answers `serving: false` without an error shows "starting", then serving.

#### [SA-M11] Read the query log's bounds without scanning an index

- **Type:** Performance
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `querylog`
- **Estimate:** S

**Problem.** Every read limited by time first asks for `min(rowid), max(rowid)` in one query. SQLite answers
either from the end of the table, but not both together: it scans a whole index. The binary search after it
saves nothing. An open journal pays this every 5 seconds, and the device, threat, anomaly and speed rounds
and the reports pay it too.

Measured with 1 million rows on an M4 Pro: 99 ms, against 0.03 ms for two subqueries. The plan is
`SCAN log_entries USING COVERING INDEX`, against `SEARCH` twice. Not measured on a Raspberry Pi, which is
much slower.

**Locations**
- `spikehog/panel/querylog.go:303-307`.

**Suggested fix.** `SELECT (SELECT min(rowid) FROM log_entries), (SELECT max(rowid) FROM log_entries)`.

**Acceptance criteria**
- [ ] A test reads `EXPLAIN QUERY PLAN` of the query and finds no `SCAN log_entries`.

#### [SA-M12] Stop polls from cancelling the request still in flight

- **Type:** Bug
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `web`, `journal`
- **Estimate:** M

**Problem.** Each poll takes a new sequence number, which makes the answer still on its way worthless. When
the server takes longer than the interval (5 seconds for the journal, 1.5 to 3 elsewhere), no answer is ever
shown and requests pile up until their 15-second limit, which slows the server further. In the journal a live
tick also replaces the first load; if that one fails, its error is dropped and the skeleton stays.

SH-M12 fixed only the "load more" part. Traced; how often a Pi is this slow was not measured, and SA-M11 makes
it rarer.

**Locations**
- `spikehog/panel/web/src/screens/journal/Journal.tsx:141-162,179-188`.
- `spikehog/panel/web/src/lib/useLoad.ts:19-45`.

**Suggested fix.** Skip a tick while a request is running, never let a live tick replace a first load, and
abort requests that a new filter replaced.

**Acceptance criteria**
- [ ] A test with answers slower than the interval shows data and has one request in flight.
- [ ] A test whose first load fails after a tick shows the error.

#### [SA-M13] Open a device's journal with all its addresses

- **Type:** Bug
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `web`, `journal`
- **Estimate:** M

**Problem.** A device's card counts queries over all its addresses, but "Journal" opens with one of them. For
a device with IPv4 and IPv6, or with a new lease, the rest is missing without a hint. A parent can conclude
that a site was not visited when it was.

Traced.

**Locations**
- `spikehog/panel/web/src/screens/devices/Devices.tsx:389-394`: `client: d.ip`.
- `spikehog/panel/web/src/ui/Anomalies.tsx:80`: the same.
- `spikehog/panel/querylog.go:287-290`: `client_ip = ?`.

**Suggested fix.** Let the filter take a device id, and have the server turn it into the device's addresses
(at most `maxDeviceAddrs`).

**Acceptance criteria**
- [ ] The journal of a device with two addresses lists queries from both, and its counts match.

#### [SA-M14] Diff the device form against what it opened with

- **Type:** Bug
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `web`, `devices`
- **Estimate:** S

**Problem.** The form is filled once, but on save it is compared with the device as the 30-second poll left it.
If another tab or an assistant changed the name, kind or fixed address meanwhile, the untouched field differs
and the old value is sent back. The comment above it promises the opposite, so SH-M15 is only partly fixed.
The banner for a new device has a similar flaw: it is tied to the first new device in the list, and loses the
typed name when the order changes.

Traced.

**Locations**
- `spikehog/panel/web/src/screens/devices/Devices.tsx:410-425`: the form.
- `spikehog/panel/web/src/screens/devices/Devices.tsx:85,108-117`: the banner.

**Suggested fix.** Keep the device as it was when the form opened, and compare with that. Keep the banner on
its device while it is still new.

**Acceptance criteria**
- [ ] A test changes the name elsewhere, saves only the kind, and the request has no name.

#### [SA-M15] Refresh the standby state on an open Overview

- **Type:** Bug
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `web`, `standby`
- **Estimate:** S

**Problem.** The Overview reads the standbys once, and compares their last sync with the current time on every
render. After 15 minutes in an open tab each healthy standby is shown as "has not called for a while". The
opposite holds too: a standby that died keeps its green "DNS answers" badge.

Traced.

**Locations**
- `spikehog/panel/web/src/lib/standby.ts:13-41`: loads once and on an event.
- `spikehog/panel/web/src/screens/overview/StandbysCard.tsx:9,13,43-50`: the 15-minute limit.

**Suggested fix.** Poll it on the Overview like the other cards.

**Acceptance criteria**
- [ ] A fake-timer test of 20 minutes with a standby that syncs shows no warning.

#### [SA-M16] Keep the "reload the page" prompt across the login after an update

- **Type:** Bug
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `web`, `update`
- **Estimate:** S

**Problem.** The card remembers the version it was loaded with, to ask for a reload after an update. An update
restarts the panel, which ends every session, so the app goes to the login form and the card is created
again, with the new version. The prompt never shows, and the old scripts go on talking to the new API.

Traced. The test passes because its fake never answers 401.

**Locations**
- `spikehog/panel/web/src/screens/settings/UpdateCard.tsx:65-71,114`.
- `spikehog/panel/sessions.go:14-17`: sessions live in memory.

**Suggested fix.** Build the version into the UI, compare it with the server's after login, and offer the
reload anywhere in the app.

**Acceptance criteria**
- [ ] A test goes through 401 and a login with a new version, and sees the prompt.

#### [SA-M17] Run the web, shell and Go checks before a release

- **Type:** Tech debt
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `ci`
- **Estimate:** M

**Problem.** No workflow runs `npm run check`, shellcheck or the four shell test files. 286 web tests and the
tests of scripts that run as root on users' machines run only when someone remembers. The Go tests run in
`makefile.yml`, but a release does not wait for them: it needs only `govulncheck` and the builds.

`publish` also moves `:latest` without waiting for `archives`. If the archives fail, `:latest` is out and
there is no GitHub release for the version.

**Locations**
- `.github/workflows/spikehog-image.yml:24-52,76-78,140-143,191-193`: the jobs and their `needs`.

**Suggested fix.** Add a `checks` job with the web, shell and `./spikehog/...` Go gates from `CLAUDE.md`. Make
`publish` need `checks` and `archives`.

**Acceptance criteria**
- [ ] A pull request that breaks a web test or a shell test fails.
- [ ] A tag whose tests fail publishes nothing.

#### [SA-M18] Make uninstall and update work with a custom `SPIKEHOG_DIR`

- **Type:** Bug
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `installer`
- **Estimate:** S

**Problem.** The README offers `SPIKEHOG_DIR`, and the installer prints `sh <dir>/install.sh uninstall`. That
script does not look at where it lies, so it acts on `/opt/spikehog`. It says "spikehog stopped" while the
containers keep running, and turns the systemd-resolved stub back on, which then competes for port 53. The
documented update command installs a second copy with the default config into `/opt/spikehog`.

Ran the uninstall with stubs. What Compose does with the second copy is traced.

**Locations**
- `spikehog/install.sh:25`: the default.
- `spikehog/install.sh:566`: the printed command.
- `spikehog/install.sh:830-866`: success although nothing was found.
- `README.md:79-80`: the option.

**Suggested fix**
1. Without the variable, use the script's own directory when `docker-compose.yml` lies next to it.
2. Fail when there is nothing to uninstall.
3. Name the directory in the printed update command.

**Acceptance criteria**
- [ ] `install_test.sh`: the script in `/srv/spikehog` acts on `/srv/spikehog`.
- [ ] Uninstalling where nothing is installed exits non-zero and does not touch systemd-resolved.

#### [SA-M19] Make switching between Docker and native work as documented

- **Type:** Bug
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `installer`
- **Estimate:** M

**Problem.** The README says: uninstall first, your config is kept. Neither direction works:
- **Docker to native:** uninstalling leaves `docker-compose.yml`, which is how the installer recognises a
  Docker install. It refuses every time with the advice to uninstall. Only `--purge` gets out, and that
  deletes the config.
- **Native to Docker:** the kept `config.yml` has `/opt/spikehog/…` paths, which the container does not have.
  DNS answers, but the user's allow and deny lists are not applied, lists are not cached, and the journal stays
  empty.

Ran both: the refusal with stubs, and Blocky with paths that do not exist.

**Locations**
- `spikehog/install.sh:576-596`: `installed_mode` and the refusal.
- `spikehog/install.sh:830-866`: `uninstall` keeps the compose file.
- `spikehog/install.sh:397-406`: an existing config is kept as it is.
- `README.md:105`: the promise.

**Suggested fix.** Remove `docker-compose.yml` on uninstall. When a config is kept, change `/app/` to
`/opt/spikehog/` or back for the mode being installed.

**Acceptance criteria**
- [ ] `install_test.sh` covers both directions, with the paths checked.

#### [SA-M20] Recover from an update request nobody picked up

- **Type:** Bug
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `update`
- **Estimate:** S

**Problem.** The panel offers updates whenever the updater program exists, and takes the request file as
"under way", however old it is. If the updater's job is not loaded (both installers only warn), or a Mac loses
power right after the click, the request stays. Every later attempt answers `update_pending` until someone
deletes the file as root. The launchd job watches the path but does not run at start, so it misses a request
that is already there.

Traced; the launchd behaviour is from its documentation.

**Locations**
- `spikehog/panel/update.go:270-274,292-296,313-316`: no age limit on the request.
- `spikehog/macos/io.github.appstead.spikehog.update.plist:13-16`: `WatchPaths` without `RunAtLoad`.
- `spikehog/install.sh:740-742`, `spikehog/macos/install.sh:372-376`: only a warning.

**Suggested fix.** Add `RunAtLoad`; without a request the updater ends at once. In the panel, take back a
request older than a few minutes that has no status, and say that the updater did not answer.

**Acceptance criteria**
- [ ] A test with an old request allows a new one and shows the reason.

#### [SA-M21] Count only DNS servers in the macOS port 53 check

- **Type:** Bug
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `installer`, `macos`
- **Estimate:** S

**Problem.** `lsof -iUDP:53` also lists programs with a connection to port 53 of another machine: a browser
with its own resolver, a VPN, the system's resolver. The installer then stops with "port 53 is already in use
by …" and asks the user to stop an innocent program. It comes and goes, on installs and on updates.

Ran the command while a client socket was connected to port 53: it was reported.

**Locations**
- `spikehog/macos/install.sh:97-99,169-174`.

**Suggested fix.** Ask for the name too (`-F cn`) and count UDP entries only when their local port is 53 and
there is no `->`.

**Acceptance criteria**
- [ ] `macos/install_test.sh` feeds `lsof` output with a client and with a server; only the server counts.

#### [SA-M22] Keep the user's `TZ` on a Docker update

- **Type:** Bug
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `installer`
- **Estimate:** S

**Problem.** The README tells users whose clock is off to set `TZ` in `.env`. Every update writes the detected
zone over it, and UTC when it detects none, as on some NAS systems. Bedtime schedules, the nightly backup and
the weekly report move by hours without a message.

Ran `write_env` over such a file. `install_test.sh` pins the overwrite.

**Locations**
- `spikehog/install.sh:357-358,422-429`.
- `README.md:357-359`: the advice.

**Suggested fix.** Keep an existing `TZ`; write the detected one only when there is none.

**Acceptance criteria**
- [ ] `install_test.sh`: `TZ=Europe/Kyiv` in `.env` survives a reinstall.

#### [SA-M23] Back off when the Telegram offset cannot be saved

- **Type:** Bug
- **Priority:** Medium
- **Labels:** `audit`, `spikehog`, `telegram`
- **Estimate:** S

**Problem.** The offset of handled button presses is read from disk each round. When it cannot be saved (a full
or read-only SD card), Telegram gives the same press again at once and the round ends without a pause. The
panel then loops through a poll, an answer and an error line, which fills the log on a disk that is already
full and floods Telegram.

Ran against a local fake: 15,605 polls in 2 seconds. A real one is limited by the round trip.

**Locations**
- `spikehog/panel/telegram_bot.go:420,447-461`.

**Suggested fix.** Keep the offset in memory as well, and return `botRetryWait` when saving fails.

**Acceptance criteria**
- [ ] A test with a directory that cannot be written handles the press once and pauses.

---

## Low

#### [SA-L1] Accept a DHCPDECLINE only from the address's own device

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `dhcp` · **Estimate:** S

**Problem.** Any device can decline any address, also one it never had. The owner's renewal is then refused for
an hour. Addresses outside the range are kept too, and the map is cleaned only by a later DISCOVER. Ran: the
owner was refused, and the map held 100,001 entries for a range of 5.

**Locations**
- `spikehog/dhcpd/pool.go:234-246`, `spikehog/dhcpd/handler.go:63-66`.

**Suggested fix.** Accept it only for that device's current lease, offer or reservation, and log it.

**Acceptance criteria**
- [ ] A stranger's DECLINE changes nothing.

#### [SA-L2] Check that an address is free before acking a remembered one

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `dhcp` · **Estimate:** S
- **Depends on:** `SA-H6`

**Problem.** A laptop that asks for the address it had from the old router gets it, even when the neighbour
table shows another device there: only DISCOVER checks that. Ran.

**Locations**
- `spikehog/dhcpd/handler.go:57-62,105-141`, `spikehog/dhcpd/pool.go:192-199`.

**Suggested fix.** Pass `inUse` to `request`, for a device without its own lease or offer of that address. Do
it after SA-H6, or stale entries will refuse good requests.

**Acceptance criteria**
- [ ] A request for an address another device answers on gets a NAK.

#### [SA-L3] Tell a timed-out settings check from bad settings

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `dns` · **Estimate:** S

**Problem.** When the check takes longer than 15 seconds at boot, is killed, or the merged config cannot be
written, good settings are marked as rejected. Blocky runs without the user's upstreams, local names and bypass
protection until the next change or restart. Traced.

**Locations**
- `spikehog/blockyconf/prepare.go:32-46,62-92`.
- `spikehog/cmd/spikehog-dns/main.go`: `validateWith`, `validateTimeout`.

**Suggested fix.** Reject only when the check itself says no. Otherwise start with the settings: a quick exit
still falls back.

**Acceptance criteria**
- [ ] A test with a check that times out starts on the merged config.

#### [SA-L4] Mark a threat as told only once it is delivered

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `notifications` · **Estimate:** S

**Problem.** A device and domain are marked for the day before the message is sent. A failed send, or the limit
of 10 an hour, drops it for the day with only a log line. New devices get an "N more" message; threats do not.
Traced.

**Locations**
- `spikehog/panel/notify_events.go:117-134,240-284`.

**Suggested fix.** Mark after delivery, and send one "more threats, see the panel" at the limit.

**Acceptance criteria**
- [ ] A test whose first send fails tells about the threat in the next round.

#### [SA-L5] Report a DHCP conflict once, not every hour

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `dhcp`, `notifications` · **Estimate:** S

**Problem.** The hourly check gives the conflict a new time, and the panel sends a message whenever the time is
newer: 24 a day while the router's DHCP stays on, with no switch to turn them off. The test repeats the same
time and misses it. Ran on the panel's side.

**Locations**
- `spikehog/panel/dhcp.go:403-414`, `spikehog/dhcpd/server.go:406-424`.

**Suggested fix.** Send when a conflict begins or the server changes, then at most once a day.

**Acceptance criteria**
- [ ] Five hourly statuses with the same server give one message.

#### [SA-L6] Build the Lists screen from the merged config

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `lists` · **Estimate:** S

**Problem.** The screen reads `config.yml` alone. With "block DNS bypass" on for everyone it still says the
`doh` list is for kids only, and the list of newly registered domains is missing. Ran for both.

**Locations**
- `spikehog/panel/lists_handler.go:107-131,151-168`.

**Suggested fix.** Read the groups from the config Blocky runs with (`loadWith`).

**Acceptance criteria**
- [ ] With both settings on, the view shows `doh` for everyone and the new-domains group.

#### [SA-L7] Never shorten extra time with "+30 min" in Telegram

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `telegram`, `kids` · **Estimate:** S

**Problem.** The button sets "kids mode until now + 30 minutes", whatever is set already. Two hours given in
the panel become 30 minutes, and a pause ends. The answer says "30 min added". Traced.

**Locations**
- `spikehog/panel/telegram_bot.go:540-545`.

**Suggested fix.** Count from the end of the extra time running now, and refuse with a reason while the device
is paused.

**Acceptance criteria**
- [ ] Tests for extra time already running and for a paused device.

#### [SA-L8] Claim the weekly report only once it is built

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `report` · **Estimate:** S

**Problem.** The week is marked as done before the report is built, so a query log that is busy at that moment
costs the week's report. Traced.

**Locations**
- `spikehog/panel/report.go:297-313`.

**Suggested fix.** Build it, then claim, then send.

**Acceptance criteria**
- [ ] A test whose first build fails sends the report in the next round.

#### [SA-L9] Keep "Show again" when every anomaly is muted

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `web` · **Estimate:** S

**Problem.** Muting the only finding removes the whole section, and with it the only "Show again". A wrong
click silences that detection for the device until another finding appears. Traced.

**Locations**
- `spikehog/panel/web/src/screens/overview/Overview.tsx:71`, `spikehog/panel/web/src/ui/Anomalies.tsx:107-114`.

**Suggested fix.** Show the section while `muted > 0` too.

**Acceptance criteria**
- [ ] A test with no findings and one muted shows "Show again".

#### [SA-L10] Show errors inside the open dialog

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `web`, `accessibility` · **Estimate:** S

**Problem.** Dialogs open with `showModal`, which puts them above everything, and the page behind them is
inactive. An error shown as a toast is then dimmed behind the backdrop and probably not read out. Saving a
local name or the IoT list has no other message. Follows from the platform's rules; not seen in a browser.

**Locations**
- `spikehog/panel/web/src/ui/Dialog.tsx:25-32`, `spikehog/panel/web/src/styles/screens.css:365-374`.
- `spikehog/panel/web/src/screens/settings/LocalNamesCard.tsx:163-169`: one of the flows.

**Suggested fix.** Show the error inside the dialog, or make the toasts a `popover` that opens above it.

**Acceptance criteria**
- [ ] A failed save in a dialog shows its reason inside the dialog.

#### [SA-L11] Confirm before removing a notification channel

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `web`, `notifications` · **Estimate:** S

**Problem.** One click on the bin next to "Test" removes the channel, with the bot token and the list of
people. The token cannot be read back. Tokens, passkeys and local names all ask first. Traced.

**Locations**
- `spikehog/panel/web/src/screens/settings/NotificationsCard.tsx:102,232-240`.

**Suggested fix.** Use `ConfirmDialog`.

**Acceptance criteria**
- [ ] A test clicks the bin, and nothing is removed before the confirmation.

#### [SA-L12] Reload the journal with the current filter after a rule change

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `web`, `journal` · **Estimate:** S

**Problem.** "Undo" stays for some seconds and reloads with the filter from when the rule was made. If the
filter changed meanwhile, the old one's rows appear under the new one. The open row is not reset either, so
live mode can stay paused for a row that is gone. Traced.

**Locations**
- `spikehog/panel/web/src/screens/journal/Journal.tsx:177,366`.

**Suggested fix.** Read the filter from a ref when reloading, and close a row that is no longer in the list.

**Acceptance criteria**
- [ ] A test undoes a rule after a filter change, and the request has the new filter.

#### [SA-L13] Name the wrong field for a mistyped DHCP address

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `dhcp`, `web` · **Estimate:** S

**Problem.** `192.168.0`, or a network without `/24`, fails while the JSON is read. The answer is a general 400
instead of `bad_dhcp` with a field, so the form shows "unexpected answer" and marks nothing. Traced.

**Locations**
- `spikehog/panel/dhcp.go:222-234`, `spikehog/panel/server.go:615-627`.
- `spikehog/panel/web/src/screens/settings/DhcpCard.tsx:363-377`.

**Suggested fix.** Take strings in the handler, and answer `bad_dhcp` with the field that does not parse.

**Acceptance criteria**
- [ ] A test sends `192.168.0` as the router and gets 422 with `field: "router"`.

#### [SA-L14] Let `SPIKEHOG_PANEL_TLS_LISTEN` survive on Docker and macOS

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `installer` · **Estimate:** S

**Problem.** The README documents the variable. Compose does not pass it on, and an edit of the compose file is
overwritten by the next update. On macOS a reinstall writes a new plist and keeps only the port and the host
names. "Off" silently becomes "on" again. Traced.

**Locations**
- `spikehog/docker-compose.yml:38-41`, `spikehog/macos/install.sh:266-276,360-363`, `README.md:286-287`.

**Suggested fix.** Pass it on in Compose with an empty default, and keep it on macOS like the host names.

**Acceptance criteria**
- [ ] The installer tests keep `off` across a reinstall on both.

#### [SA-L15] Check the panel's real port on a native Linux update

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `installer` · **Estimate:** S

**Problem.** With the panel moved to another port through `systemctl edit`, as the README describes, an update
still checks 8080 and stops when another program uses it. Ran with stubs.

**Locations**
- `spikehog/install.sh:229-231`: the fixed port.
- `spikehog/install.sh:757-763`: `panel_port` knows the real one.

**Suggested fix.** Use `panel_port` in native mode.

**Acceptance criteria**
- [ ] `install_test.sh`: panel on 8081 and 8080 busy passes the check.

#### [SA-L16] Sign the releases the root updater installs

- **Type:** Security · **Priority:** Low · **Labels:** `audit`, `spikehog`, `update`, `security` · **Estimate:** M

**Problem.** `SHA256SUMS` lies in the same release as the archives. It finds a broken download, not a changed
release: whoever can edit a release runs code as root on every native install that updates. Traced.

**Locations**
- `spikehog/update.sh:120-133`, `spikehog/install.sh:656-669`, `spikehog/macos/install.sh:199-206`.
- `.github/workflows/spikehog-image.yml:190-218`.

**Suggested fix.** Sign `SHA256SUMS` with a key kept outside the repository, and check it in `update.sh` with a
public key that ships with the install.

**Acceptance criteria**
- [ ] `update_test.sh`: an archive with matching checksums and a wrong signature is refused.

#### [SA-L17] Restore the "Bypass protection" heading in the README

- **Type:** Tech debt · **Priority:** Low · **Labels:** `audit`, `spikehog`, `docs` · **Estimate:** S

**Problem.** The quarantine commit (`03926982`) dropped the heading. Three links lead nowhere, and the section
reads as part of "Quarantine".

**Locations**
- `README.md:402`: where it belongs. `README.md:30,43,362`: the links.

**Suggested fix.** Put `## Bypass protection` back.

**Acceptance criteria**
- [ ] The three links lead to the section.

#### [SA-L18] Make the documented shellcheck gate pass

- **Type:** Tech debt · **Priority:** Low · **Labels:** `audit`, `spikehog`, `ci` · **Estimate:** S

**Problem.** `CLAUDE.md` lists `shellcheck -s sh spikehog/macos/*.sh` as a gate. It fails on
`install_test.sh`: SC2034 for variables the sourced installer reads, SC1091 and SC2329. A gate that is always
red gets ignored, and SA-M17 needs it green.

**Locations**
- `spikehog/macos/install_test.sh:10,12,122,172,176`.

**Suggested fix.** Add `shellcheck` directives with their reasons, as other scripts here have, or narrow the
gate to the scripts that ship.

**Acceptance criteria**
- [ ] The command from `CLAUDE.md` exits 0.

#### [SA-L19] Check the macOS firewall after a panel update

- **Type:** Bug · **Priority:** Low · **Labels:** `audit`, `spikehog`, `macos`, `update` · **Estimate:** S
- **Confidence:** low. A panel update on a Mac with the firewall on, then a query from another device, would
  settle it.

**Problem.** The installer lets the programs through the firewall; the updater replaces them and does not. If
macOS ties the permission to the old program, the network loses DNS while the update says `done`, because the
health checks ask only on the machine itself.

**Locations**
- `spikehog/macos/install.sh:379-391`, `spikehog/update.sh:153-161,172-177`.

**Suggested fix.** If confirmed, add the programs to the firewall again after `put`.

**Acceptance criteria**
- [ ] After a panel update with the firewall on, another device gets answers.

---

## Seen, without a card

- **A pause of all blocking also lifts schedules, device pauses, IoT and quarantine**
  (`spikehog/rulesresolver/resolver.go:139-141`). It is documented and tested, but a parent who pauses blocking
  for 5 minutes also ends bedtime for 5 minutes. A product decision.
- **`HttpsCard`** keeps its skeleton without an error when the session or the preferences fail to load.
- **A standby's "Sync now" or a restore** mounts every settings card again and drops text not saved yet.
- **The neighbour cache** (`spikehog/neigh/cache.go:67-71`) drops read errors without a log line, so profiles
  by MAC address can stop working without a trace.
