package main

// Views and the players in the pure chat: open_view, music_play, music_ops and video_ops, the old loop's own tools
// (view_app.go, media_app.go) sent by name, so the pure chat can open Design, Music, Files, Accounts and the rest,
// and play music or video, the way the old loop could. Before this the pure chat had none of them: asked to open
// Music, the model said it couldn't or ran a shell command instead.
//
// The handlers are the old loop's, unchanged. What differs is the gate: a view switch asks on the pure chat's own
// card when the call says ask=true, and in Plan mode only what changes nothing runs (opening a view, playback,
// listing); music_ops import and fix_tags download or rewrite files, so Plan mode refuses them.

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// pureViewsOn sends the view and player tools in the pure chat.
var pureViewsOn = true

const (
	pureViewName     = "open_view"
	pureMusicName    = "music_play"
	pureMusicOpsName = "music_ops"
	pureVideoOpsName = "video_ops"
)

var pureViewNames = []string{pureViewName, pureMusicName, pureMusicOpsName, pureVideoOpsName}

func isPureView(n string) bool { return toolNamed(pureViewNames, n) }

// pureViewTools are the old loop's schemas for the four, in a fixed order; a tool this build doesn't register is
// left out rather than sent without a handler.
func pureViewTools() []llm.Tool {
	var out []llm.Tool
	for _, n := range pureViewNames {
		if t, ok := tools.Def(n); ok {
			out = append(out, t)
		}
	}
	return out
}

// pureViewChanges says whether a call changes files on disk (so Plan mode refuses it).
func pureViewChanges(name string, args map[string]any) bool {
	if name != pureMusicOpsName {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(tools.ArgS(args, "action"))) {
	case "import", "fix_tags":
		return true
	}
	return false
}

// pureViewRun answers one of the four through its own handler.
func (a *App) pureViewRun(ctx context.Context, s *session, c llm.ToolCall) string {
	m := map[string]any{}
	if strings.TrimSpace(c.Function.Arguments) != "" {
		if err := json.Unmarshal([]byte(c.Function.Arguments), &m); err != nil {
			return "Not run: the arguments weren't valid JSON."
		}
	}
	name := c.Function.Name
	if name == pureViewName && strings.TrimSpace(tools.ArgS(m, "view")) == "" {
		return "Not run: the call had no view. " + pureViewName + " takes {\"view\": \"music\"}, the view one of: " + viewList() + "."
	}
	if (name == pureMusicName || name == pureMusicOpsName || name == pureVideoOpsName) && strings.TrimSpace(tools.ArgS(m, "action")) == "" {
		return "Not run: the call had no action. " + name + " takes {\"action\": \"…\"}."
	}
	if a.workMode() == "plan" && pureViewChanges(name, m) {
		return "Not run: the chat is in Plan mode, where nothing on disk changes. " + name + " " + tools.ArgS(m, "action") + " downloads or rewrites files."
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
	return capOutput(tools.RunCtx(ctx, &env, name, string(b)), pureOutCap)
}
