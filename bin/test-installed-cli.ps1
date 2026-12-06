# Installed-CLI smoke test for the Windows package. It builds the release
# binaries from the current source into a temporary folder, then builds a throwaway installer with a
# unique Inno AppId and no shortcuts, so it can never upgrade or uninstall a
# real Lore installation. It installs that package into a temporary folder,
# runs the release paths against a temporary project and removes both again
# unless -Keep is passed.
#
# Usage:
#   powershell -NoProfile -ExecutionPolicy Bypass -File bin/test-installed-cli.ps1
#   powershell -NoProfile -ExecutionPolicy Bypass -File bin/test-installed-cli.ps1 -Keep
param(
  [string]$Iscc = '',
  [switch]$Keep
)

$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
$temp = Join-Path $env:TEMP ('lore-installed-test-' + [guid]::NewGuid().ToString('N'))
$app = Join-Path $temp 'app'
$project = Join-Path $temp 'project'
$installLog = Join-Path $temp 'install.log'
$releaseDir = Join-Path $temp 'release'
$lore = Join-Path $app 'lore.exe'
$uninstaller = Join-Path $app 'unins000.exe'
$testSpec = ''
$testInstaller = ''
$testAppId = ''
$envNames = @(
  'LORE_CONFIG_DIR',
  'LORE_CLAUDE_DIR',
  'LORE_CODEX_DIR',
  'LORE_FREEBUFF_DIR',
  'LORE_FREEBUFF_DESKTOP_DIR',
  'LORE_GEMINI_DIR'
)
$oldEnv = @{}
foreach ($name in $envNames) {
  $oldEnv[$name] = [Environment]::GetEnvironmentVariable($name, 'Process')
}

function Step([string]$Message) {
  Write-Host "== $Message"
}

function Find-Iscc {
  if ($Iscc) {
    return (Resolve-Path -LiteralPath $Iscc).Path
  }
  $command = Get-Command ISCC.exe -ErrorAction SilentlyContinue
  if ($command) { return $command.Source }
  foreach ($candidate in @(
    (Join-Path $root 'build/inno-setup/ISCC.exe'),
    (Join-Path ${env:ProgramFiles(x86)} 'Inno Setup 6/ISCC.exe')
  )) {
    if (Test-Path -LiteralPath $candidate -PathType Leaf) { return $candidate }
  }
  throw 'Inno Setup 6 is required; install ISCC.exe or pass -Iscc.'
}

function Find-Go {
  $command = Get-Command go -ErrorAction SilentlyContinue
  if ($command) { return $command.Source }
  $candidate = Join-Path $env:ProgramFiles 'Go/bin/go.exe'
  if (Test-Path -LiteralPath $candidate -PathType Leaf) { return $candidate }
  throw 'Go 1.23 or newer is required.'
}

function Build-Release {
  $go = Find-Go
  $release = $releaseDir
  New-Item -ItemType Directory -Force $release | Out-Null
  Push-Location $root
  try {
    & $go build -trimpath -ldflags '-s -w' -o (Join-Path $release 'lore.exe') ./cmd/lore
    if ($LASTEXITCODE -ne 0) { throw 'lore.exe build failed' }
    & $go build -trimpath -ldflags '-H windowsgui -s -w' -o (Join-Path $release 'lore-desktop.exe') ./cmd/lore-desktop
    if ($LASTEXITCODE -ne 0) { throw 'lore-desktop.exe build failed' }
  } finally {
    Pop-Location
  }
}

function Build-TestInstaller([string]$Version) {
  $release = $releaseDir
  foreach ($name in @('lore.exe', 'lore-desktop.exe')) {
    if (!(Test-Path -LiteralPath (Join-Path $release $name) -PathType Leaf)) {
      throw "Missing test release binary: $name"
    }
  }
  $iscc = Find-Iscc
  $id = '{{' + [guid]::NewGuid().ToString().ToUpper() + '}'
  $script:testAppId = $id
  $name = 'Lore-Test-' + [guid]::NewGuid().ToString('N').Substring(0, 8)
  $script:testSpec = Join-Path $root ("pkgbuild/lore-test-" + [guid]::NewGuid().ToString('N') + ".iss")
  $spec = Get-Content -LiteralPath (Join-Path $root 'pkgbuild/windows-go.iss') -Raw
  $spec = $spec -replace 'AppId=\{\{[^}\r\n]+\}', ('AppId=' + $id)
  $spec = $spec -replace 'OutputBaseFilename=[^\r\n]+', ('OutputBaseFilename=' + $name)
  $spec = $spec.Replace('Source: "..\build\release\lore.exe"', ('Source: "' + (Join-Path $release 'lore.exe') + '"'))
  $spec = $spec.Replace('Source: "..\build\release\lore-desktop.exe"', ('Source: "' + (Join-Path $release 'lore-desktop.exe') + '"'))
  # A test install must not create or replace Start-menu or desktop shortcuts,
  # and must not launch the dashboard after a silent install.
  $spec = $spec -replace '(?ms)^\[Icons\]\r?\n.*?(?=^\[Run\])', ''
  $spec = $spec -replace '(?ms)^\[Run\]\r?\n.*\z', ''
  # Refuse to compile if a source edit changed the template in a way the
  # substitutions no longer match: a silent miss could target the real install.
  if ($spec -notmatch ('AppId=' + [regex]::Escape($id))) { throw 'test AppId substitution did not apply' }
  if ($spec -match 'AppId=\{\{9F2B7C64') { throw 'production AppId survived the test rewrite' }
  if ($spec.Contains('..\build\release\lore.exe') -or $spec.Contains('..\build\release\lore-desktop.exe')) {
    throw 'production release source survived the test rewrite'
  }
  if ($spec -notmatch [regex]::Escape((Join-Path $release 'lore.exe'))) { throw 'test lore.exe source was not substituted' }
  if ($spec -match '(?m)^\[Icons\]') { throw '[Icons] section survived the test rewrite' }
  if ($spec -match '(?m)^\[Run\]') { throw '[Run] section survived the test rewrite' }
  Set-Content -LiteralPath $testSpec -Value $spec -Encoding Ascii
  $compilerOutput = & $iscc "/DAppVersion=$Version" $testSpec 2>&1
  if ($LASTEXITCODE -ne 0) {
    throw "ISCC exited $LASTEXITCODE`n$(($compilerOutput | Out-String).Trim())"
  }
  $script:testInstaller = Join-Path $root ('build/installer/' + $name + '.exe')
  if (!(Test-Path -LiteralPath $testInstaller -PathType Leaf)) {
    throw "ISCC did not create $testInstaller"
  }
  return $testInstaller
}

function Invoke-Lore {
  param([string[]]$Arguments)
  $output = & $lore @Arguments 2>&1
  $code = $LASTEXITCODE
  $text = ($output | Out-String).Trim()
  if ($code -ne 0) {
    throw "lore $($Arguments -join ' ') exited $code`n$text"
  }
  return $text
}

function Get-DocumentSnapshot {
  $rows = foreach ($name in @('AGENTS.md', 'wiki.md', 'index.md')) {
    $path = Join-Path $project $name
    $file = Get-Item -LiteralPath $path
    $hash = (Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash
    "$name`t$hash`t$($file.LastWriteTimeUtc.Ticks)"
  }
  return ($rows -join "`n")
}

$installed = $false
$success = $false
$memoryBefore = ''
try {
  New-Item -ItemType Directory -Force $temp, $project | Out-Null

  # Keep the test away from the user's real provider stores and recents.
  $env:LORE_CONFIG_DIR = Join-Path $temp 'config'
  $env:LORE_CLAUDE_DIR = Join-Path $temp 'stores/claude'
  $env:LORE_CODEX_DIR = Join-Path $temp 'stores/codex'
  $env:LORE_FREEBUFF_DIR = Join-Path $temp 'stores/freebuff'
  $env:LORE_FREEBUFF_DESKTOP_DIR = Join-Path $temp 'stores/freebuff-desktop'
  $env:LORE_GEMINI_DIR = Join-Path $temp 'stores/gemini'

  $versionSource = Get-Content -LiteralPath (Join-Path $root 'internal/version/version.go') -Raw
  if ($versionSource -notmatch 'Version\s*=\s*"([^"]+)"') {
    throw 'Cannot read the version from internal/version/version.go'
  }
  $expectedVersion = $Matches[1]

  Step 'Building release binaries from HEAD'
  Build-Release
  Step 'Building an isolated test installer'
  $Installer = Build-TestInstaller $expectedVersion
  Write-Host "   $Installer"

  Step 'Installing into a temporary folder'
  $arguments = @(
    '/VERYSILENT',
    '/SUPPRESSMSGBOXES',
    '/NORESTART',
    '/SP-',
    '/NOICONS',
    '/TASKS=""',
    "/DIR=`"$app`"",
    "/LOG=`"$installLog`""
  )
  $setup = Start-Process -FilePath $Installer -ArgumentList $arguments -Wait -PassThru
  if ($setup.ExitCode -ne 0) {
    throw "Installer exited $($setup.ExitCode); see $installLog"
  }
  $installed = $true
  foreach ($name in @('lore.exe', 'lore-desktop.exe')) {
    if (!(Test-Path -LiteralPath (Join-Path $app $name) -PathType Leaf)) {
      throw "Installer did not create $name"
    }
  }

  New-Item -ItemType Directory -Force $project | Out-Null
  Set-Content -LiteralPath (Join-Path $project 'README.md') -Value '# Installed CLI test' -Encoding Ascii
  & git -C $project init -q
  if ($LASTEXITCODE -ne 0) { throw 'git init failed' }

  Step 'Installed binary version'
  $version = Invoke-Lore @('version')
  if ($version -ne "Lore $expectedVersion") {
    throw "Unexpected version output: $version (expected Lore $expectedVersion)"
  }

  Step 'lore init, three instruction targets and legacy Cursor cleanup'
  $legacyPath = Join-Path $project '.cursor/rules/lore.mdc'
  New-Item -ItemType Directory -Force -Path (Split-Path -Parent $legacyPath) | Out-Null
  Set-Content -LiteralPath $legacyPath -Encoding Ascii -Value "---`ndescription: Lore project memory`nalwaysApply: true`n---`n<!-- lore:start -->`n<!-- lore:managed -->`nCUSTOM LEGACY RULE THAT MUST SURVIVE`n<!-- lore:end -->"
  $init = Invoke-Lore @('init', '--project', $project)
  Write-Host ($init -split "`n" | Select-Object -First 6 | Out-String).Trim()
  foreach ($target in @('CLAUDE.md', 'GEMINI.md', '.github/copilot-instructions.md')) {
    if (!(Test-Path -LiteralPath (Join-Path $project $target) -PathType Leaf)) {
      throw "Missing instruction target: $target"
    }
  }
  if (Test-Path -LiteralPath $legacyPath) {
    throw 'The legacy Cursor rule was not removed'
  }
  $legacyConflicts = @(Get-ChildItem -LiteralPath (Join-Path $project '.lore/conflicts') -Filter '.cursor_rules_lore.mdc.*.md' -ErrorAction SilentlyContinue)
  if ($legacyConflicts.Count -ne 1 -or !(Select-String -LiteralPath $legacyConflicts[0].FullName -Pattern 'CUSTOM LEGACY RULE THAT MUST SURVIVE' -Quiet)) {
    throw 'The legacy Cursor block was not preserved in a conflict copy'
  }
  # The preservation above is the assertion. Remove the test-only conflict so
  # the later doctor check still proves a clean install.
  Remove-Item -LiteralPath (Join-Path $project '.lore/conflicts') -Recurse -Force

  Step 'Claude hooks and both MCP registrations'
  $hooksPath = Join-Path $project '.claude/settings.local.json'
  $hooks = Get-Content -LiteralPath $hooksPath -Raw | ConvertFrom-Json
  foreach ($event in @('SessionStart', 'UserPromptSubmit', 'Stop', 'PreCompact', 'SessionEnd')) {
    if (-not ($hooks.hooks.PSObject.Properties.Name -contains $event)) {
      throw "Missing Claude hook: $event"
    }
  }
  foreach ($mcpFile in @('.mcp.json', '.agents/mcp.json')) {
    $mcp = Get-Content -LiteralPath (Join-Path $project $mcpFile) -Raw | ConvertFrom-Json
    if (!$mcp.mcpServers.lore) {
      throw "Missing Lore MCP server in $mcpFile"
    }
  }

  Step 'lore status --json'
  $status = Invoke-Lore @('status', '--project', $project, '--json') | ConvertFrom-Json
  if (!$status.agents -or !$status.wiki -or !$status.index -or !$status.claude -or !$status.claudeMCP -or !$status.freebuff) {
    throw "Status is missing an installed piece: $($status | ConvertTo-Json -Compress)"
  }

  Step 'lore doctor'
  $doctor = Invoke-Lore @('doctor', '--project', $project)
  if ($doctor -match '(?m)^\s*(FAIL|WARN)') {
    throw "Doctor reported a problem:`n$doctor"
  }
  Write-Host ($doctor -split "`n" | Select-Object -First 4 | Out-String).Trim()

  Step 'lore handoff and lore search'
  Invoke-Lore @('handoff', '--project', $project, '--summary', 'Installed CLI end-to-end sentinel', '--next', 'Run the release gate', '--avoid', 'Do not skip the handoff') | Out-Null
  Invoke-Lore @('remember', '--project', $project, 'Installed CLI search sentinel') | Out-Null
  $search = Invoke-Lore @('search', '--project', $project, '--json', 'sentinel') | ConvertFrom-Json
  if ($search.text -notmatch 'Installed CLI end-to-end sentinel' -or $search.text -notmatch 'Installed CLI search sentinel') {
    throw "Search did not return the handoff and note:`n$($search.text)"
  }

  Step 'lore export and lore import'
  # Add a digest directly to the test state so the installed binary exercises
  # the session path, not only notes and handoffs. This is a throwaway project.
  $statePath = Join-Path $project '.lore/state.json'
  $state = Get-Content -LiteralPath $statePath -Raw | ConvertFrom-Json
  $session = [pscustomobject]@{
    id = 'installed-archive-session'
    source = 'codex'
    file = ''
    started = (Get-Date).ToUniversalTime().AddMinutes(-5).ToString('o')
    ended = (Get-Date).ToUniversalTime().ToString('o')
    title = 'Installed archive session sentinel'
    asked = @('Check the digest merge')
    did = 'The installed CLI preserved a session digest'
    files = @('internal/session.go')
    records = 4
  }
  $state.sessions = @($state.sessions | Where-Object { $_ }) + $session
  $stateJson = $state | ConvertTo-Json -Depth 20
  [System.IO.File]::WriteAllText($statePath, $stateJson, (New-Object System.Text.UTF8Encoding($false)))
  $archive = Join-Path $temp 'memory-archive.json'
  $archiveTarget = Join-Path $temp 'archive target'
  New-Item -ItemType Directory -Force $archiveTarget | Out-Null
  Invoke-Lore @('export', '--project', $project, '--output', $archive) | Out-Null
  if (!(Test-Path -LiteralPath $archive -PathType Leaf)) {
    throw "Export did not create $archive"
  }
  Invoke-Lore @('init', '--project', $archiveTarget) | Out-Null
  Invoke-Lore @('import', '--project', $archiveTarget, $archive) | Out-Null
  $archiveWiki = Get-Content -LiteralPath (Join-Path $archiveTarget 'wiki.md') -Raw
  if ($archiveWiki -notmatch 'Installed CLI end-to-end sentinel' -or $archiveWiki -notmatch 'Installed CLI search sentinel') {
    throw 'Import did not render the exported handoff and note in the target project'
  }
  $archiveSearch = Invoke-Lore @('search', '--project', $archiveTarget, '--json', 'Installed archive session sentinel') | ConvertFrom-Json
  if ($archiveSearch.text -notmatch 'The installed CLI preserved a session digest') {
    throw 'Import did not carry the session digest into the target project'
  }

  Step 'lore sync --json settles the documents'
  $settled = Invoke-Lore @('sync', '--project', $project, '--json') | ConvertFrom-Json
  Write-Host "   indexed $($settled.files) files, $($settled.sessions) sessions, $($settled.notes) notes"

  Step 'A clean second sync writes nothing'
  $before = Get-DocumentSnapshot
  Start-Sleep -Milliseconds 1100
  $clean = Invoke-Lore @('sync', '--project', $project, '--json') | ConvertFrom-Json
  $after = Get-DocumentSnapshot
  if ($clean.updated -and @($clean.updated).Count -gt 0) {
    throw "Clean sync reported updates: $($clean.updated -join ', ')"
  }
  if ($before -ne $after) {
    throw "Clean sync changed a managed document:`nBEFORE:`n$before`nAFTER:`n$after"
  }

  $memoryBefore = Get-DocumentSnapshot
  $success = $true
} finally {
  foreach ($name in $envNames) {
    [Environment]::SetEnvironmentVariable($name, $oldEnv[$name], 'Process')
  }
  if ($Keep) {
    Write-Host "Kept test folders: $temp"
  } else {
    if ($installed -and (Test-Path -LiteralPath $uninstaller -PathType Leaf)) {
      $uninstall = Start-Process -FilePath $uninstaller -ArgumentList @('/VERYSILENT', '/SUPPRESSMSGBOXES', '/NORESTART') -Wait -PassThru
      if ($uninstall.ExitCode -ne 0) {
        throw "Uninstaller exited $($uninstall.ExitCode)"
      }
      for ($i = 0; $i -lt 20 -and (Test-Path -LiteralPath $lore -PathType Leaf); $i++) {
        Start-Sleep -Milliseconds 250
      }
      if (Test-Path -LiteralPath $lore -PathType Leaf) {
        throw "Uninstaller left $lore behind"
      }
      if ($testAppId) {
        $key = "HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\$($testAppId)_is1"
        for ($i = 0; $i -lt 20 -and (Test-Path -LiteralPath $key); $i++) {
          Start-Sleep -Milliseconds 250
        }
        if (Test-Path -LiteralPath $key) {
          throw "Uninstaller left registry key $key"
        }
      }
      if ($memoryBefore -and (Get-DocumentSnapshot) -ne $memoryBefore) {
        throw 'Uninstall changed project memory'
      }
    }
    Remove-Item -LiteralPath $temp -Recurse -Force -ErrorAction SilentlyContinue
    if ($testSpec) { Remove-Item -LiteralPath $testSpec -Force -ErrorAction SilentlyContinue }
    if ($testInstaller) { Remove-Item -LiteralPath $testInstaller -Force -ErrorAction SilentlyContinue }
  }
}

if ($success) {
  Write-Host 'PASS: installed CLI init, targets, hooks, status, doctor, handoff, search, archive import/export, JSON, clean sync and uninstall cleanup'
}
