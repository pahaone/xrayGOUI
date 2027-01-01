# Changelog

All notable changes to xrayGOUI are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/).

Every version bump (`bump_version.ps1`) must add an entry here. The release
workflow extracts the section matching `internal/version/VERSION` and uses it
as the GitHub Release description.

## [1.35.0] - 2027-01-01

### Added
- Profile renaming in the «Profiles» sidebar list: a pencil button (shown on hover, focus or for the selected profile) opens a rename dialog that edits the profile label (`displayName` — any Unicode, up to 64 runes, whitespace collapsed, control characters dropped; an empty value brings the profile name back). The profile name itself stays the identifier: the `data/profiles/<name>` folder, the API routes, `last-profile` and the running profile are unchanged, so no profile is recreated or switched. The editor header and the sidebar are updated right away, unsaved form input in the editor is not touched.
- `PUT /api/profiles/{name}` accepts an optional `displayName`: with no `spec`/`outbound` in the body it is a rename-only request that keeps the stored outbound untouched and does not restart Xray; together with `spec`/`outbound` it renames and saves in one request. New `config.NormalizeDisplayName` helper.
- Subscription profiles keep their link to the subscription after a rename, and a subscription update refreshes the label from the inbound title again: the subscription stays the source of truth for the name (the rename dialog warns about that for subscription profiles).
- New ru/en dictionary keys: `side.rename.title`, `nameDialog.renameTitle`, `nameDialog.displayNameLabel`, `nameDialog.folderHint`, `nameDialog.subHint`, `nameDialog.renameOk`, `toast.renamed`.

## [1.34.1] - 2027-01-01

### Fixed
- Creating a new profile from the web UI no longer fails with `err.badPort` ("server port must be between 1 and 65535 (got 0)"): a server port of `0` now means "not set yet", like a missing `port` key, so the blank placeholder profile created by `POST /api/profiles` (a VLESS spec without an address and a port) is saved and the user fills the server in afterwards. Out-of-range ports (`> 65535`) are still rejected and the profile form still requires the address and the port before saving; starting a profile that has no server port yet is reported with the same `err.badPort` message instead of an unclear Xray start failure (`handleStart`).

## [1.34.0] - 2027-01-01

### Added
- **SSH protocol** (`ssh` outbound): the app dials the server in-process with `golang.org/x/crypto/ssh` (the same dynamic port forwarding as `ssh -D`) and exposes it as a loopback SOCKS5 port that Xray chains through — routing rules, traffic statistics and the mixed port work as with the other protocols. New profile form fields: `sshUser`, `sshPassword`, `sshPrivateKey` (OpenSSH/PEM, an alternative to the password), `sshPrivateKeyPassphrase` and `sshHostKey` (optional pinned server key: `SHA256:…`, `MD5:aa:bb:…` or a hex SHA-256; empty accepts any key). Authentication supports password, keyboard-interactive and public key; the server host name is resolved remotely; `keepalive@openssh.com` is sent every 30 s and a dead connection is re-dialled transparently. Only TCP is tunnelled (the SSH protocol has no UDP forwarding): Xray's DNS queries to UDP port 53 are served as DNS-over-TCP (RFC 1035 §4.2.2), any other UDP traffic is dropped.
- `ssh://` share links: `ssh://user:password@host:22#ProfileName` with an optional `?hostKey=SHA256%3A…` pin (default port 22, the password may be omitted when a private key is used). A link without a fragment creates a profile named `SSH` (then `SSH-2`, `SSH-3`, …).
- New `internal/sshtun` package — the SSH tunnel engine (`Start`/`Port`/`Stop`/`Check`, keepalive, lazy reconnect, host key pinning, DNS-over-TCP adapter) with in-process test servers covering CONNECT, DNS-over-TCP, host key pins, private key auth and reconnects.
- New `internal/socks5` package — the loopback SOCKS5 front-end (RFC 1928: no-auth CONNECT and UDP ASSOCIATE) shared by the tunnel engines; AmneziaWG now uses it instead of its own copy, the behaviour is unchanged.
- `config.ValidateSshForm`, `config.ValidSshHostKey`, `config.ReplaceProxyWithLocalSocks` (replaces the AmneziaWG-only `ReplaceProxyWithAwgSocks` and handles `amneziawg` + `ssh`), `Store.ProfileSshPort` and the `ssh-port` cache file in the profile folder.
- Connection test (`/api/test/{name}`): a new SSH step (`test.step.ssh`) that performs the SSH handshake with authentication instead of the generic TCP/TLS check; the profile is served by the SSH engine and the tunnel log goes to `data\profiles\<name>\ssh.log`.
- Web UI: the SSH protocol in the protocol selector with its own fields (user, password, private key textarea, key passphrase, host key pin) and port placeholder `22`; the transport/security sections are hidden like for AmneziaWG; new ru/en dictionary keys (`field.ssh*`, `err.badSsh*`, `test.step.ssh`). The protocol/link lists in the «About» dialog, the site (`docs/`) and both READMEs mention SSH.

### Changed
- `internal/server/awg.go` is generalised into `internal/server/tunnel.go`: a single `tunnelState`/`startTunnelFor`/`stopTunnel`/`stopTunnelFor` lifecycle for the in-process engines (`amneziawg` and `ssh`), `Server.StopAwg` → `Server.StopTunnel`.
- `golang.org/x/crypto` is now a direct dependency of the module.

## [1.33.3] - 2027-01-01

### Changed
- «About xrayGOUI» dialog redesigned: the column of six link buttons is replaced by formatted text with inline links — an intro paragraph, a «Features» list (protocols, transports, supported link schemes, routing), a highlighted call-to-action box for the Telegram bot subscription and a «Links» list (project website, source code, releases, changelog, Apache-2.0 license, Xray-core). The text block scrolls inside the dialog, the dialog itself is wider (`min-width: 480px`, `max-width: 720px`) and both locales are fully localised.
- `web/i18n.js`: new `data-i18n-html` attribute handling in `I18N.apply()` — the dictionary string is rendered as HTML (`innerHTML`), so element attributes can carry markup (`<strong>`, `<code>`, `<a>`, `<li>`). The `about.desc` and `about.link.*` keys are replaced by `about.intro`, `about.featuresTitle`, `about.features`, `about.bot`, `about.linksTitle` and `about.links`; the text block follows the interface language even while the dialog is open.

## [1.33.2] - 2027-01-01

### Changed
- Project rules (`.clinerules`, «Исходный код Xray» section): the Xray source code rule is no longer tied to a hard-coded version. The archive now follows the `Xray-core-<version>.zip` naming scheme in the project root and must be discovered at use time (the newest matching `Xray-core-*.zip` file), and the unpacked sources are expected to match the Xray core actually shipped in `Xray/` (`xray.exe -version`, `xrayVersion` in `GET /api/status`).

## [1.33.1] - 2027-01-01

### Changed
- Project rules (`.clinerules`, `.roo/rules/myrule.md`): added the «Релиз и GitHub Actions» section (release triggers, what `release.yml` verifies, artifact names `xraygoui-<VERSION>-<os>-<arch>.zip` with their `.sha256`, the release order `bump → commit → tag → push`, Linux tray/DBus and `0755` packaging notes), the rule that a version bump must be committed and pushed to GitHub with a meaningful commit message, and the rule that builds (`go build`, `cmd/distbuild`) are run only on an explicit user command; the Xray source archive referenced by the rules is now `Xray-core-26.12.22.zip` (was 26.11.9).

## [1.33.0] - 2027-01-01

### Added
- «About xrayGOUI» button (`ℹ`) in the top-right corner of the header: it opens an about dialog with the running xrayGOUI and Xray core versions (the `version` / `xrayVersion` fields of `GET /api/status`), a short project description, links to the GitHub repository, the releases page, the project website, the Apache-2.0 license and Xray-core, a Telegram bot for getting a VPN subscription (<https://t.me/psychingNet_bot>), a disclaimer and a «Check for updates» button that closes the dialog and opens the existing xrayGOUI update dialog. All texts are localised (ru/en) and the dialog follows the interface language, including the version line.

## [1.32.0] - 2026-12-30

### Added
- Profile display names: the sidebar, the editor header, the status line, the switch toast and the delete confirmation show the inbound title of the subscription link (`🇫🇮 firstVLESS`, `🇩🇪 deepVLESS`) instead of the generated folder name. The new `displayName` field lives in `data/profiles/<name>/profile.json` and is returned by `GET /api/profiles` (as `displayName`, falling back to the profile name) and by the single-profile endpoints; the folder name (`name`) stays the API identifier, so routes, `last-profile` and the running profile keep working. Manual profiles and a profile created from a typed import name keep showing their name.
- Subscription profiles are sorted by their position in the subscription response: the link index is stored as `order` in `source.json`, returned by `GET /api/profiles` and used by the list (manual profiles first, then per subscription by `order`). A reorder on the panel updates the order without touching the outbounds, so Xray is not restarted.
- Country flag emoji are rendered as real flags: `web/fonts/TwemojiCountryFlags.woff2` (78 KB, from `country-flag-emoji-polyfill@0.1.10`, MIT; glyphs from Twemoji, CC-BY 4.0 — see `web/fonts/LICENSE-TwemojiCountryFlags.md`) is bundled with the app and wired through `@font-face` with `unicode-range: U+1F1E6-1F1FF` as the first `font-family`, so Windows/Chromium no longer shows `🇫🇮` as the letters "FI". Works offline; other characters are untouched.
- `config.ShareLinkTitle(link)` — the Unicode title of a share link: percent-decoded fragment cut at the first `?` (panel parameters like `?serverDescription=…`), control characters dropped, whitespace collapsed, capped at 64 runes — and `config.ProfileSlug(title)` — the ASCII profile name for a title (`🇫🇮 firstVLESS` → `firstVLESS`).
- An AmneziaWG link carries no name anywhere (no `#` fragment and no `# name` comment in its INI payload), so such a profile is labelled `AmneziaWG-N`, where N is the position of the link in the subscription (`AmneziaWG-7` for the 7th link); a real name from the panel takes priority once it appears. A manually imported AmneziaWG link without a name becomes the profile `AmneziaWG`.

### Changed
- Subscription sync binds a link to its profile by the link title first, then by the outbound hash, then by the positional legacy name (`<subscription>-N`), so profiles created by earlier versions keep their folder and only gain the display name and the order. An outbound change still updates the profile and restarts Xray only when it is the running one; a title/order-only change no longer triggers a restart.
- Importing a share link names the profile after the title slug (`firstVLESS`) and keeps the title as its display name instead of falling back to `<subscription>-N` / `sub-N`; the fragment is decoded with any Unicode left intact.
- Two inbounds with the same title get two profiles (`dualVLESS`, `dualVLESS-2`) that both keep the title as their display name and their own position.
- `PUT /api/profiles/{name}` keeps the stored `displayName` (it used to be dropped on every save from the form or the JSON tab).
- The sidebar ellipsizes long profile labels and shows the full label in a tooltip; `.badge` no longer shrinks.
- `README.md` / `README_RU.md`: subscription display names, the `displayName` / `order` fields of `GET /api/profiles` and the bundled flag font; the landing page (`docs/`) mentions the inbound names, the flag rendering and the subscription order.

### Fixed
- Subscription profiles were listed in folder-name order (`-1, -10, -2, -3, …`): the order of the links in the subscription was never stored, so the sidebar order was wrong.
- Inbounds whose link fragment starts with an emoji were saved as `first.psyching.net-1…N`: `SanitizeProfileName` returned an empty string for them and the numeric fallback name was used as the profile name.
- Importing a share link resolved a name collision by appending to the already suffixed name, so the third import became `AmneziaWG-2-3`; the suffix is now derived from the base name (`AmneziaWG-3`).

## [1.31.5] - 2026-12-29

### Added
- `docs/sitemap.xml` for Google Search Console (the single landing page URL with `lastmod`, `changefreq` and `priority`) and `docs/robots.txt` that points to it through a `Sitemap:` directive; both are published with the GitHub Pages site at <https://pahaone.github.io/xrayGOUI/>.

## [1.31.4] - 2026-12-29

First published release since `1.30.2`, so besides the landing page split below it ships the AmneziaWG support, the AmneziaWG form fix and the project website described in the `1.31.0` – `1.31.3` entries.

### Added
- AmneziaWG (AWG 3.1) protocol: profiles with the new `amneziawg` protocol run the tunnel in-process (`amnezia-vpn/amneziawg-go/v3` with a gVisor netstack TUN — no system adapter, no administrator rights) through a local SOCKS5 front-end that the generated Xray config chains as an outbound, so routing rules, traffic statistics, the mixed port and the connection checks keep working.
- Full AWG 3.1 parameter set (Jc/Jmin/Jmax, S1–S4, H1–H4, the CPS chains I1–I5, HeaderProtectionKey, ContentPaddingAddition, ranged RekeyAfterTime/RekeyTimeout/RejectAfterTime/KeepaliveTimeout/MaxHandshakeAttempts, RandomTrailers, DisableCookies); `vpn://` (Amnezia native configs), `awg://` and `amneziawg://` share-link import plus subscription sync; a dedicated profile form section with RU/EN localization and server-side validation of keys, CIDR lists and numeric ranges.
- Project website on GitHub Pages: <https://pahaone.github.io/xrayGOUI/> — English by default with a Russian switch, screenshots follow the language, and the version badge / Windows / Linux buttons are read from the GitHub Releases API.

### Changed
- Landing page (`docs/`) split into three files, mirroring the `web/` layout: `index.html` (markup only), `style.css` (all styles, was an inline `<style>` block) and `i18n.js` (the Russian dictionary, the strings rendered by the script and the localization engine: `I18N.detect()` / `setLang()` / `apply()`, language-dependent screenshots and meta tags). `index.html` keeps only the page logic — GitHub Releases lookup, version badge, copy-command button, language switch wiring — and notifies it about a language change through the `langchange` DOM event. Behaviour, texts and screenshots are unchanged; with no inline CSS/JS left, a strict CSP can later be enabled without `'unsafe-inline'`.
- `README.md` / `README_RU.md`: AmneziaWG section (in-process tunnel, no admin rights, `vpn://` / `awg://` import), protocol list, backend dependencies and the website link.
- Connection tester skips the TCP/TLS checks for `amneziawg` (UDP transport, like Hysteria2).

### Fixed
- AmneziaWG profile form: the MTU input is a number field again, so the JSON tab (`/api/profiles/convert`) and saving no longer fail with "json: cannot unmarshal string into Go struct field .spec.awgMtu of type int"; `err.badAwgMtu` (RU/EN) now matches the server-side 0–65535 validation.

## [1.31.3] - 2026-12-29

### Added
- Project website on GitHub Pages: `docs/index.html` is published from `main` / `docs` at <https://pahaone.github.io/xrayGOUI/> — English by default with a Russian switch (RU dictionary inside the page, the choice is kept in `localStorage('lang')`), screenshots follow the language (`screens/*-en.png` / `screens/*-ru.png`).
- The landing page reads the GitHub Releases API: the version badge shows the latest tag and the Windows / Linux buttons point directly at `xraygoui-<version>-windows-x64.zip` / `-linux-x64.zip` (falls back to the Releases page when the API is unavailable); the one-line PowerShell installer can be copied with a button.
- Landing page content: hero, main screenshot, feature cards, one-command install, quick start for Windows and Linux, supported protocols and transports, screenshot gallery, Open Graph / Twitter / Schema.org metadata, `docs/favicon.ico` and `docs/.nojekyll`.
- `README.md` / `README_RU.md`: link to the project website.

### Fixed
- `docs/index.html` was rebuilt from scratch: its Cyrillic text had been destroyed by a wrong encoding (32 U+FFFD replacement characters) and every link was a placeholder (`https://github.com`, `https://githubusercontent.com`, `https://github.io`); the page is now UTF-8 with real repository, release, installer and license URLs.

## [1.31.2] - 2026-12-29

### Fixed
- AmneziaWG profile form: the MTU input was a text field, so after the form collected its values `awgMtu` was sent as a string and both the JSON tab (`/api/profiles/convert`) and saving failed with "json: cannot unmarshal string into Go struct field .spec.awgMtu of type int". MTU is now a number input (like the port field); `numberField` accepts extra attributes so the placeholder is kept.
- The `err.badAwgMtu` message (RU/EN) now matches the actual server-side validation (0–65535, empty = default 1420) instead of the incorrect 576–65535 range.

## [1.31.1] - 2026-12-29

### Changed
- README.md / README_RU.md updated for AmneziaWG: the protocol is listed in the intro and in "Supported protocols", a dedicated "AmneziaWG (AWG)" section explains the in-process tunnel (userspace gVisor netstack TUN, local SOCKS5 chained through Xray, no admin rights), the feature list mentions `vpn://` / `awg://` import and the adapter-less AWG mode, the backend deps and the project structure include `internal/awg`, and the `/api/test` row notes that TCP/TLS checks are skipped for Hysteria2 and AmneziaWG.

## [1.31.0] - 2026-12-29

### Added
- AmneziaWG (AWG) protocol support: profiles with the new `amneziawg` protocol run the tunnel in-process via `amnezia-vpn/amneziawg-go/v3` with a gVisor netstack TUN (no system adapter, no administrator rights) and a local SOCKS5 front-end (TCP CONNECT + UDP ASSOCIATE, DNS through the tunnel); the generated Xray config chains the `proxy` outbound through that local port, so routing rules, traffic statistics, the mixed port and the connection checks keep working unchanged.
- Full AWG 3.1 parameter set: Jc/Jmin/Jmax, S1–S4, H1–H4, the CPS chains I1–I5, HeaderProtectionKey, ContentPaddingAddition, ranged RekeyAfterTime/RekeyTimeout/RejectAfterTime/KeepaliveTimeout/MaxHandshakeAttempts, RandomTrailers and DisableCookies; keys are stored base64 and converted to hex for the engine UAPI.
- Share-link import and subscription sync for `vpn://` (Amnezia native base64 INI configs), `awg://` and `amneziawg://` links; the suggested profile name is taken from the `# name` comment of the config (e.g. `wagonAWG`).
- Profile form: AmneziaWG protocol with the interface/peer fields and a dedicated obfuscation section; RU/EN localization; server-side validation of keys, CIDR lists and numeric ranges (`err.badAwg*`).
- The AWG SOCKS5 port is allocated per profile and cached in `data/profiles/<name>/awg-port` (same policy as `stats-port`); the engine log goes to `awg.log` in the profile folder.
- Endpoint resolution falls back to public DNS (8.8.8.8 / 1.1.1.1) when the local router DNS refuses external names.

### Changed
- The connection tester skips the TCP/TLS checks for `amneziawg` (UDP transport, like Hysteria2); the real verification is the request through the running Xray.
- The AWG engine lifecycle is tied to Xray: started before the core on start/restart/auto-start/subscription updates, stopped on stop, profile switch, core/app update flows and application exit.

## [1.30.2] - 2026-12-28

### Fixed
- `killProcess` was reported as unused on non-Windows platforms (e.g. `GOOS=darwin`): the helper is only called by the Windows orphan cleanup, so it moved from the shared `internal/runner/orphan.go` into `orphan_windows.go` (build tag `windows`). No behavior change on Windows.

## [1.30.1] - 2026-12-28

### Fixed
- `internal/tray` failed to compile for `GOOS=darwin` with `CGO_ENABLED=0` (`undefined: systray.SetIcon/SetTitle/SetTooltip`): fyne.io/systray implements the macOS tray via cgo and exports no API without it. The systray loop is now confined to `tray_systray.go` (Windows/Linux/BSDs build tag); other platforms get a headless `runTray` fallback, so the package builds on every GOOS.

## [1.30.0] - 2026-12-28

### Added
- Application log `data/xraygoui.log`: startup diagnostics (orphan cleanup, auto-start failures) are now persisted — the GUI build has no visible console. The file is opened per write, so it can be read while the application is running.
- Foreign Xray detection: `xray.exe` processes started by other applications that listen on our mixed port are reported (never killed) — a warning banner in the web UI and a `foreignXray` field in `GET /api/status`.

### Changed
- Startup orphan cleanup hardened: an `xray.exe` started from another location but running a config from our `data/profiles` is recognized as ours and terminated (its profile is auto-resumed); kill failures are logged; a native Toolhelp32/`QueryFullProcessImageName` fallback works when PowerShell/WMI is unavailable (path-based matching only).
- `Runner.Start` waits for the startup orphan cleanup to finish, so a manual profile start can no longer race the scan and fail on ports still held by an orphaned Xray.

## [1.29.0] - 2026-12-28

### Added
- One-click profile switching: the Start button stays enabled when a profile other than the running one is selected; clicking it stops the current profile and starts the selected one (both in the UI and via `POST /api/start/{name}`). A dedicated tooltip and toast message indicate the switch.

## [1.28.5] - 2026-12-28

### Added
- `CHANGELOG.md` (Keep a Changelog format) with the full version history reconstructed from git; maintaining it is now required by the project rules and `VERSIONING.md`.
- Release workflow: the GitHub Release description is taken from the matching `CHANGELOG.md` section (missing section fails the release job); existing releases get their notes updated too.

## [1.28.4] - 2026-12-28

### Fixed
- Strip VLESS XTLS flow (`xtls-rprx-vision`) on ws/grpc/xhttp transports when importing share links and when storing raw outbounds.
- Subscription sync now overwrites manually edited profiles to match the subscription link.

## [1.28.2] - 2026-12-28

### Changed
- Migrated to the flat Xray-core 26.x settings layout (dropped `vnext`/`servers` and `alterId`); legacy outbounds are normalized on load and via the raw-outbound API.

### Added
- Share links: `spx`/`pqv` parameter support.

## [1.27.7] - 2026-12-18

### Changed
- README (EN/RU) synced with the code: hysteria2 import, `-version` flag, data layout, packages, REST API.

## [1.27.6] - 2026-12-18

### Changed
- Versioning docs: require meaningful commit messages after a version bump.

## [1.27.5] - 2026-12-18

### Changed
- Maintenance version bump.

## [1.27.3] - 2026-12-18

### Changed
- Release workflow publishes the GitHub Release automatically after a successful manual run (`create_release` defaults to true; false skips publishing).

## [1.27.2] - 2026-12-18

### Fixed
- CI: use Expand-Archive on Windows runners; platform-aware tests (Linux case-sensitive paths, BinaryName, negative duration guard, skip self-update on unsupported platforms).

## [1.27.1] - 2026-12-18

### Added
- GitHub Actions release workflow (Windows/Linux x64) with asset naming and `.sha256` checksums; cross-platform distbuild.
- Linux tray via DBus with headless fallback; graceful shutdown.

## [1.25.0] - 2026-12-18

### Added
- Hysteria2 QUIC congestion control (`finalmask.quicParams`): Congestion (reno/bbr/brutal/force-brutal) and BrutalUp/BrutalDown fields with Xray Bandwidth validation, config round-trip, raw outbound validation, form UI, RU/EN i18n and tests.

## [1.24.4] - 2026-12-18

### Added
- Application icon embedded into `xraygoui.exe` (Windows resource generated from `internal/tray/icon.ico` with rsrc).

## [1.24.3] - 2026-12-17

### Changed
- README (EN/RU): `irm ... | iex` install command; install.ps1 docs updated.

## [1.24.2] - 2026-12-17

### Changed
- Maintenance version bump.

## [1.24.1] - 2026-12-17

### Fixed
- Routing UI: emit explicit `domain:`/`full:` prefixes for domain fields (bare entries matched as substrings in Xray); keep already-prefixed conditions on round-trip; hint clarifies AND semantics inside one rule (OR needs separate rules).

## [1.24.0] - 2026-12-17

### Added
- Built-in xrayGOUI updater: daily GitHub release check (`/api/appupdate`, `/api/status`), manual update from the version badge dialog with SHA256 verification, safe extraction, helper-based file replacement keeping `data/` and geodata, graceful restart and page reload.

## [1.23.2] - 2026-12-17

### Fixed
- install.ps1: default installation folder is the current PowerShell directory instead of the script folder (the script is often run from `%TEMP%`).

## [1.23.1] - 2026-12-17

### Added
- One-command installer/updater `install.ps1`: resolves the latest GitHub release, verifies the archive SHA256, stops running processes and replaces files while preserving data and geodata, then starts the app.

### Changed
- README (EN/RU): Defender-friendly install command (`irm -OutFile` + execute) instead of `irm | iex`.

## [1.22.5] - 2026-12-16

### Changed
- SEO: README H1 carries the primary keywords; GitHub About description strengthened with protocol keywords.

## [1.22.4] - 2026-12-16

### Changed
- README (EN/RU) rewritten for end users: badges, Quick Start, supported protocols above the fold, screenshots (`docs/screens`), collapsible "Under the hood" section, extended REST API table.

## [1.22.3] - 2026-12-16

### Added
- Apache License 2.0.

### Changed
- README (EN/RU) points at the Releases page for the ready-to-run portable bundle; GitHub topics added.

## [1.22.2] - 2026-12-16

### Fixed
- CSP inline-handler violation in the web UI: removed inline `onsubmit` attributes (single submit listener in `init()`) and the inline progress-bar `style` (width set via CSSOM).

## [1.22.1] - 2026-12-15

### Added
- Security middleware protecting the local API against CSRF and DNS rebinding: loopback Host check, Origin/Sec-Fetch-Site validation for mutations, CSP / X-Frame-Options / nosniff / Referrer-Policy headers; tests and README security section.

## [1.22.0] - 2026-12-15

### Added
- Download speed test with configurable URL (`Settings.SpeedtestURL`, default Cloudflare): latency and download speed through the running profile's proxy, async job API `/api/profiles/{name}/speedtest` with progress polling and cancel, result persisted to `speedtest.json`, UI in the stats tab.

## [1.20.3] - 2026-12-14

### Changed
- Xray stats queried directly over gRPC (new `internal/xrayapi` minimal client, no grpc-go dependency); `xray api statsquery` subprocess kept as fallback; 2s result cache and throttled `stats.json` writes.

## [1.20.1] - 2026-12-14

### Changed
- Xray core update UI reworked: dedicated window opened from the Xray version badge in the header (missing-core warning, new-release mark); background check once a day; `/api/status` exposes `xrayInstalled` and `xrayUpdateAvailable`.

## [1.19.0] - 2026-12-14

### Added
- Xray core updater (`internal/xrayupdate`): background GitHub release checks and on-demand install/update of `Xray\xray.exe` from the settings dialog.

### Changed
- Missing `xray.exe` is no longer a fatal startup error — the core can be downloaded from the UI.

## [1.18.2] - 2026-12-14

### Changed
- All log messages translated to English.

## [1.18.0] - 2026-12-14

### Added
- Per-profile traffic statistics tab (Xray stats API, stable cached stats port, counters persisted to `stats.json` with stale display); full config viewer endpoint `/api/profiles/{name}/fullconfig`.
- Automatic connection check on profile start/restart, persisted to `conncheck.json` and shown in the stats tab.
- Auto-resume of the profile running at the previous shutdown; orphaned `xray.exe` processes killed at startup.

## [1.12.5] - 2026-12-14

### Added
- System tray support (Open UI / Exit that stops Xray and the web server) and browser opener; tray icon and favicon.

### Removed
- `stop.cmd`/`stop.ps1` (tray Exit covers it).

## [1.11.0] - 2026-12-13

### Added
- Geo data manager: dedicated `geodata/` folder, automatic download/refresh of `geoip.dat`/`geosite.dat` on a schedule, `/api/geodata` API, settings dialog, Xray restart on fresh geo files.

## [1.9.0] - 2026-12-13

### Added
- Global routing rules shared by all profiles: block/direct/proxy actions filtered by domains, geosite/geoip tags, IP/CIDR, ports, protocols and network; domain strategy; built-in presets; automatic blackhole outbound; `/api/routing` API; routing dialog in the header.

## [1.6.3] - 2026-12-13

### Changed
- UI: login/password grouped into a single credentials block in settings.

## [1.6.2] - 2026-12-13

### Added
- Client-side subscriptions: fetch and parse share links, profile create/update/delete sync, background scheduler, `/api/subscriptions` API, subscriptions dialog, sidebar groups profiles by subscription.

## [1.4.0] - 2026-12-13

### Added
- Hysteria2 support (config, share links, tester).
- Versioning system (`internal/version/VERSION`, `VERSIONING.md`, `bump_version.ps1`, `-version` flag, `/api/status`); first unit tests.

## Early development - 2026-12-11/12

### Added
- Initial commit: xrayGOUI — portable web GUI for the Xray client.
- Share-link import: paste vless/vmess/trojan/ss configs from the clipboard.
- `cmd/distbuild`: assemble the portable distribution into `dist/` (exe + web + Xray + zip).