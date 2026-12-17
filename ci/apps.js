// Store apps in a jsdom page (store.js). An app's files load only once it is added, by swapping its placeholders
// in index.html (<meta name="argus-app-css|js">) for real tags, which jsdom doesn't fetch. A test that uses an app
// puts its files into the page first: withApps(html, ["music"]) turns that app's placeholders into the
// <link rel="stylesheet"> and <script src> tags the test already inlines, and the Store then counts it as loaded.
module.exports = function withApps(html, ids) {
  return html.replace(/<meta name="argus-app-(css|js)" data-app="([^"]+)" data-(?:href|src)="([^"]+)">/g, (m, kind, apps, f) =>
    !apps.split(" ").some(a => ids.includes(a)) ? m : kind === "css" ? `<link rel="stylesheet" href="${f}">` : `<script src="${f}"></script>`);
};
