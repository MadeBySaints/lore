# Installed-CLI smoke test for the Windows package. It installs the built
# installer into a throwaway folder, runs the release paths against a
# temporary project and removes both again unless -Keep is passed.
#
# Usage:
#   powershell -NoProfile -ExecutionPolicy Bypass -File bin/test-installed-cli.ps1
#   powershell -NoProfile -ExecutionPolicy Bypass -File bin/test-installed-cli.ps1 `
#     -Installer C:\path\to\LoreGo-Setup-1.0.0.exe -Keep
param(
  [string]$Installer = '',
  [switch]$Keep
)

$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
if (!$Installer) {
  $Installer = Join-Path $root 'build/installer/LoreGo-Setup-1.0.0.exe'
}
$Installer = (Resolve-Path -LiteralPath $Installer).Path
if (!(Test-Path -LiteralPath $Installer -PathType Leaf)) {
  throw "Installer not found: $Installer"
}

$temp = Join-Path $env:TEMP ('lore-installed-test-' + [guid]::NewGuid().ToString('N'))
$app = Join-Path $temp 'app'
$project = Join-Path $temp 'project'
$installLog = Join-Path $temp 'install.log'
$lore = Join-Path $app 'lore.exe'
$uninstaller = Join-Path $app 'unins000.exe'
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
try {
  New-Item -ItemType Directory -Force $temp, $project | Out-Null

  # Keep the test away from the user's real provider stores and recents.
  $env:LORE_CONFIG_DIR = Join-Path $temp 'config'
  $env:LORE_CLAUDE_DIR = Join-Path $temp 'stores/claude'
  $env:LORE_CODEX_DIR = Join-Path $temp 'stores/codex'
  $env:LORE_FREEBUFF_DIR = Join-Path $temp 'stores/freebuff'
  $env:LORE_FREEBUFF_DESKTOP_DIR = Join-Path $temp 'stores/freebuff-desktop'
  $env:LORE_GEMINI_DIR = Join-Path $temp 'stores/gemini'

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
  if ($version -notmatch '\d+\.\d+\.\d+') {
    throw "Unexpected version output: $version"
  }
  Write-Host "   $version"

  Step 'lore init and the four instruction targets'
  $init = Invoke-Lore @('init', '--project', $project)
  Write-Host ($init -split "`n" | Select-Object -First 6 | Out-String).Trim()
  foreach ($target in @('CLAUDE.md', 'GEMINI.md', '.github/copilot-instructions.md', '.cursor/rules/lore.mdc')) {
    if (!(Test-Path -LiteralPath (Join-Path $project $target) -PathType Leaf)) {
      throw "Missing instruction target: $target"
    }
  }

  Step 'Claude hooks and both MCP registrations'
  $hooksPath = Join-Path $project '.claude/settings.local.json'
  $hooks = Get-Content -LiteralPath $hooksPath -Raw | ConvertFrom-Json
  foreach ($event in @('SessionStart', 'UserPromptSubmit', 'Stop', 'PreCompact', 'SessionEnd')) {
    if ($hooks.hooks.PSObject.Properties.Name -notcontains $event) {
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
  if ($doctor -match '(?m)^\s*FAIL') {
    throw "Doctor reported a failure:`n$doctor"
  }
  Write-Host ($doctor -split "`n" | Select-Object -First 4 | Out-String).Trim()

  Step 'lore handoff and lore search'
  Invoke-Lore @('handoff', '--project', $project, '--summary', 'Installed CLI end-to-end sentinel', '--next', 'Run the release gate', '--avoid', 'Do not skip the handoff') | Out-Null
  Invoke-Lore @('remember', '--project', $project, 'Installed CLI search sentinel') | Out-Null
  $search = Invoke-Lore @('search', '--project', $project, '--json', 'sentinel') | ConvertFrom-Json
  if ($search.text -notmatch 'Installed CLI end-to-end sentinel' -or $search.text -notmatch 'Installed CLI search sentinel') {
    throw "Search did not return the handoff and note:`n$($search.text)"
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

  Write-Host 'PASS: installed CLI init, targets, hooks, status, doctor, handoff, search, JSON and clean sync'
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
        Write-Warning "Uninstaller exited $($uninstall.ExitCode); remove $app manually"
      }
    }
    Remove-Item -LiteralPath $temp -Recurse -Force -ErrorAction SilentlyContinue
  }
}
