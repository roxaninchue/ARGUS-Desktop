#!/usr/bin/env bash
# Runs every automated test the way the 0.26.x fixes were checked (docs/testing/README.md).
#   ci/run-tests.sh          Go (all packages) + every node check under ci/
#   ci/run-tests.sh scenario only the two test-job scenarios (tidy Downloads, bake sale site)
# Needs Go 1.26, and on Linux the WebKitGTK headers for the main package:
#   sudo apt-get install -y gcc pkg-config libgtk-3-dev libwebkit2gtk-4.1-dev libx11-dev
# The node checks need jsdom on NODE_PATH:  npm i jsdom  (in any folder; export NODE_PATH=<that>/node_modules)
set -u
cd "$(dirname "$0")/.."
TAGS="-tags webkit2_41"
[ "$(uname)" = "Linux" ] || TAGS=""
fail=0

if [ "${1:-}" = "scenario" ]; then
  go test $TAGS -count=1 -run 'Scenario' -v . ./internal/tools ./internal/fixtures || fail=1
  exit $fail
fi

echo "== version"
W=$(sed -n 's/.*"productVersion": "\(.*\)".*/\1/p' wails.json); V=$(cat VERSION)
[ "$W" = "$V" ] && echo "VERSION $V" || { echo "wails.json ($W) doesn't match VERSION ($V)"; fail=1; }

echo "== gofmt"
bad=$(gofmt -l . | grep -v node_modules || true)
[ -z "$bad" ] && echo "clean" || { echo "$bad"; fail=1; }

echo "== go test"
go test $TAGS -count=1 ./... 2>&1 | grep -v "no test files" | tee /tmp/argus-gotest.log
grep -q -E '^(FAIL|--- FAIL)' /tmp/argus-gotest.log && fail=1

echo "== node checks"
# Checks that already fail under jsdom on 0.26.2 (layout, focus, canvas and menus jsdom can't
# do), counted as FAIL/TypeError lines. A file passes while it fails no more than this, so a
# new failure still shows. Lower a number when a fix makes a check pass.
declare -A known=( [ci/design.test.js]=0 [ci/whathappened.test.js]=9 [ci/specs.test.js]=3
                   [ci/reveal.test.js]=2 [ci/avatar.test.js]=2 [ci/postkit.test.js]=1 )
for f in ci/*.test.js; do
  out=$(node "$f" 2>&1); s=$?
  sum=$(echo "$out" | grep -E '[0-9]+/[0-9]+ passed' | tail -1)
  n=$(echo "$out" | grep -cE '^FAIL|TypeError')
  k=${known[$f]:-0}
  if [ $s -eq 0 ] && [ "$n" -eq 0 ]; then echo "ok    $f  $sum"
  elif [ "$k" -gt 0 ] && [ "$n" -le "$k" ]; then echo "ok    $f  $sum ($n known jsdom failures)"
  else echo "FAIL  $f  $sum ($n failures, $k known)"; echo "$out" | grep -E '^FAIL|TypeError' | head -5; fail=1; fi
done

[ $fail -eq 0 ] && echo "ALL GREEN" || echo "SOMETHING FAILED"
exit $fail
