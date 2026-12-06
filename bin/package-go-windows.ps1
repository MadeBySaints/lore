$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
$release = Join-Path $root 'build/release'
$installer = Join-Path $root 'build/installer'
New-Item -ItemType Directory -Force $release, $installer | Out-Null

# The installer's version and output name come from the one release string, so
# a bump cannot leave package-go-windows.ps1 and the .iss disagreeing.
$versionSource = Get-Content -LiteralPath (Join-Path $root 'internal/version/version.go') -Raw
if ($versionSource -notmatch 'Version\s*=\s*"([^"]+)"') {
  throw 'Cannot read the version from internal/version/version.go'
}
$version = $Matches[1]

$go = Get-Command go -ErrorAction SilentlyContinue
if ($go) { $go = $go.Source }
else { $go = Join-Path $env:ProgramFiles 'Go/bin/go.exe' }
if (!(Test-Path $go)) { throw 'Install Go 1.23 or newer to build Lore.' }

$ico = Join-Path $root 'pkgbuild/lore.ico'
$rsrc = Get-Command rsrc -ErrorAction SilentlyContinue
if ($rsrc) { $rsrc = $rsrc.Source }
else {
  $candidate = Join-Path (& $go env GOPATH) 'bin/rsrc.exe'
  if (Test-Path $candidate) { $rsrc = $candidate }
}
if (!$rsrc) {
  Write-Warning 'rsrc not found (go install github.com/akavel/rsrc@latest); building without the embedded Lore icon.'
}

$iscc = Get-Command ISCC.exe -ErrorAction SilentlyContinue
if ($iscc) { $iscc = $iscc.Source }
else {
  foreach ($candidate in @((Join-Path $root 'build/inno-setup/ISCC.exe'), (Join-Path ${env:ProgramFiles(x86)} 'Inno Setup 6/ISCC.exe'))) {
    if (Test-Path $candidate) { $iscc = $candidate; break }
  }
}
if (!$iscc) { throw 'Install Inno Setup 6 to build the Windows installer.' }

# Windows takes an executable's icon from its resource section, so each command
# gets a .syso compiled from the shared .ico and removed again afterwards.
$syso = @()
try {
  if ($rsrc) {
    foreach ($package in @('cmd/lore', 'cmd/lore-desktop')) {
      $file = Join-Path $root "$package/rsrc.syso"
      & $rsrc -arch amd64 -ico $ico -o $file
      if ($LASTEXITCODE -ne 0) { throw 'rsrc failed for the Lore icon' }
      $syso += $file
    }
  }

  Push-Location $root
  try {
    # -buildvcs=false keeps the build byte-identical for identical source, so
    # the deploy script can tell a real change from a new commit hash.
    & $go build -buildvcs=false -trimpath -ldflags '-s -w' -o (Join-Path $release 'lore.exe') ./cmd/lore
    if ($LASTEXITCODE -ne 0) { throw 'lore.exe build failed' }
    & $go build -buildvcs=false -trimpath -ldflags '-H windowsgui -s -w' -o (Join-Path $release 'lore-desktop.exe') ./cmd/lore-desktop
    if ($LASTEXITCODE -ne 0) { throw 'lore-desktop.exe build failed' }
  } finally {
    Pop-Location
  }

  Set-Content -LiteralPath (Join-Path $release 'VERSION') -Value $version -Encoding Ascii

  & $iscc "/DAppVersion=$version" (Join-Path $root 'pkgbuild/windows-go.iss')
  if ($LASTEXITCODE -ne 0) { throw 'Windows installer build failed' }
} finally {
  foreach ($file in $syso) { Remove-Item $file -ErrorAction SilentlyContinue }
}

Write-Host "Built $(Join-Path $installer "LoreGo-Setup-$version.exe")"
