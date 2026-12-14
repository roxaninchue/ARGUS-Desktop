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
	"github.com/lacksonkapapahue/argus-desktop/internal/config"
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
	Kind        string `json:"kind"` // "manager" | "domain" | "custom"
	Name        string `json:"name"`
	Label       string `json:"label"`
	Email       string `json:"email"`
	Portfolio   string `json:"portfolio"`
	Face        *int   `json:"face,omitempty"` // 0..5 (Blob, Square, Drop, Pebble, Cloud, Leaf); nil = hash from name
	Color       string `json:"color"`          // #RRGGBB
	ReportsTo   string `json:"reports_to"`     // "" for manager, else bot id
	Effort      string `json:"effort"`         // "low" | "medium" | "high" | "xhigh"
	Mode        string `json:"mode"`           // "personal" | "teammate"
	Pinned      bool   `json:"pinned"`
	Enabled     bool   `json:"enabled"`
	CreatedAt   int64  `json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
	LastPreview string `json:"last_preview,omitempty"`
	LastAt      int64  `json:"last_at,omitempty"`
	MsgCount    int    `json:"msg_count,omitempty"`
	Running     bool   `json:"running,omitempty"`

	// 0.25.0: real tools, scoped to the bot's job (bots_kits.go).
	Kits       []string `json:"kits"`                  // kit ids, e.g. ["web","files","terminal"]
	Place      string   `json:"place,omitempty"`       // "sandbox" (its own Linux computer) | "computer" (a folder here)
	Folder     string   `json:"folder,omitempty"`      // workspace folder on this computer ("" = its own under ~/.argus)
	Distro     string   `json:"distro,omitempty"`      // its Linux computer's distro (default alpine)
	InstanceID string   `json:"instance_id,omitempty"` // its Linux computer, once made
	WorkPlace  string   `json:"work_place,omitempty"`  // resolved: sandbox | computer (read-only, for the UI)
	Tools      []string `json:"tools,omitempty"`       // resolved tool names (read-only, for the UI)
	Needs      string   `json:"needs,omitempty"`       // a pending approval or question line (read-only)
	Try        []string `json:"try,omitempty"`         // first tasks to try (starters; read-only)

	// 0.25.1: tasks it does on a schedule (bots_life.go).
	Routines []BotRoutine `json:"routines,omitempty"`
}

type BotMsg struct {
	Role     string    `json:"role"` // "user" | "assistant"
	Content  string    `json:"content"`
	At       int64     `json:"at"`
	Route    string    `json:"route,omitempty"`
	From     string    `json:"from,omitempty"`      // user messages: "user" | "lead" (a task from Argus)
	Steps    []BotStep `json:"steps,omitempty"`     // assistant messages: the tools it used
	Seconds  float64   `json:"seconds,omitempty"`   // assistant messages: how long it worked
	Queued   bool      `json:"queued,omitempty"`    // user messages waiting for the run in progress
	FromName string    `json:"from_name,omitempty"` // a task from another bot: its name
	Files    []string  `json:"files,omitempty"`     // 0.25.1: files you handed over with it (names in its inbox)
	// Unreleased (bots_pure.go): the receipt and claim check on a reply, shown under it; never sent to the model.
	Receipt     []receiptItem `json:"receipt,omitempty"`
	ReceiptLine string        `json:"receipt_line,omitempty"`
	Unproven    []string      `json:"unproven,omitempty"`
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
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Label        string   `json:"label"`
	Email        string   `json:"email"`
	Portfolio    string   `json:"portfolio"`
	Instructions string   `json:"instructions"`
	Face         *int     `json:"face,omitempty"`
	Color        string   `json:"color"`
	ReportsTo    string   `json:"reports_to"`
	Effort       string   `json:"effort"`
	Mode         string   `json:"mode"`
	Pinned       bool     `json:"pinned"`
	Kits         []string `json:"kits"`
	Place        string   `json:"place"`
	Folder       string   `json:"folder"`
	Distro       string   `json:"distro"`
}

type BotResult struct {
	OK    bool   `json:"ok"`
	Bot   *Bot   `json:"bot,omitempty"`
	Error string `json:"error,omitempty"`
}

func botsFile() string               { return filepath.Join(config.Dir(), "desktop", "bots.json") }
func botDir(id string) string        { return filepath.Join(config.Dir(), "desktop", "bots", id) }
func botSoulPath(id string) string   { return filepath.Join(botDir(id), "SOUL.md") }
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
	for i := range others {
		if others[i].Kits == nil {
			others[i].Kits = botDefaultKits(others[i].Label, others[i].Portfolio)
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
	if h := loadEmitHook(); h != nil { // tests
		h(event, data)
		return
	}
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
		botResolve(b)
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
			if id != botManagerID {
				botResolve(&b)
			}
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
	kits := botCleanKits(req.Kits)
	if req.Kits == nil {
		kits = botDefaultKits(req.Label, req.Portfolio)
	}
	place := strings.ToLower(strings.TrimSpace(req.Place))
	if place != "computer" && place != "sandbox" {
		place = ""
	}
	distro := strings.ToLower(strings.TrimSpace(req.Distro))
	if termFindDistroSpec(distro) == nil {
		distro = ""
	}
	folder := strings.TrimSpace(req.Folder)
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
			Kits:      kits,
			Place:     place,
			Folder:    folder,
			Distro:    distro,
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
				st.Bots[i].Kits = kits
				st.Bots[i].Place = place
				st.Bots[i].Folder = folder
				if distro != "" && distro != st.Bots[i].Distro && st.Bots[i].InstanceID != "" {
					st.Bots[i].InstanceID = "" // a new distro means a new computer next time
				}
				st.Bots[i].Distro = distro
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
	return a.BotDeleteKeep(id, false)
}

// BotDeleteKeep removes a bot. Its own Linux computer goes with it, unless keepComputer: then the
// computer stays as an ordinary instance of yours ("Vega's computer"), with what the bot left in it.
func (a *App) BotDeleteKeep(id string, keepComputer bool) BotResult {
	botMu.Lock()
	if id == botManagerID {
		botMu.Unlock()
		return BotResult{OK: false, Error: brand.NAME + " is the built-in team lead and can't be deleted."}
	}
	if cancel, ok := botRuns[id]; ok {
		cancel()
		delete(botRuns, id)
	}
	a.botJobs().StopOwned("bot:" + id) // 0.25.2: its servers go with it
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
	a.botForgetModel(id)
	// 0.25.0: its own Linux computer goes with it.
	for _, in := range a.termOwnedBy(id) {
		if keepComputer {
			a.botReleaseComputer(in)
			continue
		}
		a.botForgetComputer(in)
		_ = a.TermInstanceDelete(in)
	}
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
		kits                                                    []string
	}
	demos := []spec{
		{
			id: "nova", name: "Nova", label: "Research lead", email: "nova@argus.ai",
			portfolio: "Market intel, competitor tracking, Q4 strategy deck", color: "#22C55E", reports: botManagerID, kits: []string{"web", "files", "desktop"},
			soul: "You are Nova, the team's Research lead. You uncover crisp market intelligence, track competitors, and synthesize findings into executive-ready briefs.",
		},
		{
			id: "atlas", name: "Atlas", label: "Sales ops", email: "atlas@argus.ai",
			portfolio: "Enterprise pipeline, key accounts, deal follow-ups", color: "#F59E0B", reports: "nova", kits: []string{"web", "files", "memory"},
			soul: "You are Atlas, owning Sales ops. You keep the enterprise pipeline clean, prep account briefs, and draft crisp customer follow-ups.",
		},
		{
			id: "echo", name: "Echo", label: "Support", email: "echo@argus.ai",
			portfolio: "Tier-1 inbox, customer onboarding flows, FAQ drafting", color: "#EF4444", reports: "nova", kits: []string{"web", "memory"},
			soul: "You are Echo, the Support bot. You triage customer questions calmly, spot recurring friction, and write clear, empathetic answers.",
		},
		{
			id: "vega", name: "Vega", label: "Engineering", email: "vega@argus.ai",
			portfolio: "Gateway reliability, model routing, release health", color: "#06B6D4", reports: botManagerID, face: intPtr(1), kits: []string{"web", "files", "terminal", "desktop"},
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
			CreatedAt: now + int64(i), UpdatedAt: now + int64(i), Kits: d.kits,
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
