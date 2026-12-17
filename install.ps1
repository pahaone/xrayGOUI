<#
.SYNOPSIS
    Installs or updates xrayGOUI to the latest version.

.DESCRIPTION
    The script asks for an installation folder (defaults to the current
    directory), downloads the latest xrayGOUI release from GitHub, verifies
    the archive against its SHA256 digest, stops running xraygoui.exe /
    xray.exe processes from the target folder, unpacks the archive and
    replaces the executable, web\ and Xray\ folders. User data (data\) and
    downloaded geo data (geodata\) are preserved. The application is started
    after installation.

.PARAMETER Path
    Installation folder. If omitted, the script asks for it in the terminal.

.PARAMETER NoLaunch
    Do not start the application after installation/update.

.EXAMPLE
    # Install or update with a single command in PowerShell:
    irm https://raw.githubusercontent.com/pahaone/xrayGOUI/main/install.ps1 -OutFile $env:TEMP\xrayGOUI-install.ps1; & $env:TEMP\xrayGOUI-install.ps1

.EXAMPLE
    # Local run with an explicit folder and without starting the application:
    .\install.ps1 -Path "D:\Apps\xrayGOUI" -NoLaunch
#>

param(
    [string]$Path,
    [switch]$NoLaunch
)

$ErrorActionPreference = 'Stop'

$Repo = 'pahaone/xrayGOUI'
$ApiLatestUrl = "https://api.github.com/repos/$Repo/releases/latest"
$ReleasesLatestUrl = "https://github.com/$Repo/releases/latest"
$UserAgent = 'xrayGOUI-installer'
$AssetPattern = '^xraygoui-.*-windows-x64\.zip$'
$SkipDirs = @('data', 'geodata')

function Write-Step {
    param([string]$Message)
    Write-Host "==> $Message" -ForegroundColor Cyan
}

function Write-Warn {
    param([string]$Message)
    Write-Host "!!! $Message" -ForegroundColor Yellow
}

# Older Windows PowerShell (5.1) requires TLS 1.2 for GitHub.
try {
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
} catch {
    # PowerShell 7 (.NET Core) already uses modern TLS -- nothing to do.
}

function Test-UnderDir {
    param([string]$FilePath, [string]$Dir)
    if ([string]::IsNullOrEmpty($FilePath)) { return $false }
    try {
        $full = [IO.Path]::GetFullPath($FilePath)
        $root = [IO.Path]::GetFullPath($Dir)
        if (-not $root.EndsWith('\')) { $root += '\' }
        return $full.StartsWith($root, [StringComparison]::OrdinalIgnoreCase)
    } catch {
        return $false
    }
}

# Resolves the latest release tag from the releases/latest redirect.
function Resolve-LatestTag {
    try {
        $req = [Net.HttpWebRequest]::Create($ReleasesLatestUrl)
        $req.AllowAutoRedirect = $true
        $req.UserAgent = $UserAgent
        $req.Timeout = 30000
        $resp = $req.GetResponse()
        try {
            $uri = $resp.ResponseUri.ToString()
        } finally {
            $resp.Close()
        }
        if ($uri -match '/releases/tag/([^/?#]+)') { return $Matches[1] }
    } catch {
        return $null
    }
    return $null
}

# Returns info about the latest release: version, asset name and URL,
# checksum URL and the SHA256 digest (if GitHub provides one).
function Get-LatestReleaseInfo {
    $apiError = $null
    try {
        $headers = @{ 'User-Agent' = $UserAgent; 'Accept' = 'application/vnd.github+json' }
        $api = Invoke-RestMethod -Uri $ApiLatestUrl -Headers $headers -UseBasicParsing -ErrorAction Stop
        if (-not $api.tag_name) {
            throw 'GitHub API response has no tag_name'
        }
        $asset = $null
        foreach ($a in @($api.assets)) {
            if ($a.name -match $AssetPattern) { $asset = $a; break }
        }
        if (-not $asset) {
            throw "release $($api.tag_name) has no *-windows-x64.zip archive"
        }
        return [pscustomobject]@{
            Version   = ([string]$api.tag_name).TrimStart('v')
            Tag       = [string]$api.tag_name
            AssetName = [string]$asset.name
            AssetUrl  = [string]$asset.browser_download_url
            Sha256Url = ([string]$asset.browser_download_url) + '.sha256'
            Digest    = [string]$asset.digest
        }
    } catch {
        $apiError = $_.Exception.Message
    }

    Write-Warn "GitHub API is unavailable ($apiError), resolving the release from the releases/latest page..."
    $tag = Resolve-LatestTag
    if (-not $tag) {
        throw "Failed to determine the latest xrayGOUI version: $apiError"
    }
    $version = $tag.TrimStart('v')
    $assetName = "xraygoui-$version-windows-x64.zip"
    $assetUrl = "https://github.com/$Repo/releases/download/$tag/$assetName"
    return [pscustomobject]@{
        Version   = $version
        Tag       = $tag
        AssetName = $assetName
        AssetUrl  = $assetUrl
        Sha256Url = "$assetUrl.sha256"
        Digest    = ''
    }
}

function Get-ExpectedSha256 {
    param(
        [Parameter(Mandatory = $true)]$Release,
        [Parameter(Mandatory = $true)][string]$TempDir
    )
    if ($Release.Digest -and ($Release.Digest -match '^sha256:([0-9a-fA-F]{64})$')) {
        return $Matches[1].ToLowerInvariant()
    }
    $shaPath = Join-Path $TempDir ($Release.AssetName + '.sha256')
    Write-Step "Downloading checksum $($Release.AssetName).sha256..."
    try {
        Invoke-WebRequest -Uri $Release.Sha256Url -OutFile $shaPath -UseBasicParsing -Headers @{ 'User-Agent' = $UserAgent } -ErrorAction Stop
    } catch {
        throw "Failed to download the checksum ($($Release.Sha256Url)): $($_.Exception.Message)"
    }
    $text = Get-Content -LiteralPath $shaPath -Raw
    if ($text -match '([0-9a-fA-F]{64})') {
        return $Matches[1].ToLowerInvariant()
    }
    throw "Failed to read SHA256 from $($Release.Sha256Url)"
}

# Stops running xraygoui.exe and xray.exe processes located in Dir.
function Stop-TargetProcesses {
    param([Parameter(Mandatory = $true)][string]$Dir)

    $targets = @()
    try {
        $cim = Get-CimInstance -ClassName Win32_Process -Filter "Name='xraygoui.exe' OR Name='xray.exe'" -ErrorAction Stop
        foreach ($p in $cim) {
            $exe = $p.ExecutablePath
            if ($exe -and (Test-UnderDir -FilePath $exe -Dir $Dir)) {
                $targets += [pscustomobject]@{ Id = [int]$p.ProcessId; Name = [string]$p.Name }
            }
        }
    } catch {
        foreach ($name in @('xraygoui', 'xray')) {
            foreach ($p in @(Get-Process -Name $name -ErrorAction SilentlyContinue)) {
                $exe = $null
                try { $exe = $p.Path } catch { }
                if ($exe -and (Test-UnderDir -FilePath $exe -Dir $Dir)) {
                    $targets += [pscustomobject]@{ Id = $p.Id; Name = "$name.exe" }
                }
            }
        }
    }

    if ($targets.Count -eq 0) { return }

    foreach ($t in $targets) {
        Write-Step "Stopping $($t.Name) (PID $($t.Id))..."
        Stop-Process -Id $t.Id -Force -ErrorAction SilentlyContinue
    }

    $deadline = (Get-Date).AddSeconds(10)
    do {
        Start-Sleep -Milliseconds 200
        $alive = @($targets | Where-Object { Get-Process -Id $_.Id -ErrorAction SilentlyContinue })
    } while ($alive.Count -gt 0 -and (Get-Date) -lt $deadline)

    if ($alive.Count -gt 0) {
        throw "Failed to stop the running xrayGOUI/Xray processes (PID: $($alive.Id -join ', ')). Quit the application from the tray and retry the installation."
    }
    Start-Sleep -Milliseconds 200
}

# Finds the distribution root inside the extracted archive
# (the archive may contain a nested xraygoui\ folder).
function Find-ArchiveRoot {
    param([Parameter(Mandatory = $true)][string]$ExtractDir)

    if (Test-Path -LiteralPath (Join-Path $ExtractDir 'xraygoui.exe') -PathType Leaf) {
        return $ExtractDir
    }
    $found = Get-ChildItem -LiteralPath $ExtractDir -Filter 'xraygoui.exe' -Recurse -File -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($found) { return $found.DirectoryName }
    throw 'xraygoui.exe was not found in the downloaded archive'
}

# Replaces xraygoui.exe, web\ and Xray\ (and any other distribution items)
# in the target folder without touching data\ and geodata\.
function Copy-Distribution {
    param(
        [Parameter(Mandatory = $true)][string]$SourceDir,
        [Parameter(Mandatory = $true)][string]$DestDir
    )
    $items = @(Get-ChildItem -LiteralPath $SourceDir -Force)
    if ($items.Count -eq 0) { throw 'The extracted archive is empty' }

    foreach ($item in $items) {
        $name = $item.Name
        if ($item.PSIsContainer -and ($SkipDirs -contains $name.ToLowerInvariant())) {
            continue
        }
        $dest = Join-Path $DestDir $name
        if ($item.PSIsContainer) {
            if (Test-Path -LiteralPath $dest) {
                Remove-Item -LiteralPath $dest -Recurse -Force
            }
            Copy-Item -LiteralPath $item.FullName -Destination $dest -Recurse -Force
        } else {
            Copy-Item -LiteralPath $item.FullName -Destination $dest -Force
        }
        Write-Step "Installed: $name"
    }
}

function Main {
    # --- 1. Installation folder ---------------------------------------------
    # Default to the current PowerShell directory (where the user ran the
    # command). Do NOT use $PSScriptRoot: when the script is downloaded to
    # %TEMP% and executed from there, the script folder would be Temp.
    $defaultDir = (Get-Location).ProviderPath

    $installDir = $Path
    if (-not $installDir) {
        Write-Host ''
        Write-Host 'Where should xrayGOUI be installed?'
        Write-Host "Default folder: $defaultDir"
        $answer = $null
        try {
            $answer = Read-Host 'Press Enter to install into the default folder, or type another path'
        } catch {
            $answer = $null
        }
        if ([string]::IsNullOrWhiteSpace($answer)) {
            $installDir = $defaultDir
        } else {
            $installDir = $answer.Trim().Trim('"')
        }
    }

    $installDir = [Environment]::ExpandEnvironmentVariables($installDir)
    if (-not [IO.Path]::IsPathRooted($installDir)) {
        $baseDir = (Get-Location).ProviderPath
        $installDir = Join-Path $baseDir $installDir
    }
    $installDir = [IO.Path]::GetFullPath($installDir)

    if (Test-Path -LiteralPath $installDir -PathType Leaf) {
        throw "Path '$installDir' points to a file, not to a folder"
    }
    if (-not (Test-Path -LiteralPath $installDir)) {
        Write-Step "Creating folder $installDir..."
        New-Item -ItemType Directory -Path $installDir -Force | Out-Null
    }

    $isUpdate = Test-Path -LiteralPath (Join-Path $installDir 'xraygoui.exe') -PathType Leaf
    if ($isUpdate) {
        Write-Host ''
        Write-Host "Updating the existing installation in $installDir" -ForegroundColor Cyan
    }

    # --- 2. Latest release --------------------------------------------------
    Write-Host ''
    Write-Step 'Checking for the latest xrayGOUI version...'
    $release = Get-LatestReleaseInfo
    Write-Step "Latest version: $($release.Version) ($($release.AssetName))"

    $tmpDir = Join-Path ([IO.Path]::GetTempPath()) ('xraygoui-install-' + [Guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $tmpDir -Force | Out-Null

    try {
        # --- 3. Download and SHA256 verification ----------------------------
        $zipPath = Join-Path $tmpDir $release.AssetName
        Write-Step "Downloading $($release.AssetName)..."
        try {
            Invoke-WebRequest -Uri $release.AssetUrl -OutFile $zipPath -UseBasicParsing -Headers @{ 'User-Agent' = $UserAgent } -ErrorAction Stop
        } catch {
            throw "Failed to download $($release.AssetUrl): $($_.Exception.Message)"
        }

        $expected = Get-ExpectedSha256 -Release $release -TempDir $tmpDir
        $actual = (Get-FileHash -LiteralPath $zipPath -Algorithm SHA256).Hash.ToLowerInvariant()
        if ($actual -ne $expected) {
            throw "Archive checksum mismatch! Expected $expected, got $actual. Installation cancelled."
        }
        Write-Step "SHA256 verified: $actual"

        # --- 4. Extraction --------------------------------------------------
        $extractDir = Join-Path $tmpDir 'extract'
        Write-Step 'Extracting the archive...'
        Add-Type -AssemblyName System.IO.Compression.FileSystem
        [IO.Compression.ZipFile]::ExtractToDirectory($zipPath, $extractDir)
        $srcRoot = Find-ArchiveRoot -ExtractDir $extractDir

        # --- 5. Stop processes running from the target folder ---------------
        Stop-TargetProcesses -Dir $installDir

        # --- 6. Replace files ------------------------------------------------
        Write-Step "Installing xrayGOUI $($release.Version) into $installDir..."
        Copy-Distribution -SourceDir $srcRoot -DestDir $installDir

        $exePath = Join-Path $installDir 'xraygoui.exe'
        if (-not (Test-Path -LiteralPath $exePath -PathType Leaf)) {
            throw "Installation failed: $exePath was not found"
        }

        # --- 7. Start the application ---------------------------------------
        Write-Host ''
        Write-Host "Done: xrayGOUI $($release.Version) installed into $installDir" -ForegroundColor Green
        Write-Host 'Your data (data\), geo data (geodata\) and profiles were preserved.'

        if ($NoLaunch) {
            Write-Step 'Skipping the application launch (-NoLaunch).'
        } else {
            Write-Step 'Starting xrayGOUI...'
            Start-Process -FilePath $exePath -WorkingDirectory $installDir
            Write-Host 'The web interface will open in the browser: http://127.0.0.1:8899'
        }
    } finally {
        if (Test-Path -LiteralPath $tmpDir) {
            Remove-Item -LiteralPath $tmpDir -Recurse -Force -ErrorAction SilentlyContinue
        }
    }
}

Main
