#!/usr/bin/env bash
# Fetches and starts Parcelyard on this machine, then asks how to go on. Can be run again at any time and then brings in the
# newest version: nothing that exists is overwritten. What Docker says is in install.log.
#   ./install.sh            the finished image
#   ./install.sh --build    build it from the source here, from then on always
set -euo pipefail
cd "$(dirname "$0")/.."
. deploy/ui.sh
own=parcelyard:local # the name of an image that was built here

title "Parcelyard"

command -v docker >/dev/null || fail "Docker is missing." "How to install it: https://docs.docker.com/engine/install/"
docker compose version >/dev/null 2>&1 || fail "Docker Compose is missing." "How to install it: https://docs.docker.com/compose/install/"
docker info >/dev/null 2>&1 || fail "Docker does not answer." "Is it running, and may $(id -un) use it? On Linux: sudo usermod -aG docker $(id -un), then sign in again."

value() { [ -f .env ] && sed -n "s/^$1=//p" .env | tail -1 || true; }
note() { [ -f .env ] || (umask 077 && : > .env); if grep -q "^$1=" .env; then sed -i.old "s/^$1=.*/$1=$2/" .env && rm -f .env.old; else echo "$1=$2" >> .env; fi; }
taken() { (exec 3<>"/dev/tcp/127.0.0.1/$1") 2>/dev/null; }
image=$(value PARCELYARD_IMAGE)
build=
case "${1:-}" in
  '') [ "$image" != "$own" ] || build=1 ;;
  --build) build=1 ;;
  *) fail "Only --build is known here, not $1." ;;
esac
if [ -n "$build" ]; then
  [ -f Dockerfile ] || fail "Building needs the source, and it is not in this folder." "Without --build, the finished image is fetched. Take the line PARCELYARD_IMAGE out of .env for that."
  note PARCELYARD_IMAGE "$own"
fi
running=$(docker compose ps -q parcelyard 2>/dev/null || true)
hints=()
# A port that somebody else uses is replaced by the next free one and noted in .env.
pick() {
  local name=$1 port old
  port=$(value "$name")
  port=${port:-$2}
  if [ -z "$running" ] && taken "$port"; then
    old=$port
    while taken "$port" || [ "$port" = "${other:-}" ]; do port=$((port + 1)); done
    note "$name" "$port"
    hints+=("Port $old is in use here, so Parcelyard takes $port. Noted in .env.")
  fi
  other=$port
}
pick PARCELYARD_PORT 8080
port=$other
pick PARCELYARD_PROXY_PORT 8081

# The address other devices in the network can use.
host=
if command -v ip >/dev/null; then
  host=$(ip -4 route get 1.1.1.1 2>/dev/null | sed -n 's/.* src \([0-9.]*\).*/\1/p' | head -1)
else
  for i in en0 en1 en2; do [ -n "$host" ] || host=$(ipconfig getifaddr "$i" 2>/dev/null || true); done
fi
case "$(value PARCELYARD_BIND)" in 127.0.0.1) host=localhost ;; esac
case "$host" in
  10.* | 192.168.* | 172.1[6-9].* | 172.2[0-9].* | 172.3[01].* | 100.6[4-9].* | 100.[789][0-9].* | 100.1[01][0-9].* | 100.12[0-7].* | localhost) ;;
  *)
    # A server on the internet. Parcelyard does not talk to strangers on this port, so the way in is a tunnel through ssh.
    if [ -n "$host" ]; then
      [ -n "$(value PARCELYARD_BIND)" ] || note PARCELYARD_BIND 127.0.0.1
      hints+=("This machine has a public address, so port $port is only open for the machine itself. To get in, run this on your own computer and leave it open: ssh -L $port:localhost:$port $(id -un)@$host")
    fi
    host=localhost
    ;;
esac

note PARCELYARD_HOST "$host" # so links can name it, a container does not know it

log=$PWD/install.log
SECONDS=1
if [ -n "$build" ]; then
  . deploy/build.sh
else
  (umask 077 && : > "$log")
  names=("Get Parcelyard" "Start")
  took=('' '')
  # Not through compose: it says nothing about why something did not work.
  docker pull "$(docker compose config --images | head -1)" >> "$log" 2>&1 &
  child=$!
  while_running 0 || fail "$(why "$log")" "Then run ./install.sh again."
  docker compose up -d --wait --no-build >> "$log" 2>&1 &
  child=$!
  if ! while_running 1; then
    docker compose logs --no-color --tail 40 parcelyard >> "$log" 2>&1 || true
    fail "$(why "$log")" "Then run ./install.sh again."
  fi
fi
restore
printf '\n  %s%s Parcelyard is running%s  %s%s%s\n' "$green" "$ok" "$plain" "$dim" "$(span $((SECONDS - 1)))" "$plain"
say "Everything is in $PWD"
for h in ${hints[@]+"${hints[@]}"}; do echo; say "$h"; done
echo

# How to go on: in the browser, or right here.
tty=-T
[ -t 0 ] && [ -n "$fancy" ] && tty=
docker compose exec $tty -e TERM -e NO_COLOR -e LANG="${LC_ALL:-${LC_CTYPE:-${LANG:-}}}" parcelyard parcelyard setup --first
