#!/usr/bin/env bash
# Removes Parcelyard from this machine: first everything it has stored, also in Cloudflare R2 and on request what it has
# made at Cloudflare, then container, network, volume and image, and the timer for the condition of the disks. Asks before
# it starts. What Docker says is in uninstall.log.
#   ./deploy/uninstall.sh
# Without questions, for scripts: CLOUDFLARE_API_TOKEN=... ./deploy/uninstall.sh --yes
set -euo pipefail
cd "$(dirname "$0")/.."
. deploy/ui.sh
log=$PWD/uninstall.log

title "Uninstall Parcelyard"
docker info >/dev/null 2>&1 || fail "Docker does not answer."
image=$(docker compose config --images | head -1)
if [ -z "$(docker compose ps -aq parcelyard)" ] && ! docker image inspect "$image" >/dev/null 2>&1; then
  printf '  Parcelyard is not installed here.\n\n'
  exit 0
fi

# Inside first. It knows the files on all disks and the copies in R2. If R2 cannot be emptied, it stops here.
tty=-T
[ -t 0 ] && [ -n "$fancy" ] && tty=
inside=(-e PARCELYARD_SCRIPT=1 -e CLOUDFLARE_API_TOKEN -e TERM -e NO_COLOR -e "LANG=${LC_ALL:-${LC_CTYPE:-${LANG:-}}}")
code=0
if [ -n "$(docker compose ps -q --status running parcelyard)" ]; then
  docker compose exec $tty "${inside[@]}" parcelyard parcelyard uninstall "$@" || code=$?
else
  docker compose --progress quiet run --rm --no-deps $tty "${inside[@]}" parcelyard uninstall "$@" || code=$?
fi
[ "$code" = 0 ] || { trap - EXIT; exit "$code"; }

(umask 077 && : > "$log")
names=("Remove container, network and volume" "Remove the image")
took=('' '')
echo
docker compose down --volumes --remove-orphans >> "$log" 2>&1 &
child=$!
while_running 0 || fail "$(why "$log")" "Then run ./deploy/uninstall.sh again."
docker image rm "$image" >> "$log" 2>&1 &
child=$!
while_running 1 || true
restore

if [ -e /etc/systemd/system/parcelyard-disks.timer ]; then
  printf '\n  The timer for the condition of the disks goes as well. This needs sudo.\n'
  sudo systemctl disable --now parcelyard-disks.timer 2>&1 | cat >> "$log"
  sudo rm -rf /etc/systemd/system/parcelyard-disks.timer /etc/systemd/system/parcelyard-disks.service \
    /etc/default/parcelyard-disks /usr/local/sbin/parcelyard-disks /var/lib/parcelyard-disks
  sudo systemctl daemon-reload
fi

printf '\n  %s%s Parcelyard is gone from this machine%s\n\n' "$green" "$ok" "$plain"
printf '  Still here: this folder%s' "$([ -f .env ] && echo ' with .env, which can hold secrets')"
[ -z "$(sed -n 's/^PARCELYARD_DATA_DIR=//p' .env 2>/dev/null)" ] || printf ', your empty data folder'
crontab -l 2>/dev/null | grep -q 'backup\.sh' && printf ', and an entry for the backup in crontab -e'
printf '.\n\n'
