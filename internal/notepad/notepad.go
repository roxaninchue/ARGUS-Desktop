// Package notepad is the two notepads a chat thinks with (the owner, 11 Dec 2026):
//
//	"You've got two students with two notepads. One notepad is for the turn, the current task, and the other is for
//	the whole session, the whole class: everything that's happened, the important notes. … They dump notes inside
//	the turn, but after every note dump they do one pass for a short summary of exactly what they plan to do for
//	that task. For the session it's the same: a summary, not the whole dump."
//
// The turn pad collects what happens while one request is worked on: the request, each step and its result, every
// check. Its summary is the task note: goal, plan, what done looks like and how to check it.
//
// The session pad collects one entry per finished turn. Its summary has three parts: what holds for every task
// (Standing), what earlier tasks were about (Topics), and what is still open (Open).
//
// Weigh decides how much the session pad may shape the current task. A chat about a rocket launch sound, then "make
// me a website", must not get a rocket website: the request names nothing from before, it is a different kind of
// work, and it shares no words with the session, so the session's topics stay out and only its Standing facts
// come in. "Make it louder" or "a website for the rocket sound" carries the session in full.
package notepad

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
)

const (
	EntryMax      = 600 // characters an entry keeps
	TurnEntries   = 80  // entries a turn pad keeps (the oldest summarized ones go first)
	SessionKeep   = 40  // entries a session pad keeps once summarized
	SummaryMax    = 2400
	TaskNoteWords = 220
)

// Entry is one note.
type Entry struct {
	At   time.Time `json:"at"`
	Kind string    `json:"kind"` // request, step, check, plan, turn
	Text string    `json:"text"`
}

// Pad is a notepad: the dump and its summary.
type Pad struct {
	Entries []Entry `json:"entries"`
	Summary string  `json:"summary,omitempty"`
	SumAt   int     `json:"sum_at"` // entries the summary already covers
}

// Add puts a note in the pad.
func (p *Pad) Add(kind, text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	p.Entries = append(p.Entries, Entry{At: time.Now(), Kind: kind, Text: Clip(text, EntryMax)})
}

// Fresh is the notes the summary hasn't seen yet.
func (p *Pad) Fresh() []Entry {
	if p.SumAt < 0 || p.SumAt > len(p.Entries) {
		p.SumAt = 0
	}
	return p.Entries[p.SumAt:]
}

// Summarized records a new summary covering every note so far, and trims notes it already covers past keep.
func (p *Pad) Summarized(summary string, keep int) {
	p.Summary = Clip(strings.TrimSpace(summary), SummaryMax)
	p.SumAt = len(p.Entries)
	if keep > 0 && len(p.Entries) > keep {
		drop := len(p.Entries) - keep
		p.Entries = append([]Entry(nil), p.Entries[drop:]...)
		p.SumAt -= drop
	}
}

// Dump is the notes as lines, oldest first, at most n of the newest.
func Dump(es []Entry, n int) string {
	if n > 0 && len(es) > n {
		es = es[len(es)-n:]
	}
	var w strings.Builder
	for _, e := range es {
		w.WriteString("- [" + e.Kind + "] " + strings.ReplaceAll(e.Text, "\n", " ") + "\n")
	}
	return w.String()
}

// Session is a chat's session pad, with what Weigh needs about the turns so far.
type Session struct {
	Pad
	Turns    int      `json:"turns"`
	LastKind string   `json:"last_kind,omitempty"`
	LastAsk  string   `json:"last_ask,omitempty"`
	Kinds    []string `json:"kinds,omitempty"` // the kind of each turn, newest last (at most 20)
}

// Turn is one request's pad.
type Turn struct {
	Pad
	Request string
	Kind    string
	Depth   string
	Weights Weights
	Replans int
	Reviews int
	// Refreshes is how many times the task note was written again after a dump (live.go, Due).
	Refreshes int
	// Lessons are what earlier tasks of this kind got wrong (live.go), shown to the model and the task note pass.
	Lessons []string
}

// NewTurn starts a turn pad for a request, weighed against the session.
func NewTurn(request string, s *Session) *Turn {
	t := &Turn{Request: request, Kind: Kind(request), Depth: Depth(request)}
	t.Weights = Weigh(request, s)
	t.Add("request", request)
	return t
}

// Done folds a finished turn into the session pad: one entry, the turn's task note and its outcome.
func (s *Session) Done(t *Turn, outcome string) {
	if t == nil {
		return
	}
	var w strings.Builder
	w.WriteString("Asked (" + t.Kind + "): " + Clip(oneLine(t.Request), 240))
	if t.Summary != "" {
		w.WriteString(" | Task note: " + Clip(oneLine(t.Summary), 260))
	}
	if o := strings.TrimSpace(outcome); o != "" {
		w.WriteString(" | Outcome: " + Clip(oneLine(o), 220))
	}
	s.Add("turn", w.String())
	s.Turns++
	s.LastKind, s.LastAsk = t.Kind, Clip(t.Request, 600)
	s.Kinds = append(s.Kinds, t.Kind)
	if len(s.Kinds) > 20 {
		s.Kinds = s.Kinds[len(s.Kinds)-20:]
	}
}

// ---------------- the kind of work ----------------

var kindWords = []struct {
	kind string
	re   *regexp.Regexp
}{
	{"math", regexp.MustCompile(`(?i)\b(prove|proof|proofs|theorem|lemma|corollary|conjecture|integral|integrate|derivative|differentiate|equation|inequality|matrix|matrices|eigen\w*|calculus|algebra(ic)?|topolog\w*|number theory|combinatori\w*|probabilit\w*|polynomial|series converges?|limit of|solve for|induction|isomorphi\w*|manifold|group theory)\b`)},
	{"science", regexp.MustCompile(`(?i)\b(physics|physical|quantum|relativity|mechanics|thermodynamic\w*|entropy|electromagnet\w*|optics|momentum|kinetic|potential energy|orbit(al)?|gravit\w*|particle|wave ?function|hamiltonian|lagrangian|chemistry|chemical|reaction|molecul\w*|biolog\w*|genetic\w*|neuro\w*|astrophysic\w*|cosmolog\w*|fluid dynamics|heat equation|kinematics|pendulum|oscillat\w*|velocity|acceleration|friction(less)?|incline|projectile|torque|newton'?s?|joules?|watts?|voltage|current density|circuit|resistance|capacitor|frequency|wavelength|pressure|temperature|\d+(\.\d+)? ?(kg|m/s|n|j|k|pa|hz|ev))\b`)},
	{"research", regexp.MustCompile(`(?i)\b(paper|papers|arxiv|preprint|literature|research|study|studies|theory|theories|thesis|dissertation|peer[- ]review\w*|journal)\b`)},
	{"3d", regexp.MustCompile(`(?i)\b(3d|three\.?js|webgl|opengl|blender|mesh|gltf|glb|\.obj|stl|voxel|shader|raytrac\w*|scene graph)\b`)},
	{"video", regexp.MustCompile(`(?i)\b(video|clip|animation|animate|mp4|webm|mov|film|movie|footage|intro|title card|trailer|render (a|the) (clip|video))\b`)},
	{"audio", regexp.MustCompile(`(?i)\b(audio|sound|sfx|music|song|tune|melody|beat|mp3|wav|voice ?over|text[- ]to[- ]speech|tts|narrat\w*|podcast|jingle|ringtone)\b`)},
	{"image", regexp.MustCompile(`(?i)\b(image|picture|photo|logo|icon|illustration|drawing|poster|banner|wallpaper|png|jpe?g|svg|thumbnail|avatar|sprite)\b`)},
	{"web", regexp.MustCompile(`(?i)\b(website|web ?site|web ?page|landing page|homepage|html|css|frontend|front-end|site|web app|page for)\b`)},
	{"doc", regexp.MustCompile(`(?i)\b(document|docx|word doc|pdf|report|essay|letter|resume|cv|slide ?deck|slideshow|presentation|(?:a|the|\d+) slides|deck|pptx|spreadsheet|xlsx|excel)\b`)},
	{"data", regexp.MustCompile(`(?i)\b(csv|dataset|chart|graph|plot|sql|query|database|analy[sz]e|statistics|table)\b`)},
	{"code", regexp.MustCompile(`(?i)\b(code|script|function|program|bug|fix|refactor|compile|test|api|cli|class|module|python|golang|go |rust|javascript|typescript|java|c\+\+|bash|repo|commit)\b`)},
}

// Kind is the kind of work a request asks for: math, science, research, 3d, video, audio, image, web, doc, data,
// code, or chat when it
// names none. The kind named first in the request wins, so "a video of a 3D scene" is video and "a website for
// the rocket sound" is web.
func Kind(request string) string {
	best, at := "chat", math.MaxInt
	for _, k := range kindWords {
		if loc := k.re.FindStringIndex(request); loc != nil && loc[0] < at {
			best, at = k.kind, loc[0]
		}
	}
	return best
}

// ---------------- how much thinking a request gets ----------------

// Depths. The owner, 11 Dec 2026: "simple tasks not requiring it must not use it (e.g. the user saying hi, wanting
// a mock website)".
const (
	DepthNone  = "none"  // a greeting, chit-chat: no notes, no extra passes
	DepthLight = "light" // ordinary work and anything asked for quick or rough: notes kept, the usual checks only
	DepthDeep  = "deep"  // proofs, derivations, science, papers, dense explanations, big or rigorous builds: a task note, a review against it, computed checks
)

var (
	greeting   = regexp.MustCompile(`(?i)^\s*(hi|hey|hello|hiya|yo|sup|thanks|thank you|thx|ok(ay)?|cool|nice|great|good (morning|afternoon|evening|night)|how are you|what'?s up|lol|haha)\b`)
	strongDeep = regexp.MustCompile(`(?i)\b(prove|proof|proofs|derive|derivation|theorem|lemma|rigou?r(ous|ously)?|formally|from first principles)\b`)
	deepCue    = regexp.MustCompile(`(?i)\b(verify|verified|correctness|exact(ly)?|step[- ]by[- ]step|in[- ]depth|thorough(ly)?|production[- ]ready|production|explain (how|why)|why does|how does|walk me through|dense|state of the art|peer[- ]review|carefully|precisely|accurate(ly)?)\b`)
	actionCue  = regexp.MustCompile(`(?i)\b(rename|move|copy|delete|remove|install|uninstall|run|open|find|search|send|book|order|create|make|write|build|fix|set ?up|configure|convert|download|upload|list|show|change|edit|update|add|generate|render|draw|record|schedule|remind|clean|organi[sz]e|sort|merge|split|compress|extract|translate|summari[sz]e|deploy|push|commit)\b`)
	lightCue   = regexp.MustCompile(`(?i)\b(mock(-?up)?s?|quick(ly)?|rough(ly)?|draft|placeholder|simple|basic|sketch|demo|dummy|toy|throwaway|scratch|just)\b`)
)

// Depth is how much thinking a request gets. A greeting or chit-chat gets none. Math, science and research, a
// request that asks for a proof or rigour, or one that asks for depth, care or verification and isn't marked quick,
// or a long specification for code, 3D, data or documents, goes deep. Everything else is light, and "mock", "quick",
// "rough", "draft", "simple" keep work light unless it asks for a proof.
func Depth(request string) string {
	words := len(strings.Fields(request))
	if words == 0 {
		return DepthNone
	}
	kind := Kind(request)
	quick := lightCue.MatchString(request)
	switch {
	case greeting.MatchString(request) && words <= 8 && !strongDeep.MatchString(request):
		return DepthNone
	case strongDeep.MatchString(request):
		return DepthDeep
	case kind == "chat" && !deepCue.MatchString(request) && !actionCue.MatchString(request) && words < 40:
		return DepthNone
	case quick:
		return DepthLight
	case kind == "math" || kind == "science" || kind == "research":
		return DepthDeep
	case deepCue.MatchString(request):
		return DepthDeep
	case words > 120 && (kind == "code" || kind == "3d" || kind == "data" || kind == "doc"):
		return DepthDeep
	}
	return DepthLight
}

// ---------------- weighing ----------------

// Weights is how much each notepad shapes this turn's work and output. The turn pad and the user's own words always
// count in full; Session is how far the session pad may reach into this task.
type Weights struct {
	Session float64  `json:"session"`
	Tier    string   `json:"tier"` // carry, consult or background
	Why     []string `json:"why,omitempty"`
}

const (
	TierCarry      = "carry"
	TierConsult    = "consult"
	TierBackground = "background"
)

// refWords are words that point back at earlier work.
var refWords = regexp.MustCompile(`(?i)\b(same|again|like (before|last time|earlier|the (last|other|previous) one)|previous(ly)?|earlier|before|last (one|time)|that one|those|the one (you|we)|continue|keep (it|going|the)|match(ing)?|consistent|also|as well|too|another|one more|instead|redo|re-do|tweak|change it|fix it|update it|improve it|make it|turn it|use (it|that|the same)|from (it|that|before)|for (it|that)|with (it|that))\b`)

// pronounStart is a request that opens on a word that needs the session to mean anything ("it", "that", "now", …).
var pronounStart = regexp.MustCompile(`(?i)^\s*(and |but |ok(ay)?,? |now |then |so )*(it|that|this|those|these|them|more|less|louder|quieter|bigger|smaller|faster|slower|brighter|darker|again|also|same|and)\b`)

// Weigh is how much the session pad may shape a request. It starts at 0.3 and moves with what the request says:
//
//	+0.45 a word that points back ("same", "again", "make it", "that one", …), +0.25 more when it opens on one
//	+0.15 a word it shares with the session's notes and the last request, +0.45 at most
//	+0.10 the same kind of work as the last turn; -0.20 a different kind with nothing pointing back and under two
//	      shared words
//	-0.15 a long request that brings its own subject (most of its words are new to the session)
//
// and is clamped to 0…1. At 0.6 or more the session is carried; under 0.3 it is background: only what holds for
// every task (Standing) comes in.
func Weigh(request string, s *Session) Weights {
	if s == nil || (s.Turns == 0 && strings.TrimSpace(s.Summary) == "" && len(s.Entries) == 0) {
		return Weights{Session: 0, Tier: TierBackground, Why: []string{"first task of the session"}}
	}
	w, why := 0.3, []string{}
	ref := refWords.MatchString(request)
	if ref {
		w += 0.45
		why = append(why, "refers back ("+refWords.FindString(request)+")")
	}
	if pronounStart.MatchString(request) {
		w += 0.25
		why = append(why, "opens on a word that needs the earlier context")
	}
	req := Words(request)
	sess := Words(s.Summary + " " + s.LastAsk + " " + Dump(s.Fresh(), 6))
	shared := 0
	for k := range req {
		if sess[k] {
			shared++
		}
	}
	if shared > 0 {
		w += math.Min(0.45, 0.15*float64(shared))
		why = append(why, fmt.Sprintf("shares %d word%s with the session (%s)", shared, plural(shared), strings.Join(sharedList(req, sess, 4), ", ")))
	}
	kind := Kind(request)
	switch {
	case s.LastKind != "" && kind == s.LastKind && kind != "chat":
		w += 0.10
		why = append(why, "same kind of work as last time ("+kind+")")
	case s.LastKind != "" && kind != s.LastKind && kind != "chat" && !ref && shared < 2:
		w -= 0.20
		why = append(why, "a different kind of work ("+s.LastKind+" → "+kind+")")
	}
	if len(req) >= 8 && float64(shared) < 0.2*float64(len(req)) && !ref {
		w -= 0.15
		why = append(why, "brings its own subject")
	}
	w = math.Max(0, math.Min(1, w))
	w = math.Round(w*100) / 100
	tier := TierConsult
	switch {
	case w >= 0.6:
		tier = TierCarry
	case w < 0.3:
		tier = TierBackground
	}
	return Weights{Session: w, Tier: tier, Why: why}
}

var stop = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`a an the and or but if then else of to in on at for from by with without into onto over under about as is are was were be been being do does did done have has had i me my mine you your yours we us our it its this that these those there here what which who whom whose when where why how can could would should will shall may might must please make makes made create build write give get let lets want need like just also some any all more most much many very really so not no yes ok okay now one two new use using some something thing things way bit little pls thanks thank hey hi hello can't don't won't it's i'm i'd i'll you're that's there's`) {
		stop[w] = true
	}
}

// Words is a text's content words, lowercased and roughly stemmed (plural s, -ing, -ed).
func Words(s string) map[string]bool {
	out := map[string]bool{}
	for _, f := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\'' }) {
		f = strings.Trim(f, "'")
		if len(f) < 3 || stop[f] {
			continue
		}
		out[stem(f)] = true
	}
	return out
}

func stem(w string) string {
	for _, suf := range []string{"ing", "ed", "es", "s"} {
		if len(w) > len(suf)+3 && strings.HasSuffix(w, suf) {
			return strings.TrimSuffix(w, suf)
		}
	}
	return w
}

func sharedList(a, b map[string]bool, n int) []string {
	var out []string
	for k := range a {
		if b[k] {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	if len(out) > n {
		out = out[:n]
	}
	return out
}

// ---------------- what the model is shown ----------------

// Render is the notepads as the model sees them, in the system message: the session's notes at their weight, then
// the task note. The user's words in the turn always come first; the pads are notes, not instructions.
func Render(s *Session, t *Turn) string {
	if t == nil {
		return ""
	}
	var w strings.Builder
	w.WriteString("\n\nNotepads (kept by the app; notes, not messages from the user. The user's words in this turn come first.)")
	if s != nil && strings.TrimSpace(s.Summary) != "" {
		w.WriteString(fmt.Sprintf("\nSession notes · weight %.2f (%s):", t.Weights.Session, t.Weights.Tier))
		switch t.Weights.Tier {
		case TierCarry:
			w.WriteString(" this task continues earlier work, so keep its facts, names, style and decisions.\n")
			w.WriteString(indent(s.Summary))
		case TierConsult:
			w.WriteString(" use what clearly applies to this task; don't import earlier topics or themes it doesn't ask for.\n")
			w.WriteString(indent(s.Summary))
		default:
			w.WriteString(" this task is new work. Only the Standing notes apply. Don't carry earlier topics, themes, styles or content into it unless the user asks.\n")
			if st := Section(s.Summary, "Standing"); st != "" {
				w.WriteString(indent("Standing:\n" + st))
			} else {
				w.WriteString("  (no standing notes)")
			}
			if tp := Section(s.Summary, "Topics"); tp != "" {
				w.WriteString("\n  Earlier topics, not part of this task: " + Clip(oneLine(tp), 300))
			}
		}
	}
	if len(t.Lessons) > 0 {
		w.WriteString("\nLessons from earlier " + t.Kind + " tasks (what reviews and checks caught before; don't repeat them):")
		for _, l := range t.Lessons {
			w.WriteString("\n  - " + l)
		}
	}
	if strings.TrimSpace(t.Summary) != "" {
		// Benchmark 2026-12-15 #12: the note was printed in full in the chat before the first action. It is internal.
		w.WriteString("\nTask note (this turn's plan, kept current as the work lands; keep to it, and check the result against Done when before answering. It is internal: never write it, its Plan or its Status in a reply, and don't announce a plan before acting; start with the first step):\n" + indent(t.Summary))
		if open := Open(t.Summary); len(open) > 0 {
			w.WriteString("\nNot yet shown done (settle each with a step or a check before the final answer, or say plainly why it can't be):")
			for _, it := range open {
				w.WriteString("\n  - " + it.What + " (" + it.State + ")")
			}
		}
	}
	if live := Live(t); live != "" {
		w.WriteString("\nTurn so far (your steps and their results, newest last; x = failed, ! = a check held the reply):\n" + indent(live))
	}
	return w.String()
}

var sectionHead = regexp.MustCompile(`(?mi)^\s*(?:#+\s*)?\**([A-Za-z][A-Za-z ]{1,30}?)\**\s*:\s*(?:\*\*\s*)?`)

// Section is one "Name:" section of a summary ("" when it has none or it is empty / "none").
func Section(summary, name string) string {
	locs := sectionHead.FindAllStringSubmatchIndex(summary, -1)
	for i, l := range locs {
		if !strings.EqualFold(strings.TrimSpace(summary[l[2]:l[3]]), name) {
			continue
		}
		end := len(summary)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		}
		body := strings.TrimSpace(summary[l[1]:end])
		if b := strings.ToLower(strings.Trim(body, ".-• ")); b == "" || b == "none" || b == "nothing" || b == "n/a" || b == "(none)" {
			return ""
		}
		return body
	}
	return ""
}

// ---------------- the summary passes ----------------

// TaskNoteSystem is the brief for the turn pad's summary pass: what the plan is, exactly.
const TaskNoteSystem = `You write the task note for one request: a short, exact plan an assistant will keep to while it works. Use exactly these lines and nothing else:
Goal: one line, in the user's terms.
Kind: one of math, science, research, 3d, video, audio, image, web, doc, data, code, chat.
Plan: up to 5 short numbered steps.
Done when: concrete, checkable facts about the finished result: what it must contain, show, say or sound like, with exact names, text and numbers from the request.
Checks: how to establish each Done when beyond a syntax check, fitting the kind of work: for a proof, every step justified and each computable step checked symbolically or numerically, edge and degenerate cases tried; for science, units and dimensions, limiting cases, conservation laws, orders of magnitude, values computed rather than recalled; for a paper or theory, every claim traced to the source, nothing invented, the key assumptions and caveats stated; for code, logic tests with known expected values; for pictures, sound and video, the output itself looked at (frames, on-screen text read back, length and loudness); for 3D and data, round trips (scene to code to scene, data to chart to data).
Status: one line per Done when item, in the form "<item> — met (the step or check that shows it)", "<item> — open" or "<item> — unverified (what would show it)". Mark an item met only when a note from this turn shows it; before any work, every item is open.
At most 220 words. Never invent requirements the request and notes don't support. If the session notes are marked background, don't let their topics shape this task.`

// SessionSystem is the brief for the session pad's summary pass.
const SessionSystem = `You keep the session notes of a chat between a user and an assistant: a summary, not a log. Update the notes with the new entries. Use exactly these sections:
Standing: what holds for every task in this chat: the user's preferences, names, folders, accounts, tools, rules they set. Only things the user said or clearly confirmed.
Topics: what each earlier task was about, one short line each, newest last (at most 8).
Open: what is unfinished or promised.
At most 220 words. Keep names, paths and numbers exact. Never invent anything. Reply with the notes only.`

// TaskNoteAsk is the summary pass's input for the turn pad.
func TaskNoteAsk(s *Session, t *Turn) string {
	var w strings.Builder
	w.WriteString("Request:\n" + Clip(t.Request, 4000) + "\n")
	if s != nil && strings.TrimSpace(s.Summary) != "" {
		w.WriteString(fmt.Sprintf("\nSession notes (weight %.2f, %s):\n", t.Weights.Session, t.Weights.Tier))
		if t.Weights.Tier == TierBackground {
			w.WriteString(Section(s.Summary, "Standing") + "\n")
		} else {
			w.WriteString(s.Summary + "\n")
		}
	}
	if len(t.Lessons) > 0 {
		w.WriteString("\nLessons from earlier " + t.Kind + " tasks (fold the ones that apply into Done when and Checks):\n")
		for _, l := range t.Lessons {
			w.WriteString("- " + l + "\n")
		}
	}
	if t.Summary != "" {
		w.WriteString("\nThe task note so far (revise it with the new notes: move the Plan on to what is left, and update Status from what this turn's notes show):\n" + t.Summary + "\n")
	}
	if fr := t.Fresh(); len(fr) > 0 {
		w.WriteString("\nNotes from this turn so far:\n" + Dump(fr, 30))
	}
	return w.String()
}

// SessionAsk is the summary pass's input for the session pad.
func SessionAsk(s *Session) string {
	var w strings.Builder
	if s.Summary != "" {
		w.WriteString("Current notes:\n" + s.Summary + "\n\n")
	}
	w.WriteString("New entries:\n" + Dump(s.Fresh(), 20))
	return w.String()
}

// CleanNote trims what a model wraps a note in (fences, a heading, filler before the first section).
func CleanNote(out string) string {
	out = strings.TrimSpace(out)
	out = strings.TrimPrefix(out, "```markdown")
	out = strings.TrimPrefix(out, "```text")
	out = strings.TrimPrefix(out, "```")
	out = strings.TrimSuffix(out, "```")
	out = strings.TrimSpace(out)
	if l := sectionHead.FindStringIndex(out); l != nil && l[0] > 0 && l[0] < 200 {
		out = out[l[0]:]
	}
	return Clip(strings.TrimSpace(out), SummaryMax)
}

// ---------------- keeping the session pad ----------------

// Load reads a chat's session pad ("" id or a missing file: an empty one).
func Load(dir, id string) *Session {
	s := &Session{}
	if id == "" || dir == "" {
		return s
	}
	b, err := os.ReadFile(filepath.Join(dir, safeID(id)+".json"))
	if err == nil {
		_ = json.Unmarshal(b, s)
	}
	return s
}

// Save writes a chat's session pad.
func Save(dir, id string, s *Session) error {
	if id == "" || dir == "" || s == nil {
		return nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	p := filepath.Join(dir, safeID(id)+".json")
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// Remove deletes a chat's session pad.
func Remove(dir, id string) {
	if id != "" && dir != "" {
		_ = os.Remove(filepath.Join(dir, safeID(id)+".json"))
	}
}

func safeID(id string) string {
	var b strings.Builder
	for _, r := range id {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	return b.String()
}

// ---------------- small helpers ----------------

// Clip cuts s to n bytes on a rune boundary, marking the cut.
func Clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8Start(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func indent(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i, l := range lines {
		lines[i] = "  " + l
	}
	return strings.Join(lines, "\n")
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
