#!/usr/bin/env bash
# Build fleetdeck for every platform and publish a GitHub release.
#
#   scripts/release.sh v0.1.0            build, then create the release with gh
#   scripts/release.sh v0.1.0 --dry-run  build only, into dist/
#
# GitHub Actions can do this too (.github/workflows), but this script needs
# nothing but Go, git and the GitHub CLI, so a release never waits on CI.
#
# It refuses to run with uncommitted changes or failing checks, tags the
# current commit, and uploads plain binaries plus checksums.txt, the names
# install.sh, install.ps1 and `fleetdeck update` expect:
#   fleetdeck-linux-amd64  fleetdeck-linux-arm64  fleetdeck-darwin-amd64
#   fleetdeck-darwin-arm64 fleetdeck-windows-amd64.exe fleetdeck-windows-arm64.exe
set -euo pipefail

version=${1:-}
dry=${2:-}
if [[ ! $version =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$ ]]; then
  echo "usage: scripts/release.sh vMAJOR.MINOR.PATCH [--dry-run]" >&2
  exit 2
fi
cd "$(dirname "$0")/.."

if [[ -n $(git status --porcelain) ]]; then
  echo "commit or stash your changes first" >&2
  exit 1
fi
if [[ $dry != --dry-run ]] && git rev-parse -q --verify "refs/tags/$version" >/dev/null; then
  echo "tag $version already exists" >&2
  exit 1
fi

echo "checks…"
test -z "$(gofmt -l .)" || { gofmt -l .; echo "run gofmt" >&2; exit 1; }
go vet ./...
go test ./...

rm -rf dist && mkdir dist
ldflags="-s -w -X github.com/0aub/fleetdeck/internal/cli.Version=$version"
for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64; do
  os=${target%/*} arch=${target#*/}
  out=dist/fleetdeck-$os-$arch
  [[ $os == windows ]] && out=$out.exe
  echo "building $out"
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "$ldflags" -o "$out" ./cmd/fleetdeck
done
(cd dist && { sha256sum fleetdeck-* 2>/dev/null || shasum -a 256 fleetdeck-*; } > checksums.txt)
cat dist/checksums.txt

if [[ $dry == --dry-run ]]; then
  echo "dry run: binaries are in dist/, nothing was tagged or published"
  exit 0
fi

command -v gh >/dev/null || { echo "install the GitHub CLI (gh) to publish" >&2; exit 1; }
git tag -a "$version" -m "fleetdeck $version"
git push origin "$version"
gh release create "$version" dist/* --title "fleetdeck $version" --generate-notes
echo "released $version"
