# fleetdeck installer for Windows.
#
#   irm https://raw.githubusercontent.com/0aub/fleetdeck/main/install.ps1 | iex
#
# Settings (environment variables):
#   FLEETDECK_VERSION      a release tag such as v0.1.0 (default: the latest)
#   FLEETDECK_INSTALL_DIR  where to put the program (default: %LOCALAPPDATA%\Programs\fleetdeck)
#
# It downloads fleetdeck.exe from the GitHub release, checks it against the
# release's checksums.txt, copies it into place and adds that folder to your
# user PATH. Run `fleetdeck init` afterwards to set up this machine.
# Using WSL? Install inside WSL with install.sh instead.

$ErrorActionPreference = 'Stop'
$repo = '0aub/fleetdeck'
$version = if ($env:FLEETDECK_VERSION) { $env:FLEETDECK_VERSION } else { 'latest' }
$dir = if ($env:FLEETDECK_INSTALL_DIR) { $env:FLEETDECK_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA 'Programs\fleetdeck' }

$arch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64') { 'arm64' } else { 'amd64' }
$asset = "fleetdeck-windows-$arch.exe"
$base = if ($version -eq 'latest') { "https://github.com/$repo/releases/latest/download" } else { "https://github.com/$repo/releases/download/$version" }

$tmp = Join-Path ([IO.Path]::GetTempPath()) ("fleetdeck-" + [guid]::NewGuid())
New-Item -ItemType Directory -Path $tmp | Out-Null
try {
    Write-Host "  downloading $asset ($version)"
    try {
        Invoke-WebRequest -UseBasicParsing "$base/$asset" -OutFile (Join-Path $tmp $asset)
        Invoke-WebRequest -UseBasicParsing "$base/checksums.txt" -OutFile (Join-Path $tmp 'checksums.txt')
    } catch {
        # a private repo needs a signed-in GitHub CLI
        if (-not (Get-Command gh -ErrorAction SilentlyContinue)) { throw "download failed (is there a release? a private repo needs the GitHub CLI signed in)" }
        $tag = if ($version -eq 'latest') { @() } else { @($version) }
        gh release download @tag --repo $repo --pattern $asset --pattern checksums.txt --dir $tmp --clobber
        if ($LASTEXITCODE -ne 0) { throw "download failed" }
    }

    $line = Get-Content (Join-Path $tmp 'checksums.txt') | Where-Object { $_ -match " $([regex]::Escape($asset))$" } | Select-Object -First 1
    if (-not $line) { throw "$asset is not in checksums.txt" }
    $want = ($line -split ' ')[0]
    $got = (Get-FileHash (Join-Path $tmp $asset) -Algorithm SHA256).Hash.ToLower()
    if ($got -ne $want) { throw "checksum mismatch: the download is damaged or was changed" }

    New-Item -ItemType Directory -Force -Path $dir | Out-Null
    $target = Join-Path $dir 'fleetdeck.exe'
    if (Test-Path $target) {
        # a running fleetdeck.exe can be renamed but not overwritten
        Move-Item -Force $target "$target.old"
    }
    Move-Item -Force (Join-Path $tmp $asset) $target
    Write-Host "  installed $(& $target version) to $target"

    $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
    if (-not ($userPath -split ';' | Where-Object { $_ -eq $dir })) {
        [Environment]::SetEnvironmentVariable('Path', ($userPath.TrimEnd(';') + ';' + $dir), 'User')
        $env:Path += ";$dir"
        Write-Host "  added $dir to your PATH (new terminals pick it up)"
    }
    Write-Host "  next: fleetdeck init"
} finally {
    Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}
