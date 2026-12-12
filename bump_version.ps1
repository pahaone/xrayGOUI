# bump_version.ps1 - bumps the xrayGOUI version in internal/version/VERSION.
#
# Usage:
#   .\bump_version.ps1            # bump PATCH  (bug fixes, minor changes)
#   .\bump_version.ps1 -Minor     # bump MINOR  (new feature)
#   .\bump_version.ps1 -Major     # bump MAJOR  (breaking changes)
#
# Example: .\bump_version.ps1 -Minor   -> 1.0.0 becomes 1.1.0

param(
    [switch]$Major,
    [switch]$Minor,
    [switch]$Patch
)

$ErrorActionPreference = 'Stop'

$versionFile = Join-Path $PSScriptRoot 'internal\version\VERSION'
if (-not (Test-Path $versionFile)) {
    Write-Error "version file not found: $versionFile"
}

$raw = (Get-Content $versionFile -Raw).Trim()
if ($raw -notmatch '^(\d+)\.(\d+)\.(\d+)$') {
    Write-Error "invalid version format: '$raw' (expected MAJOR.MINOR.PATCH)"
}

$vMajor = [int]$Matches[1]
$vMinor = [int]$Matches[2]
$vPatch = [int]$Matches[3]

$count = @($Major, $Minor, $Patch | Where-Object { $_ }).Count
if ($count -gt 1) {
    Write-Error 'specify only one of: -Major, -Minor, -Patch'
}

if ($Major)      { $vMajor++; $vMinor = 0; $vPatch = 0 }
elseif ($Minor)  { $vMinor++; $vPatch = 0 }
else             { $vPatch++ }   # default: PATCH

$new = "$vMajor.$vMinor.$vPatch"
Set-Content -Path $versionFile -Value $new -NoNewline -Encoding ascii

Write-Host "$raw -> $new"