#!/usr/bin/env bash
# Package an already-built Linux binary without running it or requiring root.
set -euo pipefail
cd "$(dirname "$0")/.."

version=${1#v}
arch=$2
binary=$3
if [[ ! $version =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z]+([.-][0-9A-Za-z]+)*)?$ ]]; then
  echo 'Expected a release version such as v1.2.3 or v1.2.3-rc.1' >&2
  exit 1
fi
case "$arch" in
  amd64) machine='Advanced Micro Devices X86-64' ;;
  arm64) machine='AArch64' ;;
  *) echo "Unsupported architecture: $arch" >&2; exit 1 ;;
esac
header=$(LC_ALL=C readelf -h "$binary")
if [[ "$header" != *"$machine"* ]]; then
  echo "Expected a Linux $arch executable" >&2
  exit 1
fi

mkdir -p bin
root=$(mktemp -d)
trap 'rm -rf -- "$root"' EXIT
chmod 755 "$root"
install -Dm755 "$binary" "$root/usr/bin/manticore"
install -Dm644 build/manticore.desktop "$root/usr/share/applications/com.snowmerak.manticore.desktop"
install -Dm644 icon.png "$root/usr/share/pixmaps/manticore.png"
install -Dm644 README.md "$root/usr/share/doc/manticore/README.md"
mkdir -m 755 "$root/DEBIAN"
# Debian sorts a tilde before a final release.
cat >"$root/DEBIAN/control" <<EOF
Package: manticore
Version: ${version/-/\~}
Architecture: $arch
Maintainer: snowmerak <snowmerak@users.noreply.github.com>
Section: net
Priority: optional
Homepage: https://github.com/snowmerak/manticore
Depends: libc6, libgtk-4-1, libwebkitgtk-6.0-4, libsecret-tools, default-dbus-session-bus | dbus-session-bus, ca-certificates, iproute2, pkexec, xdg-utils
Recommends: gnome-keyring, openssh-client, x-terminal-emulator
Suggests: chromium
Description: Desktop client for multiple Tailscale networks
 Manage independent tsnet profiles and route TCP connections to peers
 through per-network SOCKS5 proxies or a shared TUN interface.
EOF
out="bin/manticore_${version}_linux_${arch}.deb"
dpkg-deb --root-owner-group -Zxz -z5 --build "$root" "$out"
dpkg-deb --info "$out"
dpkg-deb --contents "$out"
