# spikehog — feature ideas

Candidate features after the native installs (macOS, Linux) and device export/import. Each one names why it is worth
doing, how it fits the current code, what "done" means, the effort and the risks. Estimates are working days for one
developer, gates included. Nothing here is scheduled yet; a feature that is picked gets its own plan in this
directory.

## Order

| # | Feature | Group | Effort | Why now |
|---|---------|-------|--------|---------|
| 1 | [Bypass protection](#1-bypass-protection) | Usefulness, security | 1–2 d | The kids profile is only as good as the bypasses it closes |
| 2 | [Schedules for the kids profile](#2-schedules-for-the-kids-profile) | Usefulness | 2–3 d | The most asked-for parental control |
| 3 | [Categories for the kids profile](#3-categories-for-the-kids-profile) | Usefulness | 1–2 d | Social, games, gambling: lists exist already |
| 4 | [Notifications](#4-notifications) | Usefulness, security | 2 d | A dead DNS server takes the whole network offline, silently |
| 5 | [Quarantine for new devices](#5-quarantine-for-new-devices) | Security | 1–2 d | Guests and unknown devices start restricted |
| 6 | [Allowlist-only profile for IoT](#6-allowlist-only-profile-for-iot) | Security | 2 d | TVs and cameras phone home; give them only what they need |
| 7 | [Newly registered domains](#7-newly-registered-domains) | Security | < 1 d | Most phishing lives on domains days old |
| 8 | [Anomaly detection](#8-anomaly-detection) | Security | 3–4 d | Malware and DNS tunnels show up in the query log first |
| 9 | [HTTPS for the panel](#9-https-for-the-panel) | Security | 2–3 d | The password crosses Wi-Fi in plain text today |
| 10 | [Passkeys](#10-passkeys) | Security | 2–3 d | No password to steal or guess |
| 11 | [Local names](#11-local-names) | Usefulness | 1 d | `nas.home` instead of an IP address |
| 12 | [Weekly report](#12-weekly-report) | Usefulness | 1–2 d | What happened, without opening the panel |
| 13 | [One-click update](#13-one-click-update) | Usefulness | 3 d | Updates today need a terminal |

Recommended first: **1 → 2 → 4**. 1 makes the kids profile hold, 2 is what parents ask for first, 4 tells someone
when the network has lost its DNS.

---

## 1. Bypass protection

**Why.** spikehog filters only the queries that reach it. A browser with its own DNS-over-HTTPS (DoH), Firefox's
built-in DoH, iCloud Private Relay or a device with hard-coded DNS goes around it, and the kids profile with it.

**How.**

- *Canary domains*, answered NXDOMAIN by `rulesresolver` for every client:
  - `use-application-dns.net`: Firefox turns its default DoH off in a network that answers NXDOMAIN for it
    (Mozilla's documented signal);
  - `mask.icloud.com` and `mask-h2.icloud.com`: Apple devices then report that Private Relay is unavailable on this
    network and use its DNS (Apple's documented signal for networks that must filter).
- *Known DoH servers* blocked by a new denylist group, `doh`. hagezi publishes one; check the exact list URL and
  its format when implementing.
  - The group goes into `spikehog-kids`, and optionally `default` through a setting ("Блокувати обхід DNS").
  - Setting it for everyone can break a work laptop whose VPN uses DoH. That is why it is a switch, off by default
    for `default`.
- *Hard-coded resolvers* (`8.8.8.8:53`) cannot be stopped by DNS. The panel explains it and links a router guide:
  redirect or block outbound port 53 except from spikehog.
- The setup check (`/api/check`) gains a line: "this browser uses its own DNS". The UI resolves a unique name under
  a domain only spikehog answers, and reports when the answer did not come from spikehog.

**Done when.**

- On a kids device, Firefox with DoH left at its default and Safari with Private Relay on both get filtered answers.
- `dns.google` is blocked for kids devices.
- The canary answers are pinned by `rulesresolver` tests.

**Risks.**

- Blocking DoH for everyone breaks some corporate VPN clients; it stays opt-in for `default`.
- Apple's and Mozilla's signals can change; tests pin today's names.

## 2. Schedules for the kids profile

**Why.** "No internet after 22:00 on school nights" is the first thing parents ask for. Today the kids profile is
on or off.

**How.**

- A schedule per kids device, or per group of kids devices: weekly time ranges with a mode.
  - The first modes are `blocked` (everything answers NXDOMAIN except an allowlist, e.g. school sites) and
    `kids` (the normal profile).
  - The schedule is stored in `devices.json` next to the profile.
- `rulesresolver` decides from the current time, in the time zone of the spikehog host. A schedule written to the
  profile file is a new profile line format (`schedule …`) parsed by `rulefile`, so the decision stays in the DNS
  path and does not depend on the panel being up.
- A "pause / extend 30 min" button on the device card writes a temporary override with an end time.
- Answer TTL for scheduled devices stays short (`blockTTL: 1m`), so a block takes effect within a minute.

**Done when.**

- A device blocked 22:00–07:00 resolves nothing in that window and everything else as `kids` outside it.
- An override ends by itself.
- A DST change is covered by a test (Europe/Kyiv).

**Risks.** Clock skew on the host; the time zone of the host must be right. The panel's setup check can show the
host's time.

## 3. Categories for the kids profile

**Why.** "Adult" is one category. Parents also want social networks, games, gambling or video blocked for a child,
or at bedtime.

**How.**

- New denylist groups in `config.yml` (`social`, `gaming`, `gambling`, `video`), loaded lazily: a group no client
  uses costs no memory. Pick lists that exist and stay maintained (hagezi, oisd), and check their URLs and sizes on
  a Raspberry Pi with 1 GB.
- Per kids device, a set of categories. Blocky's client groups are static, so `rulesresolver` maps a device to a
  client name such as `spikehog-kids-social-gaming`, with one `clientGroupsBlock` entry per combination. Generate
  the entries in the panel's `settings.yml` overlay (`blockyconf`); changing categories restarts Blocky like any
  other setting.
- With 4 categories that is 16 groups at most, which is fine.

**Done when.**

- A kids device with `social` cannot resolve `instagram.com`; one without it can.
- Memory with all categories loaded is measured and written down.

**Risks.**

- Large lists cost memory on small boards; measure before shipping them on by default.
- Lists over-block; the journal's "why blocked" must name the category.

## 4. Notifications

**Why.** If spikehog stops answering, every device loses the internet and nobody knows why. A new device or a
threat hit is worth knowing about too.

**How.**

- Channels: Telegram bot (token + chat id) and ntfy (topic URL); both are one HTTPS POST. Set in Settings, with a
  "send a test" button. Secrets are stored like the access tokens (`0600`), never returned by the API.
- Events:
  - a new device joined (from `Ops.syncDevices`);
  - a device hit the `threats` group (from the query log, deduplicated per device and domain per day);
  - the DNS server did not answer the panel's own check twice in a row (the panel already probes it, `checkDNS`).
- A dead *machine* cannot report itself. The README points to a free external check (e.g. a ping monitor on the
  router) for that case.
- Rate limit per event type; notifications never block the DNS path, since they are sent by the panel.

**Done when.**

- Stopping Blocky sends one message within a minute and one "back up" message when it answers again.
- A new device sends one message with its name or address.
- Secrets never appear in logs or API answers.

**Risks.**

- Outbound HTTPS from the panel is a new egress. Only the configured host is called: no user-supplied URL beyond
  the ntfy topic, which is validated (HTTPS, no private addresses).

## 5. Quarantine for new devices

**Why.** A device nobody recognises (a guest, a neighbour on a leaked Wi-Fi password, a new smart plug) gets full
access today.

**How.**

- A setting: "Нові пристрої — в карантин".
- A device seen for the first time gets the profile `quarantine` (threats and ads blocked, plus anything the user
  chooses) until it is named or approved on the devices page. The existing "new device" banner gains "Дозволити".
- Profile logic is in `rulesresolver` already (`kids`); `quarantine` is one more profile value in `rulefile`.

**Done when.** With the setting on, a new device is filtered by the quarantine groups at once, and approving it
moves it to `standard`.

**Risks.**

- A device whose MAC address rotates (see the MAC note in the README) comes back as new and quarantined. The banner
  says so, and naming it again is one click.

## 6. Allowlist-only profile for IoT

**Why.** TVs, cameras and plugs talk to many trackers and to things they do not need. Samsung TVs often show a third
of their queries blocked.

**How.**

- Profile `iot`: only domains on the device's allowlist resolve.
- A *learning* mode records what the device queries for a week and proposes the allowlist. The user reviews it, and
  learning switches off.
- `rulesresolver` handles the profile; per-device allowlists live in `devices.json` and are rendered to a rule file
  like the panel rules.

**Done when.** A TV in `iot` resolves its streaming domains and nothing else, and learning produces a list the user
can edit.

**Risks.** Updates of the device need new domains; the journal shows "blocked by IoT profile" so the user can add
them.

## 7. Newly registered domains

**Why.** Phishing and malware campaigns mostly use domains registered days before. Blocking domains younger than
~30 days stops many attacks before the threat feeds list them.

**How.**

- A denylist group `nrd` with a maintained NRD list (hagezi publishes NRD lists of several age windows; pick one and
  check its size).
- Off by default, a switch in Settings.
- The journal names the group, so a new legitimate site is easy to allow.

**Done when.** The switch adds the group to `default` through the settings overlay, and the journal shows "newly
registered domain".

**Risks.** False positives on brand-new legitimate sites; the allowlist covers them.

## 8. Anomaly detection

**Why.** Infected devices and DNS tunnels leave marks in DNS before anything else: bursts of NXDOMAIN (domain
generation algorithms), very long random subdomains (data exfiltration), sudden query floods.

**How.**

- A background pass in the panel over the last 10 minutes of the query log. Its reads are bounded and use the
  rowid window like `Activity`.
- Heuristics per device:
  - NXDOMAIN share and count;
  - subdomain length and entropy;
  - queries per minute against the device's own baseline.
- Findings appear on the overview and on the device card, and go out as a notification (#4).
- Thresholds are conservative; a finding links to the journal filtered to that device.

**Done when.** Synthetic DGA and tunnel traffic in a test log raises a finding, and a week of normal traffic from a
real home raises none.

**Risks.** False alarms erode trust. Ship it as "information", and tune it on real logs first.

## 9. HTTPS for the panel

**Why.** The panel is plain HTTP on the LAN: anyone on the same Wi-Fi who can sniff traffic sees the password and
session cookies.

**How.**

- On first start, generate a local CA and a certificate for the host's address and names (`SPIKEHOG_PANEL_HOSTS`),
  stored in the data directory.
- Serve HTTPS on 8443 and redirect 8080 to it once the user has trusted the certificate.
- The installer prints the certificate's fingerprint. The setup screen shows it too and explains how to trust the
  CA on a phone.
- Cookies get `Secure` on HTTPS; HSTS only after the user opts in, so a broken certificate never locks them out.

**Done when.** The panel works over HTTPS with the generated certificate, the cookie is `Secure`, and plain HTTP
only redirects.

**Risks.**

- Trusting a local CA on phones is fiddly. HTTP stays available until HTTPS is confirmed working, and the guide
  covers iOS and Android.

## 10. Passkeys

**Why.** A passkey (Touch ID, Face ID, Windows Hello, a security key) cannot be phished or guessed, and nobody has
to remember a password.

**How.**

- WebAuthn registration and login in the panel (a maintained Go WebAuthn library).
- The password stays as a fallback; `reset-password` also removes passkeys.
- WebAuthn needs a secure context: HTTPS (#9), or `localhost`. So this follows #9.

**Done when.** A user can add a passkey in Settings and log in with it, the rate limiter covers it like the
password, and a reset revokes it.

**Risks.** Depends on #9; the relying party id must match the host name the user opens.

## 11. Local names

**Why.** `http://nas.home` is easier than `192.168.0.10`, and devices can reach each other by name.

**How.**

- Blocky has `customDNS` (`config/custom_dns.go`). The panel edits a mapping of name → address in its settings
  overlay.
- Names under one local suffix (`home` or `lan`, chosen in Settings).
- Validation: a private address and a valid name. A change restarts Blocky like any setting.

**Done when.** A name added in the panel resolves on every device within seconds of the restart.

**Risks.** None worth noting; keep the suffix out of public TLDs.

## 12. Weekly report

**Why.** A short weekly summary keeps the user aware without opening the panel.

**How.**

- Built from the query log over 7 days: queries, blocked share, top blocked domains, threats per device, new
  devices, anomalies (#8).
- Delivered through the notification channels (#4) and shown on the overview.
- The log kept for 1 day gives a partial report, and the report says so.

**Done when.** A report is sent once a week at a chosen hour, with numbers matching the journal.

**Risks.** Queries over 7 days on a Raspberry Pi: use the rowid window and measure the time.

## 13. One-click update

**Why.** Updating needs a terminal today (`curl … | sh`, or `docker compose pull`).

**How.**

- The panel checks the GitHub releases (one request a day, opt-out) and shows "оновлення доступне".
- *Native installs:* a small privileged helper does the update. It cannot be the panel, which runs unprivileged
  and must stay so:
  - it is a systemd path unit or a launchd job watching a request file the panel writes;
  - it downloads the archive, verifies `SHA256SUMS`, swaps `bin/`, restarts, and rolls back when the health checks
    fail.
- *Docker:* show the command; the panel has no Docker socket and must not get one.

**Done when.** On native installs an update from the panel finishes or rolls back by itself, and the panel never
gains privileges.

**Risks.**

- A privileged helper is new attack surface. It accepts only a version string, and only downloads from the
  project's releases with checksums.

---

## Not possible at the DNS level

So the panel and README do not promise them:

- Devices using a hard-coded DNS server or a VPN. Only a router firewall rule stops those.
- HTTPS content inside an allowed domain, such as a single YouTube video.
- Per-user filtering on a shared device: spikehog sees devices, not people.
