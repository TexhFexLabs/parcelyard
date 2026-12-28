#!/usr/bin/env bash
# Uploads files and puts the link into the clipboard: send.sh photo.jpg plan.pdf
# Before the first time: parcelyard login https://files-admin.example.org
set -euo pipefail
[ $# -gt 0 ] || { echo "Which files?" >&2; exit 2; }
paths=()
while IFS= read -r p; do paths+=("$p"); done < <(parcelyard upload "$@" --folder Sent)
link=$(parcelyard link "${paths[@]}" --days 14)
echo "$link"
if command -v pbcopy >/dev/null; then printf %s "$link" | pbcopy; elif command -v wl-copy >/dev/null; then printf %s "$link" | wl-copy; elif command -v xclip >/dev/null; then printf %s "$link" | xclip -selection clipboard; fi
