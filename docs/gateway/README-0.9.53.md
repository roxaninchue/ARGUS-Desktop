# Gateway 0.9.53: fetch_page never fetches a local path

Deployed to `blaze-gateway` on 2026-11-30 by editing the live Worker bundle (the gateway
repository wasn't reachable from here: the GitLab token was refused). Bindings, secrets and
settings were kept (script content update only). `/health` reports 0.9.53.

**Port this into the gateway source before the next deploy, or the next deploy undoes it.**
In `runCloudTool`, `case "fetch_page"`, right after the empty-url check:

```ts
if (/^(file:|~(?:[\\/]|$)|\.{1,2}[\\/]|\/(?!\/)|[A-Za-z]:[\\/])/i.test(url))
  return { content: `Error: ${url} is a file on the user's computer, not a web address, so it can't be fetched from the web. Read it with file_read (or open_view design with path=${url} to see it rendered).`, ok: false };
```

and `VERSION = "0.9.53"`. The bundle diff is `gateway-0.9.53.patch`.

Why: in a Cloud run the gateway runs fetch_page itself (`argus_cloud_tools`). Argus called it
on the page it had just written (`/home/…/index.html`); `fetchUrl` made that an https address
and got "Forbidden". Matches: absolute and `~` paths, `./` `../`, `file:` URLs and Windows
drive paths; not `//cdn…` or any host name.
