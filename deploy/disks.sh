#!/usr/bin/env bash
# Asks the disks how they are and writes the essentials into a JSON file that Parcelyard only reads.
# Runs as root on the host, not in the container: Parcelyard itself gets no rights on devices.
#   disks.sh <target.json> <name>=<device> [<name>=<device> ...]
# The names are those of PARCELYARD_MAIN_NAME and PARCELYARD_VOLUMES. Needs smartmontools and python3.
set -euo pipefail
export LC_ALL=C
if [ $# -lt 2 ]; then
  echo "Usage: $0 <target.json> <name>=<device> [...]" >&2
  exit 2
fi
target=$1
shift
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
args=()
n=0
for pair in "$@"; do
  name=${pair%%=*}
  device=${pair#*=}
  if [ "$name" = "$pair" ] || [ -z "$name" ] || [ "${device#/dev/}" = "$device" ]; then
    echo "Expected name=/dev/..., not: $pair" >&2
    exit 2
  fi
  # The exit code of smartctl is a collection of hints. Whether the answer is any good shows in its content.
  smartctl --json=c --info --health --attributes "$device" > "$work/$n.json" || true
  args+=("$name" "$work/$n.json")
  n=$((n + 1))
done
python3 -I - "$work/out.json" "${args[@]}" <<'PY'
import json, sys, time

def number(v):
    return v if isinstance(v, (int, float)) and not isinstance(v, bool) else None

disks = []
for name, path in zip(sys.argv[2::2], sys.argv[3::2]):
    try:
        with open(path) as f:
            d = json.load(f)
    except ValueError:
        d = {}
    nvme = d.get("nvme_smart_health_information_log")
    table = {a.get("id"): a for a in d.get("ata_smart_attributes", {}).get("table", [])}
    if not nvme and not table:
        print(name + ": no values received", file=sys.stderr)
        continue
    raw = lambda i: number(table.get(i, {}).get("raw", {}).get("value"))
    out = {
        "name": name,
        "model": str(d.get("model_name", "")),
        "passed": d.get("smart_status", {}).get("passed"),
        "temperature": number(d.get("temperature", {}).get("current")),
        "hours": number(d.get("power_on_time", {}).get("hours")),
    }
    if nvme:
        units = number(nvme.get("data_units_written"))
        out["wear"] = number(nvme.get("percentage_used"))
        out["written"] = None if units is None else units * 512000  # this is how NVMe counts: thousands of 512 bytes
        out["errors"] = number(nvme.get("media_errors"))
    else:
        # Wear is in a different place for every maker, as what is left of 100. Samsung: 177.
        left = next((number(table[i].get("value")) for i in (177, 231, 233, 202) if i in table), None)
        out["wear"] = None if left is None else max(0, 100 - left)
        sectors = raw(241)
        out["written"] = None if sectors is None else sectors * (number(d.get("logical_block_size")) or 512)
        out["errors"] = raw(187)
        out["reallocated"] = raw(5)
    disks.append(out)
with open(sys.argv[1], "w") as f:
    json.dump({"version": 1, "time": int(time.time()), "disks": disks}, f)
if not disks:
    sys.exit("no disk has answered")
PY
# Renamed within the same folder, so Parcelyard never sees half a file.
install -m 0644 "$work/out.json" "$target.new"
mv -f "$target.new" "$target"
