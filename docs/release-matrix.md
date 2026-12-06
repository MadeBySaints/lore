# Supported release matrix

This is the 1.0.x support decision. A change to it needs a card and a release
note, because it changes what a user is told to expect.

## Packaged build

| Platform | Support | How it is delivered |
| --- | --- | --- |
| Windows 10 (1809 or newer) x64 | Supported | `LoreGo-Setup-<version>.exe`, per-user, no administrator prompt |
| Windows 11 x64 | Supported | Same installer |
| Windows on ARM | Not tested | The x64 build may run under emulation; do not promise it |
| Windows 7, 8, 8.1, 32-bit, Server Core | Not supported | No installer is built or tested |

The Windows installer:

- installs under `%LOCALAPPDATA%\Programs\LoreGo`, not `Program Files`;
- adds Start menu and desktop shortcuts and an Add/Remove Programs entry;
- replaces an existing 1.0.x install in place and preserves project memory,
  `.lore`, and the user's instruction files;
- never overwrites a 0.8 `Programs\Lore` install;
- needs no clean Windows profile and no administrator rights.

A clean profile is a supported scenario in the sense that nothing depends on
prior Lore state, but the 1.0.1 release evidence is an in-place upgrade. The
isolated installer test starts from an empty temporary install root; a live
clean-profile install is not part of the release gate.

## Source builds

| Platform | Support | Notes |
| --- | --- | --- |
| Windows 10/11 x64 | Supported | `go build ./cmd/lore` and `go build ./cmd/lore-desktop` |
| macOS (Apple Silicon and Intel) | Supported from source | No notarized `.app`, no menu-bar icon |
| Linux x86-64 | Supported from source | No distribution package, no tray icon |

`go.mod` requires Go 1.23 or newer. On macOS and Linux, `lore desktop` serves the
dashboard on loopback and opens the default browser. `--tray` has no icon there;
the process waits for `SIGINT`/`SIGTERM` instead, so a terminal is expected.

No macOS or Linux installer is produced for 1.0.x. Packaging them is tracked as
the cross-platform installers card; until that card lands, "supported from
source" means `go build` and the normal test suite, not a signed package.

## Continuous integration

CI runs `gofmt -l cmd internal` (Linux), `go vet ./...`, `go test ./...` and
`go build ./...` on Ubuntu, macOS and Windows. A release record names the CI run
that covered its exact commit; a green run on a different commit is not evidence
for the release.

## What is explicitly out of scope for 1.0.x

- A Windows service or a per-machine install.
- Automatic updates.
- A signed macOS application bundle or Mac App Store distribution.
- Linux packages (`.deb`, `.rpm`, Flatpak, Snap).
- 32-bit builds and Windows Server Core.
- Running as a different user than the one who installed Lore.

## Release checklist connection

The Windows installer is rebuilt from the release commit and installed on the
current profile before a tag. `bin/test-installed-cli.ps1` covers a fresh
isolated install. The installer is built locally; a source/tag GitHub release
does not attach it unless an asset-upload path is available.
