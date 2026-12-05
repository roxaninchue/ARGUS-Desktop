#!/usr/bin/env bash
# A/B startup timing: ci/startup/compare.sh <binary-A> <binary-B> <rounds> [stage]
# Alternates A and B launches (one warm HOME each, after a warm-up) so machine noise hits both alike,
# then prints the median of the stage (default page_boot_done) for each in ms after exec.
# SEED_HOME=<dir>: copy that folder into both HOMEs first (a realistic user: chats, ~/Music, ...).
set -u
A=$(readlink -f "$1"); B=$(readlink -f "$2"); N=${3:-10}; STAGE=${4:-page_boot_done}
W=$(mktemp -d); mkdir -p "$W/ha" "$W/hb"
if [ -n "${SEED_HOME:-}" ]; then cp -a "$SEED_HOME/." "$W/ha/"; cp -a "$SEED_HOME/." "$W/hb/"; fi
run() { # bin home -> stage ms
  local bin=$1 h=$2 tr="$W/t" t0 pid
  rm -f "$tr"; t0=$(date +%s%N)
  HOME="$h" XDG_CONFIG_HOME="$h/.config" XDG_DATA_HOME="$h/.local/share" XDG_CACHE_HOME="$h/.cache" \
    ARGUS_STARTUP_TRACE="$tr" "$bin" >/dev/null 2>&1 & pid=$!
  for _ in $(seq 1 400); do grep -q '^page_boot_done ' "$tr" 2>/dev/null && break; sleep 0.05; done
  kill "$pid" 2>/dev/null; sleep 0.3; kill -9 "$pid" 2>/dev/null; wait "$pid" 2>/dev/null
  for p in /proc/[0-9]*; do [ "$(readlink "$p/exe" 2>/dev/null)" = "$bin" ] && kill -9 "${p#/proc/}" 2>/dev/null; done; sleep 0.3
  awk -v t0="$t0" -v s="$STAGE" '$1==s {printf "%.0f\n", ($2-t0)/1e6; exit}' "$tr"
}
run "$A" "$W/ha" >/dev/null; run "$B" "$W/hb" >/dev/null
for i in $(seq 1 "$N"); do run "$A" "$W/ha" >> "$W/a"; run "$B" "$W/hb" >> "$W/b"; done
python3 - "$W/a" "$W/b" "$STAGE" <<'PY'
import sys, statistics as st
a=[float(x) for x in open(sys.argv[1]) if x.strip()]; b=[float(x) for x in open(sys.argv[2]) if x.strip()]
print("%s median ms: A %.0f (n=%d)  B %.0f (n=%d)  B-A %+.0f" % (sys.argv[3], st.median(a), len(a), st.median(b), len(b), st.median(b)-st.median(a)))
PY
rm -rf "$W"
