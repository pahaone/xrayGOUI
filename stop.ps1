# Stops xrayGOUI and Xray.
# The order matters: first stop Xray gracefully (via API or forcibly),
# then xrayGOUI, otherwise killing xraygoui.exe would leave the xray.exe process orphaned.

$ErrorActionPreference = 'SilentlyContinue'

# The web interface port is taken from data\settings.json (default 8899).
$webPort = 8899
$settingsPath = Join-Path $PSScriptRoot 'data\settings.json'
if (Test-Path $settingsPath) {
    try {
        $s = Get-Content $settingsPath -Raw | ConvertFrom-Json
        if ($s.webPort -ge 1 -and $s.webPort -le 65535) { $webPort = $s.webPort }
    } catch { }
}

# 1. Stop Xray: gracefully via API first, forcibly if that fails.
if (Get-Process -Name xray) {
    try {
        Invoke-RestMethod -Method Post -Uri "http://127.0.0.1:$webPort/api/stop" -TimeoutSec 5 | Out-Null
        Write-Host 'Xray остановлен через API.'
    } catch {
        Write-Host 'API недоступен — останавливаю xray.exe принудительно.'
        Stop-Process -Name xray -Force
    }
}

# 2. Stop xrayGOUI.
if (Get-Process -Name xraygoui) {
    Stop-Process -Name xraygoui -Force
    Write-Host 'xrayGOUI остановлен.'
}

# 3. In case of a race: if xray.exe is still alive, kill it.
if (Get-Process -Name xray) {
    Stop-Process -Name xray -Force
    Write-Host 'xray.exe остановлен принудительно.'
}

if (-not (Get-Process -Name xray, xraygoui)) {
    Write-Host 'Готово: xrayGOUI и Xray остановлены.'
} else {
    Write-Host 'Внимание: не удалось остановить все процессы.'
    exit 1
}