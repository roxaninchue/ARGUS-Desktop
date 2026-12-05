package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/ocr"
)

func screenReadStub(t *testing.T, lines []ocr.Line, err error) *[]image.Point {
	t.Helper()
	oldO, oldF := screenOCR, screenFrame
	t.Cleanup(func() { screenOCR, screenFrame = oldO, oldF })
	var sizes []image.Point
	screenOCR = func(_ context.Context, p string) ([]ocr.Line, error) {
		if f, e := os.Open(p); e == nil {
			if c, _, e := image.DecodeConfig(f); e == nil {
				sizes = append(sizes, image.Pt(c.Width, c.Height))
			}
			f.Close()
		}
		return lines, err
	}
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, termDesktopW, termDesktopH)), nil)
	screenFrame = func(string) TermDesktopFrameResp {
		return TermDesktopFrameResp{OK: true, ImgB64: base64.StdEncoding.EncodeToString(buf.Bytes())}
	}
	return &sizes
}

// A new menu's lines come back with the point at their middle, in screen pixels.
func TestScreenReadNewMenu(t *testing.T) {
	sizes := screenReadStub(t, []ocr.Line{
		{Text: "Create New...", X: 30, Y: 15, W: 300, H: 40}, // 3x: middle 180,35 -> 60,11
		{Text: "|", X: 0, Y: 60, W: 6, H: 40},
		{Text: "Paste", X: 30, Y: 75, W: 150, H: 40},
	}, nil)
	got := screenReadNew(context.Background(), "i", []deskWin{{Title: "pcmanfm", X: 300, Y: 300, W: 153, H: 237}, {Title: "big", X: 0, Y: 0, W: 1280, H: 690}})
	if len(*sizes) != 1 || (*sizes)[0] != image.Pt(153*3, 237*3) {
		t.Fatalf("only the menu is read, at 3x: %v", *sizes)
	}
	want := `Text in "pcmanfm" (read on this computer; click the point given): "Create New..." at 360,311 · "Paste" at 335,331`
	if got != want {
		t.Fatalf("%q", got)
	}
}

func TestScreenReadNoEngine(t *testing.T) {
	screenReadStub(t, nil, ocr.ErrNoEngine)
	if got := screenReadNew(context.Background(), "i", []deskWin{{Title: "m", X: 1, Y: 1, W: 100, H: 100}}); got != "" {
		t.Fatalf("%q", got)
	}
}

// Through screen_act: a right click that opens a menu gets its box and its text.
func TestPureScreenRightClickReadsMenu(t *testing.T) {
	a, s, _, _ := screenApp(t, "autopilot")
	screenReadStub(t, []ocr.Line{{Text: "Create New...", X: 30, Y: 15, W: 300, H: 40}}, nil)
	wins := []deskWin{{Title: "root", X: 2, Y: 202, W: 640, H: 480, Focused: true}}
	pureScreenHook.windows = func() []deskWin { return wins }
	pureScreenHook.run = func(context.Context, map[string]any) string {
		wins = append(wins, deskWin{Title: "pcmanfm", X: 300, Y: 300, W: 153, H: 237})
		return "OK · Alpine #1 (1 of 1 steps)"
	}
	res := a.pureRun(withDeclines(context.Background()), s, fileCall("1", pureSActName, `{"steps":[{"action":"right_click","x":300,"y":300}]}`))
	if !strings.Contains(res, `"Create New..." at 360,311`) || !strings.Contains(res, "covering x 300-453") {
		t.Fatalf("%q", res)
	}
}

// With Tesseract here, a real rendered menu reads back near the right points.
func TestScreenReadRealTesseract(t *testing.T) {
	if _, err := exec.LookPath("tesseract"); err != nil {
		t.Skip("no tesseract")
	}
	img := csvMenuImage(t, []string{"Open", "Create New...", "Paste", "Select All"})
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, &jpeg.Options{Quality: termDesktopShotQ})
	oldF := screenFrame
	t.Cleanup(func() { screenFrame = oldF })
	screenFrame = func(string) TermDesktopFrameResp {
		return TermDesktopFrameResp{OK: true, ImgB64: base64.StdEncoding.EncodeToString(buf.Bytes())}
	}
	got := screenReadNew(context.Background(), "i", []deskWin{{Title: "pcmanfm", X: 300, Y: 300, W: 160, H: 110}})
	for _, w := range []string{`"Open" at`, `"Paste" at`, `"Select All" at`} {
		if !strings.Contains(got, w) {
			t.Fatalf("missing %s in %q", w, got)
		}
	}
	t.Log(got)
}

func TestScreenCleanText(t *testing.T) {
	for in, want := range map[string]string{"’ Create New... >": "Create New... >", "(_) Show Hidden": "Show Hidden", "{_] Show Hidden": "Show Hidden", "|": "", "Paste": "Paste", "x": ""} {
		if got := screenCleanText(in); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
}

// Clicks at different points are different calls; the same click again is the same call.
func TestLoopGuardScreenPoints(t *testing.T) {
	var g loopGuard
	for i, xy := range [][2]int{{150, 500}, {427, 640}, {100, 300}, {300, 500}, {150, 300}, {430, 643}} {
		n, _ := g.see(pureSActName, fmt.Sprintf(`{"steps":[{"action":"click","x":%d,"y":%d}]}`, xy[0], xy[1]))
		want := 0
		if i == 5 {
			want = 1 // 430,643 is within 12 px of 427,640
		}
		if n != want {
			t.Fatalf("call %d %v: matched %d earlier", i, xy, n)
		}
	}
	if n, _ := g.see(pureSActName, `{"steps":[{"action":"type","text":"a"}]}`); n != 0 {
		t.Fatal(n)
	}
	if n, _ := g.see(pureSActName, `{"steps":[{"action":"type","text":"a"}]}`); n != 1 {
		t.Fatal(n)
	}
}
