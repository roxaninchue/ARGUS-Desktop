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
)

// pureViewsOn sends open_view and media in the pure chat.
var pureViewsOn = true

const (
	pureViewName  = "open_view"
	pureMediaName = "media"
)

var pureViewNames = []string{pureViewName, pureMediaName}

func isPureView(n string) bool { return toolNamed(pureViewNames, n) }

// Which old-loop tool runs each media action.
var (
	pureMusicPlayActs = []string{"play", "queue", "pause", "resume", "toggle", "next", "previous", "stop", "shuffle", "repeat", "volume", "seek", "now"}
	pureMusicOpsActs  = []string{"dj", "mixes", "play_list", "wrapped", "eq", "crossfade", "data_saver", "sleep", "import", "fix_tags"}
	pureVideoActs     = []string{"play", "series", "subtitles", "translate_subtitles", "recap", "settings"}
)

// pureViewTools are the two schemas.
func pureViewTools() []llm.Tool {
	return []llm.Tool{
		pureTool(pureViewName, "Switch the app's window to one of its views. Returns what opened.",
			map[string]any{
				"view":   map[string]any{"type": "string", "enum": viewIDs()},
				"path":   str("design: the page or image file"),
				"ask":    boolSchema("Ask the user first"),
				"reason": str("Card line"),
			}, "view"),
		pureTool(pureMediaName, "Control the Music and Video players. music: "+strings.Join(pureMusicPlayActs[:4], " ")+" "+strings.Join(pureMusicPlayActs[5:], " ")+" "+strings.Join(pureMusicOpsActs, " ")+
			". video: "+strings.Join(pureVideoActs, " ")+". Also as needed: level 0-100, seconds, mode off|all|one, on, name, period, preset, minutes, url, language.",
			map[string]any{
				"kind":   map[string]any{"type": "string", "enum": []string{"music", "video"}},
				"action": str("An action above"),
				"query":  str("Title, artist, album, playlist or mood"),
			}, "action"),
	}
}

// pureMediaTarget is the old-loop tool that runs a media call, or "" with why not.
func pureMediaTarget(kind, action string) (string, string) {
	kind = strings.ToLower(strings.TrimSpace(kind))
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

// pureViewChanges says whether a media call changes files on disk (so Plan mode refuses it).
func pureViewChanges(target, action string) bool {
	return target == "music_ops" && (action == "import" || action == "fix_tags")
}

// pureViewRun answers open_view or media through the old loop's handlers.
func (a *App) pureViewRun(ctx context.Context, s *session, c llm.ToolCall) string {
	m := map[string]any{}
	if strings.TrimSpace(c.Function.Arguments) != "" {
		if err := json.Unmarshal([]byte(c.Function.Arguments), &m); err != nil {
			return "Not run: the arguments weren't valid JSON."
		}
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
		if a.workMode() == "plan" && pureViewChanges(t, action) {
			return "Not run: the chat is in Plan mode, where nothing on disk changes. Music " + action + " downloads or rewrites files."
		}
		target = t
		m["action"] = action
		delete(m, "kind")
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
	return capOutput(tools.RunCtx(ctx, &env, target, string(b)), pureOutCap)
}
