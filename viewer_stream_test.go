package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// Video and audio reach the page over the loopback server too, behind its token, with byte ranges.
func TestViewerStreamLoopback(t *testing.T) {
	dir := t.TempDir()
	a := &App{}
	song := viewWrite(t, dir, "argus_intro.mp3", append([]byte("ID3\x04\x00"), bytes.Repeat([]byte{1, 0}, 9000)...))
	clip := viewWrite(t, dir, "clip.mp4", append([]byte("\x00\x00\x00\x18ftypmp42"), bytes.Repeat([]byte{0, 7}, 9000)...))
	note := viewWrite(t, dir, "note.txt", []byte("hi"))

	s := a.ViewerOpen(song)
	if s.Kind != "audio" || !strings.HasPrefix(s.Stream, "http://127.0.0.1:") || !strings.Contains(s.Stream, s.URL+"?t=") {
		t.Fatalf("song: %+v", s)
	}
	if v := a.ViewerOpen(clip); v.Kind != "video" || !strings.Contains(v.Stream, v.URL+"?t=") {
		t.Fatalf("clip: %+v", v)
	}
	if n := a.ViewerOpen(note); n.Stream != "" {
		t.Fatalf("only video and audio stream: %+v", n)
	}

	// The real server: a seek, the whole file, CORS for WebAudio, and no token, a wrong one, another route.
	req, _ := http.NewRequest("GET", s.Stream, nil)
	req.Header.Set("Range", "bytes=0-9")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusPartialContent || len(body) != 10 || !bytes.HasPrefix(body, []byte("ID3")) {
		t.Fatalf("range: %d %d", res.StatusCode, len(body))
	}
	if res.Header.Get("Content-Type") != "audio/mpeg" || res.Header.Get("Access-Control-Allow-Origin") != "*" || res.Header.Get("Accept-Ranges") != "bytes" {
		t.Fatalf("headers: %v", res.Header)
	}
	res, err = http.Get(s.Stream)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || len(body) != 5+18000 {
		t.Fatalf("whole: %d %d", res.StatusCode, len(body))
	}
	u, _ := url.Parse(s.Stream)
	base := u.Scheme + "://" + u.Host
	for _, bad := range []string{base + s.URL, base + s.URL + "?t=nope", base + "/media/file?t=" + u.Query().Get("t")} {
		res, err := http.Get(bad)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusForbidden && res.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d", bad, res.StatusCode)
		}
	}
	res, _ = http.Get(base + s.URL)
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("no token: %d, want 403", res.StatusCode)
	}
	// A preflight answers without the token (it carries none).
	pre, _ := http.NewRequest("OPTIONS", base+s.URL, nil)
	res, err = http.DefaultClient.Do(pre)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNoContent || !strings.Contains(res.Header.Get("Access-Control-Allow-Headers"), "Range") {
		t.Errorf("preflight: %d %v", res.StatusCode, res.Header)
	}
	// The handler on its own: an unknown key is a 404 even with the token.
	rr := httptest.NewRecorder()
	viewLoopHandler("tok").ServeHTTP(rr, httptest.NewRequest("GET", viewRoute+strings.Repeat("b", 24)+"/x?t=tok", nil))
	if rr.Code != http.StatusNotFound {
		t.Errorf("unknown key: %d", rr.Code)
	}
	rr = httptest.NewRecorder()
	viewLoopHandler("").ServeHTTP(rr, httptest.NewRequest("GET", s.URL+"?t=", nil))
	if rr.Code != http.StatusForbidden {
		t.Errorf("an empty token never opens it: %d", rr.Code)
	}
}

func TestViewPlayTargets(t *testing.T) {
	for _, goos := range []string{"linux", "windows", "darwin"} {
		for _, kind := range []string{"audio", "video"} {
			ts := viewPlayTargets(kind, goos)
			if len(ts) == 0 {
				t.Fatalf("%s %s: no targets", goos, kind)
			}
			for _, tg := range ts {
				m := viewMimeOf("x" + tg.ext)
				if !strings.HasPrefix(m, kind+"/") && !(kind == "video" && strings.HasPrefix(m, "video/")) {
					t.Errorf("%s %s: %s serves as %s", goos, kind, tg.ext, m)
				}
				if kind == "audio" && !viewHas(tg.args, "-vn") {
					t.Errorf("%s audio %s should drop any cover-art stream", goos, tg.ext)
				}
			}
		}
	}
	if ts := viewPlayTargets("audio", "linux"); ts[len(ts)-1].ext != ".wav" {
		t.Error("audio always ends on WAV, which needs no encoder library")
	}
}

func viewHas(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func TestViewerPlayableWithoutFFmpeg(t *testing.T) {
	old := viewFFmpeg
	viewFFmpeg = func() string { return "" }
	defer func() { viewFFmpeg = old }()
	a := &App{}
	dir := t.TempDir()
	s := a.ViewerOpen(viewWrite(t, dir, "song.mp3", append([]byte("ID3\x04\x00"), bytes.Repeat([]byte{1, 0}, 100)...)))
	if p := a.ViewerPlayable(s.URL); p.URL != "" || !strings.Contains(p.Error, "needs ffmpeg") || !strings.Contains(p.Error, "audio format") {
		t.Fatalf("%+v", p)
	}
	n := a.ViewerOpen(viewWrite(t, dir, "n.txt", []byte("hi")))
	if p := a.ViewerPlayable(n.URL); !strings.Contains(p.Error, "Only videos and songs") {
		t.Fatalf("text: %+v", p)
	}
	for _, u := range []string{"", viewRoute + strings.Repeat("c", 24) + "/x", "%zz"} {
		if p := a.ViewerPlayable(u); !strings.Contains(p.Error, "lost track") {
			t.Errorf("%q: %+v", u, p)
		}
	}
}

// With a real ffmpeg: an MP3 and an MKV are converted once into something every WebView plays, served from
// the cache on the next ask, and a broken file says why.
func TestViewerPlayableConverts(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg isn't installed")
	}
	oldDir := viewPlayDir
	cache := t.TempDir()
	viewPlayDir = func() string { return cache }
	defer func() { viewPlayDir = oldDir }()
	dir := t.TempDir()
	mp3 := filepath.Join(dir, "argus_intro.mp3")
	mkv := filepath.Join(dir, "clip.mkv")
	if out, err := exec.Command("ffmpeg", "-y", "-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=2", "-c:a", "libmp3lame", mp3).CombinedOutput(); err != nil {
		t.Skipf("can't make a test MP3: %s", out)
	}
	if out, err := exec.Command("ffmpeg", "-y", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=size=160x120:rate=10:duration=1", "-f", "lavfi", "-i", "sine=duration=1", "-shortest", "-c:v", "mpeg4", "-c:a", "mp2", mkv).CombinedOutput(); err != nil {
		t.Skipf("can't make a test MKV: %s", out)
	}
	a := &App{}
	s := a.ViewerOpen(mp3)
	if s.Kind != "audio" {
		t.Fatalf("mp3 kind %q", s.Kind)
	}

	// Two asks at once run one conversion.
	var wg sync.WaitGroup
	got := make([]ViewerPlay, 2)
	for i := range got {
		wg.Add(1)
		go func(i int) { defer wg.Done(); got[i] = a.ViewerPlayable(s.URL + "?t=whatever") }(i)
	}
	wg.Wait()
	p := got[0]
	if p.Error != "" || p.URL == "" || got[1].URL != p.URL || !strings.HasPrefix(p.Mime, "audio/") || !strings.Contains(p.Stream, p.URL+"?t=") {
		t.Fatalf("mp3: %+v / %+v", p, got[1])
	}
	out, ok := viewFileOf(p.URL)
	if !ok || filepath.Dir(out) != cache || !strings.Contains(filepath.Base(out), "argus_intro") {
		t.Fatalf("copy %q", out)
	}
	es, _ := os.ReadDir(cache)
	if len(es) != 1 {
		t.Fatalf("one copy in the cache, got %d", len(es))
	}
	probe, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=codec_type", "-of", "csv=p=0", out).Output()
	if err == nil && strings.TrimSpace(string(probe)) != "audio" {
		t.Fatalf("the copy should be audio only, got %q", probe)
	}
	// The copy is served like any viewer file, with ranges, on both servers.
	res, err := http.Get(p.Stream)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "audio/") {
		t.Fatalf("serve copy: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	// Asked again: from the cache, no new file.
	before, _ := os.Stat(out)
	time.Sleep(20 * time.Millisecond)
	if again := a.ViewerPlayable(s.URL); again.URL != p.URL {
		t.Fatalf("again: %+v", again)
	}
	if after, _ := os.Stat(out); !after.ModTime().After(before.ModTime()) {
		t.Error("a cached copy that is used again is kept fresh")
	}

	v := a.ViewerOpen(mkv)
	pv := a.ViewerPlayable(v.URL)
	if pv.Error != "" || !strings.HasPrefix(pv.Mime, "video/") {
		t.Fatalf("mkv: %+v", pv)
	}
	want := map[string]string{"linux": ".ogv", "darwin": ".mp4", "windows": ".webm"}[runtime.GOOS]
	if want != "" && !strings.HasSuffix(pv.URL, want) {
		t.Errorf("mkv converts to %s here, got %s", want, pv.URL)
	}

	// A file that only claims to be a song: ffmpeg's own reason, and nothing left behind.
	bad := viewWrite(t, dir, "fake.mp3", append([]byte{0xff, 0xfb, 0x90, 0x00}, bytes.Repeat([]byte{0x00, 0x01, 0x02}, 500)...))
	b := a.ViewerOpen(bad)
	pb := a.ViewerPlayable(b.URL)
	if pb.URL != "" || !strings.Contains(pb.Error, "ffmpeg couldn't convert it") {
		t.Fatalf("bad: %+v", pb)
	}
	es, _ = os.ReadDir(cache)
	for _, e := range es {
		if strings.Contains(e.Name(), ".part") || strings.Contains(e.Name(), "fake") {
			t.Errorf("left behind: %s", e.Name())
		}
	}
}

func TestViewPlayPrune(t *testing.T) {
	dir := t.TempDir()
	old, fresh, part := filepath.Join(dir, "a-old.ogg"), filepath.Join(dir, "b-new.ogg"), filepath.Join(dir, "c.ogg.part.ogg")
	for _, p := range []string{old, fresh, part} {
		os.WriteFile(p, []byte("x"), 0o600)
	}
	long := time.Now().Add(-viewPlayKeep - time.Hour)
	os.Chtimes(old, long, long)
	stale := time.Now().Add(-viewPlayMax - 2*time.Minute)
	os.Chtimes(part, stale, stale)
	viewPlayPrune(dir)
	for p, want := range map[string]bool{old: false, fresh: true, part: false} {
		if _, err := os.Stat(p); (err == nil) != want {
			t.Errorf("%s kept=%v, want %v", filepath.Base(p), err == nil, want)
		}
	}
}

func TestViewSafeName(t *testing.T) {
	for in, want := range map[string]string{"argus_intro": "argus_intro", `a/b\c:d*e?"f<g>h|`: "a_b_c_d_e__f_g_h_", "": "media", "日本語": "日本語"} {
		if got := viewSafeName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	if got := viewSafeName(strings.Repeat("x", 300)); len(got) > 80 {
		t.Errorf("long name kept %d bytes", len(got))
	}
}
