package notepad

// The living notes (the owner, 12 Dec 2026: "make it more determinant in the quality of output. It seems static
// too, only coming once and then never being used again").
//
// Before, a deep turn's task note was written once at the start and again only when a check held the reply; a light
// turn had none; the turn pad's dump never reached the model; and nothing a review caught outlived the turn. Now:
//
//	Turn so far   every depth past none: the newest steps and checks of the turn pad, rendered into the system
//	              message at every step. No model call: the dump is what the model works from.
//	Refresh       a deep turn's task note is written again after every dump (RefreshEvery steps, or a file that
//	              landed, or a failed step), at most MaxRefreshes a turn, and keeps a Status line per Done when item.
//	Open items    Status lines marked open or unverified are the turn's unfinished business: the model sees them,
//	              and the reviewer must settle every Done when item before a reply stands.
//	Lessons       what a review or a held check caught is kept per kind of work, across chats, and every later
//	              task of that kind starts from it (in its task note pass and in the system message).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	LiveSteps      = 8 // newest turn-pad entries shown as "Turn so far"
	LiveEntryMax   = 220
	RefreshEvery   = 4 // tool steps between task note refreshes on a deep turn
	MaxRefreshes   = 4 // refreshes a turn, on top of the start and the replans after a held check
	LessonsPerKind = 10
	LessonMax      = 240
)

// Live is the turn pad as the model sees it at every step: the newest steps and checks, one line each.
func Live(t *Turn) string {
	if t == nil {
		return ""
	}
	var es []Entry
	for _, e := range t.Entries {
		if e.Kind == "step" || e.Kind == "check" {
			es = append(es, e)
		}
	}
	if len(es) == 0 {
		return ""
	}
	skipped := 0
	if len(es) > LiveSteps {
		skipped = len(es) - LiveSteps
		es = es[skipped:]
	}
	var w strings.Builder
	if skipped > 0 {
		w.WriteString("(" + itoa(skipped) + " earlier step" + plural(skipped) + " not shown)\n")
	}
	for _, e := range es {
		mark := "-"
		if e.Kind == "check" {
			mark = "! check:"
		} else if Failed(e.Text) {
			mark = "x"
		}
		w.WriteString(mark + " " + Clip(oneLine(e.Text), LiveEntryMax) + "\n")
	}
	return strings.TrimRight(w.String(), "\n")
}

var failedRe = regexp.MustCompile(`(?i)(→\s*(not (run|written)|error|failed)|exit (code |status )?[1-9]\d*\b|\b(traceback|panic:|fatal:|syntaxerror|compile error|FAIL\b|--- FAIL))`)

// Failed is whether a step's line reads as a failure (a non-zero exit, an error, a held write).
func Failed(step string) bool { return failedRe.MatchString(step) }

// ---------------- status of the Done when items ----------------

var statusLine = regexp.MustCompile(`(?im)^\s*[-*•]?\s*(?:\d+[.)]\s*)?(.+?)\s*(?:—|–|-|:|\|)\s*\[?\s*(met|done|open|unverified|todo|pending|failed|not met)\b\]?(.*)$`)

// Item is one Done when item and where it stands.
type Item struct {
	What     string
	State    string // met, open or unverified
	Evidence string
}

// Status is the task note's Status section, one item per line.
func Status(note string) []Item {
	sec := Section(note, "Status")
	if sec == "" {
		return nil
	}
	var out []Item
	for _, m := range statusLine.FindAllStringSubmatch(sec, -1) {
		st := strings.ToLower(m[2])
		switch st {
		case "done":
			st = "met"
		case "todo", "pending", "failed", "not met":
			st = "open"
		}
		out = append(out, Item{What: strings.TrimSpace(m[1]), State: st, Evidence: strings.Trim(strings.TrimSpace(m[3]), "()[]:;,.- ")})
	}
	return out
}

// Open is the Done when items the task note doesn't yet show as met.
func Open(note string) []Item {
	var out []Item
	for _, it := range Status(note) {
		if it.State != "met" {
			out = append(out, it)
		}
	}
	return out
}

// ---------------- when to refresh ----------------

// Due is whether a deep turn's task note should be written again after the dump so far: RefreshEvery steps since
// the last pass, or sooner when a file landed or a step failed, at most MaxRefreshes a turn.
func (t *Turn) Due() bool {
	if t == nil || t.Depth != DepthDeep || t.Refreshes >= MaxRefreshes {
		return false
	}
	steps, landed, failed := 0, false, false
	for _, e := range t.Fresh() {
		if e.Kind != "step" {
			continue
		}
		steps++
		if Failed(e.Text) {
			failed = true
		} else if wroteRe.MatchString(e.Text) {
			landed = true
		}
	}
	return steps >= RefreshEvery || (steps > 0 && (landed || failed))
}

var wroteRe = regexp.MustCompile(`(?i)^(file_write|file_edit|doc_write|doc_edit)\b.*→\s*(wrote|edited|created|replaced|saved)`)

// ---------------- lessons across tasks ----------------

// Lessons is what reviews and checks caught, by kind of work, kept across chats (newest last).
type Lessons struct {
	ByKind map[string][]Lesson `json:"by_kind"`
}

// Lesson is one thing to get right next time.
type Lesson struct {
	At   time.Time `json:"at"`
	Text string    `json:"text"`
	Seen int       `json:"seen"` // times it was caught again
}

var lessonsMu sync.Mutex

func lessonsPath(dir string) string { return filepath.Join(dir, "lessons.json") }

// LoadLessons reads the lessons file (missing: none).
func LoadLessons(dir string) *Lessons {
	l := &Lessons{ByKind: map[string][]Lesson{}}
	if dir == "" {
		return l
	}
	lessonsMu.Lock()
	defer lessonsMu.Unlock()
	if b, err := os.ReadFile(lessonsPath(dir)); err == nil {
		_ = json.Unmarshal(b, l)
	}
	if l.ByKind == nil {
		l.ByKind = map[string][]Lesson{}
	}
	return l
}

// Learn adds lessons for a kind and saves them. A lesson already kept (same words, near enough) is moved to the end
// and counted instead of kept twice.
func Learn(dir, kind string, texts []string) error {
	if dir == "" || kind == "" || len(texts) == 0 {
		return nil
	}
	l := LoadLessons(dir)
	lessonsMu.Lock()
	defer lessonsMu.Unlock()
	cur := l.ByKind[kind]
	for _, t := range texts {
		t = Clip(oneLine(t), LessonMax)
		if t == "" {
			continue
		}
		hit := -1
		for i, c := range cur {
			if similar(c.Text, t) {
				hit = i
				break
			}
		}
		if hit >= 0 {
			c := cur[hit]
			c.Seen++
			c.At = time.Now()
			cur = append(append(cur[:hit:hit], cur[hit+1:]...), c)
			continue
		}
		cur = append(cur, Lesson{At: time.Now(), Text: t, Seen: 1})
	}
	if len(cur) > LessonsPerKind {
		cur = cur[len(cur)-LessonsPerKind:]
	}
	l.ByKind[kind] = cur
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	tmp := lessonsPath(dir) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, lessonsPath(dir))
}

// For is the lessons for a kind as lines, the most often caught first and the newest first among equals, at most n.
func (l *Lessons) For(kind string, n int) []string {
	if l == nil {
		return nil
	}
	cur := append([]Lesson(nil), l.ByKind[kind]...)
	for i, j := 0, len(cur)-1; i < j; i, j = i+1, j-1 {
		cur[i], cur[j] = cur[j], cur[i] // newest first
	}
	sort.SliceStable(cur, func(i, j int) bool { return cur[i].Seen > cur[j].Seen })
	var out []string
	for _, c := range cur {
		if n > 0 && len(out) >= n {
			break
		}
		out = append(out, c.Text)
	}
	return out
}

// similar is whether two lessons say the same thing: most of the shorter one's content words are in the other.
func similar(a, b string) bool {
	if strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) {
		return true
	}
	wa, wb := Words(a), Words(b)
	if len(wa) > len(wb) {
		wa, wb = wb, wa
	}
	if len(wa) < 3 {
		return false
	}
	hit := 0
	for w := range wa {
		if wb[w] {
			hit++
		}
	}
	return float64(hit)/float64(len(wa)) >= 0.75
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
