# spikehog — feature ideas, round 2

Candidates after the first roadmap (`roadmap.md`, features 1–13, all done). Each one names why it is worth doing,
how it fits the current code, what "done" means, the effort and the risks. Estimates are working days for one
developer, gates included. Nothing here is scheduled yet; a feature that is picked gets its own plan in this
directory.

Already there, so not proposed again: SafeSearch and YouTube Restricted for the kids profile
(`rulesresolver/safesearch.go`), one-off schedule overrides for kids devices (`panel/schedule.go`).

## Order

| # | Feature | Group | Effort | Why now |
|---|---------|-------|--------|---------|
| 1 | [Automatic device names](#1-automatic-device-names) | Usefulness | 1–2 d | Where the router gives no names, the panel shows bare addresses |
| 2 | [Built-in DHCP server](#2-built-in-dhcp-server) | Adoption | 3–5 d | Many ISP routers do not let the user change the DNS they hand out |
| 3 | [Standby spikehog](#3-standby-spikehog) | Reliability | 3–4 d | One Raspberry Pi is the network's single point of failure |
| 4 | [Telegram messages with buttons](#4-telegram-messages-with-buttons) | Usefulness | 2 d | A notification asks for a decision the user must open the panel for |
| 5 | [English interface](#5-english-interface) | Adoption | 3 d | The README is English, the UI Ukrainian only |
| 6 | [Nightly backups](#6-nightly-backups) | Reliability | < 1 d | A backup exists only when someone remembers to download it |
| 7 | ["Why does this site not work?"](#7-why-does-this-site-not-work) | Usefulness | 1 d | The most common support question for any DNS blocker |
| 8 | [Pause any device](#8-pause-any-device) | Usefulness | < 1 d | "Dinner, phones offline" works today only for kids devices |
| 9 | [Slow DNS alert](#9-slow-dns-alert) | Reliability | 1 d | A slow upstream feels like "the internet is slow", and nothing says why |

Recommended first: **1 → 2 → 3**. 1 makes everything already built easier to read (journal, quarantine, report),
2 removes the most common reason an install never starts filtering, 3 closes the worst failure: the whole network
offline because one board died.

---

## 1. Automatic device names

**Done.** Brands from `spikehog/oui` (an embedded table of the IEEE MA-L blocks of 83 household brands, built by
`spikehog/oui/gen` from `brands.txt`): ~60 KB in memory once a device list is read, 86 KB of binary. The Settings
line on whether the router answers PTR was left out: the device list shows the router's names where it does.

**Why.** The installers already point Blocky's `clientLookup` at the router, so a device gets a name when the
router answers reverse DNS (PTR). Many ISP routers do not, or answer with nothing useful. Those devices stay
`192.168.1.37` in the journal, the quarantine list and the weekly report until the user names each one.

**How.**

- *Names from the router.* Nothing new to configure: `clientLookup.upstream` is written at install, and the panel
  reads `client_name` from the query log. Settings show whether the router answers PTR at all.
- *Vendor from the MAC address.* An embedded, trimmed IEEE OUI table (MA-L prefix → short vendor name: Apple,
  Samsung, TP-Link…), sorted for binary search and loaded lazily. MACs come from `neigh` already.
  A locally administered MAC (the private Wi-Fi address of iOS, Android and Windows) has no vendor; the UI says
  "приватна адреса" instead of guessing.
- Order shown: the user's name → the router's name → "<vendor> device" → the address. The user's name always
  wins and is never overwritten.
- Later, not in this step: passive mDNS names (`_device-info._tcp`), if PTR coverage turns out poor.

**Done when.**

- On a router that does not answer PTR, a new device shows its vendor instead of a bare address.
- A device with a private Wi-Fi address shows "приватна адреса", never a wrong vendor.
- The panel's memory stays within its budget on a Raspberry Pi (measured before and after).

**Risks.**

- Private Wi-Fi addresses have no vendor, so many phones gain nothing from this step alone.
- The OUI table grows the binary; keep it trimmed (top vendors) and measure.

## 2. Built-in DHCP server

**Done.** `spikehog-dhcp` (`spikehog/dhcpd`, `spikehog/dhcpconf`) runs as a child of `spikehog-dns` once the panel
creates `data/dhcp`; the wizard is a card in Settings, fixed addresses are in the device cards. It needs only
`CAP_NET_BIND_SERVICE` (`IP_PKTINFO` instead of raw sockets), so compose needs no `NET_RAW`. The conflict
notification has no switch of its own: it goes to every configured channel. DHCP settings and leases are not
in a backup. Tested in an isolated Docker network with busybox `udhcpc` and `udhcpd`; not yet on real routers.

**Why.** spikehog works only when the router hands out its address as the DNS server. Many ISP routers lock that
field. Pi-hole and AdGuard Home ship a DHCP server for this reason: turn the router's DHCP off, let spikehog do it.
Device names come with it (the DHCP host name).

**How.**

- Off by default; turned on only through a wizard in the panel.
- Runs outside the panel: the rule "DNS keeps working when the panel fails" applies to DHCP too, since expired
  leases take devices off the network. Either its own binary `spikehog-dhcp`, supervised like `spikehog-dns`, or a
  child of `spikehog-dns`. The panel writes its settings to `data/`, the DHCP side reads them.
- Library: `github.com/insomniacslk/dhcp` (BSD-3-Clause, used by CoreDHCP); a new dependency in `go.mod`.
- Settings: address range, gateway, lease time (default 12 h, so a short crash does not drop anyone), static
  leases by MAC taken from `devices.json`. The DNS option is this machine's address.
- Leases in `data/dhcp/leases.json`, written atomically, kept across restarts.
- Conflict check before enabling: send DHCPDISCOVER and listen for offers. The wizard refuses while another server
  answers ("вимкніть DHCP на роутері"). After that, an hourly check, with a notification on conflict.
- Platforms: Docker (host network, `CAP_NET_BIND_SERVICE` and `NET_RAW` in compose) and native Linux (unit
  capabilities). Not macOS at first: laptops sleep, and `bootpd` is in the way.
- Turning it off shows the router steps to undo, as the setup wizard does for DNS.

**Done when.**

- On a network with the router's DHCP off, a new device gets an address, the gateway and spikehog as DNS.
- With the router's DHCP still on, the wizard refuses and says why.
- Killing the DHCP process: it restarts and reissues the same leases; devices that already have one keep working.

**Risks.**

- Two DHCP servers break a network, so the conflict check is a precondition, not an extra.
- Wrong subnet settings take devices offline. The wizard proposes values read from the current network and checks
  them before saving.

## 3. Standby spikehog

**Done.** `GET /api/sync` (`panel/sync.go`) answers a token of the new `sync` scope with the backup document
and a hash; a standby (`panel/standby.go`, Settings → Резервний сервер) pins the primary's CA at pairing,
polls every 5 minutes and restores as a mirror (what the primary lacks, it loses; preferences stay its own).
The backup format is now version 2 (quarantine mode, kids overrides); version 1 still restores. The primary
keeps its standbys in memory, so after a restart one shows again at its next sync. Pause is not synced.

**Why.** If the board running spikehog dies, the whole network loses DNS. A second install (a NAS, an old laptop)
that the router hands out as the second DNS server keeps the network up.

**How.**

- Pairing: on the primary, create an access token with a new read-only `sync` scope (`tokens.go` already has
  scopes). On the standby, install normally, then choose "Резервний сервер" and paste the primary's address and
  the token. The standby pins the primary's panel CA fingerprint at pairing and calls it over HTTPS.
- `GET /api/sync` on the primary returns the backup document (`backup.go`: format `spikehog-backup` plus its
  version) and its hash. The standby polls every 5 minutes and applies a changed document through the existing
  restore path.
- The standby's panel is read-only for synced parts, with a banner "Налаштування керуються з <primary>".
- The primary's overview shows the standby: last sync, version, whether it answers DNS.
- Each node keeps its own query log. The report and the journal say which node they show.
- Clients do not use the second DNS server only as a fallback: many query both. So both nodes must filter alike,
  which is what the sync guarantees.

**Done when.**

- Stopping the primary leaves DNS working through the standby, with the same rules and profiles.
- A rule added on the primary reaches the standby within 5 minutes.
- Nodes running different backup format versions refuse to sync and say "оновіть обидва".

**Risks.**

- A leaked `sync` token reads the whole configuration (no secrets: the backup carries none). It is revocable like
  any token.
- Schedules and overrides are time-based. Both nodes need correct clocks; the standby reports clock skew.

## 4. Telegram messages with buttons

**Done.** `panel/telegram_bot.go` polls `getUpdates` while a Telegram channel is set (not on a standby) and keeps
the offset in `panel/telegram.json`. Buttons: a new device in quarantine (Дозволити / Лишити в карантині) and a
new event, bedtime on a kids device (`panel/kids_time.go`, "+30 хв"). There is no "Вимкнути на 10 хв": pausing
the whole network from a threat message is the wrong answer to a threat. Callback data is a random message id
and a button index; the actions live in memory, so a restart makes the buttons of earlier messages say they
no longer work. Settings show a poll that Telegram refuses (webhook or another reader, a bad token) and keep
an optional list of Telegram users who may press.

**Why.** A notification such as "новий пристрій" or "дитина просить ще часу" asks for a decision, and today the
user has to open the panel to make it.

**How.**

- The Telegram channel exists (`notify.go`). Messages get an inline keyboard:
  - new device: "Дозволити" / "Лишити в карантині";
  - kids device: "+30 хв";
  - blocking: "Вимкнути на 10 хв".
- Each button carries a random one-time id (`callback_data`, at most 64 bytes) that maps to a pending action. It
  expires after an hour and works once.
- The panel reads answers with `getUpdates` long polling: outbound only, nothing reaches the panel from outside.
  It polls only while a Telegram channel is set and keeps its offset in `data/panel/`.
- Callbacks are accepted only from the configured chat. Actions run through `Ops`, like the HTTP API and MCP do.
  The message is edited to "Дозволено о 21:04".
- ntfy stays one-way: its action buttons would need the panel reachable from the internet.

**Done when.**

- "Дозволити" on a new-device message takes the device out of quarantine, once; a second press says it is done.
- A callback from another chat, or with an expired id, changes nothing.

**Risks.**

- In a group chat anyone can press a button. The settings recommend a private chat, and an optional allowlist of
  Telegram user ids.
- A bot with a webhook set elsewhere cannot use `getUpdates` (Telegram answers 409); the settings show that error.

## 5. English interface

**Done.** `panel/web/src/i18n`: `uk/` holds the keys per screen group, `en/` is typed from it; `t()` and `tRich()`
at render time, plurals picked by `Intl.PluralRules`, numbers and dates by the language's locale. The language is
`preferences.json`'s `language` (*Settings → Language*), else the browser's; the first setup saves it. Server
texts (notifications, the weekly report, Telegram's buttons and answers) follow it through `tr()` in
`panel/lang.go`; an install from before the setting stays Ukrainian. The README names the English labels.

**Why.** spikehog lives on GitHub with an English README, but the UI is Ukrainian only. That limits who can use it.

**How.**

- No library (bundle size, `default-src 'self'`). `src/i18n/uk.ts` is the source of truth; `en.ts` is typed from
  it, so a missing key is a compile error. `t(key, params)`, with plurals through `Intl.PluralRules`
  (`lib/plural.ts` today covers Ukrainian only).
- Language: from the browser first, then a choice in Settings saved in `preferences.json`.
- Server-side text in Ukrainian today (the weekly report, notifications) follows the same preference, through a
  small map in Go.
- `CLAUDE.md` ("UI text in Ukrainian, no i18n yet") and `panel.md` are updated.

**Done when.**

- Every screen works in both languages with no overflowing labels (checked on a phone width).
- A test fails when a key exists in one language only.

**Risks.**

- Moving several hundred strings at once breaks things quietly. Do it per screen, with the screen's tests updated
  in the same commit.

## 6. Nightly backups

**Done.** `panel/nightly_backup.go` writes the backup document once a day from 03:00 local time (a machine that
was off then writes it at the first round after, every 10 minutes) to `data/panel/backups/`, mode `0600`, and
keeps the last 7; a write that fails is logged and tried again the next day. `GET /api/backup/nightly` lists
them and `GET /api/backup/nightly/file?name=` serves one, only by its exact name. *Settings → System →
Nightly backups* downloads one or restores it through the same question and `POST /api/backup` as a chosen
file, so a standby refuses it as before.

**Why.** A backup exists only if someone downloads it by hand.

**How.**

- A background job at 03:00 local time writes the same document as the manual backup to
  `data/panel/backups/spikehog-backup-YYYY-MM-DD.json` (mode `0600`) and keeps the last 7.
- It holds no secrets: the backup already leaves out notification secrets, the CA key and passkeys.
- Settings → Система lists them, and a "Відновити" button uses the existing restore flow.

**Done when.** After a night, a backup is listed and restores, and the eighth day deletes the oldest.

**Risks.** Disk use on small SD cards: each file is bounded and only 7 are kept.

## 7. "Why does this site not work?"

**Done.** `GET /api/check/site?domain=&device=` (`panel/sitecheck.go`). The device's own settings are decided by
`rulefile.Client.Decide`, which `rulesresolver` now acts on too, read from the profiles file the panel writes;
the rules and lists by Blocky's `POST /api/query`, asked once per client name the device has (an `id-<name>.`
Host header, Blocky's client id), so its list groups are the device's. Those lookups show in the journal as
queries from the panel's machine. *Lists* has the card; a blocked journal row opens it with its domain and
device. The fix follows the cause: allow for every device (a list), remove the rule, add to the device's IoT
list, approve the quarantined device, or +30 min against the schedule; there is no per-device allow rule.

**Why.** "A site does not open" is the first question every DNS-blocker user asks. Today the answer takes digging
through the journal.

**How.**

- In Rules or the journal: enter a domain and, optionally, a device.
- The answer names who decides:
  - a blocklist group (Blocky's `POST /api/query` in `docs/api/openapi.yaml` gives the reason);
  - the user's own rule;
  - the device's profile, a category or the schedule right now.
  The per-device part reuses the `rulesresolver` decision code, so the panel and DNS cannot disagree.
- From the answer: "Дозволити для всіх" or "Дозволити для цього пристрою".
- For domains already visited, the journal shows the query log's `Reason`. This tool also covers what-if checks.

**Done when.** For a domain blocked by a list, a rule, a category and a schedule, each answer names the right
cause, and "Дозволити" makes the next lookup pass.

**Risks.** None beyond keeping one decision implementation, which the shared code ensures.

## 8. Pause any device

**Done.** A pause is the `blocked` override, now on any device (more time stays a kids device's); the panel
writes `pause <client> <Unix seconds>` lines to the profiles file for the device's MAC address and addresses,
and `rulefile.Client.Decide` blocks a paused client before anything else (`pause` in the journal and the site
check). `POST /api/devices/pause {kind, minutes}` pauses a kind, 0 resumes it. The router (the default
route's gateway, Linux only) and spikehog's own machine carry a `role` in `GET /api/devices`: a pause by kind
leaves them out, and the UI asks twice before pausing one; `you` names the browser's device, and the UI warns
before pausing it. Lengths: 15 min, 30 min, 1 h, 2 h.

**Why.** "Dinner, all phones offline" is a common household wish. Overrides exist, but only for kids devices
(`schedule.go`: `ErrBadOverride` names that limit).

**How.**

- Allow the `rulefile.ModeBlocked` override on any device, for 1 minute to `maxOverride` (12 h).
- The device card gets a "Пауза" button; a group pause covers the devices of a chosen kind (phones, tablets, TVs).
- The panel warns when the device being paused is the one the request comes from. The panel stays reachable by
  IP address, so the user cannot lock themselves out.

**Done when.** A paused device gets no answers until the time ends or "Відновити" is pressed; the others are
unaffected.

**Risks.** Pausing the router or the NAS by mistake. Those device kinds need a second confirmation.

## 9. Slow DNS alert

**Done.** `slow_dns.go`: every 5 minutes `QueryLog.UpstreamSpeeds` reads each upstream's 95th percentile (nearest
rank, in SQL) over the last 15 minutes of `RESOLVED` answers, by the upstream the reason names; above 300 ms
in two rounds in a row with at least 30 answers it is slow. One `slowDns` notification per slow spell, under the
hourly cap; `GET /api/dns/speed` gives the overview its hint, with a link to the settings. A fast round ends
the spell. Not verified against a delayed upstream end to end: the unit tests feed the query log instead.

**Why.** DNS that answers in 800 ms feels like "the internet is slow", and nothing tells the user it is the
upstream.

**How.**

- The query log already stores `DurationMs` and a `Reason` that names the upstream used
  (`querylog/database_writer.go`).
- Every 5 minutes, compute the p95 duration of resolved (non-cached) answers over the last 15 minutes, per upstream.
- Two slow rounds in a row (p95 above 300 ms) trigger:
  - a notification event `slowDNS`, rate limited like the others;
  - an overview hint naming the slow upstream, with a link to the upstream settings.

**Done when.** With an upstream delayed artificially, one notification arrives within 10 minutes and the overview
names that upstream; it stops when the delay ends.

**Risks.** Thresholds that are too eager cause noise. Start conservative and count a round only above a minimum
number of queries.

---

## Considered and not recommended

- **Daily time limits per app** ("2 hours of TikTok"). DNS cannot measure time: apps keep connections open for
  hours after one lookup, so the limit would be wrong and parents would stop trusting it.
- **A "blocked" page in the browser.** Impossible for HTTPS without intercepting certificates, which would undo
  the trust the panel's own CA is careful to limit.
- **Protection away from home (VPN).** A separate product with its own security and support load.
