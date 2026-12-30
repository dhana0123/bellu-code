# Bellu Code installer for Windows.
#
#   irm <release>/install.ps1 | iex
#   .\install.ps1 -Version 1.2.3
#
# Environment:
#   BELLU_RELEASE_URL  Release base URL (default https://github.com/dhana0123/bellu-code/releases).
#   BELLU_VERSION      Version to install (default: latest release).
#   BELLU_INSTALL_DIR  Install folder (default ~\.bellu\bin).
#
# Nothing is written to the install folder unless the archive checksum matches SHA256SUMS.
[CmdletBinding()]
param(
  [string]$Version = $env:BELLU_VERSION,
  [switch]$NoModifyPath
)

$ErrorActionPreference = 'Stop'
# Show-Banner prints the Bellu Code logo: "bellu" in gray, "code" in orange.
function Show-Banner([string]$Version) {
  Write-Host ''
  Write-Host -NoNewline '  █           █ █      ' -ForegroundColor DarkGray
  Write-Host '                   █      ' -ForegroundColor DarkYellow
  Write-Host -NoNewline '  █▀▀▀█ █▀▀▀█ █ █ █   █' -ForegroundColor DarkGray
  Write-Host '   █▀▀▀▀ █▀▀▀█ █▀▀▀█ █▀▀▀█' -ForegroundColor DarkYellow
  Write-Host -NoNewline '  █   █ █▀▀▀▀ █ █ █   █' -ForegroundColor DarkGray
  Write-Host '   █     █   █ █   █ █▀▀▀▀' -ForegroundColor DarkYellow
  Write-Host -NoNewline '  █▄▄▄█ █▄▄▄▄ █ █ █▄▄▄█' -ForegroundColor DarkGray
  Write-Host '   █▄▄▄▄ █▄▄▄█ █▄▄▄█ █▄▄▄▄' -ForegroundColor DarkYellow
  Write-Host ''
  Write-Host "  Bellu Code $Version is installed."
  Write-Host '  Type bellu in a project folder to get started.'
  Write-Host ''
}
$ProgressPreference = 'SilentlyContinue'

function Fail([string]$Message) {
  [Console]::Error.WriteLine("bellu install: $Message")
  exit 1
}

$releaseUrl = if ($env:BELLU_RELEASE_URL) { $env:BELLU_RELEASE_URL } else { 'https://github.com/dhana0123/bellu-code/releases' }
$releaseUrl = $releaseUrl.TrimEnd('/')
$installDir = if ($env:BELLU_INSTALL_DIR) { $env:BELLU_INSTALL_DIR } else { Join-Path $HOME '.bellu\bin' }

# Target detection. Only windows-x64 is published.
if (-not [System.Runtime.InteropServices.RuntimeInformation]::IsOSPlatform([System.Runtime.InteropServices.OSPlatform]::Windows)) {
  Fail 'install.ps1 supports Windows only; use install.sh on Linux and macOS'
}
$arch = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()
switch ($arch) {
  'X64' { $target = 'windows-x64' }
  default { Fail "unsupported architecture: $arch (supported: windows-x64)" }
}

# Version
if (-not $Version) {
  try {
    $req = [System.Net.WebRequest]::Create("$releaseUrl/latest")
    $req.AllowAutoRedirect = $true
    $resp = $req.GetResponse()
    $final = $resp.ResponseUri.AbsoluteUri
    $resp.Close()
  } catch {
    Fail "could not look up the latest release at $releaseUrl/latest"
  }
  $Version = $final.TrimEnd('/').Split('/')[-1]
}
$Version = $Version.TrimStart('v')
if ($Version -notmatch '^[0-9A-Za-z.+_-]+$' -or $Version -eq 'latest') { Fail "invalid version: $Version" }

$archive = "bellu-$Version-$target.zip"
$base = "$releaseUrl/download/v$Version"

$tmp = Join-Path ([System.IO.Path]::GetTempPath()) ("bellu-install-" + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $tmp | Out-Null
try {
  Write-Host "Installing Bellu Code $Version ($target)"
  try { Invoke-WebRequest -UseBasicParsing -Uri "$base/$archive" -OutFile (Join-Path $tmp $archive) }
  catch { Fail "download failed: $base/$archive" }
  try { Invoke-WebRequest -UseBasicParsing -Uri "$base/SHA256SUMS" -OutFile (Join-Path $tmp 'SHA256SUMS') }
  catch { Fail "download failed: $base/SHA256SUMS" }

  $expected = $null
  foreach ($line in Get-Content (Join-Path $tmp 'SHA256SUMS')) {
    $parts = $line.Trim() -split '\s+', 2
    if ($parts.Count -eq 2 -and $parts[1].TrimStart('*') -eq $archive) { $expected = $parts[0]; break }
  }
  if (-not $expected) { Fail "SHA256SUMS has no entry for $archive" }
  $actual = (Get-FileHash -Algorithm SHA256 -Path (Join-Path $tmp $archive)).Hash
  if ($expected.ToLowerInvariant() -ne $actual.ToLowerInvariant()) {
    Fail "checksum mismatch for $archive (expected $expected, got $actual); nothing installed"
  }

  $extract = Join-Path $tmp 'x'
  Expand-Archive -Path (Join-Path $tmp $archive) -DestinationPath $extract
  if (-not (Test-Path (Join-Path $extract 'bellu.exe'))) { Fail 'archive does not contain bellu.exe' }

  New-Item -ItemType Directory -Force -Path $installDir | Out-Null
  foreach ($f in 'bellu.exe', 'bellu-scan.exe') {
    $src = Join-Path $extract $f
    if (-not (Test-Path $src)) { continue }
    $dst = Join-Path $installDir $f
    # A running bellu.exe cannot be overwritten but can be renamed; the updater removes bellu.old on next start.
    if (Test-Path $dst) { Move-Item -Force $dst "$dst.old" -ErrorAction SilentlyContinue }
    Copy-Item -Force $src $dst
  }
  Write-Host "Installed to $installDir"

  if (-not $NoModifyPath) {
    $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
    if (-not (($userPath -split ';') -contains $installDir)) {
      [Environment]::SetEnvironmentVariable('Path', ($installDir + ';' + $userPath), 'User')
      Write-Host "Added $installDir to your user PATH. Open a new terminal to use it."
    }
  }
  Show-Banner $Version
}
finally {
  Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}
