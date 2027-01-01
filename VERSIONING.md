# xrayGOUI Versioning System

The project uses semantic versioning: **MAJOR.MINOR.PATCH** (e.g., `1.1.0`).

## Where the version is stored

The single source of truth is the file [`internal/version/VERSION`](internal/version/VERSION).
The `internal/version` package embeds this file into the binary via `go:embed`,
so the version in the built `xraygoui.exe` always matches the version in the sources —
no `-ldflags` are needed when building.

## Bump rules

**The version is bumped only when the task changes the application's own code**
(sources of `xrayGOUI`: `cmd/`, `internal/`, the web interface and any other files
that affect the binary, its behaviour or its UI). Tasks that only touch rules
(`.clinerules`), documentation (`README.md`, `VERSIONING.md`), helper scripts
(`bump_version.ps1`, `install.ps1`), Xray sources or other repository
housekeeping files do **not** bump the version: `bump_version.ps1` is not run and
no new `## [X.Y.Z]` section is added to `CHANGELOG.md` (they are still committed
and pushed as usual).

The bump type is chosen based on the nature of the code change:

| Change | What to bump | Command |
|---|---|---|
| Bug fix, minor change, refactoring | PATCH | `.\bump_version.ps1` |
| New feature, new UI/API functionality | MINOR | `.\bump_version.ps1 -Minor` |
| Breaking changes (settings.json, profile, or API format) | MAJOR | `.\bump_version.ps1 -Major` |

When bumping MAJOR and MINOR, the lower digits are reset to zero
(1.4.2 → 2.0.0 or 1.5.0).

## Changelog

**The changelog must be maintained** in [`CHANGELOG.md`](CHANGELOG.md)
(Keep a Changelog format). Every version bump must add a section

```markdown
## [X.Y.Z] - YYYY-MM-DD

### Added / Changed / Fixed / Removed
- ...
```

with a short user-facing summary of the changes, **before committing**, so the
changelog entry and the version bump land in the same commit.

**Every GitHub Release description must contain the changelog for that
version.** The release workflow extracts the `## [<version>]` section from
`CHANGELOG.md` and uses it as the release notes; if the section is missing,
the workflow fails and the release is not published.

After the version is bumped, the changes must be committed and pushed to GitHub:

```powershell
git add -A
git commit -m "<meaningful description of what changed>"
git push origin main
```

The `-m` message must be a meaningful description of the actual changes
(e.g. `fix: ignore .vscode directory`, `feat: add routing presets`), not a
generic `bump version` — optionally with the version appended (`(v<version>)`).
If the user explicitly forbids committing/pushing, skip these steps.

The local application build (`go build -ldflags "-H=windowsgui" -o xraygoui.exe
./cmd/xraygoui`) is performed **automatically as soon as the change is ready** —
right after the application code edits are finished (and the version and
`CHANGELOG.md` entry are updated when required), without waiting for a separate
command. It is only needed when the task changed the application code; tasks that
do not touch the code (rules, documentation, scripts) do not require a build. The
release archives (`go run ./cmd/distbuild`) are still built by the release
workflow — a local `distbuild` run is only for verification.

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
go run ./cmd/distbuild                     # distribution into dist/ (Windows and Linux)
```

The distribution archive is named after the release asset:
`xraygoui-<version>-<os>-<arch>.zip` (for example
`xraygoui-1.26.0-windows-x64.zip` / `xraygoui-1.26.0-linux-x64.zip`) with a
`*.zip.sha256` checksum next to it.

## Releasing

Releases are built and published by GitHub Actions ([`.github/workflows/release.yml`](.github/workflows/release.yml)):

1. Bump the version with `.\bump_version.ps1` (patch/minor/major as usual), add the matching `## [<version>]` section to `CHANGELOG.md` and commit both together.
2. Push a tag matching the version exactly: `v<MAJOR.MINOR.PATCH>` (e.g. `git tag v1.26.0 && git push origin v1.26.0`).
3. The workflow verifies that the tag equals `v` + `internal/version/VERSION`, runs `go vet` and `go test`, builds the Windows x64 and Linux x64 distributions with the latest stable Xray-core release and creates the GitHub Release with the archives and their `.sha256` files. The release description is taken from the `CHANGELOG.md` section for this version (a missing section fails the release job).

A manual run (`workflow_dispatch`) performs the same build and, on success, automatically publishes (or updates) the GitHub Release for the version from `internal/version/VERSION`; `create_release: false` skips publishing, and `xray_tag` can pin a specific Xray-core release tag.