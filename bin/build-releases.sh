#!/usr/bin/env sh
# Build the console-free launcher and CLI for macOS and Linux.
#
# Each archive is self-contained: the two binaries, install.sh, the README and
# the license. It is a per-user install with no service and no system package
# manager. The binaries are not code-signed or notarized.
set -eu

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
version=$(sed -n 's/^const Version = "\(.*\)"/\1/p' "$root/internal/version/version.go")
if [ -z "$version" ]; then
  echo "could not read the Lore version" >&2
  exit 1
fi
out="build/releases/$version"

cd "$root"
rm -rf "$out"
mkdir -p "$out"

targets="linux/amd64 linux/arm64 darwin/amd64 darwin/arm64"
for target in $targets; do
  os=${target%/*}
  arch=${target#*/}
  name="lore_${version}_${os}_${arch}"
  dir="$out/$name"
  mkdir -p "$dir"
  echo "building $name"
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -buildvcs=false -trimpath -ldflags '-s -w' -o "$dir/lore" ./cmd/lore
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -buildvcs=false -trimpath -ldflags '-s -w' -o "$dir/lore-desktop" ./cmd/lore-desktop
  cp bin/install.sh "$dir/install.sh"
  printf '%s\n' "$version" > "$dir/VERSION"
  cp README.md LICENSE "$dir/"
  chmod 0755 "$dir/install.sh" "$dir/lore" "$dir/lore-desktop"
  tar -C "$out" -czf "$out/$name.tar.gz" "$name"
  rm -rf "$dir"
done

cd "$out"
if command -v sha256sum >/dev/null 2>&1; then
  sha256sum ./*.tar.gz > SHA256SUMS
else
  shasum -a 256 ./*.tar.gz > SHA256SUMS
fi
echo "wrote $out"
cat SHA256SUMS
