#!/usr/bin/env bash
# Builds and starts Parcelyard on this machine, then asks how to go on. Can be run again at any time, for example after an
# update: nothing that exists is overwritten. What Docker says is in install.log.
#   ./install.sh
set -euo pipefail
cd "$(dirname "$0")"
. deploy/ui.sh

title "Parcelyard"

command -v docker >/dev/null || fail "Docker is missing." "How to install it: https://docs.docker.com/engine/install/"
docker compose version >/dev/null 2>&1 || fail "Docker Compose is missing." "How to install it: https://docs.docker.com/compose/install/"
docker info >/dev/null 2>&1 || fail "Docker does not answer." "Is it running, and may $(id -un) use it? On Linux: sudo usermod -aG docker $(id -un), then sign in again."

value() { [ -f .env ] && sed -n "s/^$1=//p" .env | tail -1 || true; }
note() { [ -f .env ] || (umask 077 && : > .env); if grep -q "^$1=" .env; then sed -i.old "s/^$1=.*/$1=$2/" .env && rm -f .env.old; else echo "$1=$2" >> .env; fi; }
taken() { (exec 3<>"/dev/tcp/127.0.0.1/$1") 2>/dev/null; }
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

# ─── Building ───────────────────────────────────────────────────────
# How long each step takes in seconds: the last time here, or else on a small server with four cores.
expect=(30 40 54 284 8 12)
log=$PWD/install.log
if [ -f "$log" ]; then
  last=$(sed -n 's/^times: //p' "$log" | tail -1)
  i=0
  for t in $last; do [ "$t" -gt 2 ] && [ "$i" -lt 6 ] && expect[$i]=$t; i=$((i + 1)); done
fi
(umask 077 && : > "$log")
names=("Get the base images" "Get the packages" "Build the web interface" "Build the server" "Put it together" "Start")
took=('' '' '' '' '' '')

# look prints for each of the first five steps: how many parts have begun, are done, come from the last time. Then
# how many packages of the server are built, and of how many.
look() {
  awk '
    /^#[0-9]+ \[/ || /^#[0-9]+ exporting to image/ {
      p = 0
      if ($0 ~ /\] FROM /) p = 1; else if ($0 ~ /npm ci|go mod download/) p = 2; else if ($0 ~ /ng build/) p = 3
      else if ($0 ~ /go build/) p = 4; else if ($0 ~ /exporting to image/) p = 5
      if (p && !($1 in at)) { at[$1] = p; begun[p]++ }
      next
    }
    ($1 in at) && $2 == "DONE" { if (!($1 in end)) { end[$1] = 1; done[at[$1]]++ } next }
    ($1 in at) && $2 == "CACHED" { if (!($1 in end)) { end[$1] = 1; done[at[$1]]++; old[at[$1]]++ } next }
    at[$1] == 4 && $3 == "packages:" { all = $4; next }
    at[$1] == 4 && NF == 3 && $3 ~ /^[a-z]/ { built++ }
    END { for (p = 1; p <= 5; p++) printf "%d %d %d ", begun[p], done[p], old[p]; print built + 0, all + 0 }
  ' "$log"
}

need=(4 2 1 1 1)
start=(0 0 0 0 0 0)
percent=0 before=9999
follow() { # follow <the step that is going on, 5 while starting>
  local s f i now=$SECONDS b d o built all sum=0 full=0 rest=0 real=0 plan=0 frac spent
  set -- $(look)
  built=${16} all=${17}
  # The steps follow each other: what is behind one that has begun is done.
  local current=0
  for i in 0 1 2 3 4; do
    s=$((i * 3 + 1)); b=${!s}; [ "$b" -gt 0 ] && [ "$i" -gt "$current" ] && case "$i" in 1) s=2; [ "${!s}" -ge "${need[0]}" ] && current=1 ;; *) current=$i ;; esac
  done
  for i in 0 1 2 3 4; do
    s=$((i * 3 + 2)); d=${!s}; s=$((i * 3 + 3)); o=${!s}
    if [ "$i" -lt "$current" ] || [ "$d" -ge "${need[$i]}" ]; then
      case "${took[$i]}" in '' | now)
        spent=0; [ "${start[$i]}" -gt 0 ] && spent=$((now - start[$i]))
        [ "$o" -lt "${need[$i]}" ] || spent=0
        mark "$i" "$spent" ;;
      esac
    elif [ "$i" = "$current" ] && [ -z "${took[$i]}" ]; then
      start[$i]=$((now > 0 ? now : 1)); mark "$i" now
    fi
  done
  # What the finished steps say about the speed of this machine.
  for i in 0 1 2 3 4; do
    case "${took[$i]}" in '' | now | off) ;; *) [ "${took[$i]}" -gt 4 ] && real=$((real + took[i])) && plan=$((plan + expect[i])) ;; esac
  done
  local speed=100
  [ "$plan" -gt 0 ] && speed=$((real * 100 / plan))
  [ "$speed" -lt 10 ] && speed=10
  [ "$speed" -gt 500 ] && speed=500
  for i in 0 1 2 3 4 5; do
    full=$((full + expect[i]))
    case "${took[$i]}" in
      '') rest=$((rest + expect[i] * speed / 100)) ;;
      now)
        spent=$((now - start[i]))
        frac=$((spent * 10000 / (expect[i] * speed + 1)))
        [ "$frac" -gt 95 ] && frac=95
        if [ "$i" = 3 ] && [ "$all" -gt 0 ]; then
          f=$((built * 95 / all)); [ "$built" -gt 0 ] && frac=$(((frac + f) / 2))
          # The large packages come last, so the count alone promises too much.
          o=$((expect[i] * speed / 100 - spent))
          [ "$f" -gt 5 ] && d=$((spent * (100 - f) / f + 3)) || d=0
          rest=$((rest + (o > d ? o : d)))
        else
          rest=$((rest + (expect[i] * speed / 100) * (100 - frac) / 100))
        fi
        sum=$((sum + expect[i] * frac / 100)) ;;
      *) sum=$((sum + expect[i])) ;;
    esac
  done
  f=$((sum * 100 / full)); [ "$f" -gt 99 ] && f=99
  [ "$f" -gt "$percent" ] && percent=$f
  # Never jumps up by a little, that only makes people nervous.
  if [ "$rest" -lt "$before" ] || [ "$rest" -gt $((before * 13 / 10 + 20)) ]; then before=$rest; fi
}
# watch shows the screen until the child is through. Reading the log once a second is enough, the sign turns faster.
watch() {
  local n=0
  while kill -0 "$child" 2>/dev/null; do
    [ $((n % 6)) = 0 ] && follow
    draw "$percent" "$before"
    sleep 0.15
    n=$((n + 1))
  done
  wait "$child"
}
broken() {
  local i
  for i in 0 1 2 3 4 5; do [ "${took[$i]}" = now ] && took[$i]=off; done
  draw
  fail "$(why "$log")" "Then run ./install.sh again. What is done already is kept."
}

SECONDS=1
BUILDKIT_PROGRESS=plain docker compose build >> "$log" 2>&1 &
child=$!
watch || broken
follow
for i in 0 1 2 3 4; do case "${took[$i]}" in '' | now) mark "$i" 0 ;; esac; done
start[5]=$SECONDS
mark 5 now
docker compose up -d --wait --no-build >> "$log" 2>&1 &
child=$!
if ! watch; then
  docker compose logs --no-color --tail 40 parcelyard >> "$log" 2>&1 || true
  broken
fi
child=''
mark 5 $((SECONDS - start[5]))
draw
for i in 0 1 2 3 4 5; do [ "${took[$i]}" -gt 2 ] && expect[$i]=${took[$i]}; done
echo "times: ${expect[*]}" >> "$log" # for the next time
restore
printf '\n  %s%s Parcelyard is running%s  %s%s%s\n' "$green" "$ok" "$plain" "$dim" "$(span $((SECONDS - 1)))" "$plain"
for h in ${hints[@]+"${hints[@]}"}; do echo; say "$h"; done
echo

# How to go on: in the browser, or right here.
tty=-T
[ -t 0 ] && [ -n "$fancy" ] && tty=
docker compose exec $tty -e TERM -e NO_COLOR -e LANG="${LC_ALL:-${LC_CTYPE:-${LANG:-}}}" parcelyard parcelyard setup --first
