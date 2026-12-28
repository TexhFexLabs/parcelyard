#!/bin/sh
# Installs Parcelyard on this machine, or updates it. You need Docker.
#
#   curl -fsSL https://parcelyard.dev/install.sh | sh
#
# It puts a few files into ~/parcelyard, fetches the finished image and starts it. Then it asks how to go on. Another
# folder: PARCELYARD_DIR=/srv/parcelyard. In a copy of the repository it uses what is there, and --build builds the image
# from the source instead of fetching it.
set -eu

fail() {
  printf '\n  %s\n' "$1" >&2
  [ -z "${2:-}" ] || printf '  %s\n' "$2" >&2
  echo >&2
  exit 1
}

# All in one function, so that half a download does nothing.
main() {
  command -v bash >/dev/null || fail "bash is missing." "Install it with the package manager of this system."
  case "$0" in
    *install.sh)
      here=$(cd "$(dirname "$0")" && pwd)
      [ ! -f "$here/deploy/install.sh" ] || exec bash "$here/deploy/install.sh" "$@"
      ;;
  esac

  repo=https://github.com/TexhFexLabs/parcelyard
  dir=${PARCELYARD_DIR:-$HOME/parcelyard}
  [ "${1:-}" != --build ] || fail "Building needs the source." "git clone $repo && cd parcelyard && ./install.sh --build"
  [ ! -e "$dir/.git" ] || fail "$dir is a copy of the repository." "Run ./install.sh in there."
  command -v docker >/dev/null || fail "Docker is missing." "How to install it: https://docs.docker.com/engine/install/"
  command -v tar >/dev/null || fail "tar is missing."

  work=$(mktemp -d)
  trap 'rm -rf "$work"' EXIT
  from=${PARCELYARD_FILES:-$repo/releases/latest/download/parcelyard-server.tar.gz}
  if command -v curl >/dev/null; then
    curl -fsSL --retry 3 -o "$work/files.tar.gz" "$from" || fail "The download did not work: $from" "Check the connection to the internet and try again."
  elif command -v wget >/dev/null; then
    wget -q -O "$work/files.tar.gz" "$from" || fail "The download did not work: $from" "Check the connection to the internet and try again."
  else
    fail "curl or wget is missing."
  fi
  tar -xzf "$work/files.tar.gz" -C "$work" || fail "The download is damaged. Try again."
  mkdir -p "$dir" || fail "$dir cannot be created."

  # Whoever has changed compose.yaml keeps their own.
  new=$work/parcelyard/compose.yaml
  if [ -f "$dir/compose.yaml" ] && ! cmp -s "$dir/compose.yaml" "$new" && [ "$(cksum < "$dir/compose.yaml")" != "$(cat "$dir/.compose.sum" 2>/dev/null)" ]; then
    mv "$new" "$dir/compose.yaml.new"
    printf '\n  You have changed compose.yaml, so it stays as it is. The new one is next to it: compose.yaml.new\n'
  else
    cksum < "$new" > "$dir/.compose.sum"
  fi
  cp -R "$work/parcelyard/." "$dir/"
  rm -rf "$work"
  trap - EXIT

  # The script itself came through the pipe, questions go to the terminal.
  if [ ! -t 0 ] && [ -t 1 ] && (: < /dev/tty) 2>/dev/null; then exec bash "$dir/deploy/install.sh" "$@" < /dev/tty; fi
  exec bash "$dir/deploy/install.sh" "$@"
}

main "$@"
