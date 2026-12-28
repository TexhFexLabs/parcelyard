#!/usr/bin/env bash
# Builds everything for a release into release/<version>: the program for macOS, Windows and Linux with checksums.
# Publishes nothing. The names are those the website links to, see website/content.mjs.
#   deploy/release.sh 0.1.0
# The image for both architectures, after signing in at the registry:
#   docker buildx build --platform linux/amd64,linux/arm64 --build-arg VERSION=0.1.0 -t <registry>/parcelyard:0.1.0 -t <registry>/parcelyard:latest --push .
set -euo pipefail
cd "$(dirname "$0")/.."
version=${1:?Which version? For example: deploy/release.sh 0.1.0}
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[a-z0-9.]+)?$ ]] || { echo "A version looks like 0.1.0" >&2; exit 2; }
out=$PWD/release/$version
[ ! -e "$out" ] || { echo "$out exists already" >&2; exit 2; }
make ui
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p "$out"
deploy/licenses.sh > "$work/LICENSES.txt"
for target in darwin/arm64 darwin/amd64 windows/amd64 windows/arm64 linux/amd64 linux/arm64; do
  os=${target%/*} arch=${target#*/}
  name=parcelyard-$version-${os/darwin/macos}-${arch/amd64/x86_64}
  mkdir "$work/$name"
  cp LICENSE "$work/LICENSES.txt" "$work/$name/"
  program=parcelyard
  [ "$os" != windows ] || program=parcelyard.exe
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch nice go build -trimpath -ldflags="-s -w -X main.version=$version" -o "$work/$name/$program" ./cmd/parcelyard
  if [ "$os" = windows ]; then (cd "$work" && zip -qr "$out/$name.zip" "$name"); else tar -C "$work" -czf "$out/$name.tar.gz" "$name"; fi
done
cd "$out"
if command -v sha256sum >/dev/null; then sha256sum parcelyard-* > SHA256SUMS; else shasum -a 256 parcelyard-* > SHA256SUMS; fi
ls -lh "$out"
