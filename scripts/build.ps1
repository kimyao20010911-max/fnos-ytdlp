# Build the fnOS .fpk package from source.
#
# Requires:
#   - Go 1.21+            (go.exe on PATH, or set $env:GO)
#   - Python 3.11+        (python.exe on PATH, or set $env:PYTHON)
#   - curl.exe, tar.exe   (ship with Windows 10/11)
#
# Usage:
#   .\scripts\build.ps1
#   .\scripts\build.ps1 -Version 1.0.3
#   .\scripts\build.ps1 -Proxy http://127.0.0.1:7890

param(
    [string]$Version = "",
    [string]$Proxy = ""
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

$go = if ($env:GO) { $env:GO } else { 'go' }
$py = if ($env:PYTHON) { $env:PYTHON } else { 'python' }

& $go version *> $null
if ($LASTEXITCODE -ne 0) { throw "Go not found. Install Go 1.21+ or set `$env:GO." }
& $py --version *> $null
if ($LASTEXITCODE -ne 0) { throw "Python not found. Install Python 3.11+ or set `$env:PYTHON." }

$curlArgs = @('--fail', '--location', '--retry', '3', '--retry-delay', '5', '-m', '1800')
if ($Proxy) { $curlArgs += @('--proxy', $Proxy) }

$dl = Join-Path $root 'downloads'
New-Item -ItemType Directory -Force $dl | Out-Null

function Fetch-Asset([string]$Name, [string]$Url) {
    $dest = Join-Path $dl $Name
    if ((Test-Path $dest) -and ((Get-Item $dest).Length -gt 1MB)) {
        Write-Host "  [skip] $Name"
        return $dest
    }
    Write-Host "  [get ] $Name"
    & curl.exe @curlArgs -o $dest $Url
    if ($LASTEXITCODE -ne 0) { throw "Download failed: $Url" }
    return $dest
}

Write-Host '[1/5] Fetching Linux binaries...'
$ytdlp = Fetch-Asset 'yt-dlp_linux' 'https://github.com/yt-dlp/yt-dlp/releases/latest/download/yt-dlp_linux'
$denoZip = Fetch-Asset 'deno-linux.zip' 'https://github.com/denoland/deno/releases/latest/download/deno-x86_64-unknown-linux-gnu.zip'
$ffTar = Fetch-Asset 'ffmpeg-linux.tar.xz' 'https://github.com/BtbN/FFmpeg-Builds/releases/latest/download/ffmpeg-master-latest-linux64-gpl.tar.xz'

Write-Host '[2/5] Extracting...'
$ffDir = Join-Path $dl 'ffmpeg'; New-Item -ItemType Directory -Force $ffDir | Out-Null
if (-not (Get-ChildItem $ffDir -Recurse -Filter 'ffmpeg' -File -ErrorAction SilentlyContinue)) {
    & tar.exe -xf $ffTar -C $ffDir
    if ($LASTEXITCODE -ne 0) { throw 'Failed to extract ffmpeg archive' }
}
$denoDir = Join-Path $dl 'deno'; New-Item -ItemType Directory -Force $denoDir | Out-Null
if (-not (Test-Path (Join-Path $denoDir 'deno'))) {
    Expand-Archive -Path $denoZip -DestinationPath $denoDir -Force
}
$ff = Get-ChildItem $ffDir -Recurse -Filter 'ffmpeg' -File | Select-Object -First 1
if (-not $ff) { throw 'ffmpeg binary not found in archive' }

Write-Host '[3/5] Cross-compiling server (linux/amd64)...'
$env:GOOS = 'linux'; $env:GOARCH = 'amd64'; $env:CGO_ENABLED = '0'
$serverOut = Join-Path $root 'app\server\ytdlp-server'
New-Item -ItemType Directory -Force (Join-Path $root 'app\server') | Out-Null
Push-Location (Join-Path $root 'src')
try {
    & $go build -trimpath -ldflags '-s -w' -o $serverOut .
    if ($LASTEXITCODE -ne 0) { throw 'go build failed' }
}
finally { Pop-Location }

Write-Host '[4/5] Assembling payload...'
Copy-Item $ytdlp (Join-Path $root 'app\server\yt-dlp') -Force
Copy-Item $ff.FullName (Join-Path $root 'app\server\ffmpeg') -Force
Copy-Item (Join-Path $denoDir 'deno') (Join-Path $root 'app\server\deno') -Force

if ($Version) {
    $mf = Join-Path $root 'manifest'
    $text = [IO.File]::ReadAllText($mf, [Text.Encoding]::UTF8)
    $text = [Text.RegularExpressions.Regex]::Replace($text, '(?m)^version\s*=.*$', "version               = $Version")
    [IO.File]::WriteAllText($mf, $text, (New-Object Text.UTF8Encoding($false)))
    Write-Host "  manifest version -> $Version"
}

Write-Host '[5/5] Packing fpk...'
& $py (Join-Path $root 'src\build_fpk.py') $root $root
if ($LASTEXITCODE -ne 0) { throw 'fpk build failed' }

Get-ChildItem $root -Filter *.fpk | Select-Object Name, @{n = 'MB'; e = { [math]::Round($_.Length / 1MB, 1) } } | Format-Table -AutoSize
