#!/bin/sh
# Renames the Go module (QA #26: the current path carries a personal GitHub handle).
# Run it once on main after the open branches have merged, so the ~700 import lines it
# rewrites don't conflict with work in flight:
#   sh scripts/rename-module.sh argus-desktop          # or e.g. gitlab.com/blazeinchue/argus-desktop
# It rewrites go.mod and every .go import, runs gofmt, then go vet to prove it still builds.
set -eu
cd "$(dirname "$0")/.."
new=${1:?usage: rename-module.sh NEW_MODULE_PATH}
old=$(sed -n 's/^module //p' go.mod)
[ "$old" != "$new" ] || { echo "already $new"; exit 0; }
echo "$new" | grep -Eq '^[A-Za-z0-9._~/-]+$' || { echo "bad module path: $new" >&2; exit 1; }
esc_old=$(printf '%s' "$old" | sed 's/[.[\*^$/]/\\&/g')
esc_new=$(printf '%s' "$new" | sed 's/[&/\]/\\&/g')
sed -i "s/^module $esc_old\$/module $esc_new/" go.mod
find . -name '*.go' -not -path './node_modules/*' -not -path './frontend/node_modules/*' -print0 |
  xargs -0 sed -i "s/\"$esc_old\([/\"]\)/\"$esc_new\1/g"
gofmt -w $(find . -name '*.go' -not -path '*/node_modules/*')
left=$(grep -rIl --include='*.go' "\"$old[/\"]" . || true)
[ -z "$left" ] || { echo "still importing $old:" >&2; echo "$left" >&2; exit 1; }
TAGS="-tags webkit2_41"; [ "$(uname)" = "Linux" ] || TAGS=""
go vet $TAGS ./...
echo "module renamed: $old -> $new"
