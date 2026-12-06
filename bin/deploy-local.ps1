# Rebuild Lore from this working tree and update the installed copy in place.
#
# The project shim, the Claude hooks, both MCP registrations and the shortcuts
# run the app under %LOCALAPPDATA%\Programs\LoreGo, so a source change is not
# live on this machine until it is installed there. Run this after every change
# under cmd/ or internal/.
#
# It builds both binaries and the per-user installer with
# bin/package-go-windows.ps1, stops the running app when it belongs to that
# install, installs the package silently, then verifies that the installed
# binary reports the source version and can read the project's state at the
# source schema. A version or schema mismatch fails the script, which is what
# keeps a stale install from meeting a newer .lore/state.json.
#
# Usage:
#   powershell -NoProfile -ExecutionPolicy Bypass -File bin/deploy-local.ps1
#   powershell -NoProfile -ExecutionPolicy Bypass -File bin/deploy-local.ps1 -Project C:\work\app
#   powershell -NoProfile -ExecutionPolicy Bypass -File bin/deploy-local.ps1 -NoRestart
param(
  [string]$Project = '',
  [switch]$NoRestart
)

$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
$install = Join-Path (Join-Path $env:LOCALAPPDATA 'Programs') 'LoreGo'
$target = Join-Path $install 'lore.exe'
$launcher = Join-Path $install 'lore-desktop.exe'

function Read-SourceConstant([string]$RelativePath, [string]$Pattern, [string]$Label) {
  $path = Join-Path $root $RelativePath
  if (!(Test-Path -LiteralPath $path -PathType Leaf)) { throw "Missing $RelativePath" }
  $text = Get-Content -LiteralPath $path -Raw
  if ($text -notmatch $Pattern) { throw "Cannot read the $Label from $RelativePath" }
  return $Matches[1]
}

function Get-InstalledLoreProcesses {
  return @(Get-Process -Name lore, lore-desktop -ErrorAction SilentlyContinue | Where-Object {
    try { $_.Path -and $_.Path.StartsWith($install, [StringComparison]::OrdinalIgnoreCase) } catch { $false }
  })
}

$version = Read-SourceConstant 'internal/version/version.go' 'Version\s*=\s*"([^"]+)"' 'release version'
$schema = Read-SourceConstant 'internal/state/state.go' 'const\s+Version\s*=\s*(\d+)' 'state schema'
if ($Project -eq '') {
  $Project = $root
} else {
  $Project = (Resolve-Path -LiteralPath $Project).Path
}

Write-Host "== Building Lore $version (state schema $schema)"
& (Join-Path $PSScriptRoot 'package-go-windows.ps1')

$release = Join-Path $root 'build/release/lore.exe'
$installer = Join-Path $root "build/installer/LoreGo-Setup-$version.exe"
foreach ($path in @($release, $installer)) {
  if (!(Test-Path -LiteralPath $path -PathType Leaf)) { throw "The build did not create $path" }
}
$builtHash = (Get-FileHash -LiteralPath $release -Algorithm SHA256).Hash
$installerHash = (Get-FileHash -LiteralPath $installer -Algorithm SHA256).Hash

$running = Get-InstalledLoreProcesses
if ($running.Count -gt 0) {
  Write-Host "== Stopping $($running.Count) running Lore process(es)"
  foreach ($process in $running) {
    try { $null = $process.CloseMainWindow() } catch { }
  }
  Start-Sleep -Milliseconds 600
  foreach ($process in $running) {
    try { if (!$process.HasExited) { $process | Stop-Process -Force } } catch { }
  }
  for ($attempt = 0; $attempt -lt 40; $attempt++) {
    if ((Get-InstalledLoreProcesses).Count -eq 0) { break }
    Start-Sleep -Milliseconds 250
  }
  if ((Get-InstalledLoreProcesses).Count -gt 0) {
    throw "Lore is still running from $install; close it and run this script again."
  }
}

Write-Host "== Installing $installer"
$log = Join-Path $env:TEMP ('lore-deploy-' + (Get-Date -Format 'yyyyMMdd-HHmmss') + '.log')
$arguments = @(
  '/VERYSILENT',
  '/SUPPRESSMSGBOXES',
  '/NORESTART',
  '/SP-',
  "/LOG=`"$log`""
)
$setup = Start-Process -FilePath $installer -ArgumentList $arguments -Wait -PassThru
if ($setup.ExitCode -ne 0) {
  throw "Installer exited $($setup.ExitCode); see $log"
}
if (!(Test-Path -LiteralPath $target -PathType Leaf)) {
  throw "The installer did not create $target; see $log"
}

Write-Host '== Verifying the installed build'
$installedHash = (Get-FileHash -LiteralPath $target -Algorithm SHA256).Hash
if ($installedHash -ne $builtHash) {
  throw "The installed lore.exe does not match the build from this tree (installer $installerHash; log $log)"
}
$versionOutput = (& $target version | Out-String).Trim()
if ($LASTEXITCODE -ne 0 -or $versionOutput -ne "Lore $version") {
  throw "The installed binary reports '$versionOutput', not 'Lore $version'"
}

# doctor --json also exits 1 for an unrelated failed check, so parse its report
# and judge only the state line; that is the check a stale build cannot pass.
$doctorOutput = (& $target doctor --json --project $Project 2>&1 | Out-String)
try {
  $report = $doctorOutput | ConvertFrom-Json
} catch {
  throw "lore doctor did not return JSON for ${Project}:`n$doctorOutput"
}
$stateCheck = @($report.checks | Where-Object { $_.name -eq 'state' })
if ($stateCheck.Count -ne 1 -or $stateCheck[0].status -ne 'ok') {
  throw "The installed build cannot read $Project's state: $($stateCheck[0].detail)"
}
if ($stateCheck[0].detail -notmatch ('^schema ' + $schema + ',')) {
  throw "The installed build reports '$($stateCheck[0].detail)' but this source writes schema $schema"
}

Write-Host "== Lore $version (state schema $schema) is installed at $install"
$problems = @($report.checks | Where-Object { $_.status -ne 'ok' })
if ($problems.Count -eq 0) {
  Write-Host '   Doctor: all checks pass.'
} else {
  foreach ($problem in $problems) {
    Write-Host "   $($problem.status.ToUpper()) $($problem.name): $($problem.detail)"
  }
}

if ($running.Count -gt 0) {
  if ($NoRestart) {
    Write-Host '   Lore was running and stays stopped (-NoRestart).'
  } else {
    Write-Host '== Reopening Lore'
    Start-Process -FilePath $launcher -WorkingDirectory $install
  }
}
