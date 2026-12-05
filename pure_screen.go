package main

// Stage 9 (docs/PURE-MODELS.md): the selected Linux instance's desktop comes back to the pure chat as two tools.
// Finn, 5 Dec 2026: "Linux instances only." They are sent only when a Linux instance is the chat's workspace and the
// chat's model takes pictures (a desktop is driven by x,y on a picture; without one there is nothing to aim at). This
// computer's own screen is never one of them.
//
//	screen_look: a picture of the instance's 1280x720 desktop and its open windows (title, position, size, focus).
//	             Starts the desktop when it isn't running. Never asks.
//	screen_act:  steps in order (click, double_click, right_click, move, drag, type, key, scroll, open_app, open_url,
//	             wait; at most 20), then the windows, and a picture when the screen changed a lot. In Ask and Auto
//	             the first call of a turn asks once ("Use the desktop of <instance>?", with the steps on the card);
//	             a yes covers the rest of the turn, a no holds the turn like any other no. Full access runs. Plan
//	             answers "Not done: Plan mode."
//
// They drive the old loop's desktop handler (desk_fast.go: deskTool, the same Xvfb + Openbox desktop the user watches
// on the instance's card, Take over and Stop included). The picture goes to the chat's model right after the result
// (tools.ImageSink), never to a second model: a call with no picture sink gets the windows only.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

var pureScreenOn = true

const (
	pureSLookName = "screen_look"
	pureSActName  = "screen_act"
)

func isPureScreen(name string) bool { return name == pureSLookName || name == pureSActName }

// pureScreenHook stands in for the instance and the desktop handler in tests ("" instance = none selected).
var pureScreenHook *screenHook

type screenHook struct {
	instance, name string
	run            func(ctx context.Context, args map[string]any) string
	windows        func() []deskWin // nil: no window check
}

// pureScreenInstance is the selected Linux instance (id, name), or "" when the chat works on this computer.
func (a *App) pureScreenInstance() (string, string) {
	if pureScreenHook != nil {
		return pureScreenHook.instance, pureScreenHook.name
	}
	ws := a.activeWorkspace()
	if ws == "" || ws == "host" {
		return "", ""
	}
	inst, ok := a.termReadInstanceMeta(ws)
	if !ok {
		return "", ""
	}
	name := inst.Name
	if name == "" {
		name = ws
	}
	return ws, name
}

// withScreen adds the two screen tools when a Linux instance is selected and the model takes pictures.
func (a *App) withScreen(set []llm.Tool) []llm.Tool {
	if !pureScreenOn {
		return set
	}
	if id, _ := a.pureScreenInstance(); id == "" || !a.chatModelSees() {
		return set
	}
	return append(set, pureScreenTools()...)
}

// pureScreenSent is true when the turn sends the screen tools.
func pureScreenSent(sent []llm.Tool) bool { return toolSent(sent, pureSLookName) }

func pureScreenTools() []llm.Tool {
	step := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"action": str("click, double_click, right_click, move, drag, type, key, scroll, open_app, open_url or wait"),
			"x":      num("x on the 1280x720 screen"), "y": num("y on the 1280x720 screen"),
			"to_x": num("drag: x to drop at"), "to_y": num("drag: y to drop at"),
			"text":  str("type: the text"),
			"key":   str("key: Return, Tab, Escape, BackSpace, ctrl+c, alt+F4 …"),
			"delta": num("scroll: clicks, positive down, negative up"),
			"app":   str("open_app: the program to start (xterm, mousepad, firefox …)"),
			"url":   str("open_url: the web address"),
			"ms":    num("wait: milliseconds"),
		},
		"required": []string{"action"},
	}
	return []llm.Tool{
		pureTool(pureSLookName, "Take a picture of the selected Linux instance's desktop (1280x720). Returns its open windows and the picture.", map[string]any{}),
		pureTool(pureSActName, "Do steps on the selected Linux instance's desktop, in order: click, type, press keys, scroll, drag, open a program or a web page. x,y are pixels on the 1280x720 picture. Returns the open windows, and a picture when the screen changed.",
			map[string]any{"steps": map[string]any{"type": "array", "items": step, "description": "At most 20 steps"}}, "steps"),
	}
}

// pureScreenAliases are other agents' names for the two tools (normalised). The old loop's distro_desktop and
// computer-use names take an action argument; pureScreenRun reads it.
var pureScreenAliases = map[string]string{
	"screenlook": pureSLookName, "desktopscreenshot": pureSLookName, "screencapture": pureSLookName,
	"computerscreenshot": pureSLookName, "takedesktopscreenshot": pureSLookName, "lookatscreen": pureSLookName,
	"desktopscreen": pureSLookName, "getscreen": pureSLookName, "viewscreen": pureSLookName,
	"screenact": pureSActName, "distrodesktop": pureSActName, "computer": pureSActName, "computeruse": pureSActName,
	"desktop": pureSActName, "desktopact": pureSActName, "desktopaction": pureSActName, "desktopactions": pureSActName,
	"screenaction": pureSActName, "screenactions": pureSActName, "desktopclick": pureSActName, "desktoptype": pureSActName,
	"mouseclick": pureSActName, "keypress": pureSActName, "presskey": pureSActName,
}

func pureScreenResolve(n string) string { return pureScreenAliases[n] }

// screenSteps reads the steps: a "steps" (or "actions") list, or one step written at the top level
// ({"action": "click", "x": 5, "y": 9}, the old tool's own shape). look is true for a bare screenshot.
func screenSteps(m map[string]any) (steps []any, look bool) {
	for _, k := range []string{"steps", "actions", "step"} {
		switch v := m[k].(type) {
		case []any:
			return v, false
		case map[string]any:
			return []any{v}, false
		case string:
			var l []any
			if json.Unmarshal([]byte(v), &l) == nil {
				return l, false
			}
		}
	}
	act, _ := m["action"].(string)
	act = strings.ToLower(strings.TrimSpace(act))
	switch act {
	case "":
		return nil, false
	case "screenshot", "look", "start":
		return nil, true
	}
	one := map[string]any{}
	for k, v := range m {
		one[k] = v
	}
	if act == "left_click" {
		one["action"] = "click"
	}
	return []any{one}, false
}

// screenStepWords is one line per step for the card ("click 640,60", "type \"hello\"", "key Return").
func screenStepWords(steps []any) string {
	var lines []string
	for _, v := range steps {
		st, _ := v.(map[string]any)
		act, _ := st["action"].(string)
		w := act
		switch act {
		case "click", "double_click", "right_click", "move":
			w = fmt.Sprintf("%s %v,%v", act, st["x"], st["y"])
		case "drag":
			w = fmt.Sprintf("drag %v,%v to %v,%v", st["x"], st["y"], st["to_x"], st["to_y"])
		case "type":
			t, _ := st["text"].(string)
			w = fmt.Sprintf("type %q", clipShortCU(t, 60))
		case "key":
			w = fmt.Sprintf("key %v", st["key"])
		case "scroll":
			w = fmt.Sprintf("scroll %v", st["delta"])
		case "open_app":
			w = fmt.Sprintf("open %v", st["app"])
		case "open_url":
			w = fmt.Sprintf("open %v", st["url"])
		}
		lines = append(lines, w)
	}
	return strings.Join(lines, "\n")
}

// screenOK is the turn's yes to driving the instance's desktop (kept with the turn's declines, so it ends with it).
func screenOK(ctx context.Context, id string) bool {
	d := turnDeclines(ctx)
	return d != nil && d.hosts["desktop:"+id]
}

func screenYes(ctx context.Context, id string) {
	if d := turnDeclines(ctx); d != nil {
		if d.hosts == nil {
			d.hosts = map[string]bool{}
		}
		d.hosts["desktop:"+id] = true
	}
}

func (a *App) pureScreenRun(ctx context.Context, s *session, c llm.ToolCall) string {
	name := c.Function.Name
	not := "Not taken:"
	if name == pureSActName {
		not = "Not done:"
	}
	id, instName := a.pureScreenInstance()
	if id == "" {
		return not + " no Linux instance is selected; the screen tools work on a selected instance's desktop."
	}
	m := parseArgsMap(c.Function.Arguments)
	steps, look := screenSteps(m)
	if name == pureSLookName || look {
		return a.pureScreenDo(ctx, not, map[string]any{"instance_id": id, "action": "screenshot"})
	}
	if len(steps) == 0 {
		return not + " the call had no steps. " + pureSActName + ` takes {"steps": [{"action": "click", "x": 640, "y": 60}, {"action": "type", "text": "hello"}]}.`
	}
	if len(steps) > deskMaxSteps {
		return fmt.Sprintf("%s %d steps; at most %d in one call.", not, len(steps), deskMaxSteps)
	}
	for i, v := range steps {
		st, ok := v.(map[string]any)
		act, _ := st["action"].(string)
		if !ok || !deskStepActions[strings.ToLower(strings.TrimSpace(act))] {
			return fmt.Sprintf("%s step %d has no known action (%v). Actions: click, double_click, right_click, move, drag, type, key, scroll, open_app, open_url, wait.", not, i+1, st["action"])
		}
	}
	if a.workMode() == "plan" {
		return not + " Plan mode."
	}
	if a.approval() != "autopilot" && !screenOK(ctx, id) {
		if h := pureHeld(ctx, not); h != "" {
			return h
		}
		if a.pureChoiceWith(ctx, "Use the desktop of "+instName+"?", screenStepWords(steps),
			"A yes covers this instance's desktop for the rest of this turn.", "", map[string]any{"kind": "desktop"}) == 0 {
			if ctx.Err() != nil {
				return not + " the turn was stopped."
			}
			pureDeclinedAs(ctx, "the desktop of "+instName, "a desktop action")
			return not + " the user declined using the desktop of " + instName + "."
		}
		screenYes(ctx, id)
	}
	apps := screenApps(steps)
	var before []deskWin
	if len(apps) > 0 {
		before = screenWindows(id)
	}
	out := a.pureScreenDo(ctx, not, map[string]any{"instance_id": id, "action": "actions", "actions": steps})
	if len(apps) > 0 && !strings.HasPrefix(out, "Not ") {
		out += screenAppNote(ctx, id, apps, before)
	}
	return out
}

// screenApps are the programs the steps open.
func screenApps(steps []any) []string {
	var apps []string
	for _, v := range steps {
		if st, ok := v.(map[string]any); ok && st["action"] == "open_app" {
			apps = append(apps, fmt.Sprint(st["app"]))
		}
	}
	return apps
}

func screenWindows(id string) []deskWin {
	if pureScreenHook != nil {
		if pureScreenHook.windows == nil {
			return nil
		}
		return pureScreenHook.windows()
	}
	return deskOps.Windows(id)
}

// screenNewWindows are the titles in after that weren't in before (counted, so a second xterm is new).
func screenNewWindows(before, after []deskWin) []string {
	seen := map[string]int{}
	for _, w := range before {
		seen[w.Title]++
	}
	var out []string
	for _, w := range after {
		if seen[w.Title] > 0 {
			seen[w.Title]--
			continue
		}
		out = append(out, w.Title)
	}
	return out
}

// screenAppNote says whether a window opened after open_app: a program that exits at once (no display, a missing
// terminal device) otherwise looks like a step that worked. It waits up to screenAppWait for one.
func screenAppNote(ctx context.Context, id string, apps []string, before []deskWin) string {
	if pureScreenHook != nil && pureScreenHook.windows == nil {
		return ""
	}
	deadline := time.Now().Add(screenAppWait)
	for {
		if n := screenNewWindows(before, screenWindows(id)); len(n) > 0 {
			return "\nNew window: " + strings.Join(n, ", ") + "."
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			break
		}
		select {
		case <-ctx.Done():
		case <-time.After(300 * time.Millisecond):
		}
	}
	return fmt.Sprintf("\nNo new window appeared within %d seconds of opening %s; it may have exited or still be starting.", int(screenAppWait/time.Second), strings.Join(apps, ", "))
}

var screenAppWait = 4 * time.Second

// pureScreenDo runs the old handler with this turn's context (Stop ends it, the picture reaches this turn's sink),
// and turns its result into facts.
func (a *App) pureScreenDo(ctx context.Context, not string, args map[string]any) string {
	ctx = withDeskNoDescribe(ctx)
	var out string
	if pureScreenHook != nil && pureScreenHook.run != nil {
		out = pureScreenHook.run(ctx, args)
	} else {
		out = deskTool(&tools.Env{Ctx: ctx}, args)
	}
	if ctx.Err() != nil || strings.HasPrefix(out, "Stopped: ") {
		return not + " the turn was stopped."
	}
	if strings.HasPrefix(out, "Error: ") {
		return not + " " + strings.TrimPrefix(out, "Error: ")
	}
	if tools.SinkOf(ctx) == nil && args["action"] == "screenshot" {
		out += "\nNo picture: " + a.pureNoPictures()
	}
	return pureScreenFacts(out)
}

// pureScreenFacts takes the old tool's advice out of a result.
func pureScreenFacts(out string) string {
	out = strings.Replace(out, "OK · ", "", 1)
	out = strings.ReplaceAll(out, "Screen: a small change since a model last looked, so it wasn't described (the window list is current). To look, pass question=\"…\" or use action=screenshot.",
		"Screen: a small change since the last picture, so none is attached (the window list is current). "+pureSLookName+" takes one.")
	out = strings.ReplaceAll(out, "after this distro_desktop call", "after this call")
	return out
}
