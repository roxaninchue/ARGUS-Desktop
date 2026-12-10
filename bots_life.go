package main

// 0.25.1: how bots live with the rest of Argus.
//
//   - Files you drop on a bot's thread are copied into its workspace (its Linux computer's
//     /root/inbox, or inbox/ in its folder) and the message says where, so it can open them.
//   - Routines: "every weekday at 9, check …" runs on the bot's own queue while Argus is open. A run
//     missed while the computer was off runs once when Argus starts, never a backlog.
//   - Alerts: a bot's notify is titled with its name and opens its thread. Any bot that finishes a
//     task (or a routine) while Argus is hidden says so in one notification, like the main chat.
//   - Home shows the team on purpose: who needs you, then the newest reports (bots_home in
//     home_app.go). Team results inside the main chat stay off Home's "your last message".

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/notify"
)

// ---------------- files you hand a bot ----------------

const (
	botFileMax  = 100 << 20 // one file
	botFilesMax = 300 << 20 // one hand-over
	botFilesN   = 500       // files in one hand-over (folders count each file)
)

// botFilesNote starts the line a hand-over adds to the message (the UI shows it as chips).
const botFilesNote = "[Files from the user"

// botCanUseFiles: the bot has a skill that reads files.
func botCanUseFiles(b Bot) bool {
	for _, k := range b.Kits {
		if k == "files" || k == "data" || k == "terminal" {
			return true
		}
	}
	return false
}

// BotSendFiles hands files (and an optional message) to a bot. "no_files" = it has no skill that
// reads files; "no_copy" = nothing could be copied.
func (a *App) BotSendFiles(id, text string, paths []string) string {
	b, _, ok := botFind(id)
	if !ok || id == botManagerID {
		return "not_found"
	}
	botResolve(&b)
	if !botCanUseFiles(b) {
		return "no_files"
	}
	inbox, shown, err := a.botInbox(b)
	if err != nil {
		return "error: " + err.Error()
	}
	names, err := botCopyIn(inbox, paths)
	if len(names) == 0 {
		if err != nil {
			return "error: " + err.Error()
		}
		return "no_copy"
	}
	var list []string
	for _, n := range names {
		list = append(list, shown+"/"+n)
	}
	msg := strings.TrimSpace(text)
	if msg == "" {
		msg = "Here are some files."
	}
	msg += "\n\n" + botFilesNote + ", copied into your workspace: " + strings.Join(list, ", ") + "]"
	return a.botEnqueue(id, botJob{Text: msg, From: "user", Files: names})
}

// botInbox is where handed-over files go, and how the bot names that folder.
func (a *App) botInbox(b Bot) (dir, shown string, err error) {
	if botPlace(b) == "sandbox" {
		inst, err := a.botEnsureInstance(a.botCtx(), b)
		if err != nil {
			return "", "", err
		}
		dir = filepath.Join(termInstanceRootfs(inst), "root", "inbox")
		shown = "/root/inbox"
	} else {
		dir = filepath.Join(botFolder(b), "inbox")
		shown = "inbox"
	}
	return dir, shown, os.MkdirAll(dir, 0o755)
}

// botCopyIn copies files and folders into dir (a name taken gets " (2)"), within the limits. It
// returns the top-level names it made.
func botCopyIn(dir string, paths []string) ([]string, error) {
	var names []string
	var total int64
	count := 0
	var firstErr error
	keep := func(err error) {
		if firstErr == nil {
			firstErr = err
		}
	}
	for _, p := range paths {
		p = filepath.Clean(strings.TrimSpace(p))
		st, err := os.Stat(p)
		if err != nil {
			keep(err)
			continue
		}
		name := botFreeName(dir, filepath.Base(p))
		dst := filepath.Join(dir, name)
		if !st.IsDir() {
			if st.Size() > botFileMax || total+st.Size() > botFilesMax || count >= botFilesN {
				keep(fmt.Errorf("%s is too big to hand over (100 MB a file, 300 MB in all)", filepath.Base(p)))
				continue
			}
			if err := botCopyFile(p, dst, st.Mode()); err != nil {
				keep(err)
				continue
			}
			total += st.Size()
			count++
			names = append(names, name)
			continue
		}
		made := false
		_ = filepath.WalkDir(p, func(path string, d fs.DirEntry, err error) error {
			if err != nil || count >= botFilesN {
				return nil
			}
			rel, _ := filepath.Rel(p, path)
			if d.IsDir() {
				if strings.HasPrefix(d.Name(), ".") && rel != "." || d.Name() == "node_modules" {
					return filepath.SkipDir
				}
				return os.MkdirAll(filepath.Join(dst, rel), 0o755)
			}
			if !d.Type().IsRegular() {
				return nil
			}
			in, err := d.Info()
			if err != nil || in.Size() > botFileMax || total+in.Size() > botFilesMax {
				return nil
			}
			if botCopyFile(path, filepath.Join(dst, rel), in.Mode()) == nil {
				total += in.Size()
				count++
				made = true
			}
			return nil
		})
		if made {
			names = append(names, name)
		}
	}
	return names, firstErr
}

func botFreeName(dir, name string) string {
	if _, err := os.Lstat(filepath.Join(dir, name)); errors.Is(err, os.ErrNotExist) {
		return name
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 2; ; i++ {
		cand := fmt.Sprintf("%s (%d)%s", base, i, ext)
		if _, err := os.Lstat(filepath.Join(dir, cand)); errors.Is(err, os.ErrNotExist) {
			return cand
		}
	}
}

func botCopyFile(src, dst string, mode fs.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, (mode&0o777)|0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// ---------------- routines ----------------

// BotRoutine is a task a bot does on a schedule.
type BotRoutine struct {
	ID    string `json:"id"`
	Task  string `json:"task"`
	Every string `json:"every"`         // hourly | daily | weekdays | weekly
	At    string `json:"at,omitempty"`  // HH:MM (daily, weekdays, weekly)
	Day   string `json:"day,omitempty"` // mon..sun (weekly)
	On    bool   `json:"on"`
	Next  int64  `json:"next,omitempty"` // unix ms of the next run
	Last  int64  `json:"last,omitempty"`
	Label string `json:"label,omitempty"` // "Every weekday at 09:00" (read-only)
}

var botDays = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}
var botHHMM = regexp.MustCompile(`^([01]?\d|2[0-3]):([0-5]\d)$`)

// botRoutineClean checks a routine and fills in its label; an error says what's wrong in plain words.
func botRoutineClean(r *BotRoutine) error {
	r.Task = strings.TrimSpace(r.Task)
	if r.Task == "" {
		return errors.New("say what the routine should do")
	}
	if len([]rune(r.Task)) > 2000 {
		r.Task = string([]rune(r.Task)[:2000])
	}
	r.Every = strings.ToLower(strings.TrimSpace(r.Every))
	switch r.Every {
	case "hourly", "daily", "weekdays", "weekly":
	case "", "day", "every day":
		r.Every = "daily"
	case "weekday", "workdays":
		r.Every = "weekdays"
	case "week":
		r.Every = "weekly"
	case "hour":
		r.Every = "hourly"
	default:
		return fmt.Errorf("%q isn't a schedule I know: use hourly, daily, weekdays or weekly", r.Every)
	}
	r.At = strings.TrimSpace(r.At)
	if r.Every != "hourly" {
		if r.At == "" {
			r.At = "09:00"
		}
		m := botHHMM.FindStringSubmatch(r.At)
		if m == nil {
			return fmt.Errorf("%q isn't a time: use HH:MM, e.g. 09:00", r.At)
		}
		h, _ := strconv.Atoi(m[1])
		r.At = fmt.Sprintf("%02d:%s", h, m[2])
	} else {
		r.At = ""
	}
	r.Day = strings.ToLower(strings.TrimSpace(r.Day))
	if len(r.Day) > 3 {
		r.Day = r.Day[:3]
	}
	if r.Every == "weekly" {
		if r.Day == "" {
			r.Day = "mon"
		}
		if botDayIndex(r.Day) < 0 {
			return fmt.Errorf("%q isn't a day of the week", r.Day)
		}
	} else {
		r.Day = ""
	}
	r.Label = botRoutineLabel(*r)
	return nil
}

func botDayIndex(d string) int {
	for i, x := range botDays {
		if x == d {
			return i
		}
	}
	return -1
}

func botRoutineLabel(r BotRoutine) string {
	switch r.Every {
	case "hourly":
		return "Every hour"
	case "weekdays":
		return "Every weekday at " + r.At
	case "weekly":
		return "Every " + strings.ToUpper(r.Day[:1]) + r.Day[1:] + " at " + r.At
	}
	return "Every day at " + r.At
}

// botRoutineNext is the first run strictly after from (local time).
func botRoutineNext(r BotRoutine, from time.Time) time.Time {
	if r.Every == "hourly" {
		return from.Truncate(time.Hour).Add(time.Hour)
	}
	h, m := 9, 0
	if mm := botHHMM.FindStringSubmatch(r.At); mm != nil {
		h, _ = strconv.Atoi(mm[1])
		m, _ = strconv.Atoi(mm[2])
	}
	for d := 0; d < 8; d++ {
		day := from.AddDate(0, 0, d)
		t := time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, from.Location())
		if !t.After(from) {
			continue
		}
		wd := t.Weekday()
		switch r.Every {
		case "weekdays":
			if wd == time.Saturday || wd == time.Sunday {
				continue
			}
		case "weekly":
			if int(wd) != botDayIndex(r.Day) {
				continue
			}
		}
		return t
	}
	return from.Add(24 * time.Hour)
}

// botNow is the routine clock (tests move it).
var botNow = time.Now

// BotRoutineSave adds or changes a routine (an empty id adds one).
func (a *App) BotRoutineSave(botID string, r BotRoutine) BotResult {
	if err := botRoutineClean(&r); err != nil {
		return BotResult{OK: false, Error: err.Error()}
	}
	if _, _, ok := botFind(botID); !ok || botID == botManagerID {
		return BotResult{OK: false, Error: "Bot not found."}
	}
	r.Next = botRoutineNext(r, botNow()).UnixMilli()
	var out *Bot
	botUpdate(botID, func(b *Bot) {
		if r.ID == "" {
			r.ID = fmt.Sprintf("r%d", time.Now().UnixNano()%1e9)
			b.Routines = append(b.Routines, r)
		} else {
			found := false
			for i := range b.Routines {
				if b.Routines[i].ID == r.ID {
					r.Last = b.Routines[i].Last
					b.Routines[i] = r
					found = true
				}
			}
			if !found {
				b.Routines = append(b.Routines, r)
			}
		}
		c := *b
		out = &c
	})
	a.botEmit("bots_changed", map[string]any{"id": botID})
	return BotResult{OK: true, Bot: out}
}

// BotRoutineDelete removes a routine.
func (a *App) BotRoutineDelete(botID, routineID string) BotResult {
	botUpdate(botID, func(b *Bot) {
		keep := b.Routines[:0]
		for _, r := range b.Routines {
			if r.ID != routineID {
				keep = append(keep, r)
			}
		}
		b.Routines = keep
	})
	a.botEmit("bots_changed", map[string]any{"id": botID})
	return BotResult{OK: true}
}

var botRoutineOnce sync.Once

// botRoutineLoop checks the routines every 30 seconds while Argus runs.
func (a *App) botRoutineLoop(ctx context.Context) {
	botRoutineOnce.Do(func() {
		go func() {
			a.botRoutineTick()
			t := time.NewTicker(30 * time.Second)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
					a.botRoutineTick()
				}
			}
		}()
	})
}

// botRoutineTick starts every routine that is due: once, however many runs were missed.
func (a *App) botRoutineTick() int {
	now := botNow()
	type due struct {
		bot string
		r   BotRoutine
	}
	var run []due
	botMu.Lock()
	st := loadBotsStore()
	changed := false
	for i := range st.Bots {
		for j := range st.Bots[i].Routines {
			r := &st.Bots[i].Routines[j]
			if !r.On {
				continue
			}
			if r.Next == 0 {
				r.Next = botRoutineNext(*r, now).UnixMilli()
				changed = true
				continue
			}
			if r.Next > now.UnixMilli() {
				continue
			}
			r.Last = now.UnixMilli()
			r.Next = botRoutineNext(*r, now).UnixMilli()
			changed = true
			run = append(run, due{st.Bots[i].ID, *r})
		}
	}
	if changed {
		_ = saveBotsStore(st)
	}
	botMu.Unlock()
	for _, d := range run {
		a.botEnqueue(d.bot, botJob{Text: d.r.Task, From: "routine", FromName: botRoutineLabel(d.r)})
	}
	return len(run)
}

// ---------------- alerts ----------------

// botNotify shows a notification from a bot, titled with its name; a click opens its thread.
func (a *App) botNotify(b Bot, title, body, kind string) (string, error) {
	if a.ctx == nil && botNotifySink == nil {
		return "", errors.New("notifications aren't available here")
	}
	title = strings.TrimSpace(title)
	if !strings.HasPrefix(strings.ToLower(title), strings.ToLower(b.Name)) {
		title = b.Name + ": " + title
	}
	n := notify.Note{Title: title, Body: body, Kind: kind, Chat: "bot:" + b.ID}
	if kind == "tool" { // the same 10 an hour as Argus's own notify
		nt.mu.Lock()
		var recent []time.Time
		for _, t := range nt.tool {
			if time.Since(t) < time.Hour {
				recent = append(recent, t)
			}
		}
		if len(recent) >= 10 {
			nt.tool = recent
			nt.mu.Unlock()
			return "", errors.New("already 10 notifications this hour")
		}
		nt.tool = append(recent, time.Now())
		nt.mu.Unlock()
	}
	if botNotifySink != nil {
		botNotifySink(n)
		return "test", nil
	}
	en, err := a.send(n)
	return en.Method, err
}

// botNotifySink catches notifications in tests.
var botNotifySink func(notify.Note)

// botAppHidden: the bot's thread isn't in front of the user (another app, Argus minimised or hidden, or another
// view or bot on screen), so a finished task tells them (notifyRoute decides toast or system notification).
var botAppHidden = func(a *App, bot string) bool { return !a.seenNow("bot:" + bot) }

// botAfterRun: a task (or routine) finished while you were away: one notification, like the chat.
// Tasks from Argus come back through Argus's own reply, so they don't notify twice.
func (a *App) botAfterRun(b Bot, job botJob, reply string, stopped bool, took time.Duration) {
	if stopped || job.From == "lead" || job.Done != nil || strings.TrimSpace(reply) == "" {
		return
	}
	if !botAppHidden(a, b.ID) {
		return
	}
	if job.From != "routine" && took < 15*time.Second {
		return
	}
	first := strings.TrimSpace(mdRe.ReplaceAllString(reply, ""))
	if i := strings.IndexByte(first, '\n'); i > 0 {
		first = first[:i]
	}
	title := "finished"
	if job.From == "routine" {
		title = "routine done"
	}
	_, _ = a.botNotify(b, title, clipStr(first, 200), "task")
}
