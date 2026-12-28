#!/bin/sh
# Collects the licenses of all Go packages that end up in the program. Runs while the image is built.
#   deploy/licenses.sh > licenses.txt
set -eu
go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}|{{.Dir}}{{end}}{{end}}' ./cmd/parcelyard | sort -u | while IFS='|' read -r name dir; do
  for file in "$dir"/LICENSE* "$dir"/LICENCE* "$dir"/COPYING* "$dir"/NOTICE*; do
    [ -f "$file" ] || continue
    printf '\n===== %s, %s =====\n\n' "$name" "$(basename "$file")"
    cat "$file"
  done
done
printf '\n===== Go, LICENSE =====\n\n'
cat "$(go env GOROOT)/LICENSE"
