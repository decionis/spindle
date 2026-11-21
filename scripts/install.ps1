# Install the Spindle binary from a GitHub release on Windows.
#
#   irm https://raw.githubusercontent.com/decionis/spindle/master/scripts/install.ps1 | iex
#
# Read this script before running it. It downloads one zip and checksums.txt,
# verifies the SHA-256, copies spindle.exe and adds its folder to the user PATH.
# It needs no administrator rights.
#
# Environment:
#   SPINDLE_VERSION      release tag, e.g. v0.2.0 (default: latest release)
#   SPINDLE_INSTALL_DIR  target folder (default: %LOCALAPPDATA%\Programs\spindle)
#   SPINDLE_BASE_URL     download base, for mirrors or testing a local dist\
$ErrorActionPreference = 'Stop'
$repo = 'decionis/spindle'
$dir = if ($env:SPINDLE_INSTALL_DIR) { $env:SPINDLE_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA 'Programs\spindle' }

$arch = switch ($env:PROCESSOR_ARCHITECTURE) {
  'AMD64' { 'amd64' }
  'ARM64' { 'arm64' }
  default { throw "Unsupported CPU: $($env:PROCESSOR_ARCHITECTURE)" }
}

$tag = $env:SPINDLE_VERSION
if (-not $tag) {
  $tag = (Invoke-RestMethod "https://api.github.com/repos/$repo/releases/latest").tag_name
  if (-not $tag) { throw 'Could not find the latest release; set SPINDLE_VERSION.' }
}
if ($tag -notmatch '^[A-Za-z0-9._-]+$') { throw "Invalid version: $tag" }
$version = $tag.TrimStart('v')
$base = if ($env:SPINDLE_BASE_URL) { $env:SPINDLE_BASE_URL } else { "https://github.com/$repo/releases/download/$tag" }
$zip = "spindle_${version}_windows_${arch}.zip"

$tmp = Join-Path ([System.IO.Path]::GetTempPath()) ("spindle-" + [guid]::NewGuid())
New-Item -ItemType Directory -Path $tmp | Out-Null
try {
  Write-Host "Downloading $zip"
  # Invoke-WebRequest has no file:// support, so a local dist\ is copied.
  function Get-Asset([string]$name) {
    $uri = [System.Uri]"$base/$name"
    if ($uri.IsFile) { Copy-Item -LiteralPath $uri.LocalPath -Destination (Join-Path $tmp $name) }
    else { Invoke-WebRequest -UseBasicParsing $uri -OutFile (Join-Path $tmp $name) }
  }
  Get-Asset $zip
  Get-Asset 'checksums.txt'
  $line = Get-Content (Join-Path $tmp 'checksums.txt') | Where-Object { ($_ -split '\s+')[1] -eq $zip } | Select-Object -First 1
  if (-not $line) { throw "$zip is not listed in checksums.txt" }
  $expected = ($line -split '\s+')[0].ToLower()
  $actual = (Get-FileHash -Algorithm SHA256 (Join-Path $tmp $zip)).Hash.ToLower()
  if ($expected -ne $actual) { throw "Checksum mismatch for $zip" }

  Expand-Archive -Path (Join-Path $tmp $zip) -DestinationPath (Join-Path $tmp 'x') -Force
  New-Item -ItemType Directory -Force -Path $dir | Out-Null
  Copy-Item (Join-Path $tmp 'x\spindle.exe') (Join-Path $dir 'spindle.exe') -Force
} finally {
  Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}

$userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
if (($userPath -split ';') -notcontains $dir) {
  [Environment]::SetEnvironmentVariable('Path', ($userPath.TrimEnd(';') + ';' + $dir).TrimStart(';'), 'User')
  Write-Host "Added $dir to your user PATH. Open a new terminal to use it."
}
& (Join-Path $dir 'spindle.exe') version
Write-Host 'Try it: spindle demo --tui --data $HOME\.spindle\demo'
