package main

// Video and audio in the in-app viewer (Dec 2026). Two things the asset server alone couldn't do:
//
//  1. Stream. WebKitGTK and WKWebView play <audio>/<video> unreliably from the app's custom scheme (the
//     Music and Video apps already go over http for this reason, internal/media/serve.go). So the viewer's
//     media files are also served on a loopback server, 127.0.0.1 only, behind a random token: ViewerFile.Stream.
//     The page tries Stream first, then the same-origin URL.
//  2. Play formats the WebView can't decode (an MP3 on a Linux box without the GStreamer MP3 plugin, an MKV
//     or AVI anywhere). ViewerPlayable converts the file once with ffmpeg, when it is installed, into a format
//     every WebView Argus runs in plays, caches it, and hands back the copy's addresses.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

var viewLoop struct {
	once        sync.Once
	base, token string
}

// viewLoopback starts the loopback server on first use. base is "" when it couldn't listen.
func viewLoopback() (base, token string) {
	viewLoop.once.Do(func() {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return
		}
		var b [16]byte
		_, _ = rand.Read(b[:])
		viewLoop.token = hex.EncodeToString(b[:])
		viewLoop.base = "http://" + ln.Addr().String()
		srv := &http.Server{Handler: viewLoopHandler(viewLoop.token), ReadHeaderTimeout: 10 * time.Second}
		go func() { _ = srv.Serve(ln) }()
	})
	return viewLoop.base, viewLoop.token
}

// viewLoopHandler serves /argus/view/ with ?t=<token> and nothing else.
func viewLoopHandler(token string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Range")
		w.Header().Set("Access-Control-Expose-Headers", "Content-Range, Content-Length, Accept-Ranges")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if token == "" || r.URL.Query().Get("t") != token {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if !strings.HasPrefix(r.URL.Path, viewRoute) {
			http.NotFound(w, r)
			return
		}
		viewServe(w, r)
	})
}

// viewStreamURL is a /argus/view/ address on the loopback server, or "" without one.
func viewStreamURL(viewURL string) string {
	base, token := viewLoopback()
	if base == "" || viewURL == "" {
		return ""
	}
	return base + viewURL + "?t=" + token
}

// ViewerPlay is a playable copy of a video or song the WebView couldn't play.
type ViewerPlay struct {
	URL    string `json:"url,omitempty"`
	Stream string `json:"stream,omitempty"`
	Mime   string `json:"mime,omitempty"`
	Error  string `json:"error,omitempty"`
}

var (
	viewFFmpeg  = func() string { p, _ := exec.LookPath("ffmpeg"); return p }
	viewPlayDir = func() string {
		d, err := os.UserCacheDir()
		if err != nil {
			d = os.TempDir()
		}
		return filepath.Join(d, "argus", "viewer-play")
	}
	viewPlayKeep = 7 * 24 * time.Hour
	viewPlayMax  = 30 * time.Minute
	viewPlayMu   sync.Mutex
	viewPlayRun  = map[string]*viewPlayJob{}
)

type viewPlayJob struct {
	done chan struct{}
	out  string
	err  error
}

// viewPlayTargets is what a file may be converted to, best first: the extension and ffmpeg's codec arguments,
// for the WebView on this OS. WebView2 (Chromium) plays WebM and Ogg Vorbis; WebKitGTK plays Ogg Theora/Vorbis
// with only gst-plugins-base; WKWebView plays MP4 and M4A. The later entries are for
// an ffmpeg built without libvorbis or libvpx: WAV needs no encoder library at all, and every WebView but a bare
// WebKitGTK plays H.264.
func viewPlayTargets(kind, goos string) []viewPlayTarget {
	mp4 := viewPlayTarget{".mp4", []string{"-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", "160k", "-movflags", "+faststart"}}
	m4a := viewPlayTarget{".m4a", []string{"-vn", "-c:a", "aac", "-b:a", "192k", "-movflags", "+faststart"}}
	wav := viewPlayTarget{".wav", []string{"-vn", "-c:a", "pcm_s16le"}}
	if goos == "darwin" {
		if kind == "audio" {
			return []viewPlayTarget{m4a, wav}
		}
		return []viewPlayTarget{mp4}
	}
	if kind == "audio" {
		return []viewPlayTarget{{".ogg", []string{"-vn", "-c:a", "libvorbis", "-q:a", "5"}}, wav}
	}
	webm := viewPlayTarget{".webm", []string{"-c:v", "libvpx", "-deadline", "realtime", "-cpu-used", "8", "-b:v", "2500k", "-c:a", "libvorbis", "-q:a", "4"}}
	webmOpus := viewPlayTarget{".webm", []string{"-c:v", "libvpx", "-deadline", "realtime", "-cpu-used", "8", "-b:v", "2500k", "-c:a", "libopus", "-b:a", "128k"}}
	// Theora and Vorbis decode with gst-plugins-base, which every WebKitGTK install has; VP8 needs -good.
	ogv := viewPlayTarget{".ogv", []string{"-c:v", "libtheora", "-q:v", "7", "-c:a", "libvorbis", "-q:a", "4"}}
	if goos == "linux" || goos == "freebsd" {
		return []viewPlayTarget{ogv, webm, webmOpus, mp4}
	}
	return []viewPlayTarget{webm, webmOpus, mp4}
}

type viewPlayTarget struct {
	ext  string
	args []string
}

// ViewerPlayable converts the video or song at a viewer address into a copy the WebView can play.
func (a *App) ViewerPlayable(viewURL string) ViewerPlay {
	u, err := url.Parse(viewURL)
	if err != nil {
		return ViewerPlay{Error: "Open the file again; the viewer lost track of it."}
	}
	full, ok := viewFileOf(u.Path)
	if !ok {
		return ViewerPlay{Error: "Open the file again; the viewer lost track of it."}
	}
	kind := viewKindOfFile(full)
	if kind != "audio" && kind != "video" {
		return ViewerPlay{Error: "Only videos and songs are converted for playback."}
	}
	out, err := viewConvert(full, kind)
	if err != nil {
		return ViewerPlay{Error: err.Error()}
	}
	v := viewRoute + viewRegister(out) + "/" + url.PathEscape(filepath.Base(out))
	return ViewerPlay{URL: v, Stream: viewStreamURL(v), Mime: viewMimeOf(out)}
}

func viewKindOfFile(full string) string {
	f, err := os.Open(full)
	if err != nil {
		return ""
	}
	defer f.Close()
	head := make([]byte, 8192)
	n, _ := f.Read(head)
	return viewKind(filepath.Base(full), head[:n])
}

// viewConvert makes (or finds in the cache) the playable copy of one file. One conversion per file at a time:
// a second ask while it runs waits for the first.
func viewConvert(full, kind string) (string, error) {
	ff := viewFFmpeg()
	noun := map[string]string{"audio": "audio format", "video": "video's format"}[kind]
	if ff == "" {
		return "", fmt.Errorf("This %s can't be played here, and converting it needs ffmpeg, which isn't installed.", noun)
	}
	st, err := os.Stat(full)
	if err != nil {
		return "", errors.New(viewErr(err))
	}
	dir := viewPlayDir()
	base := viewSafeName(strings.TrimSuffix(filepath.Base(full), filepath.Ext(full)))
	targets := viewPlayTargets(kind, runtime.GOOS)
	outs := make([]string, len(targets))
	for i, t := range targets {
		sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d\x00%d\x00%d%s", full, st.Size(), st.ModTime().UnixNano(), i, t.ext)))
		outs[i] = filepath.Join(dir, hex.EncodeToString(sum[:8])+"-"+base+t.ext)
		if fi, err := os.Stat(outs[i]); err == nil && fi.Size() > 0 {
			now := time.Now()
			_ = os.Chtimes(outs[i], now, now)
			return outs[i], nil
		}
	}

	job := outs[0]
	viewPlayMu.Lock()
	if j, ok := viewPlayRun[job]; ok {
		viewPlayMu.Unlock()
		<-j.done
		return j.out, j.err
	}
	j := &viewPlayJob{done: make(chan struct{})}
	viewPlayRun[job] = j
	viewPlayMu.Unlock()
	defer func() {
		viewPlayMu.Lock()
		delete(viewPlayRun, job)
		viewPlayMu.Unlock()
		close(j.done)
	}()

	if err := os.MkdirAll(dir, 0o700); err != nil {
		j.err = fmt.Errorf("This %s can't be played here, and there was nowhere to convert it (%v).", noun, err)
		return "", j.err
	}
	viewPlayPrune(dir)
	ctx, cancel := context.WithTimeout(context.Background(), viewPlayMax)
	defer cancel()
	why := ""
	for i, t := range targets {
		out := outs[i]
		tmp := out + ".part" + t.ext
		cmd := exec.CommandContext(ctx, ff, append(append([]string{"-y", "-hide_banner", "-loglevel", "error", "-i", full}, t.args...), tmp)...)
		msg, err := quiet(cmd).CombinedOutput()
		if err == nil {
			if fi, e := os.Stat(tmp); e != nil || fi.Size() == 0 {
				err = errors.New("it wrote nothing")
			} else if e := os.Rename(tmp, out); e != nil {
				err = e
			}
		}
		if err == nil {
			j.out = out
			return out, nil
		}
		_ = os.Remove(tmp)
		why = strings.TrimSpace(string(msg))
		if why == "" {
			why = err.Error()
		}
		if ctx.Err() != nil {
			why = "it took too long"
			break
		}
	}
	if len(why) > 300 {
		why = why[len(why)-300:]
	}
	j.err = fmt.Errorf("This %s can't be played here, and ffmpeg couldn't convert it: %s", noun, why)
	return "", j.err
}

// viewPlayPrune drops converted copies nobody has played for viewPlayKeep, and stale partial ones.
func viewPlayPrune(dir string) {
	es, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range es {
		fi, err := e.Info()
		if err != nil || e.IsDir() {
			continue
		}
		age := time.Since(fi.ModTime())
		if age > viewPlayKeep || (strings.Contains(e.Name(), ".part.") && age > viewPlayMax+time.Minute) {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// viewSafeName keeps a converted copy's name readable and safe on every OS.
func viewSafeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r < 32, strings.ContainsRune(`<>:"/\|?*`, r):
			b.WriteRune('_')
		default:
			b.WriteRune(r)
		}
		if b.Len() >= 80 {
			break
		}
	}
	if b.Len() == 0 {
		return "media"
	}
	return b.String()
}
