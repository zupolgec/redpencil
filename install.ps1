# Installs redpencil, the helper of the redpencil Chrome extension, on
# Windows and connects it to your browsers. No administrator rights needed.
#
#   irm https://raw.githubusercontent.com/zupolgec/redpencil/main/install.ps1 | iex
#
# Environment:
#   REDPENCIL_INSTALL_DIR   install into this folder (default: %LOCALAPPDATA%\redpencil\bin)
#   REDPENCIL_VERSION       a release (e.g. 0.3.14) instead of the latest
#   REDPENCIL_DOWNLOAD_BASE where releases are (for tests; the checksum is
#                           always verified)

function Install-Redpencil {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue'
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

    $base = if ($env:REDPENCIL_DOWNLOAD_BASE) { $env:REDPENCIL_DOWNLOAD_BASE } else { 'https://github.com/zupolgec/redpencil/releases' }
    $installDir = if ($env:REDPENCIL_INSTALL_DIR) { $env:REDPENCIL_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA 'redpencil\bin' }

    $arch = switch ($env:PROCESSOR_ARCHITECTURE) {
        'AMD64' { 'amd64' }
        'ARM64' { 'arm64' }
        default { throw "redpencil has no build for $($env:PROCESSOR_ARCHITECTURE) (amd64 and arm64 only)" }
    }
    # a 32-bit or emulated PowerShell on an ARM64 machine
    if ($env:PROCESSOR_ARCHITEW6432 -eq 'ARM64') { $arch = 'arm64' }

    if ($env:REDPENCIL_VERSION) {
        $tag = 'v' + $env:REDPENCIL_VERSION.TrimStart('v')
    } else {
        $request = [Net.WebRequest]::Create("$base/latest")
        $request.AllowAutoRedirect = $false
        $response = $request.GetResponse()
        $location = $response.Headers['Location']
        $response.Close()
        if (-not $location -or $location -notmatch '/tag/(.+)$') {
            throw "can't find the latest release at $base/latest (set REDPENCIL_VERSION to pick one)"
        }
        $tag = $Matches[1]
    }

    $asset = "redpencil_windows_$arch.zip"
    $tmp = Join-Path ([IO.Path]::GetTempPath()) ("redpencil-" + [Guid]::NewGuid())
    New-Item -ItemType Directory -Path $tmp | Out-Null
    try {
        Write-Host "Downloading redpencil $($tag.TrimStart('v')) for windows/$arch"
        $zip = Join-Path $tmp $asset
        try {
            Invoke-WebRequest -UseBasicParsing -Uri "$base/download/$tag/$asset" -OutFile $zip
            Invoke-WebRequest -UseBasicParsing -Uri "$base/download/$tag/SHA256SUMS" -OutFile (Join-Path $tmp 'SHA256SUMS')
        } catch {
            throw "can't download $base/download/$tag/$asset`: is $tag a release?"
        }
        $want = $null
        foreach ($line in Get-Content (Join-Path $tmp 'SHA256SUMS')) {
            $parts = $line -split '\s+', 2
            if ($parts.Count -eq 2 -and $parts[1].TrimStart('*') -eq $asset) { $want = $parts[0].ToLower() }
        }
        if (-not $want) { throw "$asset is not in the checksums of $tag" }
        $got = (Get-FileHash -Algorithm SHA256 $zip).Hash.ToLower()
        if ($got -ne $want) { throw "checksum mismatch for $asset (expected $want, got $got): not installed" }

        Expand-Archive -Path $zip -DestinationPath (Join-Path $tmp 'x')
        New-Item -ItemType Directory -Force -Path $installDir | Out-Null
        $dest = Join-Path $installDir 'redpencil.exe'
        $old = "$dest.old"
        if (Test-Path $old) { Remove-Item -Force $old -ErrorAction SilentlyContinue }
        # a running redpencil.exe can't be overwritten, but it can be renamed away
        if (Test-Path $dest) { Move-Item -Force $dest $old }
        try {
            Copy-Item (Join-Path $tmp 'x\redpencil.exe') $dest
        } catch {
            if (Test-Path $old) { Move-Item -Force $old $dest }
            throw
        }
        Write-Host "Installed $dest ($(& $dest --version))"

        $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
        if (-not (($userPath -split ';') -contains $installDir)) {
            $newPath = if ($userPath) { "$userPath;$installDir" } else { $installDir }
            [Environment]::SetEnvironmentVariable('Path', $newPath, 'User')
            $env:Path = "$env:Path;$installDir"
            Write-Host "Added $installDir to your PATH (open a new terminal to use it)."
        }

        & $dest install
        if ($LASTEXITCODE -ne 0) {
            Write-Warning "connecting to the browsers failed: run 'redpencil install' again"
        }
        Write-Host ''
        Write-Host 'Next: install the redpencil extension from the Chrome Web Store, then click its icon on a page.'
    } finally {
        Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
    }
}

Install-Redpencil
