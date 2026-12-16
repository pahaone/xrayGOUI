# xrayGOUI

*Read this in other languages: [Русский](README_RU.md)*

A portable web interface for configuring and running [Xray](https://xtls.github.io/en/) as a client-side proxy.

**Download** the ready-to-run portable bundle (executable + web UI + Xray, nothing to install) from the [Releases page](https://github.com/pahaone/xrayGOUI/releases/latest) — no Go toolchain required.

- **Backend**: Go (standard library only, plus `golang.org/x/sys` for the Windows registry and `golang.org/x/net` for the HTTP/2 client of the Xray stats API).
- **Frontend**: plain HTML/CSS/JS in the `web\` folder — served as-is, editable on the fly without rebuilding.
- **Portable**: all data is stored in the `data\` folder next to the executable. Nothing is written to `%APPDATA%`.
- **Mixed port**: Xray runs with a socks-inbound that accepts both HTTP and SOCKS proxies on a single port (default `127.0.0.1:10808`).
- **Routing**: the 🔀 button in the header opens the routing dialog — the traffic-splitting rules are global and shared by all profiles: block, send direct, or route through the proxy server, filtered by domains, exact domains, `geosite.dat` / `geoip.dat` tags, IP/CIDR, ports, protocols and network. Domain resolution strategy — `AsIs` / `IPIfNonMatch` / `IPOnDemand`. Two built-in preset rules are added by default (marked with a "preset" badge): private IP addresses and BitTorrent traffic — direct; edit, disable or delete them like ordinary rules. Saving the rules regenerates the configs of all profiles and restarts Xray if it is running.
- **Geo data**: `geoip.dat` / `geosite.dat` are stored in the dedicated `geodata\` folder and are downloaded/refreshed automatically (preset links from the v2rayA/dist-v2ray-rules-dat repository, update interval 48 hours by default; the URLs, the interval and auto-update can be configured in the settings dialog ⚙). Pre-existing files in the `Xray\` folder are migrated on the first start; Xray reads the files from `geodata\` via the `xray.location.asset` environment variable.
- **Xray core updates**: the app checks GitHub for fresh Xray-core releases in the background once a day (the same source as the official `install-release.sh` script) and can install or update `Xray\xray.exe` in a dedicated window — open it by clicking the Xray version badge in the header (the badge turns into a «Xray is not installed» warning when the core is missing, and a new release is highlighted with a yellow ⚠ mark) — including the first install when no core is present. The downloaded archive is verified against the SHA256 digest published by GitHub; a running Xray is stopped and restarted automatically. API: `GET /api/xrayupdate`, `POST /api/xrayupdate/check`, `POST /api/xrayupdate/install`.
- **Traffic stats**: the per-profile statistics tab shows live uplink/downlink counters, queried directly from Xray's gRPC stats API by the minimal hand-rolled gRPC client in `internal\xrayapi` (HTTP/2 cleartext, no grpc-go dependency; the `xray api statsquery` subprocess is kept only as a fallback). The last snapshot is persisted in the profile folder (`stats.json`) so the counters stay visible after Xray stops.
- **Speed test**: the «⚡ Speed test» button in the statistics tab downloads a test file through the running profile's proxy and measures the latency and the download speed (single connection, no upload test). The download URL is configured in the settings dialog ⚙ («Speed test URL»); the payload volume is part of the URL itself (default: `https://speed.cloudflare.com/__down?bytes=25000000`, i.e. 25 MB). The test shows live progress (with a percentage when the server announces `Content-Length`), can be canceled, is bounded by a 60 s download timeout and its result is persisted in the profile folder (`speedtest.json`). The profile must be running; the test traffic counts towards the profile counters.
- **Versioning**: semantic `MAJOR.MINOR.PATCH` versions; the app version and the Xray core version (detected via `xray version`) are shown as badges in the UI header and available via `xraygoui.exe -version` and `GET /api/status` (`version` and `xrayVersion` fields). See [VERSIONING.md](VERSIONING.md).
- **System tray**: while running, the app shows an icon in the notification area next to the clock. The context menu provides «Открыть интерфейс» (open the web UI in the browser) and «Завершить» (stop Xray and close the app). On Windows build with `-H=windowsgui` to run without a console window (see below).
- **Local API security**: the web server binds to the loopback interface only, and every request passes a security middleware: the `Host` header must be loopback (DNS-rebinding protection), browser mutations (POST/PUT/PATCH/DELETE) are checked against `Origin`/`Sec-Fetch-Site` (CSRF protection), and static files are served with `Content-Security-Policy: default-src 'self'; frame-ancestors 'none'`. Requests without an `Origin` from non-browser clients (curl, stop scripts) remain allowed.

## Xray core: install or update from the app

This program does **not** include the Xray core, but it can download it for
you. Click the Xray version badge in the header (it shows a «Xray is not
installed» warning when the core is missing) and press «Install» — the latest
release is fetched from the official repository
<https://github.com/XTLS/Xray-core>, its SHA256 digest (published by GitHub)
is verified and the binary is placed into the `Xray\` folder. When a fresh
release appears, the same button turns into «Update»; the check runs in the
background once a day and can be forced manually.

Alternatively, download the core manually: take the archive for your platform
(for Windows — `Xray-windows-64.zip`) from the
[releases page](https://github.com/XTLS/Xray-core/releases) and place its
contents into the `Xray\` folder next to `xraygoui.exe`, so that at least
`xray.exe` is present.

## Structure

```
xrayGOUI\
├── xraygoui.exe        — the GUI (web server)
├── Xray\               — Xray binary (+ geoip.dat / geosite.dat, migrated to geodata\)
├── geodata\            — geoip.dat / geosite.dat (downloaded automatically)
├── web\                — frontend (index.html, app.js, style.css, favicon.ico)
├── data\               — application data (created automatically)
│   ├── settings.json   — global settings (mixed port, DNS, auth)
│   ├── geodata.json    — geo data download settings (URLs, interval)
│   └── profiles\<name> — profiles: profile.json, config.json, access.log, error.log
├── cmd\xraygoui\       — entry point
├── cmd\distbuild\      — portable distribution builder
└── internal\
    ├── config\         — storage + Xray config generation
    ├── runner\         — starting/stopping the Xray process
    ├── proxy\          — OS system proxy (Windows: HKCU registry)
    ├── tester\         — connection test (DNS, TCP, TLS, proxy)
    ├── xrayapi\        — minimal gRPC client for the Xray stats API
    ├── xrayupdate\     — Xray core release check + install/update
    ├── browser\        — opening URLs in the default browser
    ├── tray\           — system tray icon and context menu
    └── server\         — HTTP server and REST API
```

## Running

```
xraygoui.exe                 — start and open the browser
xraygoui.exe -no-browser     — start without opening the browser
xraygoui.exe -port 9000      — change the web interface port
xraygoui.exe -root <folder>  — application root (defaults to the .exe folder)
xraygoui.exe -data-dir <folder> — data folder (defaults to <root>\data)
```

Web interface: http://127.0.0.1:8899

## Stopping

Right-click the tray icon and pick «Завершить» — the app stops Xray (if it is
running) and closes itself.

## Building from source

```
go build -ldflags "-H=windowsgui" -o xraygoui.exe ./cmd/xraygoui
```

The `-H=windowsgui` flag suppresses the console window on Windows (the app
lives in the system tray); without it a console window is shown as well.

Note: the `Xray\` folder is not part of the git repository, so download
[Xray-core](https://github.com/XTLS/Xray-core) manually (see above) — this is
needed both for running and for `distbuild`, which copies `Xray\` into the
distribution.

## Portable distribution

To assemble a ready-to-run distribution (executable + web UI + Xray + stop scripts):

```
go run ./cmd/distbuild
```

The result is placed in `dist\xraygoui\` and packed into `dist\xraygoui-dist.zip`:

```
dist\xraygoui\
├── xraygoui.exe
├── web\                — web interface
├── Xray\               — Xray binary, geoip.dat / geosite.dat, wintun.dll
└── data\               — empty; profiles and settings appear on first use
```

The folder is fully self-contained: copy it (or extract the zip) to any Windows
machine and run `xraygoui.exe` — no Go toolchain or source code required.
A pre-built `xraygoui-dist.zip` is attached to every [release](https://github.com/pahaone/xrayGOUI/releases) —
downloading it is the recommended way to get started.

Flags:

```
go run ./cmd/distbuild -dist <folder> — output folder (defaults to dist)
go run ./cmd/distbuild -skip-zip      — do not create the zip archive
```

The `dist\` folder is excluded from git.

## REST API (brief)

| Method | Path | Purpose |
|---|---|---|
| GET | `/api/status` | Xray status, mixed port, system proxy |
| GET/PUT | `/api/settings` | global settings |
| GET/POST | `/api/profiles` | list / create profiles |
| GET/PUT/DELETE | `/api/profiles/{name}` | read / update / delete |
| POST | `/api/start/{name}` | start Xray with a profile |
| POST | `/api/stop`, `/api/restart` | stop / restart |
| POST | `/api/test/{name}` | test a profile's connection (DNS, TCP, TLS, proxy) |
| GET | `/api/profiles/{name}/stats` | traffic counters + last connection check / speed test |
| POST/GET/DELETE | `/api/profiles/{name}/speedtest` | start / poll / cancel the download speed test |
| GET | `/api/logs?target=error\|access&profile=...&tail=N` | log tail |
| GET/POST | `/api/systemproxy` | system proxy state / toggle |

## Supported outbound protocols

VLESS (including the `xtls-rprx-vision` flow, REALITY, TLS), VMess, Trojan, Shadowsocks, Hysteria2 (Xray-core 26.x, protocol name `hysteria`, requires an Xray binary with Hysteria support), plus a "direct" mode (freedom). Transports: TCP, WebSocket, gRPC, XHTTP, Hysteria (QUIC).