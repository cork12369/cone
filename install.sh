#!/bin/sh
set -eu

REPO="cork12369/cone"
INSTALL_DIR="${CONE_INSTALL_DIR:-$HOME/.local/bin}"

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"
case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *) echo "Unsupported architecture: $ARCH" >&2; exit 1 ;;
esac

case "$OS" in
  linux|darwin) ;;
  *) echo "Unsupported OS: $OS" >&2; exit 1 ;;
esac

URL="https://github.com/${REPO}/releases/latest/download/cone-${OS}-${ARCH}"
mkdir -p "$INSTALL_DIR"
TMP="${INSTALL_DIR}/.cone.tmp.$$"

echo "Downloading ${URL}..."
if command -v curl >/dev/null 2>&1; then
  curl -fsSL "$URL" -o "$TMP"
elif command -v wget >/dev/null 2>&1; then
  wget -qO "$TMP" "$URL"
else
  echo "curl or wget is required" >&2
  exit 1
fi

chmod 755 "$TMP"
mv "$TMP" "${INSTALL_DIR}/cone"
echo "Installed cone to ${INSTALL_DIR}/cone"
"${INSTALL_DIR}/cone" version
