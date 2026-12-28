# shellcheck shell=bash disable=SC2154,SC2034
# Part of deploy/install.sh: builds the image from the source and starts it, with a percentage and the time that is left.

# How long each step takes in seconds: the last time here, or else on a small server with four cores.
expect=(30 40 54 284 8 12)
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
  # shellcheck disable=SC2046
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

docker build --progress plain -t "$own" . >> "$log" 2>&1 &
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
