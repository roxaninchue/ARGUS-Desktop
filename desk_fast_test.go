package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// fakeDesk is a scripted 1280x720 desktop: a dark background and a panel; a click on the panel's
// browser button opens a light browser window; typing draws letters in its address bar; Return (or
// open_url) loads a dark page. It counts every screenshot and every input.
type fakeDesk struct {
	mu          sync.Mutex
	frames      int // screenshots taken (each one a full capture)
	inputs      int
	noFrame     int // inputs that asked for no screenshot
	opened      []string
	browser     bool
	typed       string
	page        string
	windowsRead int
}

func (f *fakeDesk) Check(id string) error {
	if id == "" || id == "host" {
		return errors.New("never on This Computer")
	}
	return nil
}

func (f *fakeDesk) render() TermDesktopFrameResp {
	f.frames++
	img := image.NewRGBA(image.Rect(0, 0, termDesktopW, termDesktopH))
	fill := func(x0, y0, x1, y1 int, c color.RGBA) {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				img.SetRGBA(x, y, c)
			}
		}
	}
	fill(0, 0, termDesktopW, termDesktopH, color.RGBA{20, 32, 48, 255})
	fill(0, 690, termDesktopW, termDesktopH, color.RGBA{60, 60, 60, 255})
	if f.browser {
		fill(0, 0, termDesktopW, 690, color.RGBA{236, 236, 236, 255})
		fill(80, 36, 1200, 64, color.RGBA{255, 255, 255, 255})
		for i := range f.typed {
			fill(90+i*9, 42, 96+i*9, 58, color.RGBA{30, 30, 30, 255})
		}
		if f.page != "" {
			fill(0, 70, termDesktopW, 690, color.RGBA{13, 17, 23, 255})
			fill(40, 90, 400, 130, color.RGBA{240, 246, 252, 255})
		}
	}
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, &jpeg.Options{Quality: termDesktopShotQ})
	return TermDesktopFrameResp{OK: true, InstanceID: "alpine-1", Name: "Alpine #1", ImgB64: base64.StdEncoding.EncodeToString(buf.Bytes()),
		Width: termDesktopW, Height: termDesktopH, State: "running"}
}

func (f *fakeDesk) Start(string) TermDesktopFrameResp {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.render()
}

func (f *fakeDesk) Frame(string) TermDesktopFrameResp {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.render()
}

func (f *fakeDesk) Input(_ string, req TermDesktopInputReq) TermDesktopFrameResp {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inputs++
	switch req.Action {
	case "click":
		if req.Y >= 690 && req.X < 60 {
			f.browser = true
		}
	case "type":
		f.typed += req.Text
	case "key":
		if req.Key == "Return" && f.browser {
			f.page = f.typed
		}
	}
	if req.NoFrame {
		f.noFrame++
		return TermDesktopFrameResp{OK: true, InstanceID: "alpine-1", Name: "Alpine #1", Width: termDesktopW, Height: termDesktopH, State: "running"}
	}
	return f.render()
}

func (f *fakeDesk) OpenURL(_ context.Context, _ string, raw string) (string, error) {
	u, err := deskNormalizeURL(raw)
	if err != nil {
		return "", err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opened = append(f.opened, u)
	f.browser, f.typed, f.page = true, u, u
	return "Firefox", nil
}

func (f *fakeDesk) Windows(string) []deskWin {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.windowsRead++
	wins := []deskWin{{Title: "Alpine #1", X: 80, Y: 60, W: 780, H: 420, Focused: !f.browser}}
	if f.browser {
		t := "New Tab — Mozilla Firefox"
		if f.page != "" {
			t = "GitHub · Build and ship software — Mozilla Firefox"
		}
		wins = append(wins, deskWin{Title: t, X: 0, Y: 0, W: 1280, H: 690, Focused: true})
	}
	return wins
}

type deskCounts struct {
	mu       sync.Mutex
	describe int
	sizes    []image.Point
}

// deskTest puts a fake desktop and a counting vision model in place.
func deskTest(t *testing.T) (*App, *fakeDesk, *deskCounts) {
	t.Helper()
	a := testApp(t)
	a.pv = &preview{}
	a.prefs.Folder = t.TempDir()
	a.newEnv()
	old := theApp
	theApp = a
	fd := &fakeDesk{}
	dc := &deskCounts{}
	oldOps, oldDesc, oldPause, oldSees := deskOps, deskDescribe, deskPause, deskSeesOverride
	deskOps = fd
	deskPause = func(time.Duration) {}
	deskSeesOverride = func() bool { return false }
	deskDescribe = func(_ context.Context, _ *config.Config, jpg []byte, q string) (string, string, error) {
		dc.mu.Lock()
		defer dc.mu.Unlock()
		dc.describe++
		if im, err := jpeg.Decode(bytes.NewReader(jpg)); err == nil {
			dc.sizes = append(dc.sizes, im.Bounds().Size())
		}
		return "A desktop.", "test vision", nil
	}
	resetHalt(t)
	deskForget("alpine-1")
	t.Cleanup(func() {
		theApp = old
		deskOps, deskDescribe, deskPause, deskSeesOverride = oldOps, oldDesc, oldPause, oldSees
		deskForget("alpine-1")
	})
	return a, fd, dc
}

func deskCall(t *testing.T, a *App, args string) string {
	t.Helper()
	out := tools.Run(a.env, "distro_desktop", args)
	if strings.HasPrefix(out, "Error") {
		t.Fatalf("distro_desktop %s: %s", args, out)
	}
	return out
}

// The scripted job "open github.com". Before 0.24.3 it took four calls (start, click the browser,
// type the address, Return), and every call took a screenshot and asked a vision model: 4 and 4.
// Now one open_url call takes one screenshot and one vision call.
func TestDeskOpenGithubOneCallOneVision(t *testing.T) {
	a, fd, dc := deskTest(t)
	out := deskCall(t, a, `{"instance_id":"alpine-1","action":"open_url","url":"github.com"}`)
	if dc.describe != 1 || fd.frames != 1 {
		t.Fatalf("open github.com: %d vision calls and %d screenshots, want 1 and 1", dc.describe, fd.frames)
	}
	if len(fd.opened) != 1 || fd.opened[0] != "https://github.com" {
		t.Fatalf("opened %v", fd.opened)
	}
	if !strings.Contains(out, `focused: "GitHub`) || !strings.Contains(out, "[Screen view (test vision)]") {
		t.Fatalf("result: %s", out)
	}
}

// The old four-step way still works, and now only the steps that change the screen a lot are looked
// at: start (first look), the browser opening, the page loading. Typing the address is not.
func TestDeskOldStepsOnlyLookOnBigChanges(t *testing.T) {
	a, _, dc := deskTest(t)
	deskCall(t, a, `{"instance_id":"alpine-1","action":"start"}`)
	deskCall(t, a, `{"instance_id":"alpine-1","action":"click","x":20,"y":700}`)
	typed := deskCall(t, a, `{"instance_id":"alpine-1","action":"type","text":"github.com"}`)
	deskCall(t, a, `{"instance_id":"alpine-1","action":"key","key":"Return"}`)
	if dc.describe != 3 {
		t.Fatalf("vision calls = %d, want 3 (was 4)", dc.describe)
	}
	if !strings.Contains(typed, "small change") || !strings.Contains(typed, "Windows: focused:") {
		t.Fatalf("a small change gets the window list, not a vision call: %s", typed)
	}
}

// One call runs click → type → Return with one screenshot at the end (was 3 calls, 3 screenshots,
// up to 6 model calls).
func TestDeskActionsListOneScreenshot(t *testing.T) {
	a, fd, dc := deskTest(t)
	deskCall(t, a, `{"instance_id":"alpine-1","action":"click","x":20,"y":700}`) // browser open
	frames, looks := fd.frames, dc.describe
	out := deskCall(t, a, `{"instance_id":"alpine-1","actions":[{"action":"click","x":400,"y":50},{"action":"type","text":"github.com"},{"action":"key","key":"Return"}]}`)
	if fd.frames-frames != 1 || fd.noFrame != 3 {
		t.Fatalf("screenshots %d (want 1), inputs without a screenshot %d (want 3)", fd.frames-frames, fd.noFrame)
	}
	if dc.describe-looks != 1 {
		t.Fatalf("vision calls %d, want 1 (the page loaded)", dc.describe-looks)
	}
	if !strings.Contains(out, "3 of 3 steps") || fd.page != "github.com" {
		t.Fatalf("result %s page %q", out, fd.page)
	}
}

func TestDeskActionsStopAtFailedStep(t *testing.T) {
	a, fd, _ := deskTest(t)
	out := tools.Run(a.env, "distro_desktop", `{"instance_id":"alpine-1","actions":[{"action":"type","text":"a"},{"action":"open_url","url":"ftp://x"},{"action":"type","text":"b"}]}`)
	if !strings.Contains(out, "1 of 3 steps") || !strings.Contains(out, "Step 2 (open_url) failed") || fd.typed != "a" {
		t.Fatalf("out %s typed %q", out, fd.typed)
	}
	if out := tools.Run(a.env, "distro_desktop", `{"instance_id":"alpine-1","actions":[{"action":"fly"}]}`); !strings.Contains(out, "unknown action") {
		t.Fatalf("bad step: %s", out)
	}
}

// The same screen is never described twice: the answer is kept by the frame's hash.
func TestDeskCacheByFrameHash(t *testing.T) {
	a, _, dc := deskTest(t)
	deskCall(t, a, `{"instance_id":"alpine-1","action":"screenshot"}`)
	again := deskCall(t, a, `{"instance_id":"alpine-1","action":"screenshot"}`)
	if dc.describe != 1 || !strings.Contains(again, "unchanged since it was last described") {
		t.Fatalf("vision calls %d: %s", dc.describe, again)
	}
	// A question is a new look at the same screen, once.
	deskCall(t, a, `{"instance_id":"alpine-1","action":"screenshot","question":"Is a terminal open?"}`)
	deskCall(t, a, `{"instance_id":"alpine-1","action":"screenshot","question":"Is a terminal open?"}`)
	if dc.describe != 2 {
		t.Fatalf("vision calls %d, want 2", dc.describe)
	}
}

// Vision gets the 1280x720 screen itself at quality 60: x,y in the picture are x,y on the screen
// (a 960 px picture made models scale by 4/3 themselves, and they missed).
func TestDeskVisionPictureIsScreenSize(t *testing.T) {
	a, fd, dc := deskTest(t)
	deskCall(t, a, `{"instance_id":"alpine-1","action":"screenshot"}`)
	if len(dc.sizes) != 1 || dc.sizes[0] != (image.Point{termDesktopW, termDesktopH}) {
		t.Fatalf("vision picture %v", dc.sizes)
	}
	full, _ := base64.StdEncoding.DecodeString(fd.Frame("alpine-1").ImgB64)
	im, _ := jpeg.Decode(bytes.NewReader(full))
	if small := deskVisionJPEG(im); len(small) >= len(full) {
		t.Fatalf("q60 picture %d bytes, q%d frame %d", len(small), termDesktopShotQ, len(full))
	}
	if strings.Contains(deskScaleNote, "4/3") {
		t.Fatal("no scaling for the model to do")
	}
}

// A chat model that can see gets the screenshot with the tool result: no vision call at all.
func TestDeskSeeingModelGetsPictureNoVisionCall(t *testing.T) {
	a, _, dc := deskTest(t)
	sink := &tools.ImageSink{}
	out := tools.RunCtx(tools.WithImageSink(context.Background(), sink), a.env, "distro_desktop", `{"instance_id":"alpine-1","action":"open_url","url":"github.com"}`)
	imgs := sink.Take()
	defer dropViews(imgs)
	if dc.describe != 0 || len(imgs) != 1 || !strings.Contains(out, "Screenshot attached") {
		t.Fatalf("vision %d, pictures %d: %s", dc.describe, len(imgs), out)
	}
	raw, err := os.ReadFile(imgs[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	if im, err := jpeg.Decode(bytes.NewReader(raw)); err != nil || im.Bounds().Dx() != deskVisionW {
		t.Fatalf("picture: %v %v", err, im)
	}
	// Same screen again: no second picture.
	again := tools.RunCtx(tools.WithImageSink(context.Background(), sink), a.env, "distro_desktop", `{"instance_id":"alpine-1","action":"screenshot"}`)
	if len(sink.Take()) != 0 || !strings.Contains(again, "unchanged since the last screenshot") {
		t.Fatalf("same screen sent twice: %s", again)
	}
}

// The whole turn: the model asks for open_url, then answers. Counted model and vision calls.
var deskLastWire string

func deskTurn(t *testing.T, sees bool) (models int, looks int, last []llm.Message, s *session) {
	a, _, dc := deskTest(t)
	deskSeesOverride = func() bool { return sees }
	var reqs [][]llm.Message
	var mu sync.Mutex
	oldC, oldT := completeTurn, eventTap
	tp := &tap{}
	call := llm.ToolCall{ID: "c1", Type: "function"}
	call.Function.Name = "distro_desktop"
	call.Function.Arguments = `{"instance_id":"alpine-1","action":"open_url","url":"github.com"}`
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, _ []llm.Tool, o llm.Opts) (*llm.Result, error) {
		mu.Lock()
		defer mu.Unlock()
		reqs = append(reqs, append([]llm.Message(nil), msgs...))
		deskLastWire = string(llm.Wire(msgs, true, false)) // as a vision model receives it, at request time
		if len(reqs) == 1 {
			return &llm.Result{ToolCalls: []llm.ToolCall{call}, Finish: "tool_calls"}, nil
		}
		return &llm.Result{Text: "GitHub is open.", Finish: "stop"}, nil
	}
	eventTap = tp.on
	t.Cleanup(func() { completeTurn, eventTap = oldC, oldT })
	s = a.screen()
	s.id = privatePrefix + "desk"
	s.hist = []llm.Message{{Role: "user", Content: "Please use your desktop and open github.com"}}
	a.run(context.Background(), s)
	if tp.has("done") == "" {
		t.Fatalf("turn didn't finish: %v", tp.evs)
	}
	return len(reqs), dc.describe, reqs[len(reqs)-1], s
}

func TestDeskTurnOpenGithubCounts(t *testing.T) {
	models, looks, last, _ := deskTurn(t, false)
	if models != 2 || looks != 1 {
		t.Fatalf("text model: %d model calls and %d vision calls, want 2 and 1", models, looks)
	}
	for _, m := range last {
		if len(m.Attach) > 0 {
			t.Fatal("a model that can't see gets no picture")
		}
	}
}

func TestDeskTurnSeeingModelGetsPictureInSameTurn(t *testing.T) {
	models, looks, last, s := deskTurn(t, true)
	if models != 2 || looks != 0 {
		t.Fatalf("seeing model: %d model calls and %d vision calls, want 2 and 0", models, looks)
	}
	pic := last[len(last)-1]
	if pic.Role != "user" || len(pic.Attach) != 1 || pic.Attach[0].Kind != "image" || !strings.HasPrefix(pic.Content, "[Tool picture, not a message from the user]") {
		t.Fatalf("the second request ends with the screenshot: %+v", pic)
	}
	if last[len(last)-2].Role != "tool" {
		t.Fatalf("the picture follows the tool result: %+v", last[len(last)-2])
	}
	for _, m := range s.hist {
		if len(m.Attach) > 0 || strings.Contains(m.Content, "[Tool picture") {
			t.Fatal("the picture is never saved in the chat")
		}
	}
	if _, err := os.Stat(pic.Attach[0].Path); !os.IsNotExist(err) {
		t.Fatal("the screenshot file is removed once the model has seen it")
	}
	// The wire form of that request carries an image part.
	if !strings.Contains(deskLastWire, `"image_url"`) || !strings.Contains(deskLastWire, "data:image/jpeg;base64,") {
		t.Fatal("no image part on the wire")
	}
}

func TestDeskParseWindows(t *testing.T) {
	out := "0\t0\t690\t1280\t30\ttint2\n1\t0\t0\t1280\t690\tGitHub — Mozilla Firefox\n0\t80\t60\t780\t420\tAlpine #1\n0\t5\t5\t10\t10\ttip\nbad line\n"
	w := deskParseWindows(out)
	if len(w) != 2 || !w[0].Focused || w[0].W != 1280 || w[1].Title != "Alpine #1" {
		t.Fatalf("%+v", w)
	}
	if s := deskFormatWindows(w); !strings.HasPrefix(s, `Windows: focused: "GitHub — Mozilla Firefox" at 0,0 1280x690 · "Alpine #1"`) {
		t.Fatal(s)
	}
}

func TestDeskNormalizeURL(t *testing.T) {
	for in, want := range map[string]string{"github.com": "https://github.com", "http://localhost:3000/x": "http://localhost:3000/x", " https://a.b/c?d=1 ": "https://a.b/c?d=1", "about:blank": "about:blank"} {
		if got, err := deskNormalizeURL(in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "javascript:alert(1)", "ftp://x", "a b.com", "https://", "x\n;rm -rf /"} {
		if _, err := deskNormalizeURL(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	// The launcher gets the address quoted, whatever it holds.
	if c := strings.ReplaceAll(deskBrowsers[0].Cmd, "%s", termShellQuote("https://x.y/?q=a'b;c")); !strings.Contains(c, `'https://x.y/?q=a'\''b;c'`) {
		t.Fatal(c)
	}
}

func TestDeskChangedALot(t *testing.T) {
	a := make([]uint8, 576)
	b := append([]uint8(nil), a...)
	if !deskChangedALot(nil, a) {
		t.Fatal("first frame counts as a big change")
	}
	for i := 0; i < 40; i++ { // ~7%: a field filled in
		b[i] = 200
	}
	if deskChangedALot(a, b) {
		t.Fatal("7% is a small change")
	}
	for i := 0; i < 120; i++ { // ~21%: a window opened
		b[i] = 200
	}
	if !deskChangedALot(a, b) {
		t.Fatal("21% is a big change")
	}
}

func TestDeskShouldPrewarm(t *testing.T) {
	if !deskShouldPrewarm("alpine-1", "linux", "bwrap", true, "stopped") {
		t.Fatal("a picked instance with its desktop installed starts it")
	}
	for _, c := range []struct {
		id, goos, iso string
		inst          bool
		state         string
	}{{"host", "linux", "bwrap", true, "running"}, {"alpine-1", "darwin", "bwrap", true, "running"}, {"alpine-1", "linux", "", true, "running"},
		{"alpine-1", "linux", "bwrap", false, "running"}, {"alpine-1", "linux", "bwrap", true, "frozen"}} {
		if deskShouldPrewarm(c.id, c.goos, c.iso, c.inst, c.state) {
			t.Errorf("prewarmed %+v", c)
		}
	}
}

// Every distro brings a browser with its desktop, and a failed app install never fails the desktop.
func TestDesktopAppsCmdEveryDistro(t *testing.T) {
	for _, d := range termDistroSpecs {
		c := d.DesktopAppsCmd
		if !strings.Contains(c, "firefox") && !strings.Contains(c, "falkon") && !strings.Contains(c, "chromium") {
			t.Errorf("%s: no browser in %q", d.ID, c)
		}
		if strings.Contains(d.DesktopSetupCmd, "firefox") {
			t.Errorf("%s: the browser is its own step, never in DesktopSetupCmd", d.ID)
		}
	}
}

func TestDeskSchemaHasActionsArray(t *testing.T) {
	for _, tl := range tools.All() {
		if tl.Function.Name != "distro_desktop" {
			continue
		}
		props := tl.Function.Parameters["properties"].(map[string]any)
		act := props["actions"].(map[string]any)
		if act["type"] != "array" || act["items"] == nil {
			t.Fatalf("actions schema: %v", act)
		}
		if _, ok := props["url"]; !ok {
			t.Fatal("no url")
		}
		return
	}
	t.Fatal("distro_desktop not registered")
}
