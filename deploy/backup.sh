#!/usr/bin/env bash
# Backs up Parcelyard while it is running.
#   ./deploy/backup.sh               only the database, into backups/ next to the data (the last 14 are kept)
#   ./deploy/backup.sh /mnt/target   also database, files, covers and settings into another folder
# The database comes first: that way every file it names is at the target.
set -euo pipefail
cd "$(dirname "$0")/.."
file=$(docker compose exec -T parcelyard parcelyard backup)
echo "Database saved: $file"
if [ $# -gt 0 ]; then
  mkdir -p "$1"
  # Works for a named volume and for a folder. The data belongs to the user of the container, that is why sudo.
  data=$(docker inspect --format '{{range .Mounts}}{{if eq .Destination "/data"}}{{.Source}}{{end}}{{end}}' "$(docker compose ps -q parcelyard)")
  sudo rsync -a "$data/backups" "$data/blobs" "$data/covers" "$1/"
  # How it is reached, access to R2 and the authority for devices. Holds secrets and stays readable for its owner only.
  if sudo test -f "$data/settings.json"; then sudo rsync -a "$data/settings.json" "$1/"; fi
  echo "Files saved: $1"
fi
