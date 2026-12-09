package main

import (
	"bytes"
	"crypto/sha1"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/studio"
)

//go:embed picker.js
var pickerJS []byte

//go:embed reveal.js
var revealJS []byte

// Design state for the current project folder: what to preview and the saved versions.
type DesignTarget struct {
	Kind string `json:"kind"` // "file" or "url"
	Path string `json:"path"` // file: path relative to the folder
	URL  string `json:"url"`  // url: a local dev server
}

type Version struct {
	N       int               `json:"n"`
	Summary string            `json:"summary"`
	When    string            `json:"when"`
	Target  DesignTarget      `json:"target"`
	Files   map[string]string `json:"files,omitempty"`  // rel path -> content, every tracked design file at that moment
	Parent  int               `json:"parent,omitempty"` // the version it was made from (the timeline branches on restore)
	Kind    string            `json:"kind,omitempty"`   // chat | edit | restore | fix | mix
	Card    *studio.Card      `json:"card,omitempty"`   // the critic's score card
}

type DesignState struct {
	Target   DesignTarget `json:"target"`
	Versions []Version    `json:"versions"`
	Tracked  []string     `json:"tracked"`
	Head     int          `json:"head,omitempty"` // the version the live files are (new versions branch from it)
	Mode     string       `json:"mode,omitempty"` // the studio mode last used here: page | 3d | motion | audio (design_studio.go)

	Brand    studio.Brand `json:"brand"`              // the project's brand kit (studio_app.go)
	SiteID   string       `json:"site_id,omitempty"`  // shared-comments id for shipped pages
	Comments []Comment    `json:"comments,omitempty"` // pinned comments from the phone preview
	Shipped  []Shipped    `json:"shipped,omitempty"`  // where it was published
}

// Comment is a pin left on the preview (phone tap-to-comment or a shared page).
type Comment struct {
	ID       string  `json:"id"`
	Sel      string  `json:"sel"`
	Text     string  `json:"text"`
	X        float64 `json:"x"` // where on the page, 0..1 of its width
	Y        float64 `json:"y"` // px from the top of the page
	Path     string  `json:"path,omitempty"`
	Who      string  `json:"who,omitempty"`
	When     string  `json:"when"`
	Resolved bool    `json:"resolved,omitempty"`
	From     string  `json:"from,omitempty"` // phone | share
}

// Shipped is one publish.
type Shipped struct {
	Provider string `json:"provider"`
	URL      string `json:"url"`
	When     string `json:"when"`
	Version  int    `json:"version,omitempty"`
}

type preview struct {
	mu     sync.Mutex
	port   int
	folder string
	key    string // where the state lives (designDir); "" = the folder (pre-0.26 previews)
	design string // the library design on screen (design_library.go); "" = a plain folder preview
	state  DesignState

	live    map[chan string]bool // hot-reload listeners (/__argus/live)
	lan     net.Listener         // the phone preview server, when on
	lanPort int
	token   string                                         // the phone preview's secret
	dirPath func(handle string) string                     // a Directions branch's folder (studio_app.go)
	onNote  func(c Comment)                                // a new comment arrived
	libDir  func(id string) (folder, page string, ok bool) // a library design's files, for its thumbnail
}

var designExt = regexp.MustCompile(`(?i)\.(html?|css|scss|svg|jsx|tsx|vue|svelte)$`)
var localURL = regexp.MustCompile(`https?://(?:localhost|127\.0\.0\.1|0\.0\.0\.0):(\d{2,5})[^\s"'\]]*`)

// designDir is where one design's state lives. key is a folder (a plain folder preview,
// and every design made before 0.26) or "design:<id>" for a library design.
func designDir(key string) string {
	h := sha1.Sum([]byte(key))
	d := filepath.Join(config.Dir(), "desktop", "design", hex.EncodeToString(h[:6]))
	_ = os.MkdirAll(d, 0o700)
	return d
}

// load previews a folder on its own (no library design).
func (p *preview) load(folder string) { p.loadKey(folder, folder, "") }

// loadKey previews folder with the state saved under key, for library design id ("" = none).
func (p *preview) loadKey(folder, key, id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.folder, p.key, p.design = folder, key, id
	p.state = DesignState{}
	b, _ := os.ReadFile(filepath.Join(designDir(p.stateKey()), "state.json"))
	_ = json.Unmarshal(b, &p.state)
}

func (p *preview) stateKey() string {
	if p.key != "" {
		return p.key
	}
	return p.folder
}

func (p *preview) saveLocked() {
	b, _ := json.Marshal(p.state)
	_ = os.WriteFile(filepath.Join(designDir(p.stateKey()), "state.json"), b, 0o600)
}

// start runs the preview server on a free local port.
func (p *preview) start() {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return
	}
	p.port = ln.Addr().(*net.TCPAddr).Port
	srv := &http.Server{Handler: loopbackOnly(http.HandlerFunc(p.serve)), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	go srv.Serve(ln)
}

// loopbackOnly refuses a request whose Host isn't this machine (audit 2026-12-09). The preview serves project files
// on 127.0.0.1 with no key, so without this a web page could DNS-rebind its own name to 127.0.0.1:<port> and read
// them, or post comments.
func loopbackOnly(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if hh, _, err := net.SplitHostPort(host); err == nil {
			host = hh
		}
		switch strings.Trim(strings.ToLower(host), "[]") {
		case "localhost", "127.0.0.1", "::1":
			h.ServeHTTP(w, r)
		default:
			http.Error(w, "forbidden", http.StatusForbidden)
		}
	})
}

func (p *preview) base() string { return "http://localhost:" + strconv.Itoa(p.port) }

// versionFor reads ?__v=N from the page itself or, for its assets, from the Referer.
func versionFor(r *http.Request) int {
	if v := r.URL.Query().Get("__v"); v != "" {
		n, _ := strconv.Atoi(v)
		return n
	}
	if ref, err := url.Parse(r.Referer()); err == nil {
		n, _ := strconv.Atoi(ref.Query().Get("__v"))
		return n
	}
	return 0
}

func (p *preview) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Path == "/__argus/picker.js" {
		w.Header().Set("Content-Type", "text/javascript")
		w.Write(pickerJS)
		return
	}
	if r.URL.Path == "/__argus/reveal.js" {
		w.Header().Set("Content-Type", "text/javascript")
		w.Write(revealJS)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/__design/") {
		p.serveThumb(w, r)
		return
	}
	if p.special(w, r) {
		return
	}
	p.mu.Lock()
	st := p.state
	folder := p.folder
	p.mu.Unlock()
	// 0.26.3 retest (the owner): a library design is previewed at /__d/<id>/<page>, so the frame
	// always shows that design's own folder and versions. The bare /<page> URL followed
	// whatever folder the preview had last (the main chat's home folder once it was opened
	// again), and Design said "not found" while the page sat in its design folder.
	if strings.HasPrefix(r.URL.Path, "/__d/") {
		rest := strings.TrimPrefix(r.URL.Path, "/__d/")
		id, sub, _ := strings.Cut(rest, "/")
		f, dst, ok := p.designFiles(id)
		if !ok {
			http.Error(w, "that design is gone", 404)
			return
		}
		folder, st = f, dst
		r2 := r.Clone(r.Context())
		r2.URL.Path = "/" + sub
		r = r2
	}
	// A Directions branch: /__dir/<handle>/<path> serves from that specialist's copy.
	if strings.HasPrefix(r.URL.Path, "/__dir/") && p.dirPath != nil {
		rest := strings.TrimPrefix(r.URL.Path, "/__dir/")
		h, sub, _ := strings.Cut(rest, "/")
		if d := p.dirPath(h); d != "" {
			folder = d
			r2 := r.Clone(r.Context())
			r2.URL.Path = "/" + sub
			r = r2
			st.Versions = nil
			st.Target = DesignTarget{Kind: "file", Path: st.Target.Path}
		} else {
			http.Error(w, "that direction is gone", 404)
			return
		}
	}

	if st.Target.Kind == "url" && st.Target.URL != "" {
		p.proxy(w, r, st.Target.URL)
		return
	}
	rel := strings.TrimPrefix(filepath.Clean("/"+r.URL.Path), "/")
	if rel == "" || rel == "." {
		rel = st.Target.Path
	}
	var data []byte
	if n := versionFor(r); n > 0 {
		for _, v := range st.Versions {
			if v.N == n {
				if c, ok := v.Files[filepath.ToSlash(rel)]; ok {
					data = []byte(c)
				}
			}
		}
	}
	if data == nil {
		full := filepath.Join(folder, filepath.FromSlash(rel))
		if full != folder && !strings.HasPrefix(full, folder+string(filepath.Separator)) {
			http.Error(w, "outside the project", 403)
			return
		}
		if st, err := os.Stat(full); err == nil && st.IsDir() {
			full = filepath.Join(full, "index.html")
		}
		b, err := os.ReadFile(full)
		if err != nil {
			notFoundPage(w, r, full)
			return
		}
		data = b
		rel = full
	}
	ct := mime.TypeByExtension(filepath.Ext(rel))
	if ct == "" {
		ct = http.DetectContentType(data)
	}
	w.Header().Set("Content-Type", ct)
	if strings.HasPrefix(ct, "text/html") {
		data = inject(data)
	} else if strings.HasPrefix(ct, "image/svg") && r.URL.Query().Get("wrap") == "1" {
		// An SVG opened as the page: wrap it so it can be selected and edited too.
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		data = inject([]byte("<!doctype html><html><body style=\"margin:0;display:grid;place-items:center;min-height:100vh\">" + string(data) + "</body></html>"))
	}
	w.Write(data)
}

// designFiles is where library design id's preview reads from: its folder, and its design
// state (the live one when it is on screen, else the one saved for it).
func (p *preview) designFiles(id string) (string, DesignState, bool) {
	if id == "" {
		return "", DesignState{}, false
	}
	// The folder always comes from the library entry (what Designs lists and the header shows),
	// never from the preview's current folder, which follows the chat.
	e, ok := libGet(id)
	if !ok || e.Folder == "" {
		return "", DesignState{}, false
	}
	p.mu.Lock()
	live := p.design == id
	st := p.state
	p.mu.Unlock()
	if !live {
		st = readState(e.key())
	}
	if st.Target.Kind != "file" || st.Target.Path == "" {
		if t := e.target(); t.Kind == "file" {
			st.Target = t
		}
	}
	return e.Folder, st, true
}

// designPagePath strips the /__d/<id> prefix a library design's preview is served under,
// so comments and render reports name the page itself (/index.html).
func designPagePath(p string) string {
	if strings.HasPrefix(p, "/__d/") {
		if _, sub, ok := strings.Cut(strings.TrimPrefix(p, "/__d/"), "/"); ok {
			return "/" + sub
		}
		return "/"
	}
	return p
}

// serveThumb serves any library design's live files at /__design/<id>/<path>, read-only and
// without the picker, so the Designs list can show every design as a small live page.
func (p *preview) serveThumb(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/__design/")
	id, sub, _ := strings.Cut(rest, "/")
	if p.libDir == nil {
		http.Error(w, "not found", 404)
		return
	}
	folder, page, ok := p.libDir(id)
	if !ok {
		http.Error(w, "that design is gone", 404)
		return
	}
	rel := strings.TrimPrefix(filepath.Clean("/"+sub), "/")
	if rel == "" || rel == "." {
		rel = page
	}
	full := filepath.Join(folder, filepath.FromSlash(rel))
	if full != folder && !strings.HasPrefix(full, folder+string(filepath.Separator)) {
		http.Error(w, "outside the design", 403)
		return
	}
	if st, err := os.Stat(full); err == nil && st.IsDir() {
		full = filepath.Join(full, "index.html")
	}
	b, err := os.ReadFile(full)
	if err != nil {
		http.Error(w, "not found", 404)
		return
	}
	ct := mime.TypeByExtension(filepath.Ext(full))
	if ct == "" {
		ct = http.DetectContentType(b)
	}
	w.Header().Set("Content-Type", ct)
	if strings.HasPrefix(ct, "text/html") {
		b = injectTag(b, revealTag) // content hidden until scrolled into view still shows in the thumbnail
	}
	w.Write(b)
}

// notFoundPage says which file the preview looked for. A page gets a readable note (the
// canvas showed a bare "not found" with no clue where it had looked); an asset gets a plain 404.
func notFoundPage(w http.ResponseWriter, r *http.Request, full string) {
	if !isPage(full) && !strings.HasSuffix(full, string(filepath.Separator)+"index.html") {
		http.Error(w, "not found", 404)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(404)
	io.WriteString(w, `<!doctype html><html><body style="font:14px/1.5 system-ui,sans-serif;padding:32px;color:#555"><b>This page isn't there.</b><br>Design looked for <code>`+htmlEsc(shortPath(full))+`</code>.<br>If it was moved or renamed, open it again from Designs or the Preview picker.</body></html>`)
}

func htmlEsc(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

const revealTag = `<script src="/__argus/reveal.js"></script>`

// inject adds Argus's preview scripts to a page: the reveal safety net (reveal.js) and the
// picker.
func inject(html []byte) []byte {
	return injectTag(html, revealTag+`<script src="/__argus/picker.js"></script>`)
}

func injectTag(html []byte, t string) []byte {
	tag := []byte(t)
	if i := bytes.LastIndex(bytes.ToLower(html), []byte("</body>")); i >= 0 {
		return append(append(append([]byte{}, html[:i]...), tag...), html[i:]...)
	}
	return append(html, tag...)
}

func (p *preview) proxy(w http.ResponseWriter, r *http.Request, target string) {
	u, err := url.Parse(target)
	if err != nil {
		http.Error(w, "bad url", 500)
		return
	}
	rp := httputil.NewSingleHostReverseProxy(&url.URL{Scheme: u.Scheme, Host: u.Host})
	orig := rp.Director
	rp.Director = func(req *http.Request) {
		orig(req)
		req.Host = u.Host
		req.Header.Del("Accept-Encoding")
		if req.URL.Path == "/" && u.Path != "" && u.Path != "/" {
			req.URL.Path = u.Path
		}
	}
	rp.ModifyResponse = func(resp *http.Response) error {
		if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") {
			return nil
		}
		b, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return err
		}
		b = inject(b)
		resp.Body = io.NopCloser(bytes.NewReader(b))
		resp.ContentLength = int64(len(b))
		resp.Header.Set("Content-Length", strconv.Itoa(len(b)))
		resp.Header.Del("Content-Security-Policy")
		return nil
	}
	rp.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(502)
		w.Write([]byte(`<body style="font:14px system-ui;padding:40px;color:#555">The dev server at ` + target + ` isn't answering yet. It may still be starting.</body>`))
	}
	rp.ServeHTTP(w, r)
}

// threeD reports whether the previewed page is a 3D mockup (a Three.js page built from a
// argus-parts block, see the three-d-design skill). Those open in Design on their own
// unless the user chose Never, since picking and editing parts is the point of them.
func (p *preview) threeD(st DesignState) bool {
	if st.Target.Kind != "file" || st.Target.Path == "" {
		return false
	}
	p.mu.Lock()
	full := filepath.Join(p.folder, filepath.FromSlash(st.Target.Path))
	p.mu.Unlock()
	b, err := os.ReadFile(full)
	return err == nil && len(b) < 4<<20 && studio.HasParts(string(b))
}

// noteTurn records a version when the turn changed design files or found a dev server.
func (p *preview) noteTurn(changed []string, urls []string, summary string) (bool, DesignState) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(changed) == 0 && len(urls) == 0 {
		return false, p.state
	}
	if len(urls) > 0 {
		p.state.Target = DesignTarget{Kind: "url", URL: urls[len(urls)-1]}
	}
	for _, c := range changed {
		if !containsStr(p.state.Tracked, c) {
			p.state.Tracked = append(p.state.Tracked, c)
		}
		low := strings.ToLower(c)
		if p.state.Target.Kind != "url" && (strings.HasSuffix(low, ".html") || strings.HasSuffix(low, ".htm") || (strings.HasSuffix(low, ".svg") && !strings.HasSuffix(strings.ToLower(p.state.Target.Path), ".html"))) {
			p.state.Target = DesignTarget{Kind: "file", Path: c}
		}
	}
	if p.state.Target.Kind == "" {
		// Only CSS changed with no page yet: preview the folder's index.html if there is one.
		if _, err := os.Stat(filepath.Join(p.folder, "index.html")); err == nil {
			p.state.Target = DesignTarget{Kind: "file", Path: "index.html"}
		}
	}
	kind := "chat"
	switch {
	case strings.HasPrefix(summary, "[Critic fix]"):
		kind, summary = "fix", "Critic fix: "+strings.TrimSpace(strings.TrimPrefix(summary, "[Critic fix]"))
	case strings.HasPrefix(summary, "[Directions mix]"):
		kind, summary = "mix", "Mixed directions: "+strings.TrimSpace(strings.TrimPrefix(summary, "[Directions mix]"))
	}
	p.recordLocked(summary, kind)
	return true, p.state
}

// recordLocked saves the tracked files as a new version on top of Head.
func (p *preview) recordLocked(summary, kind string) Version {
	files := map[string]string{}
	for _, t := range p.state.Tracked {
		if b, err := os.ReadFile(filepath.Join(p.folder, filepath.FromSlash(t))); err == nil && len(b) < 2<<20 {
			files[t] = string(b)
		}
	}
	n := 1
	if len(p.state.Versions) > 0 {
		n = p.state.Versions[len(p.state.Versions)-1].N + 1
	}
	summary = strings.TrimSpace(summary)
	if len(summary) > 90 {
		summary = summary[:90] + "…"
	}
	parent := p.state.Head
	if parent == 0 && len(p.state.Versions) > 0 {
		parent = p.state.Versions[len(p.state.Versions)-1].N
	}
	v := Version{N: n, Summary: summary, When: time.Now().Format("15:04"), Target: p.state.Target, Files: files, Parent: parent, Kind: kind}
	if kind == "fix" {
		if pv := p.versionLocked(parent); pv != nil && pv.Card != nil {
			pv.Card.Fixed = true
			v.Card = &studio.Card{FixOf: parent}
		}
	}
	p.state.Versions = append(p.state.Versions, v)
	if len(p.state.Versions) > 60 {
		p.state.Versions = p.state.Versions[len(p.state.Versions)-60:]
	}
	p.state.Head = n
	learnTaste(p.state.Versions)
	p.saveLocked()
	go p.broadcast("reload")
	return v
}

func (p *preview) versionLocked(n int) *Version {
	for i := range p.state.Versions {
		if p.state.Versions[i].N == n {
			return &p.state.Versions[i]
		}
	}
	return nil
}

func containsStr(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// ---------- bound API ----------

type DesignView struct {
	Base     string         `json:"base"`
	Target   DesignTarget   `json:"target"`
	Versions []Version      `json:"versions"`           // without file bodies
	Files    []string       `json:"files"`              // previewable files in the design's folder
	Tracked  []string       `json:"tracked"`            // files this design's chats changed (the Current tab)
	Head     int            `json:"head"`               // the version the live files are
	Artboard *studio.Format `json:"artboard,omitempty"` // the previewed file's fixed frame (v0.9)
	Scratch  bool           `json:"scratch,omitempty"`  // the folder is a scratch design
	Mode     string         `json:"mode"`               // the studio mode (design_studio.go)
	Current  *DesignItem    `json:"current,omitempty"`  // the library design on screen (0.26, design_library.go)
	Folder   string         `json:"folder,omitempty"`   // the folder being previewed
}

func (a *App) Design() DesignView {
	a.pv.mu.Lock()
	st := a.pv.state
	folder, id := a.pv.folder, a.pv.design
	a.pv.mu.Unlock()
	v := DesignView{Base: a.pv.base(), Target: st.Target, Tracked: st.Tracked, Head: st.Head, Mode: normStudioMode(st.Mode), Folder: folder}
	for _, x := range st.Versions {
		x.Files = nil
		v.Versions = append(v.Versions, x)
	}
	var e DesignEntry
	var inLib bool
	if id != "" {
		e, inLib = libGet(id)
	}
	if inLib && folder == homeDir() {
		// A loose file in the home folder: list the design's own pages, not the whole home folder.
		for _, f := range append(append([]string(nil), e.Files...), st.Tracked...) {
			if isPage(f) && !containsStr(v.Files, f) {
				v.Files = append(v.Files, f)
			}
		}
	} else {
		for _, f := range walkFiles(folder, 5000) {
			if isPage(f.rel) {
				v.Files = append(v.Files, f.rel)
			}
		}
		// The page on screen and the ones this design changed always count, even past the walk's limit.
		for _, f := range st.Tracked {
			if isPage(f) && !containsStr(v.Files, f) {
				v.Files = append(v.Files, f)
			}
		}
	}
	if st.Target.Kind == "file" && st.Target.Path != "" && !containsStr(v.Files, st.Target.Path) {
		v.Files = append([]string{st.Target.Path}, v.Files...)
	}
	// Never leave the picker blank: with no target yet, preview index.html (or the first page).
	if v.Target.Kind == "" && len(v.Files) > 0 {
		pick := v.Files[0]
		for _, f := range v.Files {
			if strings.EqualFold(filepath.Base(f), "index.html") {
				pick = f
				break
			}
		}
		a.pv.mu.Lock()
		if a.pv.state.Target.Kind == "" {
			a.pv.state.Target = DesignTarget{Kind: "file", Path: pick}
			a.pv.saveLocked()
		}
		v.Target = a.pv.state.Target
		a.pv.mu.Unlock()
	}
	if f, ok := a.artboard(); ok {
		v.Artboard = &f
	}
	if _, ok := designRootOf(folder); ok {
		v.Scratch = true
	}
	if inLib {
		it := a.designItem(e)
		v.Current = &it
	}
	return v
}

func isPage(rel string) bool {
	l := strings.ToLower(rel)
	return strings.HasSuffix(l, ".html") || strings.HasSuffix(l, ".htm") || strings.HasSuffix(l, ".svg")
}

// SetDesignTarget picks what to preview: a project file or a local URL.
func (a *App) SetDesignTarget(kind, value string) DesignView {
	a.pv.mu.Lock()
	if kind == "url" {
		if !strings.HasPrefix(value, "http") {
			value = "http://" + value
		}
		a.pv.state.Target = DesignTarget{Kind: "url", URL: value}
	} else {
		a.pv.state.Target = DesignTarget{Kind: "file", Path: value}
	}
	a.pv.saveLocked()
	id, t := a.pv.design, a.pv.state.Target
	a.pv.mu.Unlock()
	if id != "" {
		libUpdate(id, func(e *DesignEntry) { e.setTarget(t) })
	}
	return a.Design()
}

// RestoreVersion writes a version's files back into the project.
func (a *App) RestoreVersion(n int) string {
	a.pv.mu.Lock()
	defer a.pv.mu.Unlock()
	for _, v := range a.pv.state.Versions {
		if v.N == n {
			if cur := a.pv.versionLocked(a.pv.state.Head); cur != nil && cur.N != n {
				tasteUndo(joinFiles(cur.Files), joinFiles(v.Files))
			}
			for rel, c := range v.Files {
				full := filepath.Join(a.pv.folder, filepath.FromSlash(rel))
				_ = os.MkdirAll(filepath.Dir(full), 0o755)
				if err := os.WriteFile(full, []byte(c), 0o644); err != nil {
					return "Couldn't restore " + rel + ": " + err.Error()
				}
			}
			a.pv.state.Target = v.Target
			a.pv.state.Head = n
			a.pv.saveLocked()
			if id := a.pv.design; id != "" {
				t := v.Target
				go libUpdate(id, func(e *DesignEntry) { e.setTarget(t) })
			}
			go a.pv.broadcast("reload")
			return "ok"
		}
	}
	return "That version is gone."
}

func (a *App) ClearVersions() {
	a.pv.mu.Lock()
	a.pv.state.Versions = nil
	a.pv.saveLocked()
	a.pv.mu.Unlock()
}

// OpenPreview pops the preview out to the system browser.
func (a *App) OpenPreview(version int) {
	u := a.pv.base() + "/"
	if a.pv.state.Target.Kind == "file" {
		u += a.pv.state.Target.Path
	}
	if version > 0 {
		u += "?__v=" + strconv.Itoa(version)
	}
	a.OpenURL(u)
}
