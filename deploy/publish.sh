#!/usr/bin/env bash
# Publishes a version. Before that: write CHANGELOG.md and deploy/notes.json (a few short lines for the web interface), enter
# the version in website/content.mjs, docs/guide/*/command-line.md and examples/publish.yml, commit, then
#   git tag -s v0.2.0 -m "Parcelyard 0.2.0" && git push origin main v0.2.0
# GitHub builds the image from the tag. When that is through:
#   deploy/publish.sh 0.2.0 <folder with the keys> [oldest image that can run it]
# This builds the programs here, signs update.json and makes the release. From then on every server learns about it.
set -euo pipefail
cd "$(dirname "$0")/.."
version=${1:?Which version?}
keys=${2:?Where are the keys?}
tag=v$version
image=ghcr.io/texhfexlabs/parcelyard:$version

[ -z "$(git status --porcelain)" ] || { echo "There are changes that are not committed" >&2; exit 1; }
[ "$(git rev-parse HEAD)" = "$(git rev-parse "$tag^{commit}")" ] || { echo "HEAD is not $tag" >&2; exit 1; }
git tag -v "$tag" 2>/dev/null || { echo "$tag is not signed" >&2; exit 1; }
docker manifest inspect "$image" >/dev/null || { echo "The image $image is not there yet, or not public" >&2; exit 1; }
notes=$(awk -v v="$version" '/^## /{on = index($0, "## " v ",") == 1; next} on' CHANGELOG.md)
[ -n "$notes" ] || { echo "CHANGELOG.md says nothing about $version" >&2; exit 1; }

for f in website/content.mjs docs/guide/en/command-line.md docs/guide/de/command-line.md examples/publish.yml; do
  grep -qF "$version" "$f" || { echo "$f names another version" >&2; exit 1; }
done

out=release/$version
[ -d "$out" ] || deploy/release.sh "$version"
go run ./deploy/sign -version "$version" -dir "$out" -keys "$keys" -notes deploy/notes.json ${3:+-image "$3"}
printf '%s\n\n```bash\ncurl -fsSL https://parcelyard.dev/install.sh | sh\n```\n\nThe image is `%s`. Servers that run already bring in the version by themselves or offer it in the web interface.\n' "$notes" "$image" |
  gh release create "$tag" --repo TexhFexLabs/parcelyard --verify-tag --title "Parcelyard $version${TITLE:+ $TITLE}" --notes-file - "$out"/*
