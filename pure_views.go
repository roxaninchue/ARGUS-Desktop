package main

// Views and the players in the pure chat: open_view switches the window to one of its views (Design, Music, Files,
// Accounts…), and media controls the Music and Video players. Before this the pure chat had neither: asked to open
// Music, the model said it couldn't or ran a shell command instead.
//
// Two tools, not the old loop's four: their schemas are sent with every call, so they are written short here
// (about 1.2 KB together; open_view, music_play, music_ops and video_ops as the old loop has them are 4.8 KB) and
// are the same bytes every turn, so the provider's prompt cache still hits. The handlers are the old loop's,
// unchanged: media maps each action to music_play, music_ops or video_ops. A view switch asks on the pure chat's own
// card when the call says ask=true; in Plan mode, music import and fix_tags (they download or rewrite files) are
// refused.

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
	wr "github.com/wailsapp/wails/v2/pkg/runtime"
)

// pureViewsOn sends open_view and media in the pure chat.
var pureViewsOn = true

const (
	pureViewName      = "open_view"
	pureMediaName     = "media"
	pureCloseViewName = "close_view" // Unreleased (2026-12-12: "give Argus the tool to close an app"): open_view close=true, not a schema of its own
)

var pureViewNames = []string{pureViewName, pureMediaName, pureCloseViewName}

func isPureView(n string) bool { return toolNamed(pureViewNames, n) }

// Which old-loop tool runs each media action.
var (
	pureMusicPlayActs = []string{"play", "queue", "pause", "resume", "toggle", "next", "previous", "stop", "shuffle", "repeat", "volume", "seek", "now"}
	pureMusicOpsActs  = []string{"dj", "mixes", "play_list", "wrapped", "eq", "crossfade", "data_saver", "sleep", "import", "fix_tags"}
	pureVideoActs     = []string{"play", "series", "subtitles", "translate_subtitles", "recap", "settings"}
)

// pureMediaSays rewrites the player's replies, written for the old loop's tools, into media's actions.
var pureMediaSays = strings.NewReplacer("media_download", "media download", "music_ops ", "media ", "video_ops ", "media ", "music_play ", "media ")

// pureViewTools are the two schemas, with every view and both players.
func pureViewTools() []llm.Tool { return pureViewToolsFor(viewIDs(), []string{"music", "video"}) }

// pureViewToolsFor is open_view with these views and media for these players (none: no media tool). The apps a user
// hasn't added from Extensions are left out this way (storeapps_app.go), so the model is never offered one.
func pureViewToolsFor(views, kinds []string) []llm.Tool {
	out := []llm.Tool{
		pureTool(pureViewName, "Switch the app's window to a view.",
			map[string]any{
				"view":   map[string]any{"type": "string", "enum": views},
				"path":   str("design: the page or image file"),
				"ask":    boolSchema("Ask the user first"),
				"close":  boolSchema("Close it instead"),
				"reason": str("Card line"),
			}, "view"),
	}
	music, video := toolNamed(kinds, "music"), toolNamed(kinds, "video")
	if !music && !video {
		return out
	}
	musicActs := "music: " + strings.Join(pureMusicPlayActs[:4], " ") + " " + strings.Join(pureMusicPlayActs[5:], " ") + " " + strings.Join(pureMusicOpsActs, " ") + ". "
	videoActs := "video: " + strings.Join(pureVideoActs, " ") + ". "
	head, acts, fields := "Music and Video players. ", musicActs+videoActs, "Fields: level 0-100, seconds, mode off|all|one, on, period, preset, minutes, url, language, autoplay, smart_downloads, data_saver."
	switch {
	case !video:
		head, acts, fields = "Music player. ", musicActs, "Fields: level 0-100, seconds, mode off|all|one, on, period, preset, minutes, url."
	case !music:
		head, acts, fields = "Video player. ", videoActs, "Fields: language, autoplay, smart_downloads, data_saver."
	}
	var enum []string
	if music {
		enum = append(enum, "music")
	}
	if video {
		enum = append(enum, "video")
	}
	return append(out, pureTool(pureMediaName, head+acts+"download (from YouTube; query = titles split by ;, or id). "+fields,
		map[string]any{
			"kind":     map[string]any{"type": "string", "enum": enum},
			"action":   str("An action above"),
			"query":    str("Title, artist, album or mood"),
			"playlist": str("A playlist or mix by name"),
		}, "action"))
}

// storeViewTools swaps the full open_view and media in a set for the ones that leave out the apps that aren't added.
func (a *App) storeViewTools(set []llm.Tool) []llm.Tool {
	var kinds []string
	for _, k := range []string{"music", "video"} {
		if a.storeAppOn(k) {
			kinds = append(kinds, k)
		}
	}
	views := a.storeViewIDs()
	if len(kinds) == 2 && len(views) == len(viewIDs()) {
		return set // everything added: the same bytes as before
	}
	gated := pureViewToolsFor(views, kinds)
	var out []llm.Tool
	for _, t := range set {
		switch t.Function.Name {
		case pureViewName:
			out = append(out, gated[0])
		case pureMediaName:
			if len(gated) > 1 {
				out = append(out, gated[1])
			}
		default:
			out = append(out, t)
		}
	}
	return out
}

// pureMediaTarget is the old-loop tool that runs a media call, or "" with why not.
func pureMediaTarget(kind, action string) (string, string) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if action == "download" && (kind == "" || kind == "music" || kind == "video") {
		return "media_download", ""
	}
	switch {
	case kind == "video" && toolNamed(pureVideoActs, action):
		return "video_ops", ""
	case kind == "video":
		return "", "video has no action " + action + ". One of: " + strings.Join(pureVideoActs, ", ") + "."
	case kind != "" && kind != "music":
		return "", "kind is music or video."
	case toolNamed(pureMusicPlayActs, action):
		return "music_play", ""
	case toolNamed(pureMusicOpsActs, action):
		return "music_ops", ""
	case kind == "" && toolNamed(pureVideoActs, action):
		return "video_ops", "" // series, subtitles, recap… are video's alone
	}
	return "", "music has no action " + action + ". One of: " + strings.Join(append(append([]string{}, pureMusicPlayActs...), pureMusicOpsActs...), ", ") + "."
}

// storeMediaOff says why a media call can't run now ("" = it can): its player isn't added. A download goes to the
// player its kind names (music when it names none).
func (a *App) storeMediaOff(target, kind string) string {
	app := "music"
	if target == "video_ops" || target == "media_download" && strings.EqualFold(strings.TrimSpace(kind), "video") {
		app = "video"
	}
	if a.storeAppOn(app) {
		return ""
	}
	return storeAppOff(app)
}

// pureViewChanges says whether a media call changes files on disk (so Plan mode refuses it).
func pureViewChanges(target, action string) bool {
	return target == "media_download" || target == "music_ops" && (action == "import" || action == "fix_tags")
}

// pureViewRun answers open_view or media through the old loop's handlers.
func (a *App) pureViewRun(ctx context.Context, s *session, c llm.ToolCall) string {
	m := map[string]any{}
	if strings.TrimSpace(c.Function.Arguments) != "" {
		if err := json.Unmarshal([]byte(c.Function.Arguments), &m); err != nil {
			return "Not run: the arguments weren't valid JSON."
		}
	}
	if c.Function.Name == pureCloseViewName || (c.Function.Name == pureViewName && tools.ArgB(m, "close")) {
		return a.closeViewRun(m) // close_view is open_view's close=true, by name too
	}
	target := pureViewName
	if c.Function.Name == pureViewName {
		if strings.TrimSpace(tools.ArgS(m, "view")) == "" {
			return "Not run: the call had no view. " + pureViewName + " takes {\"view\": \"music\"}, the view one of: " + viewList() + "."
		}
	} else {
		action := strings.ToLower(strings.TrimSpace(tools.ArgS(m, "action")))
		if action == "" {
			return "Not run: the call had no action. " + pureMediaName + " takes {\"kind\": \"music\", \"action\": \"play\", \"query\": \"…\"}."
		}
		t, why := pureMediaTarget(tools.ArgS(m, "kind"), action)
		if t == "" {
			return "Not run: " + why
		}
		if why := a.storeMediaOff(t, tools.ArgS(m, "kind")); why != "" {
			return "Not run: " + why
		}
		if a.workMode() == "plan" && pureViewChanges(t, action) {
			return "Not run: the chat is in Plan mode, where nothing on disk changes. Media " + action + " downloads or rewrites files."
		}
		target = t
		if t == "media_download" {
			if why := pureDownloadArgs(m); why != "" {
				return "Not run: " + why
			}
			if a.approval() != "autopilot" {
				var what []string
				for _, it := range m["items"].([]any) {
					for _, v := range it.(map[string]any) {
						what = append(what, v.(string))
					}
				}
				if !a.pureConfirmCard(ctx, "Download from YouTube?", strings.Join(what, "\n"), "") {
					if ctx.Err() != nil {
						return "Not run: the turn was stopped."
					}
					return "Not run: the user declined the download."
				}
			}
		} else {
			m["action"] = action
			delete(m, "kind")
		}
	}
	env := *a.tenv(s)
	env.Ctx = ctx
	env.Yolo = false // open_view asks only when the call says ask=true; the card is the pure chat's own
	env.Confirm = func(title, detail string) bool { return a.pureConfirmCard(ctx, title, detail, "") }
	if env.Conv == nil && s != nil {
		id := s.id
		env.Conv = func() string { return "chat:" + id }
	}
	b, _ := json.Marshal(m)
	return capOutput(pureMediaSays.Replace(tools.RunCtx(ctx, &env, target, string(b))), pureOutCap)
}

// pureDownloadArgs turns media's download call (query split by ";", or id split by ",") into media_download's items
// and kind (audio for music). It says why not when there's nothing to get.
func pureDownloadArgs(m map[string]any) string {
	var items []any
	for _, q := range strings.Split(tools.ArgS(m, "query"), ";") {
		if q = strings.TrimSpace(q); q != "" {
			items = append(items, map[string]any{"query": q})
		}
	}
	for _, id := range strings.Split(tools.ArgS(m, "id"), ",") {
		if id = strings.TrimSpace(id); id != "" {
			items = append(items, map[string]any{"id": id})
		}
	}
	if len(items) == 0 {
		return "download needs query (titles split by ;) or id."
	}
	kind := "audio"
	if strings.EqualFold(strings.TrimSpace(tools.ArgS(m, "kind")), "video") {
		kind = "video"
	}
	q := tools.ArgS(m, "quality")
	for k := range m {
		delete(m, k)
	}
	m["items"], m["kind"] = items, kind
	if q != "" {
		m["quality"] = q
	}
	return ""
}

// viewCloseHook replaces the window event close_view sends, in tests (nil = the real window).
var viewCloseHook func(view string)

// closeViewRun closes a view: the frontend closes its window (Desktop mode) or goes back to the chat when that view
// is the one on screen (views.js, view:close). Closing an app loses nothing, so it never asks.
func (a *App) closeViewRun(m map[string]any) string {
	view := strings.ToLower(strings.TrimSpace(tools.ArgS(m, "view")))
	if view == "" {
		return "Not closed: the call had no view. " + pureViewName + " takes {\"view\": \"browser\", \"close\": true}."
	}
	if view == "chat" || view == "work" {
		return "Not closed: the chat isn't closed from the chat."
	}
	name, ok := openableViews[view]
	if !ok {
		return "Not closed: there is no view " + view + ". The views: " + viewList() + "."
	}
	emit := viewCloseHook
	if emit == nil {
		if a.ctx == nil {
			return "Not closed: there is no window here."
		}
		emit = func(v string) { wr.EventsEmit(a.ctx, "view:close", v) }
	}
	emit(view)
	if view == "browser" {
		return "Closed Browser. Its tabs stay open for next time (" + pureBTabsName + " lists and closes them)."
	}
	return "Closed " + name + "."
}
