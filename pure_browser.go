package main

// 0.40.0 the built-in browser in the pure chat (Finn, 4 Dec 2026: "A browser task. Create the plan" → a made-up plan
// about typing into the address bar and fake fetch code; on "Okay go ahead" one fetch_page that didn't run, then
// "the browser … doesn't have an explicit DevTools feature … you can open the page in your regular browser").
//
// Why it happened: the pure chat sent no browser tool at all (pureSet stopped at memory), and its system line said
// "Nothing else is connected: you can't see the user's screen or open a browser window." So the model had nothing
// real to plan with, invented steps, then told the user to do it.
//
// Now the chat sends one tool, browser, which drives Argus's built-in browser (browser_app.go: the native webview, or
// Chrome over CDP): open, read, click, type, key, scroll, back/forward/reload, tabs, screenshot and eval (JavaScript
// in the page). The system line names it. Its description says, as the one line of guidance Finn asked for, that a
// request that names no site or action gets one short question first. Results are facts; a failed step says what
// still works (read again, open again, fetch_page), so a model retries instead of handing the work back.

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

var pureBrowserOn = true

const pureBrowserName = "browser"

// pureBrowserActs are the actions, and which of them change a page (they ask in Ask and Auto, and don't run in Plan).
var pureBrowserActs = map[string]bool{"open": false, "read": false, "scroll": false, "back": false, "forward": false,
	"reload": false, "tabs": false, "screenshot": false, "click": true, "type": true, "key": true, "eval": true}

func pureBrowserTool() llm.Tool {
	acts := []string{"open", "read", "click", "type", "key", "scroll", "back", "forward", "reload", "tabs", "screenshot", "eval"}
	return pureTool(pureBrowserName, "Drive "+brand.NAME+"'s built-in web browser, which the user watches live: open a page, read it as text with numbered elements, click or type by number, press keys, scroll, go back, list or switch tabs, take a screenshot, or eval JavaScript in the page (read or change the DOM, e.g. document.title = 'x'). "+
		"Each action returns the page's text and elements after it. Sign-ins made in it stay in it. When the user hasn't said which site or what to do there, ask them that in one short question before you open anything.",
		map[string]any{
			"action":    map[string]any{"type": "string", "enum": acts},
			"url":       str("Address for open, e.g. example.com"),
			"ref":       num("Element number from the page text (click, type, scroll); tab number for tabs"),
			"text":      str("Text for type (replaces the field), or the option to pick in a dropdown"),
			"submit":    boolSchema("With type: press Enter afterwards"),
			"key":       str("For key: Enter, Tab, Escape, Backspace, ArrowDown…"),
			"direction": str("For scroll: down (default), up, top, bottom"),
			"full":      boolSchema("With read: the whole page"),
			"script":    str("For eval: JavaScript; its value comes back as JSON"),
		}, "action")
}

// pureBrowserAliases: names other agents use for a browser tool (normalised).
var pureBrowserAliases = map[string]string{
	"browser": pureBrowserName, "webbrowser": pureBrowserName, "browseruse": pureBrowserName, "browseraction": pureBrowserName,
	"browsernavigate": pureBrowserName, "navigate": pureBrowserName, "browserclick": pureBrowserName, "browsertype": pureBrowserName,
	"browsersnapshot": pureBrowserName, "browserread": pureBrowserName, "browserscreenshot": pureBrowserName,
	"browsereval": pureBrowserName, "browserevaluate": pureBrowserName, "evaluatejs": pureBrowserName, "executejs": pureBrowserName,
	"playwright": pureBrowserName, "puppeteer": pureBrowserName, "chrome": pureBrowserName, "devtools": pureBrowserName,
}

// pureBrowserArgsFor maps a call by another name (browser_navigate {url}, browser_click {ref}) onto {action,…}.
func pureBrowserArgsFor(alias, raw string) string {
	m := map[string]any{}
	if json.Unmarshal([]byte(raw), &m) != nil || m == nil {
		m = map[string]any{}
	}
	act, _ := m["action"].(string)
	act = strings.ToLower(strings.TrimSpace(act))
	if act == "" {
		switch {
		case strings.Contains(alias, "navigate") || strings.Contains(alias, "open"):
			act = "open"
		case strings.Contains(alias, "click"):
			act = "click"
		case strings.Contains(alias, "type"):
			act = "type"
		case strings.Contains(alias, "screenshot"):
			act = "screenshot"
		case strings.Contains(alias, "eval") || strings.Contains(alias, "js") || alias == "devtools":
			act = "eval"
		case m["url"] != nil:
			act = "open"
		case m["script"] != nil || m["code"] != nil || m["expression"] != nil:
			act = "eval"
		default:
			act = "read"
		}
	}
	switch act {
	case "navigate", "goto", "go", "visit":
		act = "open"
	case "snapshot", "get_text", "content", "text":
		act = "read"
	case "js", "evaluate", "execute", "execute_script", "run_js", "javascript":
		act = "eval"
	case "press":
		act = "key"
	}
	m["action"] = act
	if act == "eval" && m["script"] == nil {
		for _, k := range []string{"code", "expression", "js", "function"} {
			if v, ok := m[k]; ok {
				m["script"] = v
				break
			}
		}
	}
	b, _ := json.Marshal(m)
	return string(b)
}

// pureBrowserStill is added to a failed result: the facts a model needs to try again instead of giving up.
const pureBrowserStill = "The browser is still open. read shows the page as it is now, open loads an address again, eval runs JavaScript in the page, and fetch_page reads a public page without the browser."

// pureBrowserRun runs one browser call under the approval switch.
func (a *App) pureBrowserRun(ctx context.Context, s *session, c llm.ToolCall) string {
	m := map[string]any{}
	_ = json.Unmarshal([]byte(c.Function.Arguments), &m)
	act, _ := m["action"].(string)
	act = strings.ToLower(strings.TrimSpace(act))
	changes, known := pureBrowserActs[act]
	if !known {
		return "Not run: the browser has no action " + act + ". Actions: open, read, click, type, key, scroll, back, forward, reload, tabs, screenshot, eval."
	}
	if changes && a.workMode() == "plan" {
		return "Not run: the chat is in Plan mode, where the browser only opens and reads pages. Nothing was clicked or typed."
	}
	if changes && a.approval() != "autopilot" {
		if h := pureHeld(ctx, "Not run:"); h != "" {
			return h
		}
		detail := act
		switch act {
		case "eval":
			detail = tools.ArgS(m, "script")
		case "type":
			detail = "Type into element " + tools.ArgS(m, "ref") + ": " + tools.ArgS(m, "text")
		case "click":
			detail = "Click element " + tools.ArgS(m, "ref")
		case "key":
			detail = "Press " + tools.ArgS(m, "key")
		}
		if a.pureChoiceWith(ctx, "Use the browser?", detail, "This acts on the page in the built-in browser.", "", map[string]any{"kind": "browser"}) == 0 {
			if ctx.Err() != nil {
				return "Not run: the turn was stopped."
			}
			pureDeclinedAs(ctx, detail, "a browser action")
			return "Not run: the user declined this browser action."
		}
	}
	env := *a.tenv(s)
	env.Yolo = true // asked above, or Full access
	var out string
	if pureBrowserHook != nil {
		out = pureBrowserHook(c.Function.Arguments)
	} else {
		out = tools.RunCtx(ctx, &env, pureBrowserName, c.Function.Arguments)
	}
	if strings.HasPrefix(out, "Error") || strings.HasPrefix(out, "Stopped") {
		out = strings.TrimRight(out, "\n") + "\n" + pureBrowserStill
	}
	return capOutput(out, pureOutCap)
}

// pureBrowserHook runs the browser in tests (nil = the real one).
var pureBrowserHook func(args string) string
