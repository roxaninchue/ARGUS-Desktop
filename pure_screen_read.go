package main

// Reading a menu or a small dialog for the model. Held-out desktop jobs (5 Dec 2026, 3 runs after the first screen
// fixes): pcmanfm's right-click menu showed up in the windows list with its box, and the model still clicked 30 to 200
// pixels below its items (folder 0/3). Picking an item it can read but not aim at is the general gap, so when a
// click, right click or key opens a small new window, its text is read on this computer (Tesseract, when installed)
// and each line comes back with the point at its middle: the model clicks a number instead of estimating one.

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"golang.org/x/image/draw"

	"github.com/lacksonkapapahue/argus-desktop/internal/ocr"
)

const (
	screenReadMaxArea = 640 * 520 // menus and small dialogs; an app window is a picture's job
	screenReadScale   = 3         // menu text is ~12 px high; Tesseract wants it bigger
	screenReadMax     = 24        // lines per window
)

var (
	screenOCR   = ocr.Lines
	screenFrame = func(id string) TermDesktopFrameResp { return deskOps.Frame(id) }
)

// screenReadsWindows is whether the steps can open a menu or a dialog.
func screenReadsWindows(steps []any) bool {
	for _, act := range []string{"click", "double_click", "right_click", "key"} {
		if screenHas(steps, act) {
			return true
		}
	}
	return false
}

// screenReadNew reads the new small windows: one line per window, each text line with the point to click.
// "" when there is nothing to read or no text recognition here.
func screenReadNew(ctx context.Context, id string, wins []deskWin) string {
	var small []deskWin
	for _, w := range wins {
		if w.W >= 40 && w.H >= 20 && w.W*w.H <= screenReadMaxArea {
			small = append(small, w)
		}
	}
	if len(small) == 0 {
		return ""
	}
	fr := screenFrame(id)
	if !fr.OK || fr.ImgB64 == "" {
		return ""
	}
	raw, err := base64.StdEncoding.DecodeString(fr.ImgB64)
	if err != nil {
		return ""
	}
	img, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		if img, err = png.Decode(bytes.NewReader(raw)); err != nil {
			return ""
		}
	}
	dir, err := os.MkdirTemp("", "argus-screen-read-")
	if err != nil {
		return ""
	}
	defer os.RemoveAll(dir)
	var out []string
	for i, w := range small {
		r := image.Rect(w.X, w.Y, w.X+w.W, w.Y+w.H).Intersect(img.Bounds())
		if r.Empty() {
			continue
		}
		big := image.NewRGBA(image.Rect(0, 0, r.Dx()*screenReadScale, r.Dy()*screenReadScale))
		draw.CatmullRom.Scale(big, big.Bounds(), img, r, draw.Src, nil)
		p := filepath.Join(dir, fmt.Sprintf("w%d.png", i))
		f, err := os.Create(p)
		if err != nil {
			continue
		}
		err = png.Encode(f, big)
		f.Close()
		if err != nil {
			continue
		}
		lines, err := screenOCR(ctx, p)
		if err != nil {
			return strings.Join(out, "\n") // no recogniser: the box alone stays the answer
		}
		var items []string
		for _, l := range lines {
			t := screenCleanText(l.Text)
			if t == "" {
				continue
			}
			x := r.Min.X + (l.X+l.W/2)/screenReadScale
			y := r.Min.Y + (l.Y+l.H/2)/screenReadScale
			items = append(items, fmt.Sprintf("%q at %d,%d", t, x, y))
			if len(items) == screenReadMax {
				break
			}
		}
		if len(items) > 0 {
			out = append(out, fmt.Sprintf("Text in %q (read on this computer; click the point given): %s", w.Title, strings.Join(items, " · ")))
		}
	}
	return strings.Join(out, "\n")
}

// screenCleanText keeps a line with at least two letters, trimmed of the marks Tesseract reads from icons and edges.
func screenCleanText(s string) string {
	// An icon or a check box in front of an item reads as a token with no letters or digits ("’", "(_)", "{_]").
	f := strings.Fields(s)
	for len(f) > 1 && !strings.ContainsFunc(f[0], func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
		f = f[1:]
	}
	s = strings.TrimSpace(strings.Trim(strings.Join(f, " "), "|_—–-=~'`\"»«©®’‘"))
	letters := 0
	for _, r := range s {
		if unicode.IsLetter(r) {
			letters++
		}
	}
	if letters < 2 {
		return ""
	}
	return s
}
