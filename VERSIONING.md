# xrayGOUI Versioning System

The project uses semantic versioning: **MAJOR.MINOR.PATCH** (e.g., `1.1.0`).

## Where the version is stored

The single source of truth is the file [`internal/version/VERSION`](internal/version/VERSION).
The `internal/version` package embeds this file into the binary via `go:embed`,
so the version in the built `xraygoui.exe` always matches the version in the sources —
no `-ldflags` are needed when building.

## Bump rules

**The version must be bumped after every completed task.** The bump type is chosen based on the nature of the task:

| Change | What to bump | Command |
|---|---|---|
| Bug fix, minor change, refactoring | PATCH | `.\bump_version.ps1` |
| New feature, new UI/API functionality | MINOR | `.\bump_version.ps1 -Minor` |
| Breaking changes (settings.json, profile, or API format) | MAJOR | `.\bump_version.ps1 -Major` |

When bumping MAJOR and MINOR, the lower digits are reset to zero
(1.4.2 → 2.0.0 or 1.5.0).

The script is run from the project root and prints the result, for example:

```
PS G:\programming\xrayGOUI> .\bump_version.ps1 -Minor
1.0.0 -> 1.1.0
```

## Where the version is displayed

- **Web interface** — a badge in the header next to the «xrayGOUI» title (the data comes from `GET /api/status`, the `version` field). A second badge next to it shows the Xray core version (the `xrayVersion` field, detected by running `xray version`).
- **Command line** — `xraygoui.exe -version` prints `xrayGOUI <version>` and exits.
- **Startup log** — the line `xrayGOUI <version>: web interface is available at ...`.

## Application update check

The application checks GitHub for a fresh xrayGOUI release once a day and
at startup (`internal/appupdate`); it only reads the release metadata and
never downloads or installs anything by itself. When a newer version is
published, the application version badge in the header gets a yellow «⚠»
mark and the «xrayGOUI update» dialog (opened by clicking the badge) shows
the available version. The update is installed only on an explicit user
command from that dialog: the release archive is downloaded, its SHA256
digest is verified, the distribution files are replaced (keeping `data\`
and `geodata\`) and the application is restarted. The state is available
via `GET /api/appupdate` and the `appUpdateAvailable` / `appLatestVersion`
fields of `GET /api/status`.

## Building

The version is included into the build automatically:

```powershell
go build -ldflags "-H=windowsgui" -o xraygoui.exe ./cmd/xraygoui   # regular build (Windows: no console window)
go run ./cmd/distbuild                     # distribution into dist/
```