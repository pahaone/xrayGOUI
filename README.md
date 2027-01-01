# xrayGOUI — Portable Web UI Client for Xray-core

[![Release](https://img.shields.io/github/v/release/pahaone/xrayGOUI)](https://github.com/pahaone/xrayGOUI/releases/latest)
[![Downloads](https://img.shields.io/github/downloads/pahaone/xrayGOUI/total)](https://github.com/pahaone/xrayGOUI/releases)
[![Platform](https://img.shields.io/badge/platform-Windows%2010%2F11%20%7C%20Linux-blue)](#quick-start)
[![Go](https://img.shields.io/github/go-mod/go-version/pahaone/xrayGOUI)](https://go.dev)
[![License](https://img.shields.io/github/license/pahaone/xrayGOUI)](LICENSE)

*Read this in other languages: [Русский](README_RU.md)*

**Website:** <https://pahaone.github.io/xrayGOUI/> · **Releases:** <https://github.com/pahaone/xrayGOUI/releases/latest>

A **portable** client for the [Xray](https://xtls.github.io/en/) core with a web interface — run **VLESS / REALITY / Hysteria2 / AmneziaWG / SSH / Trojan / Shadowsocks / VMess** on Windows or Linux without installing anything. Download the zip, unpack, launch `xraygoui.exe` (Windows) or `xraygoui` (Linux). No Go, no config files to hand-edit.

## Quick start

### Windows

1. **Download** the latest archive [`xraygoui-*-windows-x64.zip`](https://github.com/pahaone/xrayGOUI/releases/latest) (and, if you want to verify it, the matching `.zip.sha256`) from the [Releases page](https://github.com/pahaone/xrayGOUI/releases).
2. **Unpack** it to any folder — the bundle already contains the Xray core, geo data and the web UI (fully self-contained, nothing is written to `%APPDATA%`).
3. **Run** `xraygoui.exe` — the interface opens at <http://127.0.0.1:8899> (the app lives in the system tray). Paste a `vless://…` link (📋 button) or create a profile, press **▶ Start**, and toggle the **System proxy** switch.

### Linux

1. **Download** the latest archive [`xraygoui-*-linux-x64.zip`](https://github.com/pahaone/xrayGOUI/releases/latest) and its checksum `xraygoui-*-linux-x64.zip.sha256` from the [Releases page](https://github.com/pahaone/xrayGOUI/releases).
2. **Verify and unpack** it to any folder:

   ```bash
   sha256sum -c xraygoui-*-linux-x64.zip.sha256
   unzip xraygoui-*-linux-x64.zip
   cd xraygoui
   ```

   The bundle is self-contained (Xray core + `geoip.dat`/`geosite.dat` + web UI); the executable bits are preserved in the archive (`xraygoui` and `Xray/xray` are `0755`).
3. **Run** `./xraygoui` — the interface opens at <http://127.0.0.1:8899>. On a desktop session the app shows a tray icon (via DBus/StatusNotifier); on a headless server (no session bus) it runs without a tray — use `-no-browser` and open the URL yourself, and stop it with `SIGTERM`/`Ctrl+C` (Xray is stopped and the running profile is remembered for auto-start).

> `xrayGOUI` is a portable folder: nothing is installed system-wide, `data/` (profiles, settings) and `geodata/` live next to the executable. On Linux the system proxy switch and the in-app self-update are Windows-only features; Xray itself and the web UI work the same on both platforms.

> Prefer the command line? The download URLs of the latest build are available via the GitHub API:
> ```powershell
> (Invoke-RestMethod https://api.github.com/repos/pahaone/xrayGOUI/releases/latest).assets.browser_download_url
> ```
> ```bash
> curl -fsSL https://api.github.com/repos/pahaone/xrayGOUI/releases/latest | grep -o '"browser_download_url": "[^"]*"'
> ```

## Install or update with a single command

Open **PowerShell** and paste this line:

```powershell
irm https://raw.githubusercontent.com/pahaone/xrayGOUI/main/install.ps1 | iex
```

The script is downloaded and executed in memory, in a single command.

The script asks where to install — press **Enter** to use the current PowerShell folder (the folder you ran the command from), or type another path. Then it downloads the latest release from GitHub, verifies the archive against its SHA256 digest, stops the `xraygoui.exe` / `xray.exe` running from that folder (if any) and replaces `xraygoui.exe`, `web\` and `Xray\`. Your `data\` (profiles, settings), `geodata\` and any other files are left untouched, so the same command installs a fresh copy or updates an existing installation. At the end the application is started.

When running the script locally, two parameters are available:

```
.\install.ps1 -Path "D:\Apps\xrayGOUI"   — skip the folder question
.\install.ps1 -NoLaunch                   — do not start the app after installing
```

## Supported protocols

**Outbounds:** VLESS (incl. `xtls-rprx-vision` flow, **REALITY**, TLS), VMess, Trojan, Shadowsocks, Hysteria2 (Xray-core 26.x), **AmneziaWG (AWG 3.1)**, **SSH** — plus a "direct" (freedom) mode.
**Transports:** TCP, WebSocket, gRPC, XHTTP, Hysteria (QUIC).
**Inbound:** a single mixed port that serves both HTTP and SOCKS5 (default `127.0.0.1:10808`).

### AmneziaWG (AWG)

AmneziaWG profiles run the tunnel **in-process** via [amneziawg-go](https://github.com/amnezia-vpn/amneziawg-go) with a userspace network stack (gVisor netstack TUN) — no system network adapter, no administrator rights, nothing is installed into the OS. The tunnel is exposed as a local SOCKS5 port that Xray chains through, so routing rules, traffic statistics and the mixed port work exactly as with the other protocols. The full AWG 3.1 obfuscation parameter set is supported: Jc/Jmin/Jmax, S1–S4, H1–H4, the I1–I5 chains, HeaderProtectionKey, ContentPaddingAddition, rekey/keepalive timings, RandomTrailers and DisableCookies. Profiles are imported from `vpn://` (Amnezia native configs), `awg://` and `amneziawg://` links and from subscriptions; the tunnel log is written to `data\profiles\<name>\awg.log`.

### SSH

SSH profiles dial the server **in-process** with [golang.org/x/crypto/ssh](https://pkg.go.dev/golang.org/x/crypto/ssh) (the same dynamic forwarding as `ssh -D`) and expose it as a local SOCKS5 port that Xray chains through — routing rules, statistics and the mixed port work exactly as with the other protocols. Authentication is a password (plus keyboard-interactive answers for PAM-only servers) and/or an OpenSSH/PEM private key with an optional passphrase. The server host name is resolved on the remote side; `keepalive@openssh.com` pings every 30 s and a dead connection is re-dialled transparently.

- **Only TCP is tunnelled** — the SSH protocol has no UDP forwarding. UDP port 53 of Xray's DNS queries is served as DNS-over-TCP (RFC 1035 §4.2.2) through the SSH server, any other UDP traffic is dropped.
- **Host key** — by default any server key is accepted; set the `sshHostKey` field to pin it (`SHA256:…`, `MD5:aa:bb:…` or a hex SHA-256) and the handshake fails when the key does not match.
- **Links** — `ssh://user:password@host:22#ProfileName`, with an optional `?hostKey=SHA256%3A…` pin (the default port is 22; the password may be omitted when a private key is used).
- **Credentials** are stored in the profile's `profile.json` in plain text, like every other outbound; the tunnel log is written to `data\profiles\<name>\ssh.log`.

## Screenshots

| Main screen — profiles & VLESS/REALITY editor | Routing — per-domain / geo rules |
|---|---|
| ![Main screen](docs/screens/main-en.png) | ![Routing dialog](docs/screens/routing-en.png) |

## Features

- **Zero install** — a single portable folder; move it to any Windows PC and it keeps working. All data lives in `data\` next to the executable.
- **Import from a link** — paste a `vless://`, `vmess://`, `trojan://`, `ss://`, `hysteria2://`, `vpn://`, `awg://` or `ssh://` share link and the profile is created for you.
- **AmneziaWG without a TUN adapter** — AWG tunnels run inside the app on a userspace network stack: no administrator rights, no system network changes.
- **Subscriptions** — add a subscription URL (🔗) and profiles are imported and refreshed on a schedule. Every profile is shown under the inbound title of its link (`🇫🇮 firstVLESS`, `🇩🇪 deepVLESS`) in the order the subscription returns them; an AmneziaWG link carries no name, so its profile is labelled `AmneziaWG-N` (N — the position of the link in the subscription). Emoji flags are drawn as real flags by the bundled `web/fonts/TwemojiCountryFlags.woff2`, so they look the same on every system.
- **Routing rules** — the 🔀 dialog splits traffic per domain, `geosite.dat` / `geoip.dat` tag, IP/CIDR, port, protocol and network: block, send direct, or route through the proxy. Two presets (private IPs, BitTorrent) ship enabled.
- **Live traffic stats & speed test** — per-profile uplink/downlink counters read straight from Xray's gRPC API, plus a built-in ⚡ download speed test through the running proxy.
- **Auto geo data** — `geoip.dat` / `geosite.dat` are downloaded and refreshed automatically.
- **Xray core updater** — the app checks GitHub daily and installs/updates `xray.exe` in one click (SHA256-verified).
- **xrayGOUI updater** — the app checks GitHub daily for a fresh xrayGOUI release; the update is installed only on your command (download, SHA256 verification, restart keeping `data\` and `geodata\`).
- **System tray** — sits in the notification area; right-click → *Open interface* / *Quit*.
- **Local & secure** — binds to loopback only, with CSRF and DNS-rebinding protection and a strict CSP.
- **Bilingual UI** — Russian / English switch in the header.

<details>
<summary>Under the hood</summary>

- **Backend**: Go (standard library, plus `golang.org/x/sys` for the Windows registry, `golang.org/x/net` for the HTTP/2 client of the Xray stats API, `fyne.io/systray` + `github.com/godbus/dbus/v5` for the system tray on Windows/Linux, `github.com/amnezia-vpn/amneziawg-go/v3` + gVisor netstack for in-process AmneziaWG tunnels, and `golang.org/x/crypto/ssh` for the in-process SSH client).
- **Frontend**: plain HTML/CSS/JS in the `web\` folder — served as-is, editable on the fly without rebuilding.
- **Versioning**: semantic `MAJOR.MINOR.PATCH`; the app version and the Xray core version are shown as badges in the UI header and available via `xraygoui.exe -version` and `GET /api/status`. See [VERSIONING.md](VERSIONING.md).

</details>

## Updating xrayGOUI from the app

Once a day (and at startup) the app checks GitHub for a fresh xrayGOUI release; nothing is downloaded or installed automatically. When an update is available, the application version badge in the header gets a yellow «⚠» mark. Click the application version badge to open the «xrayGOUI update» dialog and press **Update** — only then the release archive is downloaded from [GitHub](https://github.com/pahaone/xrayGOUI/releases), verified against its SHA256 digest, unpacked and the application files (`xraygoui.exe`, `web\`, `Xray\`, etc.) are replaced. The `data\` and `geodata\` folders are not touched. The application closes, updates itself and starts again; the web page reloads automatically. Updating from the interface is supported on Windows (x64).

## Xray core: install or update from the app

The portable bundle already ships a working Xray core. When a fresh release appears, the app checks GitHub once a day and offers to update: click the Xray version badge in the header and press **Update** — the archive is fetched from the official [XTLS/Xray-core](https://github.com/XTLS/Xray-core) releases, verified against the SHA256 digest published by GitHub, and placed into the `Xray\` folder. A running Xray is restarted automatically.

If you build from source instead, the core is **not** included — take `Xray-windows-64.zip` from the [releases page](https://github.com/XTLS/Xray-core/releases) and unpack it into the `Xray\` folder next to `xraygoui.exe` (or just click **Install** on the version badge).

## Command line

```
xraygoui.exe                 — start and open the browser
xraygoui.exe -no-browser     — start without opening the browser
xraygoui.exe -port 9000      — change the web interface port
xraygoui.exe -root <folder>  — application root (defaults to the .exe folder)
xraygoui.exe -data-dir <folder> — data folder (defaults to <root>\data)
xraygoui.exe -version        — print the version and exit
```

Web interface: <http://127.0.0.1:8899>

To stop, right-click the tray icon and pick **Quit** — the app stops Xray (if running) and closes itself.

## Project structure

```
xrayGOUI\
├── xraygoui.exe        — the GUI (web server)
├── Xray\               — Xray binary (+ geoip.dat / geosite.dat, migrated to geodata\)
├── geodata\            — geoip.dat / geosite.dat (downloaded automatically)
├── web\                — frontend (index.html, app.js, i18n.js, style.css, favicon.ico, fonts\TwemojiCountryFlags.woff2)
├── data\               — application data (created automatically)
│   ├── settings.json   — global settings (mixed port, DNS, routing, auth)
│   ├── geodata.json    — geo data download settings (URLs, interval)
│   ├── subscriptions.json — subscriptions (URLs, schedule)
│   ├── xraygoui.log    — application log (startup, orphan cleanup, auto-start)
│   └── profiles\<name> — profiles: profile.json, config.json, logs, stats
├── cmd\xraygoui\       — entry point
├── cmd\distbuild\      — portable distribution builder
└── internal\
    ├── config\         — storage + Xray config generation
    ├── awg\            — in-process AmneziaWG tunnel engine
    ├── sshtun\         — in-process SSH tunnel engine (ssh -D style)
    ├── socks5\         — loopback SOCKS5 front-end shared by the tunnel engines
    ├── runner\         — starting/stopping the Xray process
    ├── proxy\          — OS system proxy (Windows: HKCU registry)
    ├── tester\         — connection test (DNS, TCP/TLS/SSH, proxy) + speed test
    ├── xrayapi\        — minimal gRPC client for the Xray stats API
    ├── geodata\        — geoip.dat / geosite.dat download and refresh
    ├── subscription\   — subscription fetching and scheduled sync
    ├── xrayupdate\     — Xray core release check + install/update
    ├── appupdate\      — xrayGOUI release check + update on demand
    ├── browser\        — opening URLs in the default browser
    ├── tray\           — system tray icon and context menu
    ├── version\        — embedded application version
    └── server\         — HTTP server and REST API
```

## Building from source

```
go build -ldflags "-H=windowsgui" -o xraygoui.exe ./cmd/xraygoui
```

The `-H=windowsgui` flag suppresses the console window on Windows (the app lives in the system tray); without it a console window is shown as well.

Note: the `Xray\` folder is not part of the git repository, so download [Xray-core](https://github.com/XTLS/Xray-core) manually (see above) — this is needed both for running and for `distbuild`, which copies `Xray\` into the distribution.

## Building the portable distribution

To assemble a ready-to-run distribution (executable + web UI + Xray):

```
go run ./cmd/distbuild
```

The result is placed in `dist\xraygoui\` and packed into a release-named archive `dist\xraygoui-<version>-<os>-<arch>.zip` (e.g. `xraygoui-1.25.0-windows-x64.zip` or `xraygoui-1.25.0-linux-x64.zip`), with a checksum file `*.zip.sha256` next to it (`sha256sum -c` compatible). These archives are attached to every [release](https://github.com/pahaone/xrayGOUI/releases). The folder is fully self-contained: copy it (or extract the zip) to the target machine and run `xraygoui.exe` (Windows) or `xraygoui` (Linux) — no Go toolchain or source code required.

Flags:

```
go run ./cmd/distbuild -dist <folder>     — output folder (defaults to dist)
go run ./cmd/distbuild -skip-zip          — do not create the zip archive and .sha256
go run ./cmd/distbuild -goos <os>         — target OS: windows or linux (defaults to the host)
go run ./cmd/distbuild -goarch <arch>     — target architecture: amd64, arm64, 386 (defaults to the host)
go run ./cmd/distbuild -xray-dir <folder> — folder with the Xray core (defaults to Xray/)
```

The build is cross-platform (`GOOS`/`GOARCH`, `CGO_ENABLED=0`): a Linux distribution can be assembled on Windows and vice versa. Executable bits are preserved in the zip (`xraygoui` and `Xray/xray` are always stored as `0755`), so the Linux archive runs right after extraction.

The `dist\` folder is excluded from git.

## Building with GitHub Actions

Releases are built automatically by the [`.github/workflows/release.yml`](.github/workflows/release.yml) workflow:

- **On a `v<version>` tag** (e.g. `v1.26.0`) — the workflow verifies that the tag matches [`internal/version/VERSION`](internal/version/VERSION), runs the tests, builds **Windows x64** and **Linux x64** distributions and attaches the archives and their `.sha256` files to the GitHub Release.
- **Manually** (`Actions → Release → Run workflow`) — the same build steps run and, on success, the GitHub Release for the version from `internal/version/VERSION` is published (or updated) automatically. Set `create_release: false` to skip publishing (artifacts only); `xray_tag` pins a specific Xray-core tag instead of the latest stable one.

Release procedure:

```powershell
.\bump_version.ps1 -Minor      # bump the version in internal/version/VERSION
git add -A; git commit -m "release v1.26.0"
git tag v1.26.0
git push origin main --tags
```

The Xray core is not part of the repository: the workflow downloads the latest stable [XTLS/Xray-core](https://github.com/XTLS/Xray-core/releases) release (`Xray-windows-64.zip` / `Xray-linux-64.zip`) and unpacks it into `Xray/` before the build.

> **Linux build notes:** the tray uses DBus/StatusNotifier. Without a session bus (headless server, SSH, container) the app starts in headless mode without a tray icon — the web UI and Xray still work, and the process shuts down gracefully on `SIGTERM`/`SIGINT`/Ctrl+C (Xray is stopped and the running profile is remembered for auto-start). The system proxy and the `xrayGOUI` self-update are Windows-only.

## REST API (brief)

| Method | Path | Purpose |
|---|---|---|
| GET | `/api/status` | Xray status, mixed port, system proxy, foreign Xray processes on the mixed port |
| GET/PUT | `/api/settings` | global settings |
| GET/PUT | `/api/routing` | routing rules (shared by all profiles) |
| GET/POST | `/api/profiles` | list / create profiles (a list item carries `displayName` — the inbound title of the link — and `order`, the position of the link in the subscription) |
| GET/PUT/DELETE | `/api/profiles/{name}` | read / update / delete (a `PUT` body may carry `displayName` to rename the profile label; on its own it keeps the outbound and does not restart Xray, an empty value falls back to the profile name) |
| POST | `/api/profiles/import` | create a profile from a share link |
| GET | `/api/profiles/{name}/fullconfig` | generated Xray config (read-only) |
| POST | `/api/profiles/convert` | convert between the form spec and raw outbound |
| POST | `/api/start/{name}` | start Xray with a profile (stops the running one first if it is a different profile) |
| POST | `/api/stop`, `/api/restart` | stop / restart |
| POST | `/api/test/{name}` | test a profile's connection (DNS, TCP/TLS or an SSH handshake, proxy; TCP/TLS are skipped for the UDP protocols Hysteria2 and AmneziaWG) |
| GET | `/api/profiles/{name}/stats` | traffic counters + last connection check / speed test |
| POST/GET/DELETE | `/api/profiles/{name}/speedtest` | start / poll / cancel the download speed test |
| GET | `/api/logs?target=error\|access&profile=...&tail=N` | log tail |
| GET/POST | `/api/systemproxy` | system proxy state / toggle |
| GET/POST | `/api/subscriptions` | list / create subscriptions |
| PUT/DELETE | `/api/subscriptions/{id}` | update / delete a subscription |
| POST | `/api/subscriptions/{id}/update` | sync a subscription now |
| GET/PUT | `/api/geodata` | geo data settings / file state |
| POST | `/api/geodata/update` | download `geoip.dat` / `geosite.dat` now |
| GET | `/api/xrayupdate` | Xray core state and available update |
| POST | `/api/xrayupdate/check`, `/api/xrayupdate/install` | check / install the Xray core update |
| GET | `/api/appupdate` | xrayGOUI update state |
| POST | `/api/appupdate/check`, `/api/appupdate/install` | check / install the xrayGOUI update |

## License

[Apache-2.0](LICENSE). This project is not affiliated with the Xray-core authors.
