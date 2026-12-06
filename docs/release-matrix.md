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
| macOS 11+ (Apple Silicon and Intel) | Supported | `lore_<version>_darwin_<arch>.tar.gz`; per-user `install.sh`, unsigned |
| Linux x86-64 and arm64 | Supported | `lore_<version>_linux_<arch>.tar.gz`; per-user `install.sh`, no package manager |
| Windows 10/11 x64 from source | Supported | `go build ./cmd/lore` and `go build ./cmd/lore-desktop` |

`bin/build-releases.sh` cross-compiles both binaries for `linux/amd64`,
`linux/arm64`, `darwin/amd64` and `darwin/arm64`, then writes a tarball with
`install.sh`, `README.md` and `LICENSE` plus a `SHA256SUMS` file. Each archive is
built with `CGO_ENABLED=0`, so it has no runtime dependency.

`install.sh` installs `lore` and `lore-desktop` into `~/.local/bin` (or
`--prefix DIR`). On Linux it adds a per-user `.desktop` entry; on macOS it adds
an unsigned `~/Applications/Lore.app` launcher. Nothing is installed as a
service, and no administrator rights are required. The macOS bundle is not
notarized, so Gatekeeper may require an explicit Open the first time; the Linux
archives are not distribution packages. CI smoke-runs only the Linux amd64
archive; the macOS and arm64 builds are cross-compiled but not executed there.

`go.mod` requires Go 1.23 or newer. On macOS and Linux, `lore desktop` serves the
dashboard on loopback and opens the default browser. `--tray` has no icon there;
the detached process keeps serving until it is stopped with `SIGINT`/`SIGTERM`,
so stopping it is a terminal action. A Linux or macOS package manager, a signed
macOS bundle and auto-updates remain out of scope.

## Continuous integration

CI runs `gofmt -l cmd internal` (Linux), `go vet ./...`, `go test ./...` and
`go build ./...` on Ubuntu, macOS and Windows. A second job builds the four Unix
archives, installs the Linux amd64 archive into a temporary prefix, runs
`lore --version`, and uploads the archives and checksums. A release record names
the CI run that covered its exact commit; a green run on a different commit is
not evidence for the release.

## What is explicitly out of scope for 1.0.x

- A Windows service or a per-machine install.
- Automatic updates.
- A signed or notarized macOS bundle, or Mac App Store distribution.
- Linux packages (`.deb`, `.rpm`, Flatpak, Snap).
- 32-bit builds and Windows Server Core.
- Running as a different user than the one who installed Lore.

## Release checklist connection

The Windows installer is rebuilt from the release commit and installed on the
current profile before a tag. `bin/test-installed-cli.ps1` covers a fresh
isolated install, and `bin/deploy-local.ps1` updates the current profile in
place after any source change, verifying both the release string and the state
schema the installed build can read. The installer is built locally; a
source/tag GitHub release does not attach it unless an asset-upload path is
available.
