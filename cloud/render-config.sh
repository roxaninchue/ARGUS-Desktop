#!/bin/sh
# Writes wrangler.toml from wrangler.template.toml with the ids from the environment.
#   sh render-config.sh          deploy: needs CLOUDFLARE_ACCOUNT_ID and BLAZE_KV_ID
#   sh render-config.sh --local  wrangler dev / tests: a local-only KV id when BLAZE_KV_ID is unset
# A deploy without BLAZE_KV_ID stops here: wrangler would otherwise create a new, empty KV
# namespace and every account and session in the live one would be gone from the Worker.
set -eu
cd "$(dirname "$0")"
if [ "${1:-}" = "--local" ]; then
  : "${BLAZE_KV_ID:=00000000000000000000000000000000}"
else
  : "${CLOUDFLARE_ACCOUNT_ID:?set CLOUDFLARE_ACCOUNT_ID (the Cloudflare account to deploy to)}"
  : "${BLAZE_KV_ID:?set BLAZE_KV_ID (the id of the live KV namespace bound as KV)}"
fi
case "$BLAZE_KV_ID" in
  *[!0-9a-f]*|"") echo "BLAZE_KV_ID must be a 32-character hex namespace id" >&2; exit 1 ;;
esac
[ ${#BLAZE_KV_ID} -eq 32 ] || { echo "BLAZE_KV_ID must be a 32-character hex namespace id" >&2; exit 1; }
sed "s/\${BLAZE_KV_ID}/$BLAZE_KV_ID/" wrangler.template.toml > wrangler.toml
echo "wrangler.toml written (KV ${BLAZE_KV_ID%"${BLAZE_KV_ID#????}"}…)"
