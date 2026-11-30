package main

// 0.26.4: an image Argus made or found on this computer (a chart from a script, a photo, a
// render) is shown in the chat, not in another app's window. open_view with an image path, and
// open_url on a local image, register the file and hand back a line the reply puts on its own:
// ![name](/argus/img/<id>.png). The asset server only ever serves files registered this way.

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

const imgRoute = "/argus/img/"

var imageExts = map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp", ".svg": "image/svg+xml"}

var shownImages = struct {
	sync.Mutex
	m map[string]string // "<id><ext>" → file
}{m: map[string]string{}}

// isImageFile is a picture the chat can show.
func isImageFile(p string) bool { _, ok := imageExts[strings.ToLower(filepath.Ext(p))]; return ok }

// showImage registers an image file and returns the Markdown line that shows it in the chat.
func showImage(p string) (string, error) {
	ext := strings.ToLower(filepath.Ext(p))
	if _, ok := imageExts[ext]; !ok {
		return "", fmt.Errorf("%s isn't an image the chat can show (png, jpg, gif, webp, svg)", filepath.Base(p))
	}
	st, err := os.Stat(p)
	if err != nil {
		return "", err
	}
	if st.IsDir() || st.Size() == 0 {
		return "", fmt.Errorf("%s is empty or a folder", p)
	}
	if st.Size() > 40<<20 {
		return "", fmt.Errorf("%s is over 40 MB", filepath.Base(p))
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	key := hex.EncodeToString(b) + ext
	shownImages.Lock()
	shownImages.m[key] = p
	shownImages.Unlock()
	alt := strings.NewReplacer("[", "", "]", "").Replace(strings.TrimSuffix(filepath.Base(p), ext))
	return "![" + alt + "](" + imgRoute + key + ")", nil
}

// imageToolText is what open_view / open_url return for an image.
func imageToolText(p string) string {
	line, err := showImage(p)
	if err != nil {
		return "Error: " + err.Error()
	}
	return "That's an image, so it's shown in the chat rather than in Design or another app. Put this line on its own in your reply and the user sees it there (they can open the file from it):\n" + line + "\nThe file is " + p + "."
}

// imageHandler serves registered images and hands everything else to next.
func imageHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, imgRoute) {
			next.ServeHTTP(w, r)
			return
		}
		key := strings.TrimPrefix(r.URL.Path, imgRoute)
		shownImages.Lock()
		p := shownImages.m[key]
		shownImages.Unlock()
		if p == "" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", imageExts[strings.ToLower(filepath.Ext(key))])
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'") // an SVG can't run script
		http.ServeFile(w, r, p)
	})
}

func init() { tools.ShowImage = imageToolText }
