package main

// Pictures and media on the browser's page (Dec 2026). Asked for "the photos on this page", the agent read the page
// as text (which has no image addresses) or ran its own JavaScript and got relative src values, 1×1 tracking pixels,
// data: blobs and the same picture three times. browser_media (and the old loop's browser action "media") lists
// what the page shows, cleaned up in code:
//
//   - found (webMediaJS): <img> (with its srcset, lazy data-src, alt and size), <picture> sources, <video> and
//     <audio> with their <source>s and poster, og:image / og:video / twitter:image / twitter:player:stream /
//     link rel=image_src, and CSS background images of the first elements of the page (cheap: computed style of at
//     most webMediaBgScan elements).
//   - cleaned (mediaClean): every address made absolute against the page; srcset's best candidate (widest w, else
//     highest x); data:, blob: and non-web addresses dropped; tracking pixels (1×1 or smaller, the analytics and ad
//     beacons, anything on an ad network) and pictures inside ads dropped; the same address once (its alt, size and
//     where it was found merged); capped at limit (default 40, at most 100).
//   - saved (save: the item numbers): downloaded into this chat's folder under Argus's attachments
//     (attachDir("browser-media")/<chat>), each at most maxReplyFile, only http(s) on the public web (a host on this
//     computer or its network is refused, redirects included), only an image, video or audio body. Plan mode saves
//     nothing. attach_file shows a saved file in the reply.

import (
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

const (
	pureBMediaName   = "browser_media"
	webMediaDefault  = 40
	webMediaMost     = 100
	webMediaBgScan   = 1500 // elements whose CSS background is read
	webMediaSaveMost = 10
)

// maxReplyFile is the most bytes a file saved from a page (or shown in a reply) may have: showImage's cap.
const maxReplyFile = 40 << 20

// pureBMediaOn sends browser_media beside the browser tools.
var pureBMediaOn = true

// webMediaJS lists the page's pictures and media, raw (mediaClean does the rest in Go). %d: background scan cap.
const webMediaJS = `(() => {
 const BG = %d;
 const clean = s => String(s || "").replace(/\s+/g, " ").trim();
` + webAdJS + ` const items = [], MAX = 600;
 const add = (kind, from, el, o) => { if (items.length < MAX) items.push(Object.assign({ kind, from, ad: !!el && isAd(el) }, o)); };
 const box = el => { try { const r = el.getBoundingClientRect(); return [Math.round(r.width), Math.round(r.height)]; } catch (e) { return [0, 0]; } };
 for (const im of document.querySelectorAll("img")) {
   const [dw, dh] = box(im);
   add("image", "img", im, { src: im.currentSrc || im.getAttribute("src") || "", lazy: im.getAttribute("data-src") || im.getAttribute("data-lazy-src") || im.getAttribute("data-original") || "",
     srcset: im.getAttribute("srcset") || im.getAttribute("data-srcset") || "", alt: clean(im.getAttribute("alt")).slice(0, 160),
     w: im.naturalWidth || +im.getAttribute("width") || 0, h: im.naturalHeight || +im.getAttribute("height") || 0, dw, dh });
 }
 for (const s of document.querySelectorAll("picture source[srcset]")) add("image", "picture", s, { src: "", srcset: s.getAttribute("srcset"), type: s.getAttribute("type") || "",
   alt: clean((s.parentElement && s.parentElement.querySelector("img") || {}).alt).slice(0, 160) });
 for (const m of document.querySelectorAll("video,audio")) {
   const kind = m.tagName === "VIDEO" ? "video" : "audio";
   add(kind, m.tagName.toLowerCase(), m, { src: m.currentSrc || m.getAttribute("src") || "", poster: m.getAttribute("poster") || "", w: m.videoWidth || +m.getAttribute("width") || 0, h: m.videoHeight || +m.getAttribute("height") || 0,
     alt: clean(m.getAttribute("aria-label") || m.getAttribute("title")).slice(0, 160) });
   for (const s of m.querySelectorAll("source[src]")) add(kind, "source", m, { src: s.getAttribute("src"), type: s.getAttribute("type") || "" });
 }
 const metas = { "og:image": "image", "og:image:url": "image", "og:image:secure_url": "image", "twitter:image": "image", "twitter:image:src": "image",
   "og:video": "video", "og:video:url": "video", "og:video:secure_url": "video", "twitter:player:stream": "video", "og:audio": "audio", "og:audio:url": "audio", "og:audio:secure_url": "audio" };
 for (const m of document.querySelectorAll("meta[property],meta[name]")) { const k = (m.getAttribute("property") || m.getAttribute("name") || "").toLowerCase(); if (metas[k]) add(metas[k], k, null, { src: m.getAttribute("content") || "" }); }
 for (const l of document.querySelectorAll("link[rel=image_src]")) add("image", "image_src", null, { src: l.getAttribute("href") || "" });
 let n = 0;
 if (document.body) for (const el of document.body.querySelectorAll("*")) {
   if (++n > BG) break;
   const bg = getComputedStyle(el).backgroundImage; if (!bg || bg === "none" || bg.indexOf("url(") < 0) continue;
   const [dw, dh] = box(el);
   for (const m of bg.matchAll(/url\(\s*["']?([^"')]+)["']?\s*\)/g)) add("image", "background", el, { src: m[1], dw, dh, alt: clean(el.getAttribute("aria-label") || el.getAttribute("title")).slice(0, 160) });
 }
 return { url: location.href, base: document.baseURI, title: document.title, items };
})()`

// mediaRaw is one thing webMediaJS found.
type mediaRaw struct {
	Kind   string `json:"kind"` // image, video, audio
	From   string `json:"from"` // img, picture, video, audio, source, og:image …, background
	Src    string `json:"src"`
	Lazy   string `json:"lazy"`
	Srcset string `json:"srcset"`
	Type   string `json:"type"`
	Alt    string `json:"alt"`
	Poster string `json:"poster"`
	W      int    `json:"w"`
	H      int    `json:"h"`
	DW     int    `json:"dw"`
	DH     int    `json:"dh"`
	Ad     bool   `json:"ad"`
}

type mediaRawPage struct {
	URL   string     `json:"url"`
	Base  string     `json:"base"`
	Title string     `json:"title"`
	Items []mediaRaw `json:"items"`
}

// mediaItem is one cleaned entry: an absolute address, what it is, and what is known about it.
type mediaItem struct {
	N      int      `json:"n"`
	Kind   string   `json:"kind"`
	URL    string   `json:"url"`
	Alt    string   `json:"alt,omitempty"`
	W      int      `json:"w,omitempty"`
	H      int      `json:"h,omitempty"`
	Type   string   `json:"type,omitempty"`
	Poster string   `json:"poster,omitempty"`
	From   []string `json:"from"`
}

// mediaDropped counts what mediaClean left out, by why.
type mediaDropped struct {
	Pixels, Inline, Ads, Same, Over int
}

// mediaTracker: beacons and pixels by their address (analytics, ad and social trackers).
var mediaTracker = regexp.MustCompile(`(?i)(^|[/._-])(pixel|beacon|tracking|tracker|spacer|blank|1x1|clear)\.(gif|png|jpe?g|webp)(\?|$)|/(tr|collect|pixel|beacon|b/ss|p\.gif|g/collect|j/collect|ping|track|impression)(\?|/|$)|(facebook\.com/tr|google-analytics\.com|googletagmanager\.com|analytics\.twitter\.com|bat\.bing\.com|px\.ads\.linkedin\.com|ct\.pinterest\.com|sb\.scorecardresearch\.com|pixel\.quantserve\.com|stats\.wp\.com|pixel\.wp\.com)`)

// srcsetBest is srcset's best candidate: the widest "w", else the highest "x" (a bare url is 1x), with its width
// when the descriptor gives one.
func srcsetBest(set string) (string, int) {
	best, bestW, bestScore := "", 0, -1.0
	for _, part := range srcsetSplit(set) {
		f := strings.Fields(part)
		if len(f) == 0 {
			continue
		}
		u, score, w := f[0], 1.0, 0
		if len(f) > 1 {
			d := strings.ToLower(f[len(f)-1])
			if v, err := strconv.ParseFloat(strings.TrimRight(d, "wx"), 64); err == nil {
				switch {
				case strings.HasSuffix(d, "w"):
					score, w = v*10000, int(v) // any width beats any density: srcsets don't mix them
				case strings.HasSuffix(d, "x"):
					score = v
				}
			}
		}
		if score > bestScore {
			best, bestW, bestScore = u, w, score
		}
	}
	return best, bestW
}

// srcsetSplit splits a srcset at the commas between candidates (a comma inside a url, as in a CDN's
// "w_400,h_300", stays: a candidate ends at a comma followed by space or at a descriptor).
func srcsetSplit(set string) []string {
	var out []string
	cur := strings.Builder{}
	for i := 0; i < len(set); i++ {
		c := set[i]
		if c == ',' && (i+1 == len(set) || set[i+1] == ' ' || set[i+1] == '\n' || set[i+1] == '\t' || strings.Contains(strings.TrimSpace(cur.String()), " ")) {
			out = append(out, cur.String())
			cur.Reset()
			continue
		}
		cur.WriteByte(c)
	}
	if strings.TrimSpace(cur.String()) != "" {
		out = append(out, cur.String())
	}
	return out
}

// mediaAbs makes raw absolute against base; "" for anything that isn't an http(s) address (data:, blob:, js).
func mediaAbs(base *url.URL, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	low := strings.ToLower(raw)
	for _, p := range []string{"data:", "blob:", "javascript:", "about:", "mailto:", "file:", "chrome:", "filesystem:"} {
		if strings.HasPrefix(low, p) {
			return ""
		}
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	if base != nil {
		u = base.ResolveReference(u)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	u.Fragment = ""
	return u.String()
}

// mediaClean turns what the page script found into the list browser_media shows: absolute, best size, no pixels,
// ads or data: blobs, each address once, kind "" or image/video/audio, at most limit.
func mediaClean(pg mediaRawPage, kind string, limit int) ([]mediaItem, mediaDropped) {
	var d mediaDropped
	if limit <= 0 {
		limit = webMediaDefault
	}
	if limit > webMediaMost {
		limit = webMediaMost
	}
	base, _ := url.Parse(firstNonEmpty(pg.Base, pg.URL))
	var out []mediaItem
	at := map[string]int{}
	for _, r := range pg.Items {
		if kind != "" && kind != "all" && r.Kind != kind {
			continue
		}
		if r.Ad {
			d.Ads++
			continue
		}
		src, w := r.Src, r.W
		if s := strings.TrimSpace(r.Lazy); s != "" && (src == "" || strings.HasPrefix(strings.ToLower(strings.TrimSpace(src)), "data:")) {
			src = s // a lazy picture: the real one waits in data-src
		}
		if r.Srcset != "" {
			if best, bw := srcsetBest(r.Srcset); best != "" && (bw == 0 || bw >= w || src == "") {
				src = best
				if bw > 0 {
					w = bw
				}
			}
		}
		u := mediaAbs(base, src)
		if u == "" {
			if strings.HasPrefix(strings.ToLower(strings.TrimSpace(src)), "data:") || strings.HasPrefix(strings.ToLower(strings.TrimSpace(src)), "blob:") {
				d.Inline++
			}
			continue
		}
		h := r.H
		if w == 0 && h == 0 {
			w, h = r.DW, r.DH
		}
		if r.Kind == "image" && ((w > 0 && w <= 2 && h > 0 && h <= 2) || (r.DW > 0 && r.DW <= 2 && r.DH > 0 && r.DH <= 2) || mediaTracker.MatchString(u)) {
			d.Pixels++
			continue
		}
		if webIsAdURL(u) {
			d.Ads++
			continue
		}
		if i, ok := at[u]; ok {
			m := &out[i]
			d.Same++
			if m.Alt == "" {
				m.Alt = r.Alt
			}
			if m.W == 0 && w > 0 {
				m.W, m.H = w, h
			}
			if !containsStr(m.From, r.From) {
				m.From = append(m.From, r.From)
			}
			continue
		}
		it := mediaItem{Kind: r.Kind, URL: u, Alt: r.Alt, W: w, H: h, Type: r.Type, From: []string{r.From}}
		if r.Poster != "" {
			it.Poster = mediaAbs(base, r.Poster)
		}
		at[u] = len(out)
		out = append(out, it)
	}
	// What the page says it is about (og:image …) first, then the page's order.
	meta := func(m mediaItem) bool {
		for _, f := range m.From {
			if strings.Contains(f, ":") || f == "image_src" {
				return true
			}
		}
		return false
	}
	sort.SliceStable(out, func(i, j int) bool { return meta(out[i]) && !meta(out[j]) })
	if len(out) > limit {
		d.Over = len(out) - limit
		out = out[:limit]
	}
	for i := range out {
		out[i].N = i + 1
	}
	return out, d
}

// mediaText is the list as the model reads it.
func mediaText(pg mediaRawPage, items []mediaItem, d mediaDropped) string {
	var b strings.Builder
	count := map[string]int{}
	for _, it := range items {
		count[it.Kind]++
	}
	var parts []string
	for _, k := range []string{"image", "video", "audio"} {
		if n := count[k]; n > 0 {
			parts = append(parts, mediaCount(n, k))
		}
	}
	if len(parts) == 0 {
		parts = []string{"no pictures or media"}
	}
	fmt.Fprintf(&b, "Media on %q · %s: %s", firstNonEmpty(clean1(pg.Title), "(no title)"), pg.URL, strings.Join(parts, ", "))
	var left []string
	if d.Pixels > 0 {
		left = append(left, mediaCount(d.Pixels, "tracking pixel"))
	}
	if d.Inline > 0 {
		left = append(left, mediaCount(d.Inline, "inline data: picture"))
	}
	if d.Ads > 0 {
		left = append(left, mediaCount(d.Ads, "ad"))
	}
	if d.Over > 0 {
		left = append(left, fmt.Sprintf("%d more past the limit", d.Over))
	}
	if len(left) > 0 {
		b.WriteString(" (left out: " + strings.Join(left, ", ") + ")")
	}
	for _, it := range items {
		fmt.Fprintf(&b, "\n[%d] %s %s", it.N, it.Kind, it.URL)
		if it.W > 0 && it.H > 0 {
			fmt.Fprintf(&b, " %d×%d", it.W, it.H)
		} else if it.W > 0 {
			fmt.Fprintf(&b, " %dw", it.W)
		}
		if it.Type != "" {
			b.WriteString(" " + it.Type)
		}
		if it.Alt != "" {
			fmt.Fprintf(&b, " alt=%q", it.Alt)
		}
		if it.Poster != "" {
			b.WriteString(" poster=" + it.Poster)
		}
		if f := strings.Join(it.From, ", "); f != "img" && f != "" {
			b.WriteString(" (" + f + ")")
		}
	}
	return b.String()
}

func mediaCount(n int, w string) string {
	if n == 1 {
		return "1 " + w
	}
	return fmt.Sprintf("%d %ss", n, w)
}

// webMedia keeps the last list, so save numbers name what the model was shown.
var webMedia struct {
	sync.Mutex
	items []mediaItem
}

// browserMedia runs the "media" action: run evaluates the page script (cdpConn.eval or the native webview).
func browserMedia(ctx context.Context, started time.Time, args map[string]any, run pageEval) string {
	var pg mediaRawPage
	if err := run(ctx, fmt.Sprintf(webMediaJS, webMediaBgScan), &pg); err != nil {
		return "Error: the page's media couldn't be read: " + err.Error()
	}
	kind := strings.ToLower(strings.TrimSpace(fmt.Sprint(firstNonNil(args["kind"]))))
	limit := 0
	switch v := args["limit"].(type) {
	case int:
		limit = v
	default:
		limit, _ = anyInt(v)
	}
	items, d := mediaClean(pg, kind, limit)
	webMedia.Lock()
	webMedia.items = items
	webMedia.Unlock()
	return fmt.Sprintf("OK (%.1fs) · %s", time.Since(started).Seconds(), mediaText(pg, items, d))
}

// ---------------- the pure chat's tool ----------------

func pureBMediaTool() llm.Tool {
	return pureTool(pureBMediaName, "List the pictures, video and audio on the browser's page: absolute addresses, the best srcset size, alt text and sizes, og:image and the like; tracking pixels, ads and data: pictures left out. Numbers in save download those items into this chat's files.",
		map[string]any{"kind": map[string]any{"type": "string", "enum": []string{"all", "image", "video", "audio"}, "description": "Only this kind (default all)"},
			"limit": num("Most items listed (default 40, at most 100)"),
			"save":  map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "Item numbers from this list to download"}})
}

// pureBMediaTools is browser_media when it is on (sent after the browser tools, pure_tools.go).
func pureBMediaTools() []llm.Tool {
	if !pureBMediaOn {
		return nil
	}
	return []llm.Tool{pureBMediaTool()}
}

// mediaSaveHook replaces the download in tests (nil = HTTP).
var mediaSaveHook func(ctx context.Context, u, dir string) (string, error)

// pureMediaRun lists the page's media, then saves the items save names.
func (a *App) pureMediaRun(ctx context.Context, s *session, m map[string]any) string {
	var save []int
	if raw, ok := m["save"].([]any); ok {
		for _, v := range raw {
			if n := browserRefOf(v); n > 0 {
				save = append(save, n)
			}
		}
	}
	args := map[string]any{"action": "media"}
	for _, k := range []string{"kind", "limit"} {
		if v, ok := m[k]; ok {
			args[k] = v
		}
	}
	if err := hostBrowser.waitTurn(ctx); err != nil {
		return "Not read: the turn was stopped."
	}
	out := pureBrowserFacts(a.pureBrowserDo(ctx, args))
	if strings.HasPrefix(out, "Error: ") {
		return "Not read: " + strings.TrimPrefix(out, "Error: ")
	}
	out = a.pureBrowserShown(ctx, out)
	if len(save) == 0 || !strings.Contains(out, "Media on ") {
		return out
	}
	if a.workMode() == "plan" {
		return out + "\nNot saved: Plan mode."
	}
	webMedia.Lock()
	items := append([]mediaItem(nil), webMedia.items...)
	webMedia.Unlock()
	dir := mediaDir(s)
	var lines []string
	if len(save) > webMediaSaveMost {
		lines = append(lines, fmt.Sprintf("Only the first %d of %d were saved.", webMediaSaveMost, len(save)))
		save = save[:webMediaSaveMost]
	}
	for _, n := range save {
		if n > len(items) {
			lines = append(lines, fmt.Sprintf("Not saved [%d]: there is no item %d in the list.", n, n))
			continue
		}
		it := items[n-1]
		p, err := a.mediaSave(ctx, it.URL, dir)
		if err != nil {
			lines = append(lines, fmt.Sprintf("Not saved [%d]: %v", n, err))
			continue
		}
		lines = append(lines, fmt.Sprintf("Saved [%d] to %s", n, p))
	}
	return out + "\n" + strings.Join(lines, "\n")
}

// mediaDir is where this chat's saved media go (Argus's attachment folder, one folder per chat).
func mediaDir(s *session) string {
	id := "chat"
	if s != nil && s.id != "" {
		id = safeName(s.id)
	}
	return filepath.Join(attachDir("browser-media"), id)
}

// mediaSave downloads u into dir and returns the file's path. Only the public web: a host on this computer or its
// network is refused, redirects included; only an image, video or audio body, at most maxReplyFile bytes.
func (a *App) mediaSave(ctx context.Context, u, dir string) (string, error) {
	if mediaSaveHook != nil {
		return mediaSaveHook(ctx, u, dir)
	}
	pu, err := url.Parse(u)
	if err != nil || (pu.Scheme != "http" && pu.Scheme != "https") {
		return "", fmt.Errorf("%s isn't a web address", u)
	}
	if pureIsPrivate(ctx, pu.Hostname()) {
		return "", fmt.Errorf("%s is on this computer or its network", pu.Host)
	}
	cl := &http.Client{Timeout: 90 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 5 {
			return fmt.Errorf("too many redirects")
		}
		if pureIsPrivate(ctx, r.URL.Hostname()) {
			return fmt.Errorf("it redirects to %s, on this computer or its network", r.URL.Host)
		}
		return nil
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36")
	resp, err := cl.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return "", fmt.Errorf("the site answered %s", resp.Status)
	}
	ct, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if !strings.HasPrefix(ct, "image/") && !strings.HasPrefix(ct, "video/") && !strings.HasPrefix(ct, "audio/") {
		return "", fmt.Errorf("it is %s, not a picture, video or audio file", firstNonEmpty(ct, "of no stated type"))
	}
	if resp.ContentLength > maxReplyFile {
		return "", fmt.Errorf("it is %s, over the %s limit", humanSize(resp.ContentLength), humanSize(maxReplyFile))
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	p := mediaFileName(dir, pu, ct)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	n, err := io.Copy(f, io.LimitReader(resp.Body, maxReplyFile+1))
	f.Close()
	if err == nil && n > maxReplyFile {
		err = fmt.Errorf("it is over the %s limit", humanSize(maxReplyFile))
	}
	if err != nil {
		_ = os.Remove(p)
		return "", err
	}
	return p, nil
}

// mediaFileName is a new file name in dir from the address's last part (safe characters only) and the body's type.
func mediaFileName(dir string, u *url.URL, ct string) string {
	base := path.Base(u.Path)
	ext := strings.ToLower(path.Ext(base))
	name := safeName(strings.TrimSuffix(base, path.Ext(base)))
	if exts, _ := mime.ExtensionsByType(ct); len(exts) > 0 && !containsStr(exts, ext) {
		ext = exts[0]
		if ct == "image/jpeg" {
			ext = ".jpg"
		}
	}
	if len(ext) > 6 || strings.ContainsAny(ext, `/\`) {
		ext = ""
	}
	p := filepath.Join(dir, name+ext)
	for i := 2; ; i++ {
		if _, err := os.Lstat(p); os.IsNotExist(err) {
			return p
		}
		p = filepath.Join(dir, fmt.Sprintf("%s-%d%s", name, i, ext))
	}
}
