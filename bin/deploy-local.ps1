# Rebuild Lore from this working tree and update the installed copy in place.
#
# The project shim, the Claude hooks, both MCP registrations and the shortcuts
# run the app under %LOCALAPPDATA%\Programs\LoreGo, so a source change is not
# live on this machine until it is installed there. Run this after every change
# to cmd/, internal/, bin/ or pkgbuild/.
#
# It builds both binaries and the per-user installer with
# bin/package-go-windows.ps1, stops the running app when it belongs to that
# install, installs the package silently, then verifies that both installed
# binaries match the build, that the release string is the source's, and that
# the installed app can read the project's state at the source schema. A
# mismatch fails the script, which is what keeps a stale install from meeting a
# newer .lore/state.json. Only -Project's state is preflighted, while the
# install is per-user and shared by every attached project, so deploy from the
# tree whose schema matters. A failed verification exits without reopening an
# app it stopped: a build that cannot read the project is not put back in
# service.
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
$installPrefix = $install.TrimEnd('\') + '\'
$target = Join-Path $install 'lore.exe'
$launcher = Join-Path $install 'lore-desktop.exe'
$releaseDir = Join-Path $root 'build/release'
$release = Join-Path $releaseDir 'lore.exe'
$releaseLauncher = Join-Path $releaseDir 'lore-desktop.exe'

function Read-SourceSchema {
  $path = Join-Path $root 'internal/state/state.go'
  if (!(Test-Path -LiteralPath $path -PathType Leaf)) { throw 'Missing internal/state/state.go' }
  $text = Get-Content -LiteralPath $path -Raw
  if ($text -notmatch 'const\s+Version\s*=\s*(\d+)') {
    throw 'Cannot read the state schema from internal/state/state.go'
  }
  return [int]$Matches[1]
}

function Get-InstalledLoreProcesses {
  return @(Get-Process -Name lore, lore-desktop -ErrorAction SilentlyContinue | Where-Object {
    try { $_.Path -and $_.Path.StartsWith($installPrefix, [StringComparison]::OrdinalIgnoreCase) } catch { $false }
  })
}

# A restart should reopen the dashboard on the project the user had selected,
# not on the first attached project. The tray app forwards these arguments.
function Get-DashboardProject {
  for ($port = 7317; $port -lt 7337; $port++) {
    try {
      $status = Invoke-RestMethod -Uri "http://127.0.0.1:$port/api/status" -TimeoutSec 1
      if ($null -ne $status.PSObject.Properties['watchingCount']) {
        if ($status.project) { return [string]$status.project }
        return ''
      }
    } catch { }
  }
  return ''
}

# Native commands must not have their stderr merged into the pipeline here:
# Windows PowerShell turns that into a terminating error under 'Stop', which
# would hide doctor's own message. Redirect stderr to a file and return both.
function Invoke-Lore([string[]]$Arguments) {
  $errFile = Join-Path $env:TEMP ('lore-deploy-' + [guid]::NewGuid().ToString('N') + '.err')
  try {
    $stdout = (& $target @Arguments 2> $errFile | Out-String).Trim()
    $code = $LASTEXITCODE
    $stderr = ''
    if (Test-Path -LiteralPath $errFile -PathType Leaf) {
      # Get-Content -Raw returns $null for an empty file under Windows
      # PowerShell 5.1, so guard the Trim instead of calling it on $null.
      $raw = Get-Content -LiteralPath $errFile -Raw
      if ($null -ne $raw) { $stderr = $raw.Trim() }
    }
    return [pscustomobject]@{ Code = $code; Stdout = $stdout; Stderr = $stderr }
  } finally {
    Remove-Item -LiteralPath $errFile -Force -ErrorAction SilentlyContinue
  }
}

function Assert-InstalledFile([string]$Installed, [string]$ExpectedHash) {
  if (!(Test-Path -LiteralPath $Installed -PathType Leaf)) { throw "The installer did not create $Installed" }
  $installedHash = (Get-FileHash -LiteralPath $Installed -Algorithm SHA256).Hash
  if ($installedHash -ne $ExpectedHash) {
    throw "Installed $Installed does not match the build from this tree"
  }
}

$schema = Read-SourceSchema
if ($Project -eq '') {
  $Project = $root
} else {
  $Project = (Resolve-Path -LiteralPath $Project).Path
}

# Refuse before installing anything if this source cannot read the project's
# state: an older tree must not replace a working newer build.
$statePath = Join-Path (Join-Path $Project '.lore') 'state.json'
if (Test-Path -LiteralPath $statePath -PathType Leaf) {
  $parsed = $true
  $stateVersion = 0
  try {
    $header = Get-Content -LiteralPath $statePath -Raw | ConvertFrom-Json
    if ($null -ne $header.version) { $stateVersion = [int]$header.version }
  } catch {
    $parsed = $false
  }
  if (!$parsed) {
    Write-Warning "Could not read the schema version of $statePath; the installed build will report it."
  } elseif ($stateVersion -gt $schema) {
    throw "$statePath is schema $stateVersion but this source writes schema $schema. Update the source tree before deploying; installing this build would leave the newer state unreadable."
  }
}

Write-Host '== Building Lore'
& (Join-Path $PSScriptRoot 'package-go-windows.ps1')

$versionFile = Join-Path $releaseDir 'VERSION'
if (!(Test-Path -LiteralPath $versionFile -PathType Leaf)) { throw "The build did not write $versionFile" }
$version = (Get-Content -LiteralPath $versionFile -Raw).Trim()
if ($version -eq '') { throw "$versionFile is empty" }
$installer = Join-Path (Join-Path $root 'build/installer') "LoreGo-Setup-$version.exe"
foreach ($path in @($release, $releaseLauncher, $installer)) {
  if (!(Test-Path -LiteralPath $path -PathType Leaf)) { throw "The build did not create $path" }
}

$builtHash = (Get-FileHash -LiteralPath $release -Algorithm SHA256).Hash
$builtLauncherHash = (Get-FileHash -LiteralPath $releaseLauncher -Algorithm SHA256).Hash
$alreadyInstalled = (Test-Path -LiteralPath $target -PathType Leaf) -and
  (Test-Path -LiteralPath $launcher -PathType Leaf) -and
  ((Get-FileHash -LiteralPath $target -Algorithm SHA256).Hash -eq $builtHash) -and
  ((Get-FileHash -LiteralPath $launcher -Algorithm SHA256).Hash -eq $builtLauncherHash)

$running = Get-InstalledLoreProcesses
if ($alreadyInstalled) {
  Write-Host '== The installed build already matches this tree'
  if ($running.Count -gt 0) { Write-Host '   The running app is left alone.' }
} else {
  if ($running.Count -gt 0) {
    $dashboardProject = Get-DashboardProject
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
  $setup = Start-Process -FilePath $installer -ArgumentList @(
    '/VERYSILENT',
    '/SUPPRESSMSGBOXES',
    '/NORESTART',
    '/SP-',
    "/LOG=`"$log`""
  ) -Wait -PassThru
  if ($setup.ExitCode -ne 0) { throw "Installer exited $($setup.ExitCode); see $log" }

  Write-Host '== Verifying the installed build'
  Assert-InstalledFile $target $builtHash
  Assert-InstalledFile $launcher $builtLauncherHash
}

$probe = Invoke-Lore @('version')
if ($probe.Code -ne 0 -or $probe.Stdout -ne "Lore $version") {
  throw "The installed binary reports '$($probe.Stdout)' (exit $($probe.Code)), not 'Lore $version'. $($probe.Stderr)"
}

# doctor --json also exits 1 for an unrelated failed check, so parse its report
# and judge only the state line; that is the check a stale build cannot pass.
$doctor = Invoke-Lore @('doctor', '--json', '--project', $Project)
try {
  $report = $doctor.Stdout | ConvertFrom-Json
} catch {
  throw "lore doctor did not return JSON for ${Project}:`n$($doctor.Stdout)`n$($doctor.Stderr)"
}
$stateCheck = @($report.checks | Where-Object { $_.name -eq 'state' })
if ($stateCheck.Count -ne 1 -or $stateCheck[0].status -ne 'ok') {
  throw "The installed build cannot read $Project's state: $($stateCheck[0].detail)"
}
if ($stateCheck[0].detail -notmatch ('^schema ' + $schema + ',')) {
  throw "The installed build reports '$($stateCheck[0].detail)' but this source writes schema $schema"
}

# build/ is this machine's scratch space; keep its plain dev build from being
# the stale binary that a later command (or a person) runs by mistake.
foreach ($dev in @((Join-Path $root 'build/lore.exe'), (Join-Path $root 'build/lore'))) {
  try {
    Copy-Item -LiteralPath $release -Destination $dev -Force
  } catch {
    Write-Warning "Could not refresh $dev from the verified build: $($_.Exception.Message)"
  }
}

Write-Host "== Verified Lore $version (state schema $schema) at $install"
$problems = @($report.checks | Where-Object { $_.status -ne 'ok' })
if ($problems.Count -eq 0) {
  Write-Host '   Doctor: all checks pass.'
} else {
  foreach ($problem in $problems) {
    Write-Host "   $($problem.status.ToUpper()) $($problem.name): $($problem.detail)"
  }
}

if ($running.Count -gt 0 -and !$alreadyInstalled) {
  if ($NoRestart) {
    Write-Host '   Lore was running and stays stopped (-NoRestart).'
  } else {
    Write-Host '== Reopening Lore'
    if ($dashboardProject -ne '' -and (Test-Path -LiteralPath $dashboardProject -PathType Container)) {
      Start-Process -FilePath $launcher -WorkingDirectory $install -ArgumentList "--project `"$dashboardProject`""
    } else {
      Start-Process -FilePath $launcher -WorkingDirectory $install
    }
  }
}
