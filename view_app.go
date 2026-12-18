package main

// open_view: Argus switches the window into one of its views (Design, Memory, Jobs…) by
// itself. Visual work opens Design without asking; other views ask first unless the user
// asked for them. The top bar then shows "DESIGN · Exit", which returns to the chat.

import (
	"sort"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
	wr "github.com/wailsapp/wails/v2/pkg/runtime"
)

// Views open_view can switch to. Each id is one the frontend opens (frontend/dist/views.js LIST, or a
// window.VIEWS page); ci/views.test.js checks every id here against it.
var openableViews = map[string]string{
	"chat": "Chat", "design": "Design", "memory": "Memory", "jobs": "Jobs", "schedule": "Schedule",
	"accounts": "Accounts", "doctor": "Doctor", "settings": "Settings", "router": brand.NAME + "Router", "phone": "Phone",
	"music": "Music", "video": "Video", // v0.19 media_app.go
	"files": "Files", "browser": "Browser", "terminal": "Terminal", "bots": "Bots", "learn": "Learn",
	"archive": "Archive", "skills": "Skills", "usage": "Usage", "postkit": "Post kit",
}

// viewIDs is every id open_view takes, sorted, with chat last.
func viewIDs() []string {
	ids := make([]string, 0, len(openableViews))
	for id := range openableViews {
		if id != "chat" {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return append(ids, "chat")
}

func viewList() string {
	ids := viewIDs()
	return strings.Join(ids[:len(ids)-1], ", ") + " or chat"
}

const openViewLine = "\nVIEWS\n- When a task is visual (a website, a page, a design, 3D, a poster), call open_view with view=design and ask=false. Once the page exists, call it with path=<the page file>: that opens that design and its own chat, and the result says whether the preview actually drew it. Say a design is open, loaded or live only when that result says the preview drew it; otherwise say what it said. For any other view, set ask=true unless the user asked for that view. open_view chat goes back to the plain chat. An image you made or found (a chart, a photo, a render): open_view design with path=<the image> once and put the line it returns in your reply, so it shows in the chat.\n"

// viewEmitHook replaces the window event in tests (nil = the real window).
var viewEmitHook func(view string)

// openViewDesc is open_view's description, shared by the old loop and the pure chat.
var openViewDesc = "Switch " + brand.NAME + "'s window to one of its views: design (live preview for anything visual), files, browser, terminal, memory, jobs, schedule, accounts (connections, logins, API keys, MCP), doctor, settings, skills, usage, router (" + brand.NAME + "Router: models and keys), or chat to go back; and the apps the user added from Extensions: music and video (the players), bots, learn, archive, postkit (captions, hashtags and crops for a post), phone (" + brand.NAME + " Link: pair the Android phone). Visual work: ask=false. Other views: ask=true unless the user asked for that view."

// viewOff, when set, says why a view can't be opened now ("" = it can): an app the user hasn't added (storeapps_app.go).
var viewOff func(view string) string

// openView validates the request, asks when needed, and tells the UI. It returns the
// tool result for the model.
func openView(view, reason string, ask bool, confirm func(title, detail string) bool, emit func(string)) string {
	view = strings.ToLower(strings.TrimSpace(view))
	name, ok := openableViews[view]
	if !ok {
		return "Error: unknown view " + view + ". Use one of: " + viewList() + "."
	}
	if viewOff != nil {
		if why := viewOff(view); why != "" {
			return "Not opened: " + why
		}
	}
	if emit == nil {
		return "Error: there is no window to switch here."
	}
	if ask && confirm != nil && view != "chat" {
		detail := strings.TrimSpace(reason)
		if !confirm("Switch to "+name+"?", detail) {
			return "The user stayed in the chat."
		}
	}
	emit(view)
	if view == "chat" {
		return "Back in the chat."
	}
	return "Opened " + name + ". The user can press Exit to return to the chat."
}

func init() {
	tools.Register("open_view", openViewDesc,
		[][3]string{{"view", "string", viewList()}, {"ask", "boolean", "Ask the user before switching"}, {"reason", "string", "One short line shown when asking"}, {"close", "boolean", "Close that view (its window) instead of opening it"}, {"path", "string", "design only: the page file to put on screen (opens that design and its own chat). Without it, the design this chat last worked on. An image file (a chart, a photo) is shown in the chat instead."}},
		[]string{"view"}, func(e *tools.Env, args map[string]any) string {
			a := theApp
			// close=true closes the view, as in the pure chat (pure_views.go closeViewRun). Closing loses nothing, so it never asks.
			if tools.ArgB(args, "close") {
				if a == nil {
					return "Not closed: there is no window here."
				}
				// The old loop has no browser_tabs tool, so its result doesn't point at one.
				return strings.Replace(a.closeViewRun(args), " ("+pureBTabsName+" lists and closes them)", "", 1)
			}
			var emit func(string)
			if a != nil && a.ctx != nil {
				emit = func(v string) { wr.EventsEmit(a.ctx, "view:open", v) }
			}
			if viewEmitHook != nil {
				emit = viewEmitHook
			}
			// 0.26.2: open_view design opens the design itself and reports what the preview drew (design_open.go).
			if strings.EqualFold(strings.TrimSpace(tools.ArgS(args, "view")), "design") && emit != nil && a != nil {
				conv := ""
				if e != nil && e.Conv != nil {
					conv = strings.TrimPrefix(e.Conv(), "chat:")
				}
				local := func(p string) (string, bool) { return e.LocalPath(p) }
				return a.openDesignView(tools.ArgS(args, "path"), conv, a.lastPrompt(conv), local, a.openViewEmit, 8*time.Second)
			}
			var confirm func(string, string) bool
			if e != nil && !e.Yolo {
				confirm = e.Confirm
			}
			return openView(tools.ArgS(args, "view"), tools.ArgS(args, "reason"), tools.ArgB(args, "ask"), confirm, emit)
		})
}
