#!/usr/bin/env bash
# Startup timing for Argus Desktop (perf, Dec 2026).
# Usage: ci/startup/measure.sh <argus-binary> <runs> [warm|cold]
# Needs an X display (e.g. Xvfb :99 and DISPLAY=:99). Each run launches the app with
# ARGUS_STARTUP_TRACE set, waits for the page to report boot_done, then quits it.
# warm: one HOME reused across runs (after one untimed warm-up launch). cold: a fresh HOME each run.
# Prints one line per run with every stage in ms after exec, then the medians.
set -u
BIN=$(readlink -f "$1"); RUNS=${2:-10}; MODE=${3:-warm}
WORK=$(mktemp -d); OUT="$WORK/runs.txt"; : > "$OUT"
HOMEDIR="$WORK/home"; mkdir -p "$HOMEDIR"
# SEED_HOME=<dir>: start every HOME as a copy of that folder (a realistic user: chats, ~/Music, ...).
seed() { [ -n "${SEED_HOME:-}" ] && cp -a "$SEED_HOME/." "$1/"; return 0; }
seed "$HOMEDIR"
one() { # $1 = trace file, $2 = home
  local tr=$1 h=$2 t0 pid
  rm -f "$tr"
  t0=$(date +%s%N)
  HOME="$h" XDG_CONFIG_HOME="$h/.config" XDG_DATA_HOME="$h/.local/share" XDG_CACHE_HOME="$h/.cache" \
    ARGUS_STARTUP_TRACE="$tr" "$BIN" >/dev/null 2>&1 &
  pid=$!
  for _ in $(seq 1 400); do
    grep -q '^page_boot_done ' "$tr" 2>/dev/null && break
    sleep 0.05
  done
  kill "$pid" 2>/dev/null; sleep 0.3; kill -9 "$pid" 2>/dev/null; wait "$pid" 2>/dev/null
  for p in /proc/[0-9]*; do [ "$(readlink "$p/exe" 2>/dev/null)" = "$BIN" ] && kill -9 "${p#/proc/}" 2>/dev/null; done; sleep 0.3
  awk -v t0="$t0" '{printf "%s=%.0f ", $1, ($2-t0)/1e6} END {print ""}' "$tr" 2>/dev/null
}
if [ "$MODE" = warm ]; then one "$WORK/warmup.trace" "$HOMEDIR" >/dev/null; fi
for i in $(seq 1 "$RUNS"); do
  h="$HOMEDIR"; if [ "$MODE" = cold ]; then h="$WORK/home$i"; mkdir -p "$h"; seed "$h"; fi
  line=$(one "$WORK/t$i.trace" "$h"); echo "run$i $line" | tee -a "$OUT"
done
python3 - "$OUT" <<'PY'
import sys, statistics as st
rows=[dict(kv.split('=') for kv in l.split()[1:] if '=' in kv) for l in open(sys.argv[1])]
keys=[]
for r in rows:
    for k in r:
        if k not in keys: keys.append(k)
print("median ms after exec (n=%d):" % len(rows))
for k in keys:
    v=[float(r[k]) for r in rows if k in r]
    print("  %-20s %7.0f  (min %.0f, max %.0f, n=%d)" % (k, st.median(v), min(v), max(v), len(v)))
PY
rm -rf "$WORK"
