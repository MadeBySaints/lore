#!/usr/bin/env sh
# Install Lore for one user from an unpacked release archive.
#
#   ./install.sh [--prefix DIR] [--no-launcher]
#
# The default prefix is ~/.local. The two binaries go in PREFIX/bin; a Linux
# desktop entry or a macOS application bundle is added unless --no-launcher is
# given. Nothing runs as a service and nothing needs administrator rights.
set -eu

prefix=${PREFIX:-"$HOME/.local"}
launcher=1
while [ $# -gt 0 ]; do
  case "$1" in
    --prefix)
      if [ $# -lt 2 ]; then
        echo "--prefix needs a directory" >&2
        exit 2
      fi
      prefix=$2
      shift 2
      ;;
    --prefix=*)
      prefix=${1#--prefix=}
      shift
      ;;
    --no-launcher)
      launcher=0
      shift
      ;;
    --help|-h)
      sed -n '2,9p' "$0" | sed 's/^# //'
      exit 0
      ;;
    *)
      echo "unknown option: $1" >&2
      exit 2
      ;;
  esac
done

here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
version=dev
if [ -f "$here/VERSION" ]; then
  version=$(cat "$here/VERSION")
fi
for file in lore lore-desktop; do
  if [ ! -f "$here/$file" ]; then
    echo "missing $file next to install.sh; unpack the whole archive" >&2
    exit 1
  fi
done
case "$prefix" in
  /*) ;;
  *) prefix=$(pwd)/$prefix ;;
esac
bin="$prefix/bin"
mkdir -p "$bin"
install -m 0755 "$here/lore" "$bin/lore"
install -m 0755 "$here/lore-desktop" "$bin/lore-desktop"

os=$(uname -s 2>/dev/null || echo unknown)
if [ "$launcher" -eq 1 ]; then
  if [ "$os" = "Darwin" ]; then
    app="$HOME/Applications/Lore.app"
    mkdir -p "$app/Contents/MacOS"
    cp "$here/lore-desktop" "$app/Contents/MacOS/lore-desktop"
    cp "$here/lore" "$app/Contents/MacOS/lore"
    chmod 0755 "$app/Contents/MacOS/lore" "$app/Contents/MacOS/lore-desktop"
    cat > "$app/Contents/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key><string>Lore</string>
  <key>CFBundleDisplayName</key><string>Lore</string>
  <key>CFBundleIdentifier</key><string>com.madebysaints.lore</string>
  <key>CFBundleVersion</key><string>$version</string>
  <key>CFBundleShortVersionString</key><string>$version</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleExecutable</key><string>lore-desktop</string>
  <key>LSMinimumSystemVersion</key><string>11.0</string>
  <key>NSHighResolutionCapable</key><true/>
</dict>
</plist>
EOF
    echo "Installed the Lore launcher in $app (unsigned)."
  elif [ "$os" = "Linux" ]; then
    data=${XDG_DATA_HOME:-"$HOME/.local/share"}
    mkdir -p "$data/applications"
    cat > "$data/applications/lore.desktop" <<EOF
[Desktop Entry]
Type=Application
Name=Lore
Comment=Project memory dashboard
Exec="$bin/lore-desktop"
Terminal=false
Categories=Development;
EOF
    chmod 0644 "$data/applications/lore.desktop"
    echo "Installed the Lore desktop entry in $data/applications/lore.desktop."
  fi
fi

echo "Installed lore and lore-desktop in $bin."
case ":$PATH:" in
  *":$bin:"*) ;;
  *) echo "Add $bin to PATH, for example: export PATH=\"$bin:\$PATH\"" ;;
esac
echo "Run: lore desktop --project /path/to/project"
