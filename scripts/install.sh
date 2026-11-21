#!/bin/sh
# Install the Spindle binary from a GitHub release on macOS or Linux.
#
#   curl -fsSL https://raw.githubusercontent.com/decionis/spindle/master/scripts/install.sh | sh
#
# Read this script before piping it to a shell. It downloads one archive and
# checksums.txt from the release, verifies the SHA-256, and copies one file.
# It needs no root unless SPINDLE_INSTALL_DIR points at a system directory.
#
# Environment:
#   SPINDLE_VERSION      release tag, e.g. v0.2.0 (default: latest release)
#   SPINDLE_INSTALL_DIR  target directory (default: $HOME/.local/bin)
#   SPINDLE_BASE_URL     download base, for mirrors or testing a local dist/
set -eu

REPO="decionis/spindle"
INSTALL_DIR="${SPINDLE_INSTALL_DIR:-$HOME/.local/bin}"

fail() { echo "spindle install: $*" >&2; exit 1; }
need() { command -v "$1" >/dev/null 2>&1 || fail "$1 is required"; }
need curl
need tar
need uname

case "$(uname -s)" in
  Darwin) os=darwin ;;
  Linux) os=linux ;;
  *) fail "unsupported OS $(uname -s); on Windows use scripts/install.ps1" ;;
esac
case "$(uname -m)" in
  x86_64 | amd64) arch=amd64 ;;
  arm64 | aarch64) arch=arm64 ;;
  *) fail "unsupported CPU $(uname -m)" ;;
esac

tag="${SPINDLE_VERSION:-}"
if [ -z "$tag" ]; then
  tag=$(curl -fsSL "https://api.github.com/repos/$REPO/releases/latest" |
    sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' | head -n 1)
  [ -n "$tag" ] || fail "could not find the latest release; set SPINDLE_VERSION"
fi
case "$tag" in
  *[!A-Za-z0-9._-]*) fail "invalid version: $tag" ;;
esac
version="${tag#v}"
base="${SPINDLE_BASE_URL:-https://github.com/$REPO/releases/download/$tag}"
archive="spindle_${version}_${os}_${arch}.tar.gz"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT INT TERM
echo "Downloading $archive"
curl -fsSL -o "$tmp/$archive" "$base/$archive" || fail "download failed: $base/$archive"
curl -fsSL -o "$tmp/checksums.txt" "$base/checksums.txt" || fail "checksums.txt download failed"

expected=$(awk -v f="$archive" '$2 == f { print $1 }' "$tmp/checksums.txt")
[ -n "$expected" ] || fail "$archive is not listed in checksums.txt"
if command -v sha256sum >/dev/null 2>&1; then
  actual=$(sha256sum "$tmp/$archive" | awk '{ print $1 }')
else
  actual=$(shasum -a 256 "$tmp/$archive" | awk '{ print $1 }')
fi
[ "$expected" = "$actual" ] || fail "checksum mismatch for $archive"

tar -xzf "$tmp/$archive" -C "$tmp" spindle
mkdir -p "$INSTALL_DIR"
install -m 0755 "$tmp/spindle" "$INSTALL_DIR/spindle" 2>/dev/null || { cp "$tmp/spindle" "$INSTALL_DIR/spindle"; chmod 0755 "$INSTALL_DIR/spindle"; }
if [ "$os" = darwin ]; then
  # Unsigned binary: clear the download quarantine so the first run is not blocked.
  xattr -d com.apple.quarantine "$INSTALL_DIR/spindle" 2>/dev/null || true
fi

echo "Installed $("$INSTALL_DIR/spindle" version) to $INSTALL_DIR/spindle"
case ":$PATH:" in
  *":$INSTALL_DIR:"*) ;;
  *) echo "Add $INSTALL_DIR to your PATH to run spindle by name." ;;
esac
echo "Try it: spindle demo --tui --data ~/.spindle/demo"
