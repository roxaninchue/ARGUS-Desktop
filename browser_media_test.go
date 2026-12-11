package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A page's media as webMediaJS reports it: relative, srcset, lazy, data:, pixels, an ad, the same picture twice,
// og:image, video with sources and a poster, a CSS background.
var mediaFixture = mediaRawPage{URL: "https://shop.example.com/p/42?x=1", Base: "https://shop.example.com/p/42?x=1", Title: "Red shoes",
	Items: []mediaRaw{
		{Kind: "image", From: "img", Src: "/img/shoe-400.jpg", Srcset: "/img/shoe-400.jpg 400w, /img/shoe-1200.jpg 1200w, /img/shoe-800.jpg 800w", Alt: "Red shoe, side", W: 400, H: 300},
		{Kind: "image", From: "img", Src: "data:image/gif;base64,R0lGOD", Lazy: "gallery/2.jpg", Alt: "Red shoe, top"},
		{Kind: "image", From: "img", Src: "data:image/png;base64,iVBOR", Alt: "inline"},
		{Kind: "image", From: "img", Src: "https://shop.example.com/t.gif", W: 1, H: 1},
		{Kind: "image", From: "img", Src: "https://www.facebook.com/tr?id=1&ev=PageView", W: 0, H: 0},
		{Kind: "image", From: "img", Src: "https://tpc.googlesyndication.com/simgad/123.jpg", W: 300, H: 250},
		{Kind: "image", From: "img", Src: "https://cdn.example.net/banner.jpg", W: 728, H: 90, Ad: true},
		{Kind: "image", From: "img", Src: "../p/42/../../img/shoe-1200.jpg#zoom", Alt: "", W: 1200, H: 900},
		{Kind: "image", From: "og:image", Src: "https://shop.example.com/img/og.jpg"},
		{Kind: "image", From: "twitter:image", Src: "//shop.example.com/img/og.jpg"},
		{Kind: "video", From: "video", Src: "", Poster: "/v/poster.jpg", W: 1280, H: 720},
		{Kind: "video", From: "source", Src: "/v/clip.mp4", Type: "video/mp4"},
		{Kind: "video", From: "source", Src: "blob:https://shop.example.com/abc"},
		{Kind: "audio", From: "audio", Src: "sounds/click.mp3"},
		{Kind: "image", From: "background", Src: "/img/hero.webp", DW: 1024, DH: 400},
		{Kind: "image", From: "picture", Srcset: "/img/a.avif 1x, /img/a@2x.avif 2x", Type: "image/avif"},
	}}

func TestMediaClean(t *testing.T) {
	items, d := mediaClean(mediaFixture, "", 0)
	var got []string
	for _, it := range items {
		got = append(got, it.Kind+" "+it.URL)
	}
	want := []string{
		"image https://shop.example.com/img/og.jpg",
		"image https://shop.example.com/img/shoe-1200.jpg",
		"image https://shop.example.com/p/gallery/2.jpg",
		"video https://shop.example.com/v/clip.mp4",
		"audio https://shop.example.com/p/sounds/click.mp3",
		"image https://shop.example.com/img/hero.webp",
		"image https://shop.example.com/img/a@2x.avif",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if d.Pixels != 2 || d.Ads != 2 || d.Inline != 2 || d.Same != 2 {
		t.Fatalf("dropped %+v", d)
	}
	shoe := items[1]
	if shoe.W != 1200 || shoe.H != 300 || shoe.Alt != "Red shoe, side" || strings.Join(shoe.From, ",") != "img" {
		t.Fatalf("srcset best merged with the same picture found again: %+v", shoe)
	}
	if og := items[0]; strings.Join(og.From, ",") != "og:image,twitter:image" || og.N != 1 {
		t.Fatalf("og:image and twitter:image are one item: %+v", og)
	}
	if items[6].Type != "image/avif" || items[2].Alt != "Red shoe, top" {
		t.Fatalf("type and lazy alt: %+v %+v", items[6], items[2])
	}
	if hero := items[5]; hero.W != 1024 || hero.H != 400 {
		t.Fatalf("background size from its box: %+v", hero)
	}
	// Only one kind, and the cap.
	if v, _ := mediaClean(mediaFixture, "video", 0); len(v) != 1 || v[0].Kind != "video" {
		t.Fatalf("videos: %+v", v)
	}
	cut, d := mediaClean(mediaFixture, "image", 2)
	if len(cut) != 2 || d.Over != 3 || cut[1].N != 2 {
		t.Fatalf("cap: %d %+v", len(cut), d)
	}
	if many, _ := mediaClean(mediaFixture, "", 1000); len(many) != 7 {
		t.Fatal("a big limit is capped, not an error")
	}
	text := mediaText(mediaFixture, items, d)
	for _, w := range []string{`Media on "Red shoes" · https://shop.example.com/p/42?x=1: 5 images, 1 video, 1 audio`, "[2] image https://shop.example.com/img/shoe-1200.jpg 1200×300 alt=\"Red shoe, side\"",
		"(og:image, twitter:image)", "[4] video https://shop.example.com/v/clip.mp4 video/mp4", "left out: "} {
		if !strings.Contains(text, w) {
			t.Fatalf("text lacks %q:\n%s", w, text)
		}
	}
}

func TestSrcsetAndAbs(t *testing.T) {
	cases := []struct {
		set, want string
		w         int
	}{
		{"a.jpg 1x, b.jpg 2x, c.jpg 1.5x", "b.jpg", 0},
		{"a.jpg 320w,b.jpg 1024w, c.jpg 640w", "b.jpg", 1024},
		{"https://cdn.example.com/w_400,h_300/a.jpg 400w, https://cdn.example.com/w_800,h_600/a.jpg 800w", "https://cdn.example.com/w_800,h_600/a.jpg", 800},
		{"only.jpg", "only.jpg", 0},
		{"", "", 0},
	}
	for _, c := range cases {
		if got, w := srcsetBest(c.set); got != c.want || w != c.w {
			t.Errorf("srcsetBest(%q) = %q %d, want %q %d", c.set, got, w, c.want, c.w)
		}
	}
	base, _ := url.Parse("https://a.example/dir/page.html")
	for raw, want := range map[string]string{"x.png": "https://a.example/dir/x.png", "/x.png": "https://a.example/x.png", "//b.example/y.png": "https://b.example/y.png",
		"data:image/png;base64,AA": "", "blob:https://a.example/1": "", "javascript:alert(1)": "", "file:///etc/passwd": "", "ftp://a.example/x": "", " ": ""} {
		if got := mediaAbs(base, raw); got != want {
			t.Errorf("mediaAbs(%q) = %q, want %q", raw, got, want)
		}
	}
}

// browser_media is sent with the browser tools, has a strict schema, gives no instructions, and routes.
func TestBrowserMediaTool(t *testing.T) {
	var found bool
	for _, tl := range pureSet() {
		if tl.Function.Name == pureBMediaName {
			found = true
			checkToolSchema(t, tl)
			b, _ := json.Marshal(tl)
			d := strings.ToLower(string(b))
			for _, x := range []string{"never", "must", "always", "should", "use this", "when to", "don't", "prefer"} {
				if strings.Contains(d, x) {
					t.Errorf("browser_media gives an instruction (%q)", x)
				}
			}
			if len(b) > 900 {
				t.Errorf("browser_media schema is %d bytes", len(b))
			}
		}
	}
	if !found || !isPureBrowser(pureBMediaName) {
		t.Fatal("browser_media isn't sent")
	}
	pureBMediaOn = false
	for _, tl := range pureSet() {
		if tl.Function.Name == pureBMediaName {
			t.Error("off still sends it")
		}
	}
	pureBMediaOn = true
	if pureBrowserResolve("getimages") != pureBMediaName || pureBrowserAction(`{"action":"images"}`) != pureBMediaName {
		t.Fatal("aliases")
	}
	if got := pureBrowserArgsFor(pureBMediaName, `{"type":"photos","max":5,"download":[1,"3"]}`); got != `{"kind":"image","limit":5,"save":[1,"3"]}` {
		t.Fatalf("args: %s", got)
	}
	line := pureToolsLine(pureTerm{Shell: "bash", OS: "Linux"}, pureShellName, pureBOpenName, pureBMediaName)
	if !strings.Contains(line, "browser_media, which lists the pictures, video and audio on the browser's page") {
		t.Fatalf("tools line: %s", line)
	}
	if browserActWords("media", nil) != "Listing the page's pictures" {
		t.Fatal("live words")
	}
}

// The action runs the page script, cleans its answer and keeps the list for save.
func TestBrowserMediaAction(t *testing.T) {
	ran := ""
	out := browserMedia(context.Background(), time.Now(), map[string]any{"kind": "image", "limit": float64(3)}, func(_ context.Context, js string, v any) error {
		ran = js
		b, _ := json.Marshal(mediaFixture)
		return json.Unmarshal(b, v)
	})
	if !strings.Contains(ran, "BG = 1500") || !strings.Contains(ran, "const isAd") {
		t.Fatal("not the media script")
	}
	if !strings.HasPrefix(out, "OK (") || !strings.Contains(out, ": 3 images (left out:") || strings.Contains(out, "video") {
		t.Fatalf("out %s", out)
	}
	webMedia.Lock()
	n := len(webMedia.items)
	webMedia.Unlock()
	if n != 3 {
		t.Fatalf("kept %d", n)
	}
	if e := browserMedia(context.Background(), time.Now(), nil, func(context.Context, string, any) error { return errors.New("gone") }); e != "Error: the page's media couldn't be read: gone" {
		t.Fatal(e)
	}
}

// Saving: numbers from the last list, the cap, Plan mode, a missing number.
func TestPureMediaSave(t *testing.T) {
	a, s, _ := pureBrowserApp(t, "auto")
	a.prefs.Composer.WorkMode = "build"
	pureBrowserHook = func(ctx context.Context, act string, args map[string]any) string {
		return browserMedia(ctx, time.Now(), args, func(_ context.Context, _ string, v any) error {
			b, _ := json.Marshal(mediaFixture)
			return json.Unmarshal(b, v)
		})
	}
	defer func() { mediaSaveHook = nil }()
	var got []string
	mediaSaveHook = func(_ context.Context, u, dir string) (string, error) {
		got = append(got, u)
		if strings.HasSuffix(u, ".mp4") {
			return "", fmt.Errorf("it is text/html, not a picture, video or audio file")
		}
		return filepath.Join(dir, filepath.Base(u)), nil
	}
	out := a.pureBrowserRun(context.Background(), s, webCall("1", pureBMediaName, map[string]any{"save": []any{2.0, 4.0, 99.0}}))
	if !strings.Contains(out, "Saved [2] to "+filepath.Join(mediaDir(s), "shoe-1200.jpg")) || !strings.Contains(out, "Not saved [4]: it is text/html") ||
		!strings.Contains(out, "Not saved [99]: there is no item 99") || len(got) != 2 {
		t.Fatalf("out %s\ngot %v", out, got)
	}
	a.prefs.Composer.WorkMode = "plan"
	got = nil
	out = a.pureBrowserRun(context.Background(), s, webCall("2", pureBMediaName, map[string]any{"save": []any{1.0}}))
	if !strings.HasSuffix(out, "Not saved: Plan mode.") || len(got) != 0 {
		t.Fatalf("plan: %s", out)
	}
}

// The download itself: a public picture is saved; a page, an oversize body and a host on this network are refused.
func TestMediaSaveHTTP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/a/photo":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("\x89PNG\r\n\x1a\nfake"))
		case "/page.jpg":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html>"))
		case "/big.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			w.Header().Set("Content-Length", fmt.Sprint(maxReplyFile+1))
		}
	}))
	defer srv.Close()
	old := pureHostHook
	defer func() { pureHostHook = old }()
	pureHostHook = func(string) bool { return false } // the test server stands in for a public site
	a := &App{}
	dir := t.TempDir()
	p, err := a.mediaSave(context.Background(), srv.URL+"/a/photo", dir)
	if err != nil || filepath.Base(p) != "photo.png" {
		t.Fatalf("saved %q %v", p, err)
	}
	if b, _ := os.ReadFile(p); !strings.HasPrefix(string(b), "\x89PNG") {
		t.Fatal("body")
	}
	if p2, err := a.mediaSave(context.Background(), srv.URL+"/a/photo", dir); err != nil || filepath.Base(p2) != "photo-2.png" {
		t.Fatalf("a second save gets its own name: %q %v", p2, err)
	}
	if _, err := a.mediaSave(context.Background(), srv.URL+"/page.jpg", dir); err == nil || !strings.Contains(err.Error(), "text/html") {
		t.Fatalf("a page: %v", err)
	}
	if _, err := a.mediaSave(context.Background(), srv.URL+"/big.mp4", dir); err == nil || !strings.Contains(err.Error(), "limit") {
		t.Fatalf("too big: %v", err)
	}
	pureHostHook = func(string) bool { return true }
	if _, err := a.mediaSave(context.Background(), srv.URL+"/a/photo", dir); err == nil || !strings.Contains(err.Error(), "on this computer or its network") {
		t.Fatalf("private: %v", err)
	}
	if _, err := a.mediaSave(context.Background(), "file:///etc/passwd", dir); err == nil {
		t.Fatal("a file address was fetched")
	}
}
