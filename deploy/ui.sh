# shellcheck shell=bash disable=SC2154,SC2034,SC2120
# Shared by install.sh and deploy/uninstall.sh: a calm screen, and everything else goes into a log file.
# Works with the old bash of macOS. Without a terminal there is one line for each step, no colours and no movement.

fancy=
[ -t 1 ] && [ "${TERM:-dumb}" != dumb ] && fancy=1
if [ -n "$fancy" ] && [ -z "${NO_COLOR:-}" ]; then
  bold=$'\033[1m' dim=$'\033[2m' red=$'\033[31m' green=$'\033[32m' ember=$'\033[38;5;209m' plain=$'\033[0m'
else
  bold='' dim='' red='' green='' ember='' plain=''
fi
case "${LC_ALL:-${LC_CTYPE:-${LANG:-}}}" in
  *[Uu][Tt][Ff]*) ok='✓' no='✗' dot='·' full='━' rest='─' spin='⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏' ;;
  *) ok='+' no='x' dot='.' full='#' rest='-' spin='|/-\' ;;
esac

names=() took=() # the steps on the screen: name, and seconds, "now", "off" or nothing
drawn=0 tick=0 child=''

title() { printf '\n  %s%s%s\n\n' "$bold" "$1" "$plain"; }
span() { if [ "$1" -lt 60 ]; then printf '%d s' "$1"; else printf '%d min %02d s' $(($1 / 60)) $(($1 % 60)); fi; }
left() {
  if [ "$1" -lt 10 ]; then printf 'almost done'; elif [ "$1" -lt 55 ]; then printf 'about %d s left' $((($1 + 9) / 10 * 10)); else printf 'about %d min left' $((($1 + 30) / 60)); fi
}

# draw [percent] [seconds left]
draw() {
  [ -n "$fancy" ] || return 0
  local i out='' width=30 n sign percent=${1:-} rest_of=${2:-}
  [ "$drawn" = 0 ] && printf '\033[?25l'
  tick=$((tick + 1))
  for i in "${!names[@]}"; do
    case "${took[$i]}" in
      '') out="$out  $dim$dot ${names[$i]}$plain" ;;
      now) sign=${spin:$((tick % ${#spin})):1}; out="$out  $ember$sign$plain ${names[$i]}" ;;
      off) out="$out  $red$no$plain ${names[$i]}" ;;
      *) out="$out  $green$ok$plain ${names[$i]}"; [ "${took[$i]}" -gt 0 ] && out="$out  $dim$(span "${took[$i]}")$plain" ;;
    esac
    out="$out"$'\033[K\n'
  done
  if [ -n "$percent" ]; then
    n=$((percent * width / 100))
    out="$out"$'\033[K\n'"  $ember$(printf "%${n}s" '' | sed "s/ /$full/g")$plain$dim$(printf "%$((width - n))s" '' | sed "s/ /$rest/g")$plain $(printf '%3d' "$percent") %  $dim${rest_of:+$(left "$rest_of")}$plain"$'\033[K\n'
  fi
  [ "$drawn" -gt 0 ] && printf '\033[%dA' "$drawn"
  printf '%s\033[J' "$out"
  drawn=${#names[@]}
  [ -z "$percent" ] || drawn=$((drawn + 2))
}
# mark <step> <seconds, now or off>
mark() {
  took[$1]=$2
  [ -n "$fancy" ] && return 0
  case "$2" in now) echo "  ... ${names[$1]}" ;; off) ;; *) echo "  $ok ${names[$1]}" ;; esac
}
restore() { [ -z "$fancy" ] || printf '\033[?25h'; }

# while_running <step>: shows a step until the child is through. Everything it says is in the log.
while_running() {
  local began=$SECONDS
  mark "$1" now
  while kill -0 "$child" 2>/dev/null; do draw; sleep 0.15; done
  if wait "$child"; then child=''; mark "$1" $((SECONDS - began)); draw; else child=''; mark "$1" off; draw; return 1; fi
}

# why <log>: the reason in one sentence, for what goes wrong most often.
why() {
  local text
  text=$(tail -n 80 "$1")
  case "$text" in
    *'no space left'*) echo "The disk is full. Parcelyard needs about 500 MB, and 4 GB to build it. To make room: docker system prune" ;;
    *'port is already allocated'* | *'address already in use'*) echo "Another program uses the port. Set another one in .env, for example PARCELYARD_PORT=8090." ;;
    *'manifest unknown'* | *'no matching manifest'*) echo "There is no image for this machine. Parcelyard runs on x86-64 and ARM with 64 bits." ;;
    *toomanyrequests* | *'rate limit'*) echo "The registry has limited the downloads from your address. Wait an hour, or sign in with: docker login" ;;
    *'signal: killed'* | *'cannot allocate memory'* | *'out of memory'* | *'exit code: 137'*) echo "This machine ran out of memory. Building needs about 2 GB. Close something, or add swap." ;;
    *'no such host'* | *'i/o timeout'* | *'TLS handshake timeout'* | *'network is unreachable'* | *'failed to resolve'* | *ENOTFOUND* | *ETIMEDOUT* | *ECONNRESET*) echo "A download did not work. Check the connection to the internet of this machine." ;;
    *'permission denied'*) echo "Something may not be written. If you use a data folder of your own, it has to belong to the user 65532." ;;
    *unhealthy*) echo "Parcelyard starts but does not answer." ;;
    *) printf '%s\n' "$text" | grep -iE 'error|failed' | tail -1 | sed -E 's/^#[0-9]+ ([0-9.]+ )?//' | cut -c1-160 ;;
  esac
}

# say prints a paragraph, wrapped to the window.
say() {
  local w=80
  [ -z "$fancy" ] || w=$(tput cols 2>/dev/null || echo 80)
  [ "$w" -gt 92 ] && w=92
  printf '%s\n' "$1" | fold -s -w $((w > 24 ? w - 4 : 20)) | sed -e '1s/^/  /' -e '2,$s/^/    /'
}

# fail <sentence> [what to do]
fail() {
  restore
  printf '\n%s' "$red" >&2
  say "$no $1" >&2
  printf '%s' "$plain" >&2
  [ -z "${2:-}" ] || say "  $2" >&2
  [ -z "${log:-}" ] || [ ! -s "$log" ] || printf '    %sDetails: %s%s\n' "$dim" "$log" "$plain" >&2
  echo >&2
  exit 1
}
trap 'restore' EXIT
trap '[ -z "$child" ] || kill "$child" 2>/dev/null; restore; printf "\n\n  Stopped. You can start again at any time.\n\n"; trap - EXIT; exit 130' INT TERM
