package main

// Faster desktop control (v0.24.3, deskfast).
//
// distro_desktop used to send every click, key press and typing step to a vision model (up to 45 s
// each) and to describe the same screen again and again. Now:
//   - After an action Argus returns cheap text: the open windows, which one has focus and where each
//     sits, read with xdotool inside the instance. A vision model only looks on action=screenshot, when
//     the model asks a question, or when the screen changed a lot since it last looked.
//   - What a vision model said is cached by the frame's hash: the same screen is never described twice.
//   - One call can run several steps (actions: click → type → Return) and takes one screenshot at the end.
//   - open_url opens a page in the instance's browser in one step (installing one if none is there).
//   - When the chat model can see, the screenshot goes to it with the tool result (tools.ImageSink)
//     and no separate vision call is made.
//   - The picture for vision is the 1280x720 screen at JPEG quality 60. (A 960 px picture made models
//     scale x,y by 4/3 themselves, and they missed; live 29 Nov 2026.)
//   - Picking or starting an instance whose desktop is installed starts Xvfb + Openbox in the
//     background, and a browser is installed with the desktop, so the first action doesn't wait.

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"hash/fnv"
	"image"
	"image/jpeg"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/screen"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

const (
	deskVisionW       = 1280 // the picture a model gets is the screen itself: x,y in it are the x,y to click
	deskVisionQ       = 60
	deskBigChange     = 0.12 // share of a 32x18 thumbnail's cells that must change for "changed a lot"
	deskMaxSteps      = 20   // steps in one actions list
	deskDefaultLook   = "Describe the visible windows, the focused window and its text, buttons and fields, and the approximate x,y of interactive targets."
	deskAppsStampFile = ".argus_desktop_apps_v2" // v2: Chromium first (distro_browser drives it over DevTools)
)

// deskWin is one window on an instance's desktop.
type deskWin struct {
	Title      string
	X, Y, W, H int
	Focused    bool
}

// deskBackend is what the tool needs from a desktop. The App is the real one; tests count calls on a fake.
type deskBackend interface {
	Check(id string) error
	Start(id string) TermDesktopFrameResp
	Frame(id string) TermDesktopFrameResp
	Input(id string, req TermDesktopInputReq) TermDesktopFrameResp
	OpenURL(ctx context.Context, id, rawURL string) (string, error)
	Windows(id string) []deskWin
}

var (
	deskOps      deskBackend = appDesk{}
	deskDescribe             = screen.Describe
	deskPause                = time.Sleep
)

// ---------- The tool ----------

func deskTool(e *tools.Env, args map[string]any) string {
	a := theApp
	if a == nil {
		return "Error: Argus Desktop is not ready."
	}
	instID := strings.TrimSpace(tools.ArgS(args, "instance_id"))
	if cuHaltedFor(instID) {
		return cuHaltedMsg
	}
	if err := deskOps.Check(instID); err != nil {
		return "Error: " + err.Error()
	}
	act := strings.ToLower(strings.TrimSpace(tools.ArgS(args, "action")))
	steps, perr := deskSteps(args["actions"])
	if perr != nil {
		return "Error: " + perr.Error()
	}
	if act == "" && len(steps) > 0 {
		act = "actions"
	}
	if act == "actions" && len(steps) == 0 {
		return "Error: action=actions needs an actions list, e.g. [{\"action\":\"click\",\"x\":640,\"y\":60},{\"action\":\"type\",\"text\":\"hello\"},{\"action\":\"key\",\"key\":\"Return\"}]."
	}
	ctx := e.Ctx
	if ctx == nil {
		ctx = context.Background()
	}

	if waitErr := a.waitWhileTakenOver(ctx, instID); waitErr != nil {
		return "Stopped: " + waitErr.Error()
	}
	cuStateMu.Lock()
	cuActive[instID] = time.Now().UnixMilli()
	cuStateMu.Unlock()

	if act == "stop" {
		res := a.TermDesktopStop(instID)
		cuStateMu.Lock()
		delete(cuActive, instID)
		cuStateMu.Unlock()
		deskForget(instID)
		inst, _ := a.termReadInstanceMeta(instID)
		a.termEmit("computer_use", map[string]any{
			"instance_id": instID, "instance_name": inst.Name, "distro_id": inst.DistroID,
			"action": "stop", "detail": "Desktop session closed", "active": false,
		})
		if !res.OK {
			return "Error: " + res.Error
		}
		return "Stopped isolated desktop for " + instID
	}

	var frame TermDesktopFrameResp
	x := tools.ArgI(args, "x", 0)
	y := tools.ArgI(args, "y", 0)
	detail := act
	var notes []string
	switch act {
	case "start":
		frame = deskOps.Start(instID)
		detail = "Started isolated desktop (1280×720)"
	case "screenshot":
		frame = deskOps.Frame(instID)
		if !frame.OK {
			frame = deskOps.Start(instID)
		}
		detail = "Captured screenshot"
	case "open_url":
		u := firstNonEmpty(strings.TrimSpace(tools.ArgS(args, "url")), strings.TrimSpace(tools.ArgS(args, "text")))
		used, err := deskOps.OpenURL(ctx, instID, u)
		if err != nil {
			return "Error: " + err.Error()
		}
		frame = deskOps.Frame(instID)
		detail = "opened " + clipShortCU(u, 60) + " in " + used
	case "actions":
		var done int
		done, notes = deskRunSteps(ctx, instID, steps)
		frame = deskOps.Frame(instID)
		detail = fmt.Sprintf("%d of %d steps", done, len(steps))
	default:
		req := deskReq(act, args)
		frame = deskOps.Input(instID, req)
		detail = deskDetail(req)
	}
	if !frame.OK {
		if len(notes) > 0 {
			return "Error: " + frame.Error + "\n" + strings.Join(notes, "\n")
		}
		return "Error: " + frame.Error
	}

	cuStateMu.Lock()
	cuActive[instID] = time.Now().UnixMilli()
	cuStateMu.Unlock()
	a.termEmit("computer_use", map[string]any{
		"instance_id": instID, "instance_name": frame.Name, "distro_id": frame.DistroID, "accent": frame.Accent,
		"action": act, "detail": detail, "x": x, "y": y, "img_b64": frame.ImgB64,
		"width": frame.Width, "height": frame.Height, "state": frame.State, "ram_kb": frame.RAMKB,
		"active": true, "taken_over": false,
	})

	var b strings.Builder
	fmt.Fprintf(&b, "OK · %s (%s) · %dx%d · state=%s", frame.Name, detail, frame.Width, frame.Height, frame.State)
	for _, n := range notes {
		b.WriteString("\n" + n)
	}
	if w := deskFormatWindows(deskOps.Windows(instID)); w != "" {
		b.WriteString("\n" + w)
	}
	b.WriteString(deskLook(ctx, a, instID, act, strings.TrimSpace(tools.ArgS(args, "question")), frame))
	return b.String()
}

func deskReq(act string, args map[string]any) TermDesktopInputReq {
	return TermDesktopInputReq{
		Action: act,
		X:      tools.ArgI(args, "x", 0),
		Y:      tools.ArgI(args, "y", 0),
		ToX:    tools.ArgI(args, "to_x", 0),
		ToY:    tools.ArgI(args, "to_y", 0),
		Text:   tools.ArgS(args, "text"),
		Key:    tools.ArgS(args, "key"),
		Delta:  tools.ArgI(args, "delta", 3),
		App:    tools.ArgS(args, "app"),
	}
}

func deskDetail(req TermDesktopInputReq) string {
	switch req.Action {
	case "click", "double_click", "right_click", "move":
		return fmt.Sprintf("%s (%d, %d)", req.Action, req.X, req.Y)
	case "drag":
		return fmt.Sprintf("drag (%d,%d) → (%d,%d)", req.X, req.Y, req.ToX, req.ToY)
	case "type":
		return fmt.Sprintf("typing %q", clipShortCU(req.Text, 32))
	case "key":
		return "key " + req.Key
	case "open_app":
		return "launching " + req.App
	case "wait":
		return "wait"
	case "focus":
		return fmt.Sprintf("focus %q", clipShortCU(req.Text, 40))
	}
	return req.Action
}

// ---------- Several steps in one call ----------

// deskStep is one entry of the actions list; open_url and wait are steps too.
type deskStep struct {
	Req TermDesktopInputReq
	URL string
	Ms  int
}

var deskStepActions = map[string]bool{
	"click": true, "double_click": true, "right_click": true, "move": true, "drag": true, "type": true,
	"key": true, "scroll": true, "open_app": true, "open_url": true, "wait": true, "mousedown": true, "mouseup": true,
	"focus": true,
}

func deskSteps(v any) ([]deskStep, error) {
	if v == nil {
		return nil, nil
	}
	var list []any
	switch t := v.(type) {
	case []any:
		list = t
	case []map[string]any:
		for _, m := range t {
			list = append(list, m)
		}
	case string:
		if strings.TrimSpace(t) == "" {
			return nil, nil
		}
		return nil, errors.New("actions must be a JSON list of steps, not a string")
	default:
		return nil, errors.New("actions must be a list of steps")
	}
	if len(list) > deskMaxSteps {
		return nil, fmt.Errorf("at most %d steps in one actions list (got %d)", deskMaxSteps, len(list))
	}
	out := make([]deskStep, 0, len(list))
	for i, it := range list {
		m, ok := it.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("step %d is not an object", i+1)
		}
		act := strings.ToLower(strings.TrimSpace(tools.ArgS(m, "action")))
		if !deskStepActions[act] {
			return nil, fmt.Errorf("step %d: unknown action %q (use click, double_click, right_click, move, drag, type, key, scroll, open_app, open_url, focus or wait)", i+1, act)
		}
		st := deskStep{Req: deskReq(act, m)}
		switch act {
		case "open_url":
			st.URL = firstNonEmpty(strings.TrimSpace(tools.ArgS(m, "url")), strings.TrimSpace(tools.ArgS(m, "text")))
		case "focus":
			st.Req.Text = firstNonEmpty(strings.TrimSpace(tools.ArgS(m, "window")), firstNonEmpty(strings.TrimSpace(tools.ArgS(m, "title")), strings.TrimSpace(tools.ArgS(m, "text"))))
			if st.Req.Text == "" {
				return nil, fmt.Errorf("step %d: focus needs window (part of the window's title)", i+1)
			}
		case "wait":
			st.Ms = tools.ArgI(m, "ms", 500)
			if st.Ms < 0 {
				st.Ms = 0
			}
			if st.Ms > 10000 {
				st.Ms = 10000
			}
		}
		out = append(out, st)
	}
	return out, nil
}

// deskStepPause is how long a step lets the desktop react before the next one.
func deskStepPause(act string) time.Duration {
	switch act {
	case "open_app":
		return 700 * time.Millisecond
	case "click", "double_click", "right_click", "key", "drag":
		return 150 * time.Millisecond
	case "type", "scroll":
		return 60 * time.Millisecond
	}
	return 20 * time.Millisecond
}

// deskRunSteps runs the steps in order with no screenshot between them. It stops at the first step
// that fails and says which one.
func deskRunSteps(ctx context.Context, id string, steps []deskStep) (int, []string) {
	var notes []string
	for i, st := range steps {
		if ctx.Err() != nil || cuHaltedFor(id) {
			notes = append(notes, fmt.Sprintf("Stopped before step %d.", i+1))
			return i, notes
		}
		act := st.Req.Action
		switch act {
		case "wait":
			deskPause(time.Duration(st.Ms) * time.Millisecond)
			continue
		case "open_url":
			used, err := deskOps.OpenURL(ctx, id, st.URL)
			if err != nil {
				notes = append(notes, fmt.Sprintf("Step %d (open_url) failed: %v. Later steps did not run.", i+1, err))
				return i, notes
			}
			notes = append(notes, fmt.Sprintf("Step %d: opened %s in %s.", i+1, clipShortCU(st.URL, 60), used))
			continue
		}
		req := st.Req
		req.NoFrame = true
		if act == "focus" {
			// Held-out desktop jobs (5 Dec 2026): a Mousepad window behind the welcome terminal could not be reached;
			// clicks landed on the terminal. focus raises the window whose title holds the words.
			w, err := deskFindWindow(deskOps.Windows(id), req.Text)
			if err != nil {
				notes = append(notes, fmt.Sprintf("Step %d (focus) failed: %v. Later steps did not run.", i+1, err))
				return i, notes
			}
			req.Text = w.Title
		}
		var before []deskWin
		if act == "open_app" {
			before = deskOps.Windows(id)
		}
		if r := deskOps.Input(id, req); !r.OK {
			notes = append(notes, fmt.Sprintf("Step %d (%s) failed: %s. Later steps did not run.", i+1, deskDetail(st.Req), r.Error))
			return i, notes
		}
		deskPause(deskStepPause(act))
		if act == "open_app" {
			// A program opened behind another window is out of reach of clicks: raise its window once it shows.
			deskRaiseNew(ctx, id, before)
		}
	}
	return len(steps), notes
}

// deskFindWindow is the open window whose title holds want (case-insensitive; an exact title wins).
func deskFindWindow(wins []deskWin, want string) (deskWin, error) {
	w := strings.ToLower(strings.TrimSpace(want))
	var hit []deskWin
	for _, x := range wins {
		if strings.ToLower(x.Title) == w {
			return x, nil
		}
		if strings.Contains(strings.ToLower(x.Title), w) {
			hit = append(hit, x)
		}
	}
	if len(hit) > 0 {
		return hit[0], nil
	}
	var names []string
	for _, x := range wins {
		names = append(names, strconv.Quote(x.Title))
	}
	if len(names) == 0 {
		return deskWin{}, fmt.Errorf("no window's title holds %q; no windows are open", want)
	}
	return deskWin{}, fmt.Errorf("no window's title holds %q; open windows: %s", want, strings.Join(names, ", "))
}

// deskRaiseTries is how many times (250 ms apart) open_app looks for the new window before moving on.
var deskRaiseTries = 12

// deskRaiseNew waits up to deskRaiseTries looks for a window that wasn't in before and raises it when it isn't focused.
func deskRaiseNew(ctx context.Context, id string, before []deskWin) {
	for try := 0; try < deskRaiseTries && ctx.Err() == nil; try++ {
		after := deskOps.Windows(id)
		seen := map[string]int{}
		for _, w := range before {
			seen[w.Title]++
		}
		for _, w := range after {
			if seen[w.Title] > 0 {
				seen[w.Title]--
				continue
			}
			if !w.Focused {
				deskOps.Input(id, TermDesktopInputReq{Action: "focus", Text: w.Title, NoFrame: true})
				deskPause(deskStepPause("click"))
			}
			return
		}
		deskPause(250 * time.Millisecond)
	}
}

// ---------- Looking at the screen only when it helps ----------

type deskSeen struct {
	mu     sync.Mutex
	thumb  []uint8 // 32x18 luminance of the last frame a model looked at
	sent   uint64  // frame key of the last picture the chat model got
	answer map[string]string
	order  []string
}

var deskSeenBy sync.Map // instanceID -> *deskSeen

func deskSeenFor(id string) *deskSeen {
	v, _ := deskSeenBy.LoadOrStore(id, &deskSeen{answer: map[string]string{}})
	return v.(*deskSeen)
}

func deskForget(id string) { deskSeenBy.Delete(id); webForget(id) }

func (s *deskSeen) get(key string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.answer[key]
	return t, ok
}

func (s *deskSeen) put(key, text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.answer[key]; !ok {
		s.order = append(s.order, key)
	}
	s.answer[key] = text
	for len(s.order) > 32 {
		delete(s.answer, s.order[0])
		s.order = s.order[1:]
	}
}

func (s *deskSeen) saw(thumb []uint8) {
	s.mu.Lock()
	s.thumb = thumb
	s.mu.Unlock()
}

// bigChange: no model has looked yet, or more than deskBigChange of the thumbnail changed.
func (s *deskSeen) bigChange(thumb []uint8) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return deskChangedALot(s.thumb, thumb)
}

func deskChangedALot(old, cur []uint8) bool {
	if len(old) == 0 || len(old) != len(cur) {
		return true
	}
	n := 0
	for i := range cur {
		d := int(cur[i]) - int(old[i])
		if d < 0 {
			d = -d
		}
		if d > 24 {
			n++
		}
	}
	return float64(n) > deskBigChange*float64(len(cur))
}

// deskThumb is a 32x18 luminance thumbnail, enough to tell a new window or page from a typed letter.
func deskThumb(img image.Image) []uint8 {
	t := screen.Fit(img, 32)
	b := t.Bounds()
	out := make([]uint8, 0, b.Dx()*b.Dy())
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := t.At(x, y).RGBA()
			out = append(out, uint8((299*(r>>8)+587*(g>>8)+114*(bl>>8))/1000))
		}
	}
	return out
}

func deskFrameKey(raw []byte) uint64 {
	h := fnv.New64a()
	_, _ = h.Write(raw)
	return h.Sum64()
}

// deskVisionJPEG is the smaller picture a model looks at (960 px wide, quality 60).
func deskVisionJPEG(img image.Image) []byte {
	small := screen.Fit(img, deskVisionW)
	b, err := screen.JPEG(small, deskVisionQ)
	if err != nil {
		return nil
	}
	return b
}

const deskScaleNote = "The picture is the 1280x720 screen itself: x,y in the picture are the x,y to click."

type deskNoDescribeKey struct{}

// withDeskNoDescribe marks a call whose screen is never sent to a second model (the pure chat's screen tools).
func withDeskNoDescribe(ctx context.Context) context.Context {
	return context.WithValue(ctx, deskNoDescribeKey{}, true)
}

func deskNoDescribe(ctx context.Context) bool {
	b, _ := ctx.Value(deskNoDescribeKey{}).(bool)
	return b
}

// deskLook decides whether a model looks at this frame and returns what goes into the tool result.
func deskLook(ctx context.Context, a *App, id, act, question string, frame TermDesktopFrameResp) string {
	if a.cfg == nil || a.prefs.Vision.Off || a.prefs.Vision.NoPixels || frame.ImgB64 == "" {
		return ""
	}
	raw, err := base64.StdEncoding.DecodeString(frame.ImgB64)
	if err != nil {
		return ""
	}
	img, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		return ""
	}
	st := deskSeenFor(id)
	thumb := deskThumb(img)
	key := deskFrameKey(raw)
	big := st.bigChange(thumb) || (deskNoDescribe(ctx) && tools.SinkOf(ctx) != nil) // the pure chat sees every change
	if act != "screenshot" && question == "" && !big {
		return "\nScreen: a small change since a model last looked, so it wasn't described (the window list is current). To look, pass question=\"…\" or use action=screenshot."
	}
	q := question
	if q == "" {
		q = deskDefaultLook
	}

	if sink := tools.SinkOf(ctx); sink == nil && deskNoDescribe(ctx) {
		return "" // Stage 9 (pure_screen.go): no other model is asked to describe the screen
	}
	// The chat model can see: it gets the picture with this result, no separate vision call.
	if sink := tools.SinkOf(ctx); sink != nil {
		st.mu.Lock()
		same := st.sent == key
		st.mu.Unlock()
		if same && question == "" {
			return "\nScreen: unchanged since the last screenshot you saw."
		}
		small := deskVisionJPEG(img)
		if small == nil {
			return ""
		}
		f, err := os.CreateTemp("", "argus-desk-*.jpg")
		if err == nil {
			_, werr := f.Write(small)
			f.Close()
			if werr == nil {
				sink.Add(tools.Image{Path: f.Name(), Mime: "image/jpeg", Caption: "Screenshot of " + frame.Name + " after this distro_desktop call. " + deskScaleNote})
				st.mu.Lock()
				st.sent = key
				st.mu.Unlock()
				st.saw(thumb)
				line := "\n[Screenshot attached: you see it right after this result. " + deskScaleNote + "]"
				if question != "" {
					line += "\nLook for: " + question
				}
				return line
			}
			os.Remove(f.Name())
		}
	}

	ckey := strconv.FormatUint(key, 16) + "|" + q
	if ans, ok := st.get(ckey); ok {
		st.saw(thumb)
		return "\n[Screen unchanged since it was last described]:\n" + ans
	}
	small := deskVisionJPEG(img)
	if small == nil {
		return ""
	}
	vctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	ans, model, verr := deskDescribe(vctx, a.cfg, small, "This is an isolated 1280x720 Linux desktop ("+frame.Name+"). "+q+" "+deskScaleNote)
	if verr != nil {
		return fmt.Sprintf("\n[Note: visual description unavailable: %v — the window list above is current; inspect with terminal_env (xdotool, xwininfo) if needed]", verr)
	}
	st.put(ckey, ans)
	st.saw(thumb)
	return fmt.Sprintf("\n[Screen view (%s)]:\n%s", model, ans)
}

// ---------- Window list (cheap text after every action) ----------

// deskWindowsScript prints one line per named, visible window: focused, x, y, w, h, title (tab separated).
const deskWindowsScript = `a=$(xdotool getactivewindow 2>/dev/null)
for w in $(xdotool search --onlyvisible --name . 2>/dev/null); do
 n=$(xdotool getwindowname "$w" 2>/dev/null) || continue
 [ -n "$n" ] || continue
 X=0; Y=0; WIDTH=0; HEIGHT=0
 eval "$(xdotool getwindowgeometry --shell "$w" 2>/dev/null | grep -E '^(X|Y|WIDTH|HEIGHT)=[0-9-]+$')"
 f=0; [ "$w" = "$a" ] && f=1
 printf '%s\t%s\t%s\t%s\t%s\t%s\n' "$f" "$X" "$Y" "$WIDTH" "$HEIGHT" "$n"
done`

func deskParseWindows(out string) []deskWin {
	var wins []deskWin
	seen := map[string]bool{}
	for _, ln := range strings.Split(out, "\n") {
		f := strings.SplitN(strings.TrimRight(ln, "\r"), "\t", 6)
		if len(f) != 6 {
			continue
		}
		title := strings.TrimSpace(f[5])
		if title == "" || strings.EqualFold(title, "tint2") || strings.EqualFold(title, "openbox") {
			continue
		}
		w := deskWin{Title: title, Focused: f[0] == "1"}
		w.X, _ = strconv.Atoi(f[1])
		w.Y, _ = strconv.Atoi(f[2])
		w.W, _ = strconv.Atoi(f[3])
		w.H, _ = strconv.Atoi(f[4])
		if w.W < 40 || w.H < 20 { // tool tips, hidden helpers
			continue
		}
		k := fmt.Sprintf("%s|%d|%d", title, w.X, w.Y)
		if seen[k] {
			continue
		}
		seen[k] = true
		wins = append(wins, w)
	}
	return wins
}

func deskFormatWindows(wins []deskWin) string {
	if len(wins) == 0 {
		return ""
	}
	// Focused window first, then at most 9 others.
	var parts []string
	for _, w := range wins {
		if w.Focused {
			parts = append(parts, fmt.Sprintf("focused: %q at %d,%d %dx%d", clipShortCU(w.Title, 80), w.X, w.Y, w.W, w.H))
		}
	}
	n := 0
	for _, w := range wins {
		if w.Focused || n >= 9 {
			continue
		}
		n++
		parts = append(parts, fmt.Sprintf("%q at %d,%d %dx%d", clipShortCU(w.Title, 60), w.X, w.Y, w.W, w.H))
	}
	return "Windows: " + strings.Join(parts, " · ")
}

// ---------- The real desktop ----------

type appDesk struct{}

func (appDesk) Check(id string) error { return theApp.termDesktopRejectHost(id) }
func (appDesk) Start(id string) TermDesktopFrameResp {
	return theApp.TermDesktopStart(id)
}
func (appDesk) Frame(id string) TermDesktopFrameResp { return theApp.TermDesktopFrame(id) }
func (appDesk) Input(id string, req TermDesktopInputReq) TermDesktopFrameResp {
	return theApp.TermDesktopInput(id, req)
}

func (appDesk) Windows(id string) []deskWin {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, _, err := termRunDesktopCmd(ctx, termInstanceRootfs(id), termInstanceTmp(id), id, deskWindowsScript)
	if err != nil && strings.TrimSpace(out) == "" {
		return nil
	}
	return deskParseWindows(out)
}

// deskNormalizeURL adds https:// to a bare host and refuses anything that isn't a web address.
func deskNormalizeURL(raw string) (string, error) {
	u := strings.TrimSpace(raw)
	if u == "" {
		return "", errors.New("url is required for open_url (e.g. github.com)")
	}
	if strings.ContainsAny(u, " \t\r\n") {
		return "", errors.New("the url has spaces in it")
	}
	low := strings.ToLower(u)
	if !strings.Contains(low, "://") && !strings.HasPrefix(low, "about:") {
		u = "https://" + u
	}
	p, err := url.Parse(u)
	if err != nil {
		return "", fmt.Errorf("not a web address: %s", raw)
	}
	switch strings.ToLower(p.Scheme) {
	case "http", "https":
		if p.Host == "" {
			return "", fmt.Errorf("not a web address: %s", raw)
		}
	case "about":
	case "file":
		// QA 2026-12-10: the browser tool reads a page's text into the chat, so file:// on a key, token or
		// browser-login store was a way round the shell's ask-first rule for them.
		if fp, err := url.PathUnescape(p.Path); err == nil && tools.SecretPath(filepath.FromSlash(fp)) {
			return "", errors.New("refused: that file holds keys or passwords, and the browser doesn't open it. Use file_read, which asks the user first")
		}
	default:
		return "", fmt.Errorf("open_url opens web pages (http or https), not %s:", p.Scheme)
	}
	return u, nil
}

type deskBrowser struct {
	Name  string   // shown in the result
	Bins  []string // inside the rootfs
	Cmd   string   // %s = the quoted URL
	Title string   // what its window title carries
}

var deskBrowsers = []deskBrowser{
	{"Firefox", []string{"usr/bin/firefox", "usr/lib/firefox/firefox", "usr/local/bin/firefox"}, "firefox --new-tab %s", "Firefox"},
	{"Firefox ESR", []string{"usr/bin/firefox-esr"}, "firefox-esr --new-tab %s", "Firefox"},
	{"Chromium", []string{"usr/bin/chromium", "usr/bin/chromium-browser", "usr/lib/chromium/chromium"}, "$(command -v chromium || command -v chromium-browser) --no-sandbox --disable-gpu --test-type --hide-crash-restore-bubble --no-first-run --no-default-browser-check --disable-dev-shm-usage %s", "Chromium"},
	{"Chrome", []string{"usr/bin/google-chrome", "usr/bin/google-chrome-stable"}, "$(command -v google-chrome || command -v google-chrome-stable) --no-sandbox --no-first-run --no-default-browser-check --disable-dev-shm-usage %s", "Chrome"},
	{"Falkon", []string{"usr/bin/falkon"}, "QTWEBENGINE_DISABLE_SANDBOX=1 QTWEBENGINE_CHROMIUM_FLAGS=--no-sandbox falkon %s", "Falkon"},
	{"Epiphany", []string{"usr/bin/epiphany", "usr/bin/epiphany-browser"}, "$(command -v epiphany || command -v epiphany-browser) %s", ""},
}

func deskFindBrowser(rf string) *deskBrowser {
	for i := range deskBrowsers {
		for _, b := range deskBrowsers[i].Bins {
			if st, err := os.Stat(filepath.Join(rf, b)); err == nil && !st.IsDir() {
				return &deskBrowsers[i]
			}
		}
	}
	return nil
}

func (appDesk) OpenURL(ctx context.Context, id, rawURL string) (string, error) {
	a := theApp
	u, err := deskNormalizeURL(rawURL)
	if err != nil {
		return "", err
	}
	if fr := a.TermDesktopFrame(id); !fr.OK {
		if fr = a.TermDesktopStart(id); !fr.OK {
			return "", errors.New(fr.Error)
		}
	}
	rf, tmp := termInstanceRootfs(id), termInstanceTmp(id)
	if name, _ := webChromium(rf, webPort(id)); name != "" { // the same browser distro_browser drives
		if s, err := webSession(ctx, id); err == nil {
			if _, _, err := webDo(ctx, s, "open", map[string]any{"url": u}); err == nil {
				return name, nil
			}
		}
	}
	b := deskFindBrowser(rf)
	if b == nil {
		inst, _ := a.termReadInstanceMeta(id)
		ictx, cancel := context.WithTimeout(ctx, 6*time.Minute)
		ierr := a.deskEnsureApps(ictx, inst)
		cancel()
		if b = deskFindBrowser(rf); b == nil {
			if ierr == nil {
				ierr = errors.New("no browser package for this distro")
			}
			return "", fmt.Errorf("no web browser is installed in %s and installing one failed: %v", id, ierr)
		}
	}
	if err := termLaunchDesktopApp(rf, tmp, id, fmt.Sprintf(b.Cmd, termShellQuote(u))); err != nil {
		return "", err
	}
	mgr := getTermMgr()
	mgr.mu.Lock()
	dp := mgr.desktops[id]
	mgr.mu.Unlock()
	termNudgeDesktopStream(dp)

	// Wait for the browser's window to have focus (a first Firefox start takes a few seconds),
	// then for the page to stop changing.
	host := ""
	if p, err := url.Parse(u); err == nil {
		host = strings.TrimPrefix(strings.ToLower(p.Hostname()), "www.")
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) && ctx.Err() == nil {
		deskPause(300 * time.Millisecond)
		if deskBrowserUp(appDesk{}.Windows(id), b.Title, host) {
			break
		}
	}
	var last uint64
	settle := time.Now().Add(6 * time.Second)
	for time.Now().Before(settle) && ctx.Err() == nil && dp != nil {
		deskPause(400 * time.Millisecond)
		_, h, _, err := termCaptureDesktopJPEG(dp, rf, tmp, id, false)
		if err == nil && h != 0 && h == last {
			break
		}
		last = h
	}
	return b.Name, ctx.Err()
}

// deskBrowserUp: the focused window is the browser (its name or the page's host is in the title).
func deskBrowserUp(wins []deskWin, title, host string) bool {
	for _, w := range wins {
		if !w.Focused {
			continue
		}
		t := strings.ToLower(w.Title)
		if (title != "" && strings.Contains(t, strings.ToLower(title))) || (host != "" && strings.Contains(t, strings.SplitN(host, ".", 2)[0])) {
			return true
		}
	}
	return false
}

// ---------- Apps baked in, desktops started ahead ----------

var deskAppsLocks sync.Map // instanceID -> *sync.Mutex

// deskEnsureApps installs the distro's common desktop apps (a web browser) once per instance, so a
// task never spends minutes installing one in the terminal. Already there = nothing to do.
func (a *App) deskEnsureApps(ctx context.Context, inst TermInstance) error {
	rf := termInstanceRootfs(inst.ID)
	stamp := filepath.Join(rf, deskAppsStampFile)
	if _, err := os.Stat(stamp); err == nil {
		return nil
	}
	v, _ := deskAppsLocks.LoadOrStore(inst.ID, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	defer mu.Unlock()
	if _, err := os.Stat(stamp); err == nil {
		return nil
	}
	if deskFindBrowser(rf) != nil {
		_ = os.WriteFile(stamp, []byte(time.Now().Format(time.RFC3339)), 0o644)
		return nil
	}
	spec := termFindDistroSpec(inst.DistroID)
	if spec == nil || spec.DesktopAppsCmd == "" {
		return fmt.Errorf("%s has no desktop apps: only Debian computers do. Make a new computer (it will be Debian)", inst.Name)
	}
	out, code, err := termRunPkg(ctx, rf, termInstanceTmp(inst.ID), inst.ID, spec.DesktopAppsCmd, nil)
	if err != nil || code != 0 {
		return fmt.Errorf("installing the browser failed (%d): %s", code, clipShortCU(strings.TrimSpace(deskTail(out, 3)), 200))
	}
	_ = os.WriteFile(stamp, []byte(time.Now().Format(time.RFC3339)), 0o644)
	return nil
}

func deskTail(s string, n int) string {
	ls := strings.Split(strings.TrimSpace(s), "\n")
	if len(ls) > n {
		ls = ls[len(ls)-n:]
	}
	return strings.Join(ls, " · ")
}

// deskShouldPrewarm: start an instance's desktop ahead only on Linux with bwrap, for an instance whose
// desktop is already installed (never a first-time install in the background) and that isn't frozen.
func deskShouldPrewarm(id, goos, isolator string, installed bool, state string) bool {
	return id != "" && id != "host" && goos == "linux" && isolator != "" && installed && state != "frozen"
}

var (
	deskPrewarming sync.Map // instanceID -> struct{}
	deskPrewarmOff bool     // tests
)

// deskPrewarm starts Xvfb + Openbox in the background when an instance is picked or started, and
// installs the common apps if this desktop predates them.
func (a *App) deskPrewarm(id string) {
	if a == nil || deskPrewarmOff {
		return
	}
	inst, ok := a.termReadInstanceMeta(id)
	if !ok {
		return
	}
	_, serr := os.Stat(filepath.Join(termInstanceRootfs(id), termDesktopStampFile))
	if !deskShouldPrewarm(id, runtime.GOOS, termIsolator(), serr == nil, inst.State) {
		return
	}
	if _, busy := deskPrewarming.LoadOrStore(id, struct{}{}); busy {
		return
	}
	go func() {
		defer deskPrewarming.Delete(id)
		if fr := a.TermDesktopStart(id); !fr.OK {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		_ = a.deskEnsureApps(ctx, inst)
	}()
}

// ---------- Can the chat model see? ----------

// deskSeesOverride lets tests say whether the chat model sees.
var deskSeesOverride func() bool

// chatModelSees says whether this turn's chat model takes pictures, so a tool's screenshot can go to
// it directly. Unsure (Auto in Argus Cloud, no live list yet) counts as no: the tool then asks a
// vision model as before.
func (a *App) chatModelSees() bool {
	if a == nil || a.cfg == nil || a.prefs.Vision.Off || a.prefs.Vision.NoPixels || a.cfg.PrivateVision {
		return false
	}
	if deskSeesOverride != nil {
		return deskSeesOverride()
	}
	if ts := llm.Targets(a.cfg, true); len(ts) > 0 {
		return llm.Info(ts[0].Provider, ts[0].Model).Vision
	}
	return false
}

// ---------- Screenshots on the next request ----------

// withViews puts the screenshots tools handed over after the tool results, as one picture message.
// It is only in this request (never saved), and its text says it comes from the tool, not the user.
func withViews(msgs []llm.Message, view []tools.Image) []llm.Message {
	if len(view) == 0 {
		return msgs
	}
	var caps []string
	var att []llm.Attach
	for _, v := range view {
		if _, err := os.Stat(v.Path); err != nil {
			continue
		}
		caps = append(caps, v.Caption)
		att = append(att, llm.Attach{Kind: "image", Path: v.Path, Send: v.Path, Name: filepath.Base(v.Path), Mime: v.Mime, Note: "tool screenshot"})
	}
	if len(att) == 0 {
		return msgs
	}
	out := append([]llm.Message(nil), msgs...)
	return append(out, llm.Message{Role: "user", Content: "[Tool picture, not a message from the user] " + strings.Join(caps, " "), Attach: att})
}

func dropViews(view []tools.Image) {
	for _, v := range view {
		if v.Path != "" {
			_ = os.Remove(v.Path)
		}
	}
}
