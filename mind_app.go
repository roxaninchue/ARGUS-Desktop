package main

// One mind (v0.16+): one continuous main conversation, a journal of every turn and a
// memories table as the source of truth (internal/mind). This file wires it into the
// app: the one-time migration, journaling and the cheap save-as-you-go pass after each
// turn, the idle review, the memory tools and the prompt block. Shared text and schema:
// docs/plans/plan-one-mind.md.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/mind"
	"github.com/lacksonkapapahue/argus-desktop/internal/store"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// mainConv is the id of the one continuous main conversation (Chat mode, no project).
const mainConv = "main"

const (
	migratedKey   = "migrated_v1"    // chats imported into the journal
	importedKey   = "imported_v1"    // argus.db memories imported into the memories table
	idleAfter     = 10 * time.Minute // no turn for this long = idle
	reviewEvery   = 10 * time.Minute // at most one review chunk per this
	reviewChunk   = 12000            // characters of journal per review call
	coreChars     = 1600             // pinned core budget in the prompt
	indexPerKind  = 14
	extractTurnCh = 6000 // characters of the finished turn the after-turn pass reads
)

var mindState struct {
	sync.Mutex
	lastTurn   time.Time
	lastReview time.Time
	reviewing  bool
}

func mindDB() *mind.DB {
	d, err := mind.Default()
	if err != nil {
		return nil
	}
	return d
}

// mindReviewOn: Settings › Behaviour › Learning › Review past chats when idle (default on).
func (a *App) mindReviewOn() bool { return a.prefs.MindReview == nil || *a.prefs.MindReview }

func (a *App) SetMindReview(on bool) { a.setPrefs(func(pr *Prefs) { pr.MindReview = &on }) }

// startMind runs the migration in the background and starts the idle-review clock.
func (a *App) startMind() {
	mindState.Lock()
	mindState.lastTurn = time.Now()
	mindState.Unlock()
	go func() {
		a.migrateMind()
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for range t.C {
			a.maybeIdleReview(context.Background(), false)
		}
	}()
}

// migrateMind imports every saved chat into the journal (queued for review) and the
// argus.db memories into the memories table, once. Both steps are idempotent: journal
// rows are unique per (conv, turn), imported memories carry their argus.db id, and a
// flag records each finished step. Chat files are never changed or deleted.
func (a *App) migrateMind() (journaled, imported int) {
	d := mindDB()
	if d == nil {
		return 0, 0
	}
	if d.Meta(migratedKey) == "" {
		for _, c := range a.allConvs() {
			var ms []mind.Msg
			for i, m := range c.Messages {
				ms = append(ms, mind.Msg{Turn: i, Role: m.Role, Content: m.Content, At: c.Updated})
			}
			n, err := d.Journal(c.ID, ms)
			if err != nil {
				return journaled, imported // try again next launch; nothing is lost
			}
			journaled += n
		}
		_ = d.SetMeta(migratedKey, time.Now().Format(time.RFC3339))
	}
	if d.Meta(importedKey) == "" {
		have := map[int64]bool{}
		for _, m := range d.All() {
			if m.Mirror != 0 {
				have[m.Mirror] = true
			}
		}
		for _, f := range tools.Facts() {
			id, _ := strconv.ParseInt(strings.TrimPrefix(f.ID, "m"), 10, 64)
			if id == 0 || have[id] {
				continue
			}
			kind := mind.NormKind(f.Category)
			if _, err := d.Save(mind.Memory{Kind: kind, Subject: subjectOf(f.Text), Text: f.Text, Mirror: id, Created: f.Date.Unix()}); err == nil {
				imported++
			}
		}
		_ = d.SetMeta(importedKey, time.Now().Format(time.RFC3339))
	}
	return journaled, imported
}

// subjectOf guesses a subject for an imported line: its first capitalised name, else "general".
func subjectOf(text string) string {
	for i, w := range strings.Fields(text) {
		w = strings.Trim(w, ".,:;!?'\"()")
		if i > 0 && len(w) > 1 && w[0] >= 'A' && w[0] <= 'Z' {
			return w
		}
	}
	if f := strings.Fields(text); len(f) > 0 && f[0] == "User" {
		return f[0]
	}
	return "general"
}

// journalConv appends a conversation's new messages to the journal.
func journalConv(id string, hist []llm.Message) []int64 {
	d := mindDB()
	if d == nil || id == "" {
		return nil
	}
	from := d.Journaled(id) + 1
	if from > len(hist) { // cleared or edited: keep what's there, add nothing twice
		return nil
	}
	var ms []mind.Msg
	for i := from; i < len(hist); i++ {
		role := hist[i].Role
		if role == "user" && !hist[i].ByPerson() {
			role = "report" // an agent's report or a job result: idle review never reads it as the person
		}
		ms = append(ms, mind.Msg{Turn: i, Role: role, Content: hist[i].Content})
	}
	_, _ = d.Journal(id, ms)
	return nil
}

// mindAfterTurn journals the turn and runs the cheap save-as-you-go pass (background).
func (a *App) mindAfterTurn(id string, hist []llm.Message) {
	mindState.Lock()
	mindState.lastTurn = time.Now()
	mindState.Unlock()
	journalConv(id, hist)
	if !a.learnOn() || a.cfg == nil {
		return
	}
	if t := turnSlice(hist); t.Reply == "" {
		// 0.27.1 (Mark): a turn that failed showed "Remembered" under its error. Nothing is
		// saved from a turn that got no answer; Retry saves it with the answer.
		return
	}
	go func() {
		d := mindDB()
		if d == nil {
			return
		}
		// The finished turn: from the last user message on, user + assistant text only.
		start := 0
		for i := len(hist) - 1; i >= 0; i-- {
			if hist[i].Role == "user" {
				start = i
				break
			}
		}
		said := personSaid(hist, saidTurns)
		var b strings.Builder
		for _, m := range hist[start:] {
			if (m.Role == "user" || m.Role == "assistant") && strings.TrimSpace(m.Content) != "" {
				b.WriteString(m.Role + ": " + m.Content + "\n")
			}
		}
		text := b.String()
		if len(text) > extractTurnCh {
			text = text[:extractTurnCh]
		}
		if len(strings.TrimSpace(text)) < 20 {
			return
		}
		ms := a.extract(d, text, said)
		ids := []int64{}
		for _, t := range d.Unreviewed(1 << 30) {
			if t.Conv == id {
				ids = append(ids, t.ID)
			}
		}
		for _, m := range ms {
			a.mindSave(d, m)
		}
		if ms != nil {
			_ = d.MarkReviewed(ids) // the turn was read; the idle review can skip it
		}
	}()
}

// extract asks the cheapest model what to remember from text. nil = the call failed.
// 0.27.2: EXISTING is the pinned core plus every saved line the turn's words touch, each with
// its id, so the pass can skip what is there in other words, replace what changed and forget.
//
// Every line comes back with its source: user_stated only when the user's own words carry it
// (saidByUser), else agent_inferred, so mindSave's write policy screens what came from a reply.
func (a *App) extract(d *mind.DB, text string, said []string) []mind.Memory {
	a.setMindNames()
	seen := map[int64]bool{}
	var existing strings.Builder
	add := func(ms []mind.Memory) {
		for _, m := range ms {
			if seen[m.ID] || existing.Len() > 6000 {
				continue
			}
			seen[m.ID] = true
			fmt.Fprintf(&existing, "- [%d] %s · %s: %s\n", m.ID, m.Kind, m.Subject, m.Text)
		}
	}
	add(d.Core(coreChars))
	add(d.Search(text, "", 25))
	msgs := []llm.Message{{Role: "system", Content: mind.ExtractPrompt},
		{Role: "user", Content: "EXISTING:\n" + firstNonEmpty(existing.String(), "(none)\n") + "\nCONVERSATION:\n" + text}}
	out, err := llmQuick(context.Background(), a, msgs)
	if err != nil {
		return nil
	}
	ms := mind.ParseExtract(out)
	if ms == nil {
		ms = []mind.Memory{}
	}
	for i := range ms {
		ms[i].Source = sourceOf(ms[i].Text, said)
	}
	return ms
}

// saidTurns is how many of the person's latest messages can make a line user_stated.
const saidTurns = 4

// personSaid is the last n messages the person typed in hist (never an agent's report, a job result or
// an autopilot reply, which are user-role but not theirs).
func personSaid(hist []llm.Message, n int) []string {
	var out []string
	for i := len(hist) - 1; i >= 0 && len(out) < n; i-- {
		if hist[i].ByPerson() && !strings.HasPrefix(hist[i].Content, autoPrefix) {
			out = append(out, hist[i].Content)
		}
	}
	return out
}

// saveSource is a memory_save line's source: the person's latest messages in this chat decide it.
func (a *App) saveSource(e *tools.Env, text string) string {
	if e == nil || e.Conv == nil {
		return "agent_inferred"
	}
	return sourceOf(text, personSaid(a.convHist(e.Conv()), saidTurns))
}

// sayWords is text as lowercase words in order, short ones kept ("is", "my"), so word pairs follow the wording.
func sayWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r > 127) })
}

// sourceOf is where a memory line came from, judged in code and never taken from the model's word:
// user_stated when at least 60% of its consecutive word pairs are in one message the person wrote,
// else agent_inferred. Pairs, not a bag of words: a line stitched from words they used elsewhere fails.
func sourceOf(line string, said []string) string {
	lw := sayWords(line)
	if len(lw) < 2 {
		return "agent_inferred"
	}
	for _, msg := range said {
		mw := sayWords(msg)
		have := map[[2]string]bool{}
		for i := 1; i < len(mw); i++ {
			have[[2]string{mw[i-1], mw[i]}] = true
		}
		n := 0
		for i := 1; i < len(lw); i++ {
			if have[[2]string{lw[i-1], lw[i]}] {
				n++
			}
		}
		if n*10 >= (len(lw)-1)*6 {
			return "user_stated"
		}
	}
	return "agent_inferred"
}

// setMindNames tells the memory table the names the user goes by (the account's first name).
func (a *App) setMindNames() {
	if f := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(a.firstNameLine()), "User's first name:")); f != "" {
		mind.UserNames = []string{strings.TrimSuffix(f, ".")}
	}
}

// llmQuick is the cheap model call (swappable in tests): llm.Quick over the user's own
// providers, free models first.
var llmQuick = func(ctx context.Context, a *App, msgs []llm.Message) (string, error) {
	return llm.Quick(ctx, a.cfg, msgs, 60*time.Second)
}

// mindSave writes one memory and keeps an argus.db copy in step so Argus CLI sees it.
// A line marked Forget deletes that memory instead (0.27.2).
func (a *App) mindSave(d *mind.DB, m mind.Memory) mind.Saved {
	if m.Forget > 0 {
		if old, ok := d.Get(m.Forget); ok {
			a.mindDelete(d, old)
			return mind.Saved{ID: old.ID, Action: "forgot", Old: old.Text}
		}
		return mind.Saved{}
	}
	// Argus_Loop.md Learn and Invariant 1: secrets are never kept, and a line that reads as instructions
	// or as the task in progress is kept only when the user said it (mind.CheckLine, the pure chat's policy).
	if m.Text != "" {
		if v := mind.CheckLine(m.Text, m.Source); !v.OK {
			return mind.Saved{Action: "refused", Old: v.Reason}
		}
	}
	a.setMindNames()
	r, err := d.Save(m)
	for _, x := range d.TakeDropped() {
		a.dropMirror(x) // copies Save merged away
	}
	if err != nil {
		return r
	}
	if db, err := store.Default(); err == nil {
		cur, _ := d.Get(r.ID)
		if cur.Mirror != 0 {
			_ = db.Edit(cur.Mirror, cur.Text)
		} else if id, _, err := db.Add(cur.Text, "", "", time.Now()); err == nil && id > 0 {
			d.SetMirror(r.ID, id)
		}
	}
	if r.Action != "same" {
		a.emit("learned", map[string]any{"kind": "memory", "action": map[string]string{"added": "saved", "updated": "updated"}[r.Action], "text": m.Text, "auto": true})
	}
	return r
}

// mindDelete forgets one memory everywhere: the memory table, its argus.db copy, and the
// chats' carried-over lines that say the same (0.27.2: "forget the snake" left all three).
func (a *App) mindDelete(d *mind.DB, m mind.Memory) {
	if d.Delete(m.ID) != nil {
		return
	}
	a.dropMirror(m)
	a.emit("learned", map[string]any{"kind": "memory", "action": "forgot", "text": m.Text, "auto": true})
}

func (a *App) dropMirror(m mind.Memory) {
	if m.Mirror == 0 {
		return
	}
	if db, err := store.Default(); err == nil {
		_ = db.Delete(m.Mirror)
	}
}

// ---------- idle review ----------

// idleOK: no turn for idleAfter, nothing running, on mains power and a quiet CPU.
func (a *App) idleOK() bool {
	a.mu.Lock()
	busy := a.busy
	a.mu.Unlock()
	mindState.Lock()
	idle := time.Since(mindState.lastTurn) >= idleAfter
	mindState.Unlock()
	return !busy && idle && onMains() && cpuQuiet()
}

// maybeIdleReview reviews one chunk of unreviewed journal turns when Argus is idle
// (force skips the idle and throttle checks; tests). Returns how many turns it marked.
func (a *App) maybeIdleReview(ctx context.Context, force bool) int {
	if !a.mindReviewOn() || a.cfg == nil {
		return 0
	}
	mindState.Lock()
	if mindState.reviewing || (!force && time.Since(mindState.lastReview) < reviewEvery) {
		mindState.Unlock()
		return 0
	}
	mindState.Unlock()
	if !force && !a.idleOK() {
		return 0
	}
	d := mindDB()
	if d == nil {
		return 0
	}
	ts := d.Unreviewed(reviewChunk)
	if len(ts) == 0 {
		return 0
	}
	mindState.Lock()
	mindState.reviewing, mindState.lastReview = true, time.Now()
	mindState.Unlock()
	defer func() { mindState.Lock(); mindState.reviewing = false; mindState.Unlock() }()
	var said []string
	for _, t := range ts {
		if t.Role == "user" && !strings.HasPrefix(t.Content, autoPrefix) { // reports are journaled as "report"
			said = append(said, t.Content)
		}
	}
	ms := a.extract(d, mind.Transcript(ts), said)
	if ms == nil {
		return 0 // the model call failed: keep them queued
	}
	for _, m := range ms {
		if m.SourceTurn == 0 {
			m.SourceTurn = ts[0].ID
		}
		a.mindSave(d, m)
	}
	ids := make([]int64, len(ts))
	for i, t := range ts {
		ids[i] = t.ID
	}
	_ = d.MarkReviewed(ids)
	return len(ids)
}

// onMains: false only when we can tell the PC runs on battery (Linux sysfs).
func onMains() bool {
	if runtime.GOOS != "linux" {
		return true
	}
	ms, _ := filepath.Glob("/sys/class/power_supply/*/online")
	if len(ms) == 0 {
		return true
	}
	for _, p := range ms {
		if b, err := os.ReadFile(p); err == nil && strings.TrimSpace(string(b)) == "1" {
			return true
		}
	}
	return false
}

// cpuQuiet: the 1-minute load is under half the cores (Linux/macOS /proc); true elsewhere.
func cpuQuiet() bool {
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return true
	}
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return true
	}
	l, err := strconv.ParseFloat(f[0], 64)
	return err != nil || l < float64(runtime.NumCPU())/2
}

// ---------- prompt ----------

// mindBlock is ONE MIND + WHAT YOU KNOW (pinned core + memory index).
func (a *App) mindBlock(query string) string {
	d := mindDB()
	if d == nil {
		return ""
	}
	return "\n" + mind.MindRule + "\n" + mind.Block(d.CoreFor(coreChars, query, a.workScoped()), d.Index(indexPerKind))
}

// ---------- tools ----------

func init() {
	tools.Register("memory_search", "Search what you know about the user (the memory table): profile, preferences, people, projects, decisions, facts. Use it before answering anything personal or about past plans; the prompt only carries a pinned core and an index of subjects.",
		[][3]string{{"query", "string", "Words or a subject from the MEMORY INDEX"}, {"kind", "string", "Optional: profile, preference, person, project, decision or fact"}, {"limit", "integer", "Max results (default 10)"}}, []string{"query"},
		func(e *tools.Env, args map[string]any) string {
			d := mindDB()
			if d == nil {
				return "Error: memory isn't available."
			}
			ms := d.Search(tools.ArgS(args, "query"), tools.ArgS(args, "kind"), tools.ArgI(args, "limit", 10))
			if len(ms) == 0 {
				return "Nothing in memory matches. Try other words, or search_chat for earlier conversations."
			}
			var b strings.Builder
			for _, m := range ms {
				fmt.Fprintf(&b, "[%d] %s · %s: %s (updated %s)\n", m.ID, m.Kind, m.Subject, m.Text, time.Unix(m.Updated, 0).Format("2 Jan 2006"))
			}
			return b.String()
		})
	memSave := func(e *tools.Env, args map[string]any) string {
		d := mindDB()
		if d == nil || theApp == nil {
			return "Error: memory isn't available."
		}
		text := firstNonEmpty(tools.ArgS(args, "text"), tools.ArgS(args, "fact"))
		r := theApp.mindSave(d, mind.Memory{Kind: firstNonEmpty(tools.ArgS(args, "kind"), "fact"), Subject: firstNonEmpty(tools.ArgS(args, "subject"), "user"), Text: text, Related: tools.ArgS(args, "related"), Replaces: idArg(tools.ArgS(args, "replaces")),
			Source: theApp.saveSource(e, text)})
		switch r.Action {
		case "refused":
			return "Not saved: " + r.Old + "."
		case "added":
			return fmt.Sprintf("Saved [%d].", r.ID)
		case "updated":
			return fmt.Sprintf("Updated [%d] (was: %s).", r.ID, r.Old)
		case "same":
			return fmt.Sprintf("Already known [%d].", r.ID)
		}
		return "Error: nothing saved (empty line?)."
	}
	tools.Register("memory_save", "Save one lasting thing the user asked you to remember (lines are also saved automatically after each turn). One line with the user's conditions kept exactly. A line that repeats or supersedes a saved one replaces it (newest wins); pass replaces=id when you know which.",
		[][3]string{{"kind", "string", "profile, preference, person, project, decision or fact"}, {"subject", "string", "Who or what it's about: 'user' for the user themself, else e.g. 'Rhea Banda', 'HomeGlow'"}, {"text", "string", "The line to remember"}, {"replaces", "string", "Optional: id of the saved line this one replaces"}, {"related", "string", "Optional other subjects, comma-separated"}}, []string{"text"}, memSave)
	// 0.27.2: remember / recall / forget were the older argus.db tools; a "forget" there left the
	// memory table untouched. They are now the same one store under their old names.
	tools.Register("remember", "Same as memory_save.", [][3]string{{"fact", "string", "One short sentence"}, {"replaces", "string", "Optional: id it replaces"}}, []string{"fact"}, memSave)
	tools.Register("recall", "Same as memory_search.", [][3]string{{"query", "string", "Words to look for"}, {"limit", "integer", "Max results"}}, []string{"query"},
		func(e *tools.Env, args map[string]any) string { return tools.Run(e, "memory_search", mustJSON(args)) })
	tools.Register("forget", "Delete saved memories when the user asks you to forget something. First memory_search for it (try the other words it may be saved under), then forget each line by id ([12]); words instead of an id delete the lines clearly about them. Says what was removed; never save a note about it instead.",
		[][3]string{{"text", "string", "A memory id like 12 or #12, or the words the lines are about ('neighbour snake')"}}, []string{"text"},
		func(e *tools.Env, args map[string]any) string {
			d := mindDB()
			if d == nil || theApp == nil {
				return "Error: memory isn't available."
			}
			q := tools.ArgS(args, "text")
			var gone []mind.Memory
			if id := idArg(q); id > 0 {
				if m, ok := d.Get(id); ok {
					gone = append(gone, m)
				}
			} else {
				gone = forgetMatches(d.Search(q, "", 40), q)
			}
			if len(gone) == 0 {
				return "No saved memory matches " + q + ". Nothing to remove."
			}
			var b strings.Builder
			for _, m := range gone {
				theApp.mindDelete(d, m)
				fmt.Fprintf(&b, "\n- %s", m.Text)
			}
			return fmt.Sprintf("Forgot %d line(s):%s", len(gone), b.String())
		})
	tools.Register("memory_update", "Rewrite one memory line by id (from memory_search) when it changed, so there's never an old and a new version. Optional new kind or subject.",
		[][3]string{{"id", "integer", "Memory id"}, {"text", "string", "The new line"}, {"kind", "string", "Optional new kind"}, {"subject", "string", "Optional new subject"}}, []string{"id", "text"},
		func(e *tools.Env, args map[string]any) string {
			d := mindDB()
			if d == nil {
				return "Error: memory isn't available."
			}
			id := int64(tools.ArgI(args, "id", 0))
			if err := d.Update(id, tools.ArgS(args, "text"), tools.ArgS(args, "kind"), tools.ArgS(args, "subject")); err != nil {
				return "Error: " + err.Error()
			}
			if m, ok := d.Get(id); ok && m.Mirror != 0 {
				if db, err := store.Default(); err == nil {
					_ = db.Edit(m.Mirror, m.Text)
				}
			}
			return fmt.Sprintf("Updated [%d].", id)
		})
}

// workScoped says whether a memory subject belongs to one design or project (its name shares a
// word with the subject: "bake sale page" and "Kabulonga Primary School Bake Sale"). 0.26.3.
func (a *App) workScoped() func(string) bool {
	names := map[string]bool{}
	add := func(s string) {
		for _, w := range mind.Words(s) {
			names[w] = true
		}
	}
	for _, e := range libAll() {
		add(e.Name)
		add(filepath.Base(e.Folder))
	}
	for _, p := range loadProjects() {
		add(p.Name)
	}
	return func(subject string) bool {
		for _, w := range mind.Words(subject) {
			if names[w] {
				return true
			}
		}
		return false
	}
}

// idArg reads 12, "12" or "#12" (0 when it isn't an id).
func idArg(s string) int64 {
	s = strings.TrimPrefix(strings.Trim(strings.TrimSpace(s), "[]"), "#")
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

func mustJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

// forgetMatches keeps the search hits that are really about q: every meaning word of q that
// is in some hit must be in the line, or in the line's subject (not just one shared word).
func forgetMatches(hits []mind.Memory, q string) []mind.Memory {
	ws := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(q), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len(w) > 3 && !forgetFiller[w] {
			ws[strings.TrimSuffix(w, "s")] = true
		}
	}
	if len(ws) == 0 {
		return nil
	}
	var out []mind.Memory
	for _, m := range hits {
		line := strings.ToLower(m.Subject + " " + m.Text)
		n := 0
		for w := range ws {
			if strings.Contains(line, w) {
				n++
			}
		}
		if n*2 >= len(ws) || n >= 2 {
			out = append(out, m)
		}
	}
	return out
}

var forgetFiller = map[string]bool{"anything": true, "about": true, "everything": true, "that": true, "this": true, "with": true, "please": true, "forget": true, "memory": true, "memories": true, "saved": true, "thing": true, "things": true, "stuff": true, "their": true, "there": true}
