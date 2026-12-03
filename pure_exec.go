package main

// Pure-turn execution for Stage 5+ core tools, find_tools, extra catalog tools, connected accounts / MCP servers,
// bots, background agents and specialists.
//
// Safety contract (same as Stages 1-4):
//   - Plan mode runs read-only tools and refuses every mutating or external-side-effect call with "Not run: Plan mode.".
//   - Private chat refuses memory/skill/brief/schedule/bot/agent mutations with "Not run: private chat.".
//   - Ask / Auto / Full access govern approval cards; one decline holds further approval cards for the rest of the turn.
//   - tools.Blocked commands and catastrophic paths are refused in every mode.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/agents"
	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// pureCatalogHandles reports whether name is handled by pureCatalogRun given the currently sent tools.
func (a *App) pureCatalogHandles(sent []llm.Tool, name string) bool {
	if toolSent(sent, name) && (pureCatalogHas(name) || (a.conn != nil && a.conn.Handles(name))) {
		return true
	}
	if toolSent(sent, pureFindToolsName) {
		if pureCatalogHas(name) {
			return true
		}
		if a.conn != nil && a.conn.Handles(name) {
			return true
		}
	}
	return false
}

// pureCatalogRun executes one Stage 5+, extra-catalog, connector/MCP, bot, agent or specialist call in a pure turn.
func (a *App) pureCatalogRun(ctx context.Context, s *session, c llm.ToolCall) string {
	name := c.Function.Name
	raw := c.Function.Arguments
	if strings.TrimSpace(raw) == "" {
		raw = "{}"
	}
	if s != nil && isPrivate(s.id) && purePrivateBlocked(name) {
		return "Not run: private chat. Nothing from a private chat is saved."
	}
	// Calling an extra tool directly by name activates it for the rest of this chat.
	if s != nil && pureCatalogHas(name) && !isPureCoreMore(name) {
		s.activateExtra(name)
	}

	if name == pureFindToolsName {
		return a.pureRunFindTools(s, raw)
	}

	var argMap map[string]any
	_ = json.Unmarshal([]byte(raw), &argMap)
	if argMap == nil {
		argMap = map[string]any{}
	}
	strArg := func(k string) string {
		if v, ok := argMap[k].(string); ok {
			return strings.TrimSpace(v)
		}
		return ""
	}

	// Plan mode gate: read-only operations run; anything that changes files, state, system or remote state is refused.
	if a.workMode() == "plan" && !a.pureCatalogReadOnly(name, argMap) {
		return "Not run: Plan mode."
	}

	// Tool-specific pre-flight guards and approval cards (matching Stages 1-4).
	switch name {
	case pureGitName:
		gargs := strArg("args")
		if gargs == "" {
			return `Not run: the call had no args. git takes {"args": "status"}.`
		}
		fullCmd := "git " + gargs
		if why := tools.Blocked(fullCmd); why != "" {
			return "Not run: " + why + ". " + brand.NAME + " doesn't run this in any mode."
		}
		class, why := gitClass(strings.Fields(gargs))
		readOnly := class == gitRead
		needAsk := a.approval() == "ask" || (a.approval() == "auto" && !readOnly)
		if needAsk {
			// A remote or discarding call always asks with its why line: no saved "Always allow" rule covers it.
			if class == gitRemote || class == gitDiscard {
				if held := pureCheckDeclined(ctx, "Not run"); held != "" {
					return held
				}
				if a.pureChoiceWith(ctx, "Run this git command?", fullCmd, why, "", map[string]any{"kind": "git"}) == 0 {
					if ctx.Err() != nil {
						return "Not run: the turn was stopped."
					}
					pureRecordDecline(ctx, fullCmd, "a command")
					return "Not run: the user declined this git command."
				}
			} else if a.allowedBy(fullCmd) == "" {
				if held := pureCheckDeclined(ctx, "Not run"); held != "" {
					return held
				}
				if !a.pureConfirm(ctx, fullCmd) {
					if ctx.Err() != nil {
						return "Not run: the turn was stopped."
					}
					pureRecordDecline(ctx, fullCmd, "a command")
					return "Not run: the user declined this command."
				}
			}
		}

	case pureRunCodeName:
		code := strArg("code")
		if code == "" {
			return `Not run: the call had no code. run_code takes {"language": "python", "code": "…"}.`
		}
		asked := strArg("language")
		lang := tools.LangName(asked)
		if strings.TrimSpace(asked) == "" {
			lang = tools.GuessLang(code) // 0.36.x: no language runs a shell-looking snippet as bash, not Python
		} else if lang == "" {
			return "Not run: run_code runs python, node, bash, go or powershell, not " + strings.TrimSpace(asked) + "."
		}
		guarded := code
		if arr, ok := argMap["packages"].([]any); ok && len(arr) > 0 {
			var ps []string
			for _, x := range arr {
				ps = append(ps, fmt.Sprint(x))
			}
			guarded += "\n" + strings.Join(ps, " ")
		}
		if why := tools.Blocked(guarded); why != "" {
			return "Not run: " + why + ". " + brand.NAME + " doesn't run this in any mode."
		}
		if a.approval() != "autopilot" {
			if held := pureCheckDeclined(ctx, "Not run"); held != "" {
				return held
			}
			preview := code
			if len(preview) > 500 {
				preview = preview[:500] + "\n…"
			}
			if !a.pureConfirmCard(ctx, "Run "+langLabel[lang]+" code?", preview, "") {
				if ctx.Err() != nil {
					return "Not run: the turn was stopped."
				}
				pureRecordDecline(ctx, code, "code")
				return "Not run: the user declined this code."
			}
		}

	case pureInstallName:
		pkg := strArg("name")
		if pkg == "" {
			return `Not run: the call had no name. install_tool takes {"name": "…"}.`
		}
		if a.approval() != "autopilot" {
			if held := pureCheckDeclined(ctx, "Not run"); held != "" {
				return held
			}
			cmd := pkg
			if ic := a.info.InstallCommand(strings.ToLower(pkg)); ic != "" {
				cmd = ic
			}
			if !a.pureConfirmCard(ctx, "Install "+pkg+"?", cmd, "") {
				if ctx.Err() != nil {
					return "Not run: the turn was stopped."
				}
				pureRecordDecline(ctx, "install "+pkg, "an install")
				return "Not run: the user declined installing " + pkg + "."
			}
		}

	case pureClipboardName:
		act := strings.ToLower(strArg("action"))
		if act == "" && strArg("text") != "" {
			act = "write"
		}
		if act == "write" || act == "set" || act == "copy" {
			txt := strArg("text")
			if txt == "" {
				return `Not run: the call had no text. clipboard write takes {"action": "write", "text": "…"}.`
			}
			if a.approval() != "autopilot" {
				if held := pureCheckDeclined(ctx, "Not run"); held != "" {
					return held
				}
				preview := txt
				if len(preview) > 160 {
					preview = preview[:160] + "…"
				}
				if !a.pureConfirmCard(ctx, "Copy text to clipboard?", preview, "") {
					if ctx.Err() != nil {
						return "Not run: the turn was stopped."
					}
					pureRecordDecline(ctx, "clipboard write", "a clipboard write")
					return "Not run: the user declined writing to the clipboard."
				}
			}
		}

	case "http_request":
		u := strArg("url")
		if u == "" {
			return `Not run: the call had no url. http_request takes {"url": "…"}.`
		}
		method := strings.ToUpper(strArg("method"))
		if method == "" {
			method = "GET"
		}
		readOnly := method == "GET" || method == "HEAD" || method == "OPTIONS"
		if a.approval() == "ask" || (a.approval() == "auto" && !readOnly) {
			if held := pureCheckDeclined(ctx, "Not run"); held != "" {
				return held
			}
			if !a.pureConfirmCard(ctx, "Send "+method+" request?", method+" "+u, "") {
				if ctx.Err() != nil {
					return "Not run: the turn was stopped."
				}
				pureRecordDecline(ctx, method+" "+u, "an HTTP request")
				return "Not run: the user declined this HTTP request."
			}
		}

	case "download_file":
		u := strArg("url")
		if u == "" {
			return `Not run: the call had no url. download_file takes {"url": "…"}.`
		}
		if a.approval() != "autopilot" {
			if held := pureCheckDeclined(ctx, "Not run"); held != "" {
				return held
			}
			detail := u
			if dst := strArg("path"); dst != "" {
				detail += " → " + dst
			}
			if !a.pureConfirmCard(ctx, "Download this file?", detail, "") {
				if ctx.Err() != nil {
					return "Not run: the turn was stopped."
				}
				pureRecordDecline(ctx, u, "a download")
				return "Not run: the user declined this download."
			}
		}

	case "file_move", "file_undo", "file_delete", "file_trash":
		if a.approval() != "autopilot" {
			if held := pureCheckDeclined(ctx, "Not run"); held != "" {
				return held
			}
			title, detail := pureFileOpCard(name, argMap)
			if !a.pureConfirmCard(ctx, title, detail, "") {
				if ctx.Err() != nil {
					return "Not run: the turn was stopped."
				}
				pureRecordDecline(ctx, detail, "a file change")
				return "Not run: the user declined this file change."
			}
		}

	case "schedule":
		act := strings.ToLower(strArg("action"))
		if act != "list" && a.approval() != "autopilot" {
			if held := pureCheckDeclined(ctx, "Not run"); held != "" {
				return held
			}
			detail := strings.TrimSpace(strArg("name") + " · " + strArg("when") + " · " + firstNonEmpty(strArg("command"), strArg("prompt")))
			if detail == "·  ·" || detail == "" {
				detail = act
			}
			title := "Schedule this task?"
			if act == "remove" {
				title = "Remove scheduled task?"
			}
			if !a.pureConfirmCard(ctx, title, detail, "") {
				if ctx.Err() != nil {
					return "Not run: the turn was stopped."
				}
				pureRecordDecline(ctx, detail, "a schedule change")
				return "Not run: the user declined this schedule change."
			}
		}

	case "open_url":
		target := strArg("target")
		if target == "" {
			return `Not run: the call had no target. open_url takes {"target": "…"}.`
		}
		if !isImageFile(strings.TrimPrefix(target, "file://")) && a.approval() == "ask" {
			if held := pureCheckDeclined(ctx, "Not run"); held != "" {
				return held
			}
			if !a.pureConfirmCard(ctx, "Open this?", target, "") {
				if ctx.Err() != nil {
					return "Not run: the turn was stopped."
				}
				pureRecordDecline(ctx, target, "opening a link")
				return "Not run: the user declined opening this."
			}
		}

	case pureWebSearchName:
		return a.pureWebSearchRun(ctx, argMap)
	case pureFetchPageName:
		return a.pureFetchPageRun(ctx, argMap)

	case "update_argus", "media_download", "write_skill":
		if a.approval() != "autopilot" {
			if held := pureCheckDeclined(ctx, "Not run"); held != "" {
				return held
			}
			title := "Run " + name + "?"
			detail := raw
			switch name {
			case "update_argus":
				title, detail = "Check and install "+brand.NAME+" update?", "Check for updates and install if available"
			case "media_download":
				title, detail = "Download media from YouTube?", raw
			case "write_skill":
				title, detail = "Save skill?", strArg("name")
			}
			if !a.pureConfirmCard(ctx, title, detail, "") {
				if ctx.Err() != nil {
					return "Not run: the turn was stopped."
				}
				pureRecordDecline(ctx, name, "this action")
				return "Not run: the user declined this action."
			}
		}
	}

	// Dispatch non-registry app tools first.
	switch {
	case name == "get_weather":
		return capOutput(a.runWeather(ctx, raw), pureOutCap)

	case name == "update_argus":
		return capOutput(a.selfUpdate(), pureOutCap)

	case agents.IsMainTool(name):
		if a.agents == nil {
			return "Not run: background agents are not initialized."
		}
		conv := ""
		if s != nil {
			conv = s.id
		}
		out := a.agents.HandleLeadTool(name, raw, agents.Lead{
			Conv:     conv,
			Folder:   s.dir(a.prefs.Folder),
			Mode:     a.workMode(),
			MaxSteps: pureMaxSteps,
		})
		return capOutput(out.Result, pureOutCap)

	case isTeamTool(name):
		conv := ""
		if s != nil {
			conv = s.id
		}
		out, _ := a.teamExec(name, raw, conv)
		return capOutput(out, pureOutCap)

	case a.conn != nil && a.conn.Handles(name):
		res := a.conn.Run(ctx, name, raw)
		return capOutput(res, pureOutCap)
	}

	// Standard internal/tools & root registered tools (browser, web_search, fetch_page, git, run_code,
	// install_tool, memory_*, read_screen, see_screen, clipboard, file_*, show_image, home_board,
	// design_tool, project_tool, csv_*, music_*, video_ops, media_download, flashcards_*, schedule,
	// notify, open_view, phone_ask, terminal_env, distro_*, search_chat, read_turn, read_artifact,
	// update_brief, load_skill, write_skill, about_argus, system_info, http_request, download_file, open_url).
	baseEnv := a.tenv(s)
	if baseEnv == nil {
		return "Not run: tool environment is not ready."
	}
	env := *baseEnv
	// For tools whose approval we handled above, set Yolo=true so they don't show a duplicate card.
	// Tools that still call env.Confirm/env.Approve directly (e.g. phone_ask, csv_report outside project,
	// open_view with ask=true) route cleanly through pureEnvConfirm (honoring turnDeclines & Stop).
	env.Yolo = a.approval() == "autopilot" || purePreApproved(name)
	env.Confirm = a.pureEnvConfirm(ctx, name)
	env.Approve = a.pureEnvConfirm(ctx, name)

	res := tools.RunCtx(ctx, &env, name, raw)
	if name == "file_delete" || name == "file_trash" || name == "file_move" || name == "file_undo" {
		emit(a.ctx, "fm:changed", map[string]any{"tool": name})
	}
	return capOutput(res, pureOutCap)
}

func purePreApproved(name string) bool {
	switch name {
	case pureGitName, pureRunCodeName, pureInstallName, pureClipboardName,
		"file_delete", "file_trash", "file_move", "file_undo",
		"schedule", "download_file", "http_request", "open_url", "write_skill", "media_download":
		return true
	}
	return false
}

// pureEnvConfirm adapts a pure approval card (with turnDeclines and Stop cancellation) for inner tools' Env.Confirm.
func (a *App) pureEnvConfirm(ctx context.Context, toolName string) func(title, detail string) bool {
	return func(title, detail string) bool {
		if d := turnDeclines(ctx); d != nil && d.declined != "" {
			return false
		}
		if !a.pureConfirmCard(ctx, title, detail, "") {
			if ctx.Err() == nil {
				pureRecordDecline(ctx, firstNonEmpty(detail, toolName), "this action")
			}
			return false
		}
		return true
	}
}

func pureCheckDeclined(ctx context.Context, prefix string) string {
	d := turnDeclines(ctx)
	if d != nil && d.declined != "" {
		return prefix + ": the user declined " + d.whatOr() + " earlier in this turn (" + d.declined + "). No card was shown for this one."
	}
	return ""
}

func pureRecordDecline(ctx context.Context, whatDetail, kind string) {
	if d := turnDeclines(ctx); d != nil {
		d.declined, d.what = whatDetail, kind
	}
}

func pureFileOpCard(name string, m map[string]any) (string, string) {
	switch name {
	case "file_delete":
		p, _ := m["path"].(string)
		return "Move this to the Trash?", p
	case "file_trash":
		if arr, ok := m["paths"].([]any); ok {
			var ps []string
			for _, x := range arr {
				if s, ok := x.(string); ok {
					ps = append(ps, s)
				}
			}
			return fmt.Sprintf("Move %d item%s to the Trash?", len(ps), plural(len(ps))), strings.Join(ps, "\n")
		}
		return "Move files to the Trash?", ""
	case "file_move":
		if arr, ok := m["moves"].([]any); ok {
			var lines []string
			for _, x := range arr {
				if obj, ok := x.(map[string]any); ok {
					lines = append(lines, fmt.Sprintf("%v → %v", obj["from"], obj["to"]))
				}
			}
			return fmt.Sprintf("Move %d file%s?", len(lines), plural(len(lines))), strings.Join(lines, "\n")
		}
		return "Move files?", ""
	case "file_undo":
		id, _ := m["id"].(string)
		return "Restore files from undo log?", id
	}
	return "Change files?", name
}

func pureGitReadOnly(gargs string) bool {
	return planGit(gargs) == "" || versionCheck.MatchString("git "+strings.TrimSpace(gargs))
}

var langLabel = map[string]string{"python": "Python", "node": "Node.js", "bash": "Shell", "go": "Go", "powershell": "PowerShell"}

// pureCatalogReadOnly reports whether a tool call only reads (allowed in Plan mode).
func (a *App) pureCatalogReadOnly(name string, m map[string]any) bool {
	act := ""
	if v, ok := m["action"].(string); ok {
		act = strings.ToLower(strings.TrimSpace(v))
	}
	switch name {
	case pureWebSearchName, pureFetchPageName, pureMemSearchName, pureReadScreenName, pureSeeScreenName,
		pureFindToolsName, "file_inventory", "file_plan", "show_image", "system_info", "notify",
		"pdf_read", "docx_read", "xlsx_read", "ocr",
		"docx_write", "xlsx_write", "pdf_fill",
		"get_weather", "search_chat", "read_turn", "read_artifact", "load_skill", "flashcards_due",
		"team_list", "list_agents", "check_specialist", "dispatch_specialist", "message_specialist",
		"cancel_specialist", pureConnectorLoad, pureConnectorSuggest, "about_argus":
		return true
	case pureGitName:
		g, _ := m["args"].(string)
		return pureGitReadOnly(g)
	case pureClipboardName:
		return act == "" || act == "read" || act == "get" || act == "paste"
	case pureBrowserName:
		return act == "" || act == "open" || act == "read" || act == "scroll" || act == "back" ||
			act == "forward" || act == "reload" || act == "tabs" || act == "screenshot"
	case "http_request":
		method := "GET"
		if v, ok := m["method"].(string); ok && strings.TrimSpace(v) != "" {
			method = strings.ToUpper(strings.TrimSpace(v))
		}
		return method == "GET" || method == "HEAD" || method == "OPTIONS"
	case "schedule":
		return act == "list"
	case "home_board":
		return act == "" || act == "list" || act == "refresh"
	case "design_tool":
		return act == "" || act == "status" || act == "formats" || act == "brand" || act == "versions"
	case "project_tool":
		return act == "" || act == "list" || act == "info"
	case "terminal_env":
		return act == "" || act == "list"
	case "music_play":
		return act == "now"
	case "music_ops":
		return act == "mixes" || act == "wrapped"
	case "video_ops":
		return act == "series" || act == "recap"
	case "open_url":
		t, _ := m["target"].(string)
		return isImageFile(strings.TrimPrefix(t, "file://"))
	default:
		if a.conn != nil && a.conn.Handles(name) {
			return a.conn.ReadOnly(name)
		}
		return false
	}
}

// pureRunFindTools searches pureExtraSpecs (and connected accounts/MCP servers) and enables matching tools on s.
func (a *App) pureRunFindTools(s *session, raw string) string {
	var in struct {
		Query string `json:"query"`
	}
	_ = json.Unmarshal([]byte(raw), &in)
	q := strings.TrimSpace(in.Query)
	private := s != nil && isPrivate(s.id)

	var available []pureToolSpec
	for _, sp := range pureExtraSpecs {
		if private && sp.privateBlock {
			continue
		}
		available = append(available, sp)
	}

	if q == "" {
		var b strings.Builder
		b.WriteString("Additional tools available via find_tools:\n")
		for _, sp := range available {
			fmt.Fprintf(&b, "- %s: %s\n", sp.tool.Function.Name, sp.tool.Function.Description)
		}
		return strings.TrimRight(b.String(), "\n")
	}

	// Score matches by exact tool name first, then token overlap across name, tags and description.
	type scored struct {
		sp    pureToolSpec
		score int
	}
	tokens := strings.FieldsFunc(strings.ToLower(q), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-')
	})
	var hits []scored
	for _, sp := range available {
		name := strings.ToLower(sp.tool.Function.Name)
		hay := name + " " + strings.ToLower(sp.tags) + " " + strings.ToLower(sp.tool.Function.Description)
		sc := 0
		for _, tok := range tokens {
			if tok == "" {
				continue
			}
			if name == tok || normName(name) == normName(tok) {
				sc += 100
			} else if strings.Contains(name, tok) {
				sc += 30
			} else if strings.Contains(" "+strings.ToLower(sp.tags)+" ", " "+tok+" ") {
				sc += 20
			} else if strings.Contains(hay, tok) {
				sc += 8
			}
		}
		if sc > 0 {
			hits = append(hits, scored{sp: sp, score: sc})
		}
	}
	// Sort highest score first, deterministic tiebreak by name.
	for i := 0; i < len(hits); i++ {
		for j := i + 1; j < len(hits); j++ {
			if hits[j].score > hits[i].score || (hits[j].score == hits[i].score && hits[j].sp.tool.Function.Name < hits[i].sp.tool.Function.Name) {
				hits[i], hits[j] = hits[j], hits[i]
			}
		}
	}
	if len(hits) > 8 {
		hits = hits[:8]
	}
	if len(hits) == 0 {
		var b strings.Builder
		fmt.Fprintf(&b, "No additional tool matched %q. Available additional tools:\n", q)
		for _, sp := range available {
			fmt.Fprintf(&b, "- %s: %s\n", sp.tool.Function.Name, sp.tool.Function.Description)
		}
		return strings.TrimRight(b.String(), "\n")
	}

	var enabled []string
	var b strings.Builder
	b.WriteString("Enabled for this chat:\n")
	for _, h := range hits {
		n := h.sp.tool.Function.Name
		enabled = append(enabled, n)
		fmt.Fprintf(&b, "- %s: %s\n", n, h.sp.tool.Function.Description)
	}
	if s != nil {
		s.activateExtra(enabled...)
	}
	return strings.TrimRight(b.String(), "\n")
}
