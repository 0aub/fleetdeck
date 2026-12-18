#!/bin/sh
# fleetdeck installer for Linux, macOS and WSL.
#
#   curl -fsSL https://raw.githubusercontent.com/0aub/fleetdeck/main/install.sh | sh
#
# Settings (environment variables):
#   FLEETDECK_VERSION      a release tag such as v0.1.0 (default: the latest)
#   FLEETDECK_INSTALL_DIR  where to put the program (default: ~/.local/bin)
#   FLEETDECK_DOWNLOAD_BASE  download from this URL instead of GitHub (mirrors, tests)
#
# It downloads one binary from the GitHub release, checks it against the
# release's checksums.txt, and copies it into place. Nothing else changes:
# run `fleetdeck init` afterwards to set up this machine.
set -eu

REPO=0aub/fleetdeck
VERSION=${FLEETDECK_VERSION:-latest}
DIR=${FLEETDECK_INSTALL_DIR:-$HOME/.local/bin}

say() { printf '  %s\n' "$*"; }
fail() { printf '  fleetdeck install: %s\n' "$*" >&2; exit 1; }

case $(uname -s) in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  *) fail "this script is for Linux, macOS and WSL; on Windows use install.ps1" ;;
esac
case $(uname -m) in
  x86_64 | amd64) arch=amd64 ;;
  arm64 | aarch64) arch=arm64 ;;
  *) fail "no build for $(uname -m) yet; build from source: go install github.com/$REPO/cmd/fleetdeck@latest" ;;
esac
asset=fleetdeck-$os-$arch

if [ "$VERSION" = latest ]; then
  base=https://github.com/$REPO/releases/latest/download
else
  base=https://github.com/$REPO/releases/download/$VERSION
fi

[ -n "${FLEETDECK_DOWNLOAD_BASE:-}" ] && base=$FLEETDECK_DOWNLOAD_BASE

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

fetch() { # url file
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL "$1" -o "$2"
  elif command -v wget >/dev/null 2>&1; then
    wget -q "$1" -O "$2"
  else
    fail "needs curl or wget"
  fi
}

say "downloading $asset ($VERSION)"
if ! fetch "$base/$asset" "$tmp/$asset" 2>/dev/null || ! fetch "$base/checksums.txt" "$tmp/checksums.txt" 2>/dev/null; then
  # a private repo needs a signed-in GitHub CLI
  command -v gh >/dev/null 2>&1 || fail "download failed (is there a release? a private repo needs the GitHub CLI signed in)"
  tag=$VERSION
  [ "$tag" = latest ] && tag=
  gh release download $tag --repo "$REPO" --pattern "$asset" --pattern checksums.txt --dir "$tmp" --clobber ||
    fail "download failed"
fi

want=$(grep " $asset\$" "$tmp/checksums.txt" | cut -d' ' -f1)
[ -n "$want" ] || fail "$asset is not in checksums.txt"
if command -v sha256sum >/dev/null 2>&1; then
  got=$(sha256sum "$tmp/$asset" | cut -d' ' -f1)
else
  got=$(shasum -a 256 "$tmp/$asset" | cut -d' ' -f1)
fi
[ "$got" = "$want" ] || fail "checksum mismatch: the download is damaged or was changed"

mkdir -p "$DIR"
chmod 755 "$tmp/$asset"
mv -f "$tmp/$asset" "$DIR/fleetdeck"
say "installed $("$DIR/fleetdeck" version) to $DIR/fleetdeck"

run="fleetdeck"
case ":$PATH:" in
  *":$DIR:"*) ;;
  *)
    # put DIR on the PATH in the user's shell for new terminals
    case "${SHELL##*/}" in
      zsh)  rc="$HOME/.zshrc";  line="export PATH=\"$DIR:\$PATH\"" ;;
      fish) rc="$HOME/.config/fish/config.fish"; line="fish_add_path $DIR" ;;
      bash) rc="$HOME/.bashrc"; [ "$(uname -s)" = Darwin ] && rc="$HOME/.bash_profile"
            line="export PATH=\"$DIR:\$PATH\"" ;;
      *)    rc="$HOME/.profile"; line="export PATH=\"$DIR:\$PATH\"" ;;
    esac
    if [ -f "$rc" ] && grep -qF "$DIR" "$rc"; then :
    else
      mkdir -p "$(dirname "$rc")" && printf '\n# fleetdeck\n%s\n' "$line" >> "$rc" &&
        say "added $DIR to your PATH in $rc (new terminals pick it up)"
    fi
    run="$DIR/fleetdeck" ;;
esac
say "next: $run init"
