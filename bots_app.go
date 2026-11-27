package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	wr "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/cloudai"
	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// Additive Bots / Team backend (Argus Mobile parity: BotRules, TeamStore, BotEditor, BotThreads).
// Zero edits to existing Go files; stores roster in <config>/desktop/bots.json, souls in
// <config>/desktop/bots/<id>/SOUL.md, and threads in <config>/desktop/bots/<id>/thread.json.

const (
	botManagerID        = "manager"
	botManagerColor     = "#3466FF"
	botManagerLabel     = "Lead"
	botManagerPortfolio = "Runs the team: routes work, creates bots, keeps the roster tidy, and keeps track of what you need."
	botDefaultTeamName  = "My team"
	botNameMax          = 60
	botInstructionsMax  = 8000
)

var (
	botHexRe  = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	botSlugRe = regexp.MustCompile(`[^a-z0-9]+`)
	botMu     sync.Mutex
	botRuns   = map[string]context.CancelFunc{}
)

type Bot struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`                  // "manager" | "domain" | "custom"
	Name        string `json:"name"`
	Label       string `json:"label"`
	Email       string `json:"email"`
	Portfolio   string `json:"portfolio"`
	Face        *int   `json:"face,omitempty"`        // 0..5 (Blob, Square, Drop, Pebble, Cloud, Leaf); nil = hash from name
	Color       string `json:"color"`                 // #RRGGBB
	ReportsTo   string `json:"reports_to"`            // "" for manager, else bot id
	Effort      string `json:"effort"`                // "low" | "medium" | "high" | "xhigh"
	Mode        string `json:"mode"`                  // "personal" | "teammate"
	Pinned      bool   `json:"pinned"`
	Enabled     bool   `json:"enabled"`
	CreatedAt   int64  `json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
	LastPreview string `json:"last_preview,omitempty"`
	LastAt      int64  `json:"last_at,omitempty"`
	MsgCount    int    `json:"msg_count,omitempty"`
	Running     bool   `json:"running,omitempty"`
}

type BotMsg struct {
	Role    string `json:"role"` // "user" | "assistant"
	Content string `json:"content"`
	At      int64  `json:"at"`
	Route   string `json:"route,omitempty"`
}

type BotsStoreFile struct {
	TeamName string `json:"team_name"`
	Bots     []Bot  `json:"bots"`
}

type BotsState struct {
	TeamName string `json:"team_name"`
	Bots     []Bot  `json:"bots"`
}

type BotDetail struct {
	Bot          Bot      `json:"bot"`
	Instructions string   `json:"instructions"`
	Messages     []BotMsg `json:"messages"`
}

type BotSaveReq struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Label        string `json:"label"`
	Email        string `json:"email"`
	Portfolio    string `json:"portfolio"`
	Instructions string `json:"instructions"`
	Face         *int   `json:"face,omitempty"`
	Color        string `json:"color"`
	ReportsTo    string `json:"reports_to"`
	Effort       string `json:"effort"`
	Mode         string `json:"mode"`
	Pinned       bool   `json:"pinned"`
}

type BotResult struct {
	OK    bool   `json:"ok"`
	Bot   *Bot   `json:"bot,omitempty"`
	Error string `json:"error,omitempty"`
}

func botsFile() string          { return filepath.Join(config.Dir(), "desktop", "bots.json") }
func botDir(id string) string   { return filepath.Join(config.Dir(), "desktop", "bots", id) }
func botSoulPath(id string) string { return filepath.Join(botDir(id), "SOUL.md") }
func botThreadPath(id string) string { return filepath.Join(botDir(id), "thread.json") }

func intPtr(v int) *int { return &v }

func managerBot(now int64, keep *Bot) Bot {
	created := now
	if keep != nil && keep.CreatedAt > 0 {
		created = keep.CreatedAt
	}
	return Bot{
		ID:        botManagerID,
		Kind:      "manager",
		Name:      brand.NAME,
		Label:     botManagerLabel,
		Portfolio: botManagerPortfolio,
		Face:      intPtr(0),
		Color:     botManagerColor,
		ReportsTo: "",
		Effort:    "medium",
		Mode:      "personal",
		Pinned:    true,
		Enabled:   true,
		CreatedAt: created,
		UpdatedAt: now,
	}
}

func loadBotsStore() BotsStoreFile {
	var st BotsStoreFile
	if b, err := os.ReadFile(botsFile()); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	if strings.TrimSpace(st.TeamName) == "" {
		st.TeamName = botDefaultTeamName
	}
	now := time.Now().UnixMilli()
	var mgr *Bot
	var others []Bot
	for i := range st.Bots {
		if st.Bots[i].ID == botManagerID {
			m := st.Bots[i]
			mgr = &m
		} else {
			others = append(others, st.Bots[i])
		}
	}
	st.Bots = append([]Bot{managerBot(now, mgr)}, others...)
	return st
}

func saveBotsStore(st BotsStoreFile) error {
	if err := os.MkdirAll(filepath.Dir(botsFile()), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(botsFile(), b, 0o600)
}

func loadBotSoul(id string) string {
	b, err := os.ReadFile(botSoulPath(id))
	if err != nil {
		return ""
	}
	return string(b)
}

func saveBotSoul(id, text string) error {
	if err := os.MkdirAll(botDir(id), 0o700); err != nil {
		return err
	}
	return os.WriteFile(botSoulPath(id), []byte(strings.TrimSpace(text)), 0o600)
}

func loadBotThread(id string) []BotMsg {
	var msgs []BotMsg
	if b, err := os.ReadFile(botThreadPath(id)); err == nil {
		_ = json.Unmarshal(b, &msgs)
	}
	return msgs
}

func saveBotThread(id string, msgs []BotMsg) error {
	if err := os.MkdirAll(botDir(id), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(msgs, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(botThreadPath(id), b, 0o600)
}

func botSlug(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	s = botSlugRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		s = "bot"
	}
	if len(s) > 32 {
		s = strings.Trim(s[:32], "-")
	}
	return s
}

func botNameProblem(name string, bots []Bot, selfID string) string {
	n := strings.TrimSpace(name)
	if n == "" {
		return "Give the bot a name."
	}
	if len([]rune(n)) > botNameMax {
		return fmt.Sprintf("Keep the name under %d characters.", botNameMax)
	}
	low := strings.ToLower(n)
	if selfID != botManagerID && (low == strings.ToLower(brand.NAME) || low == "argus" || low == "manager") {
		return fmt.Sprintf("%s is %s's name.", n, brand.NAME)
	}
	for _, b := range bots {
		if b.ID != selfID && strings.EqualFold(strings.TrimSpace(b.Name), n) {
			return fmt.Sprintf("Another bot is already called %s.", n)
		}
	}
	return ""
}

func botLoops(selfID, targetID string, bots []Bot) bool {
	if selfID == "" || targetID == "" || targetID == botManagerID {
		return false
	}
	if selfID == targetID {
		return true
	}
	byID := make(map[string]Bot, len(bots))
	for _, b := range bots {
		byID[b.ID] = b
	}
	seen := map[string]bool{selfID: true}
	cur := targetID
	for cur != "" && cur != botManagerID {
		if seen[cur] {
			return true
		}
		seen[cur] = true
		next, ok := byID[cur]
		if !ok {
			break
		}
		cur = next.ReportsTo
	}
	return false
}

func botCleanPreview(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "\r", " "), "\n", " "))
	for strings.Contains(s, "  ") {
		s = strings.ReplaceAll(s, "  ", " ")
	}
	r := []rune(s)
	if len(r) > 120 {
		return string(r[:119]) + "…"
	}
	return s
}

func botIsRunning(id string) bool {
	botMu.Lock()
	defer botMu.Unlock()
	_, ok := botRuns[id]
	return ok
}

func (a *App) botEmit(event string, data any) {
	if a.ctx != nil {
		wr.EventsEmit(a.ctx, event, data)
	}
}

// BotsList returns the team name and full roster with thread previews and live running flags.
func (a *App) BotsList() BotsState {
	botMu.Lock()
	st := loadBotsStore()
	running := make(map[string]bool, len(botRuns))
	for id := range botRuns {
		running[id] = true
	}
	botMu.Unlock()

	for i := range st.Bots {
		b := &st.Bots[i]
		b.Running = running[b.ID]
		if b.ID == botManagerID {
			continue
		}
		msgs := loadBotThread(b.ID)
		b.MsgCount = len(msgs)
		if len(msgs) > 0 {
			last := msgs[len(msgs)-1]
			b.LastPreview = botCleanPreview(last.Content)
			b.LastAt = last.At
		}
	}
	// Keep Manager first, then bots by recent activity (newest first), then creation order.
	if len(st.Bots) > 1 {
		others := st.Bots[1:]
		sort.SliceStable(others, func(i, j int) bool {
			if others[i].LastAt != others[j].LastAt {
				return others[i].LastAt > others[j].LastAt
			}
			return others[i].CreatedAt < others[j].CreatedAt
		})
	}
	return BotsState{TeamName: st.TeamName, Bots: st.Bots}
}

// BotGet returns a bot, its SOUL.md instructions, and its conversation thread.
func (a *App) BotGet(id string) BotDetail {
	st := loadBotsStore()
	for _, b := range st.Bots {
		if b.ID == id {
			b.Running = botIsRunning(id)
			msgs := loadBotThread(id)
			b.MsgCount = len(msgs)
			if len(msgs) > 0 {
				last := msgs[len(msgs)-1]
				b.LastPreview = botCleanPreview(last.Content)
				b.LastAt = last.At
			}
			return BotDetail{Bot: b, Instructions: loadBotSoul(id), Messages: msgs}
		}
	}
	return BotDetail{}
}

// BotSetTeamName updates the team display header ("My team").
func (a *App) BotSetTeamName(name string) string {
	botMu.Lock()
	defer botMu.Unlock()
	st := loadBotsStore()
	n := strings.TrimSpace(name)
	if n == "" {
		n = botDefaultTeamName
	}
	if len([]rune(n)) > 48 {
		n = string([]rune(n)[:48])
	}
	st.TeamName = n
	_ = saveBotsStore(st)
	return st.TeamName
}

// BotSave creates or updates a custom bot and its SOUL.md instructions.
func (a *App) BotSave(req BotSaveReq) BotResult {
	botMu.Lock()
	defer botMu.Unlock()

	st := loadBotsStore()
	if req.ID == botManagerID {
		return BotResult{OK: false, Error: brand.NAME + " is the locked team lead and cannot be modified."}
	}
	if prob := botNameProblem(req.Name, st.Bots, req.ID); prob != "" {
		return BotResult{OK: false, Error: prob}
	}

	color := strings.TrimSpace(req.Color)
	if !botHexRe.MatchString(color) {
		color = "#7C5CFF"
	}
	effort := strings.ToLower(strings.TrimSpace(req.Effort))
	switch effort {
	case "low", "medium", "high", "xhigh":
	default:
		effort = "medium"
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "teammate" {
		mode = "personal"
	}
	reportsTo := strings.TrimSpace(req.ReportsTo)
	if reportsTo == "" {
		reportsTo = botManagerID
	}
	if req.ID != "" && botLoops(req.ID, reportsTo, st.Bots) {
		return BotResult{OK: false, Error: "That reporting line would create a loop."}
	}
	var face *int
	if req.Face != nil {
		v := ((*req.Face % 6) + 6) % 6
		face = &v
	}

	now := time.Now().UnixMilli()
	instructions := strings.TrimSpace(req.Instructions)
	if r := []rune(instructions); len(r) > botInstructionsMax {
		instructions = string(r[:botInstructionsMax])
	}

	var saved Bot
	if req.ID == "" {
		base := botSlug(req.Name)
		id := base
		exists := func(cand string) bool {
			for _, b := range st.Bots {
				if b.ID == cand {
					return true
				}
			}
			return false
		}
		for n := 2; exists(id); n++ {
			id = fmt.Sprintf("%s-%d", base, n)
		}
		saved = Bot{
			ID:        id,
			Kind:      "custom",
			Name:      strings.TrimSpace(req.Name),
			Label:     strings.TrimSpace(req.Label),
			Email:     strings.TrimSpace(req.Email),
			Portfolio: strings.TrimSpace(req.Portfolio),
			Face:      face,
			Color:     color,
			ReportsTo: reportsTo,
			Effort:    effort,
			Mode:      mode,
			Pinned:    req.Pinned,
			Enabled:   true,
			CreatedAt: now,
			UpdatedAt: now,
		}
		st.Bots = append(st.Bots, saved)
	} else {
		found := false
		for i := range st.Bots {
			if st.Bots[i].ID == req.ID {
				st.Bots[i].Name = strings.TrimSpace(req.Name)
				st.Bots[i].Label = strings.TrimSpace(req.Label)
				st.Bots[i].Email = strings.TrimSpace(req.Email)
				st.Bots[i].Portfolio = strings.TrimSpace(req.Portfolio)
				st.Bots[i].Face = face
				st.Bots[i].Color = color
				st.Bots[i].ReportsTo = reportsTo
				st.Bots[i].Effort = effort
				st.Bots[i].Mode = mode
				st.Bots[i].Pinned = req.Pinned
				st.Bots[i].UpdatedAt = now
				saved = st.Bots[i]
				found = true
				break
			}
		}
		if !found {
			return BotResult{OK: false, Error: "That bot isn't on the team any more."}
		}
	}

	if err := saveBotsStore(st); err != nil {
		return BotResult{OK: false, Error: err.Error()}
	}
	if err := saveBotSoul(saved.ID, instructions); err != nil {
		return BotResult{OK: false, Error: err.Error()}
	}
	return BotResult{OK: true, Bot: &saved}
}

// BotDelete removes a bot (refusing Manager) and re-parents any direct reports to Manager.
func (a *App) BotDelete(id string) BotResult {
	botMu.Lock()
	if id == botManagerID {
		botMu.Unlock()
		return BotResult{OK: false, Error: brand.NAME + " is the built-in team lead and can't be deleted."}
	}
	if cancel, ok := botRuns[id]; ok {
		cancel()
		delete(botRuns, id)
	}
	st := loadBotsStore()
	keep := make([]Bot, 0, len(st.Bots))
	removed := false
	for _, b := range st.Bots {
		if b.ID == id {
			removed = true
			continue
		}
		if b.ReportsTo == id {
			b.ReportsTo = botManagerID
		}
		keep = append(keep, b)
	}
	if !removed {
		botMu.Unlock()
		return BotResult{OK: false, Error: "Bot not found."}
	}
	st.Bots = keep
	_ = saveBotsStore(st)
	_ = os.RemoveAll(botDir(id))
	botMu.Unlock()
	return BotResult{OK: true}
}

// BotAddDemoTeam adds Argus Mobile's signature demo team (Nova, Atlas, Echo reporting to Nova, and Vega).
func (a *App) BotAddDemoTeam() BotsState {
	botMu.Lock()
	st := loadBotsStore()
	now := time.Now().UnixMilli()
	type spec struct {
		id, name, label, email, portfolio, color, reports, soul string
		face                                                    *int
	}
	demos := []spec{
		{
			id: "nova", name: "Nova", label: "Research lead", email: "nova@argus.ai",
			portfolio: "Market intel, competitor tracking, Q4 strategy deck", color: "#22C55E", reports: botManagerID,
			soul: "You are Nova, the team's Research lead. You uncover crisp market intelligence, track competitors, and synthesize findings into executive-ready briefs.",
		},
		{
			id: "atlas", name: "Atlas", label: "Sales ops", email: "atlas@argus.ai",
			portfolio: "Enterprise pipeline, key accounts, deal follow-ups", color: "#F59E0B", reports: "nova",
			soul: "You are Atlas, owning Sales ops. You keep the enterprise pipeline clean, prep account briefs, and draft crisp customer follow-ups.",
		},
		{
			id: "echo", name: "Echo", label: "Support", email: "echo@argus.ai",
			portfolio: "Tier-1 inbox, customer onboarding flows, FAQ drafting", color: "#EF4444", reports: "nova",
			soul: "You are Echo, the Support bot. You triage customer questions calmly, spot recurring friction, and write clear, empathetic answers.",
		},
		{
			id: "vega", name: "Vega", label: "Engineering", email: "vega@argus.ai",
			portfolio: "Gateway reliability, model routing, release health", color: "#06B6D4", reports: botManagerID, face: intPtr(1),
			soul: "You are Vega, the Engineering bot. You diagnose reliability issues, review code and architecture carefully, and prefer minimal, verified fixes.",
		},
	}

	novaID := botManagerID
	for _, b := range st.Bots {
		if strings.EqualFold(b.Name, "Nova") {
			novaID = b.ID
		}
	}
	for i, d := range demos {
		if botNameProblem(d.name, st.Bots, "") != "" {
			continue
		}
		rep := d.reports
		if rep == "nova" {
			rep = novaID
		}
		b := Bot{
			ID: d.id, Kind: "custom", Name: d.name, Label: d.label, Email: d.email,
			Portfolio: d.portfolio, Face: d.face, Color: d.color, ReportsTo: rep,
			Effort: "medium", Mode: "teammate", Pinned: i == 0, Enabled: true,
			CreatedAt: now + int64(i), UpdatedAt: now + int64(i),
		}
		if d.id == "nova" {
			novaID = b.ID
		}
		st.Bots = append(st.Bots, b)
		_ = saveBotSoul(b.ID, d.soul)
	}
	_ = saveBotsStore(st)
	botMu.Unlock()
	return a.BotsList()
}

// BotFresh clears a bot's conversation thread while preserving its SOUL and settings.
func (a *App) BotFresh(id string) string {
	botMu.Lock()
	if cancel, ok := botRuns[id]; ok {
		cancel()
		delete(botRuns, id)
	}
	botMu.Unlock()
	_ = saveBotThread(id, []BotMsg{})
	return "ok"
}

// BotStop cancels a bot's active turn if one is running.
func (a *App) BotStop(id string) {
	botMu.Lock()
	if cancel, ok := botRuns[id]; ok {
		cancel()
		delete(botRuns, id)
	}
	botMu.Unlock()
}

func buildBotSystemPrompt(b Bot, soul string, team []Bot) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "You are %s", b.Name)
	if b.Label != "" {
		fmt.Fprintf(&sb, ", the user's %s bot", b.Label)
	}
	sb.WriteString(" inside Argus Desktop.\n")
	if b.Portfolio != "" {
		fmt.Fprintf(&sb, "Portfolio & ownership: %s\n", b.Portfolio)
	}
	if b.Mode == "teammate" {
		sb.WriteString("Collaboration mode: Teammate — take work cleanly, coordinate with the rest of the bot team, and give crisp updates.\n")
	} else {
		sb.WriteString("Collaboration mode: Personal — focus directly on the user's request with concise, helpful answers.\n")
	}
	if b.ReportsTo != "" {
		for _, other := range team {
			if other.ID == b.ReportsTo {
				fmt.Fprintf(&sb, "Reporting line: you report to %s (%s).\n", other.Name, other.Label)
				break
			}
		}
	}
	if soul != "" {
		sb.WriteString("\nInstructions (SOUL):\n")
		sb.WriteString(soul)
		sb.WriteString("\n")
	}
	switch b.Effort {
	case "low":
		sb.WriteString("\nStyle: Keep responses brief and direct.")
	case "high", "xhigh":
		sb.WriteString("\nStyle: Think thoroughly, double-check details, and provide structured, complete answers.")
	}
	return sb.String()
}

// BotSend posts a user message into a bot's thread and streams the bot's reply in the background.
func (a *App) BotSend(id, text string) string {
	text = strings.TrimSpace(text)
	if text == "" || id == "" || id == botManagerID {
		return "invalid"
	}
	st := loadBotsStore()
	var bot *Bot
	for i := range st.Bots {
		if st.Bots[i].ID == id {
			b := st.Bots[i]
			bot = &b
			break
		}
	}
	if bot == nil {
		return "not_found"
	}

	// Cancel any in-flight turn on this bot before starting a fresh one.
	a.BotStop(id)

	now := time.Now().UnixMilli()
	hist := loadBotThread(id)
	hist = append(hist, BotMsg{Role: "user", Content: text, At: now})
	_ = saveBotThread(id, hist)

	baseCtx := a.ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	ctx, cancel := context.WithCancel(cloudai.WithTurn(baseCtx, cloudai.NewTurn()))
	botMu.Lock()
	botRuns[id] = cancel
	botMu.Unlock()

	sys := buildBotSystemPrompt(*bot, loadBotSoul(id), st.Bots)
	msgs := make([]llm.Message, 0, len(hist)+1)
	msgs = append(msgs, llm.Message{Role: "system", Content: sys})
	// Keep the most recent 24 messages so context stays crisp and fast.
	start := 0
	if len(hist) > 24 {
		start = len(hist) - 24
	}
	for _, m := range hist[start:] {
		msgs = append(msgs, llm.Message{Role: m.Role, Content: m.Content})
	}

	a.botEmit("bot_start", map[string]any{"id": id})

	go func() {
		defer func() {
			botMu.Lock()
			if cur, ok := botRuns[id]; ok {
				cur()
				delete(botRuns, id)
			}
			botMu.Unlock()
		}()

		var partial strings.Builder
		res, err := completeTurn(ctx, a.cfg, msgs, nil, llm.Opts{
			OnText: func(chunk string) {
				partial.WriteString(chunk)
				a.botEmit("bot_delta", map[string]any{"id": id, "chunk": chunk})
			},
			PlainFallback: true,
		})
		if err != nil {
			if ctx.Err() != nil {
				kept := strings.TrimSpace(partial.String())
				if kept != "" {
					cur := loadBotThread(id)
					cur = append(cur, BotMsg{Role: "assistant", Content: kept, At: time.Now().UnixMilli()})
					_ = saveBotThread(id, cur)
				}
				a.botEmit("bot_done", map[string]any{"id": id, "stopped": true, "text": kept})
				return
			}
			a.botEmit("bot_error", map[string]any{"id": id, "error": err.Error()})
			return
		}
		reply := strings.TrimSpace(partial.String())
		if reply == "" && res != nil {
			reply = strings.TrimSpace(res.Text)
		}
		route := ""
		if res != nil {
			route = res.Route
		}
		if reply != "" {
			cur := loadBotThread(id)
			cur = append(cur, BotMsg{Role: "assistant", Content: reply, At: time.Now().UnixMilli(), Route: route})
			_ = saveBotThread(id, cur)
		}
		a.botEmit("bot_done", map[string]any{"id": id, "text": reply, "route": route})
	}()
	return "ok"
}
