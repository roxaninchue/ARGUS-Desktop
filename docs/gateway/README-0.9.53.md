# Gateway 0.9.53: fetch_page never fetches a local path

Deployed to `blaze-gateway` on 2026-11-30 and committed to `blazeinchue/argus-agent` (eb6794bf,
`gateway/src/loop.ts`: `isLocalPath` and the guard in `runCloudTool`, `case "fetch_page"`), merged to main
with 0.9.48-0.9.52. `gateway-0.9.53.patch` is the same change against the deployed bundle.

Why: in a Cloud run the gateway runs fetch_page itself (`argus_cloud_tools`). Argus called it
on the page it had just written (`/home/…/index.html`); `fetchUrl` made that an https address
and got "Forbidden". Matches: absolute and `~` paths, `./` `../`, `file:` URLs and Windows
drive paths; not `//cdn…` or any host name.
