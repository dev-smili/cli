# Installs smili on Windows from its GitHub Releases:
#
#   irm https://dev-smili.github.io/cli/install.ps1 | iex
#
# Pass a version to install that release instead of the latest:
#
#   & ([scriptblock]::Create((irm https://dev-smili.github.io/cli/install.ps1))) -Version 3.0.1
#
# Environment variables (used when the matching parameter isn't given):
#   SMILI_VERSION      Version to install (default: latest)
#   SMILI_INSTALL_DIR  Directory to install smili into (default: ~\.local\bin)
#   SMILI_DOWNLOAD_URL Where to download the archives from instead of the
#                      release (for testing a local build; needs a version)
#
# The install directory is added to your user PATH if it isn't there already.
# Running it again updates smili in place.

param(
  [string]$Version = $(if ($env:SMILI_VERSION) { $env:SMILI_VERSION } else { 'latest' }),
  [string]$InstallDir = $(if ($env:SMILI_INSTALL_DIR) { $env:SMILI_INSTALL_DIR } else { Join-Path $HOME '.local\bin' })
)

# Errors are thrown rather than calling exit, which would close the window of
# anyone running this through `irm | iex`.
function Install-Smili {
  param([string]$Version, [string]$InstallDir)

  $ErrorActionPreference = 'Stop'
  # The progress bar makes downloads much slower in Windows PowerShell.
  $ProgressPreference = 'SilentlyContinue'
  # Windows PowerShell 5.1 doesn't enable TLS 1.2, which GitHub requires, by default.
  [Net.ServicePointManager]::SecurityProtocol =
    [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

  $repo = 'dev-smili/cli'

  # PROCESSOR_ARCHITEW6432 is set when a 32-bit shell runs on 64-bit Windows.
  $cpu = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
  $arch = switch ($cpu) {
    'AMD64' { 'amd64' }
    'ARM64' { 'arm64' }
    default { throw "smili install: unsupported architecture: $cpu" }
  }

  if ($Version -eq 'latest') {
    if ($env:SMILI_DOWNLOAD_URL) {
      throw 'smili install: SMILI_DOWNLOAD_URL needs a version, not latest'
    }
    $release = Invoke-RestMethod -UseBasicParsing "https://api.github.com/repos/$repo/releases/latest"
    $Version = $release.tag_name
  }
  $Version = $Version -replace '^v', ''
  if ($Version -notmatch '^[A-Za-z0-9.+-]+$') {
    throw "smili install: invalid version: $Version"
  }

  $archive = "smili_${Version}_windows_${arch}.zip"
  $baseUrl = if ($env:SMILI_DOWNLOAD_URL) { $env:SMILI_DOWNLOAD_URL } else { "https://github.com/$repo/releases/download/v$Version" }
  $tmp = Join-Path ([IO.Path]::GetTempPath()) ([Guid]::NewGuid().ToString())
  New-Item -ItemType Directory -Path $tmp | Out-Null

  try {
    Write-Host "Downloading smili $Version (windows/$arch)..."
    $zip = Join-Path $tmp $archive
    $sums = Join-Path $tmp 'checksums.txt'
    Invoke-WebRequest -UseBasicParsing "$baseUrl/$archive" -OutFile $zip
    Invoke-WebRequest -UseBasicParsing "$baseUrl/checksums.txt" -OutFile $sums

    $expected = Get-Content $sums |
      ForEach-Object { $f = $_ -split '\s+'; if ($f[1] -eq $archive) { $f[0] } } |
      Select-Object -First 1
    if (-not $expected) {
      throw "smili install: no checksum for $archive in checksums.txt"
    }
    $actual = (Get-FileHash -Algorithm SHA256 $zip).Hash
    if ($actual -ne $expected) {
      throw "smili install: checksum mismatch for $archive (expected $expected, got $actual)"
    }

    Expand-Archive -Path $zip -DestinationPath $tmp -Force
    New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
    $exe = Join-Path $InstallDir 'smili.exe'
    try {
      Copy-Item (Join-Path $tmp 'smili.exe') $exe -Force
    } catch {
      throw "smili install: could not write $exe. Close any running smili and try again. $_"
    }
  } finally {
    Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
  }

  Write-Host "Installed $(& $exe --version) to $exe"

  $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
  $entries = @($userPath -split ';' | Where-Object { $_ } | ForEach-Object { $_.TrimEnd('\') })
  if ($entries -notcontains $InstallDir.TrimEnd('\')) {
    $newPath = (@($entries) + $InstallDir) -join ';'
    [Environment]::SetEnvironmentVariable('Path', $newPath, 'User')
    $env:Path = "$env:Path;$InstallDir"
    Write-Host ""
    Write-Host "Added $InstallDir to your user PATH. Open a new terminal to use smili there."
  }
}

Install-Smili -Version $Version -InstallDir $InstallDir
