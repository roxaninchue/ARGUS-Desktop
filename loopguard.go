package main

// 0.34.0 candidate: the loop guard (the owner, 2026-12-02: "add this loop guard"). Within one turn every tool call is
// remembered as (tool name, normalised arguments). A call that is the same as, or nearly the same as, earlier calls
// to the same tool this turn is counted. The guard is code and facts only: it never tells the model what to do.
//
//	3rd similar call (loopNoteAt):  it runs, and its result gets one fact line: "[Same as 2 earlier calls this turn (~89% alike).]"
//	6th similar call (loopBlockAt): it doesn't run. Its result is "Not run: this call matches 5 earlier calls this turn."
//
// Read-only tools count too. The screen shows a quiet "Loop guard" row (the "loopguard" event).
//
// 0.35.0, polling a job: checking a running job's output again is repetitive by nature, and fair while the job is
// still producing something. So a call can carry a state, and two calls count as alike only when their states are
// equal too. job_log's state is what it would read (each job's running/exited state, exit code and output; not the
// clock), so a job_log whose result changed since the earlier ones doesn't count as a repeat of them. Polling a job
// whose output hasn't moved counts like any other repeat: the 3rd gets the "Same as" line, the 6th doesn't run.
//
// Unreleased, legitimate work (the owner, 7 Dec 2026: "make the smarter loop guard for legitimate work"). A live run
// read animate_starship_launch.py a section at a time ({"path":…,"offset":580}, then 720, 860 …): the arguments read as
// ~95% alike by letters, so from the 6th section every read was "Not run" and the model answered from a cut transcript.
// Two changes, both code:
//
//   - file_read is compared by what it reads (readSimilarity): the same files and how much of their line ranges
//     overlap. Paging through a file, or reading another file, scores 0; reading the same lines again scores 1. And
//     like git status, a read, list or search after a write this turn isn't a repeat of the ones before it (pure.go
//     passes the change count as the state).
//   - A call is held only when the repeats are going nowhere. Every call's result is remembered (done); when every
//     earlier similar call brought back a result none of the others did, the 6th still runs with its "Same as" line
//     (loopVerdictFor). Work that keeps producing something new is let through up to loopHardBlockAt similar calls;
//     a call whose similar calls returned the same thing twice is held as before.

// Unreleased, waiting (the owner, 9 Dec 2026, a Rust build piped through tail: "fix the strictness on the loop guard …
// we don't want to eliminate it, just make it smarter"). The build printed nothing until it ended, so every job_log
// read the same; the 6th was held, and since a held call has no result, every later poll counted as "going nowhere"
// and was held too, then the model's `ps` checks were held the same way. Four changes:
//
//   - Waiting is not looping. A job_log with wait, or a run_shell that only sleeps, while one of this chat's jobs is
//     running isn't counted (pure.go). Both wait in the app and end early when the job exits (pure_jobs.go).
//   - Back off instead of holding. A job_log or run_shell that would be noted or held while one of this chat's jobs is
//     still running first waits for that job to exit or print something (loopBackoff: 10s, 20s, 40s … 2m), then runs
//     with a "Waited …" fact. A busy-poll becomes a slow poll; the turn's time budget still ends it.
//   - A held call isn't remembered as a result (skip): it no longer makes every later similar call look stuck, and it
//     doesn't count toward the next one.
//   - run_shell's state counts shell edits (sed -i, patch, git checkout, npm install …, pureShellEdits) and this chat's
//     jobs starting or ending (pureJobsShape), so the checks after a fix or a server restart aren't repeats.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
)

const (
	loopSimilar  = 0.85 // arguments at least this alike (0..1) count as the same call
	loopNoteAt   = 3    // the similar call that gets the "Same as" line (this one included)
	loopBlockAt  = 6    // the similar call that doesn't run (this one included)
	loopLevenMax = 2000 // canonical arguments longer than this are compared by their words instead

	// 0.37.0: web_search queries are compared by their words (searchSimilarity), at least this alike. Tuned on the
	// live runs (3 Dec 2026): the passport turn's 19 rewordings of "Zambia passport fee" get the "Same as" line from
	// the 4th and two don't run; per-restaurant searches ("Mike's Kitchen Lusaka opening hours", "Ocean Basket Lusaka
	// trading hours") and the Ndola research are never counted past one.
	loopSearchSimilar = 2.0 / 3

	// Unreleased: similar calls that each brought back something new run up to this many (this one included); the
	// next is held whatever its results were. pureMaxSteps and the stall check still bound the turn.
	loopHardBlockAt = 12

	// Unreleased (the owner, 7 Dec 2026: "it's kicking in for a part of this turn that was long ago"): a call is
	// compared with the last loopWindow calls of the turn only. A long build turn reads, edits and tests the same files
	// many times over; a read 40 calls back isn't the loop this call is in.
	loopWindow = 20
)

// loopGuard is one turn's record of the calls made so far. It lives in runPure, so it ends with the turn.
type loopGuard struct {
	calls []loopCall
	last  []int // indexes of the earlier calls the latest call matched
}

type loopCall struct {
	name, args, state string
	res               string // hash of the call's result ("" until done, or when it didn't run)
	held              bool   // Unreleased: the guard held it; it isn't compared with later calls
}

// see compares a call with the earlier calls this turn (same tool name only) and records it. It returns how many earlier
// calls are at least loopSimilar alike and their mean similarity (0..1).
func (g *loopGuard) see(name, args string) (n int, sim float64) { return g.seeState(name, args, "") }

// seeState is see for a call whose result depends on a state outside its arguments (0.35.0: job_log). Earlier calls
// count only when their state is the same.
func (g *loopGuard) seeState(name, args, state string) (n int, sim float64) {
	c := loopCall{name: name, args: canonArgs(args), state: state}
	total := 0.0
	g.last = g.last[:0]
	from := max(0, len(g.calls)-loopWindow) // Unreleased: only the recent calls count, not the start of a long turn
	for i := from; i < len(g.calls); i++ {
		e := g.calls[i]
		if e.held || e.name != c.name || e.state != c.state {
			continue
		}
		s, bar := argSimilarity(e.args, c.args), loopSimilar
		if c.name == pureWebName {
			s, bar = searchSimilarity(e.args, c.args), loopSearchSimilar
		}
		if c.name == pureSActName {
			s = screenStepsSimilarity(e.args, c.args)
		}
		if c.name == pureReadName {
			s = readSimilarity(e.args, c.args)
		}
		if s >= bar {
			g.last = append(g.last, i)
			n++
			total += s
		}
	}
	g.calls = append(g.calls, c)
	if n > 0 {
		sim = total / float64(n)
	}
	return n, sim
}

// loopVerdict is what the guard does with a call that matches n earlier calls: "" (nothing), "note" or "block".
func loopVerdict(n int) string {
	switch {
	case n+1 >= loopBlockAt:
		return "block"
	case n+1 >= loopNoteAt:
		return "note"
	}
	return ""
}

// done records the result of the latest call seen. A call that didn't run leaves its result empty.
func (g *loopGuard) done(res string) {
	if len(g.calls) == 0 {
		return
	}
	if pureNotRun(res) || strings.TrimSpace(res) == "" {
		g.calls[len(g.calls)-1].res = ""
		return
	}
	h := sha256.Sum256([]byte(res))
	g.calls[len(g.calls)-1].res = hex.EncodeToString(h[:8])
}

// skip marks the latest call seen as held by the guard (Unreleased): it ran nothing, so it says nothing about whether
// the work is going anywhere, and later calls aren't compared with it.
func (g *loopGuard) skip() {
	if len(g.calls) > 0 {
		g.calls[len(g.calls)-1].held, g.calls[len(g.calls)-1].res = true, ""
	}
}

// loopBackoff is how long a repeat waits for a running job to change before it runs (Unreleased): 10s for the 3rd
// similar call, doubling to at most 2 minutes. A test can make it shorter.
var loopBackoffUnit = 10 * time.Second

func loopBackoff(count int) time.Duration {
	if count < loopNoteAt {
		return 0
	}
	d := loopBackoffUnit << min(count-loopNoteAt, 6)
	return min(d, 12*loopBackoffUnit)
}

// shellEditRe matches a command that changes files or packages (Unreleased): run_shell's checks after one of these
// aren't repeats of the checks before it, as after a file_write or file_edit.
var shellEditRe = regexp.MustCompile(`(?i)` + strings.Join([]string{
	`\bsed\b[^|;&]*\s-[a-z]*i`, `\bperl\b[^|;&]*\s-[a-z]*i`, `\bpatch\b`, `\bapply_patch\b`,
	`\bgit\s+(apply|checkout|restore|reset|stash|pull|merge|rebase|cherry-pick|am|switch|revert)\b`,
	`\b(mv|cp|rm|touch|mkdir|ln|truncate|unzip|tar\s+-?x\w*)\b`, `\btee\b`,
	`\b(npm|pnpm|yarn|bun)\s+(i|install|add|remove|rm|uninstall|update|upgrade|ci|link)\b`,
	`\b(pip3?|uv\s+pip)\s+install\b`, `\b(uv|poetry|pdm)\s+(add|remove|sync|install|lock)\b`,
	`\bcargo\s+(add|remove|update|fmt|fix|clean)\b`, `\bgo\s+(get|mod\s+tidy|fmt|generate|work)\b`, `\bgofmt\b[^|;&]*\s-w\b`,
	`\b(prettier|biome)\b[^|;&]*--write\b`, `\beslint\b[^|;&]*--fix\b`, `\bruff\b[^|;&]*(--fix|\bformat\b)`,
	`\b(black|rustfmt|isort|autopep8)\b`, `\bclang-format\b[^|;&]*\s-i\b`, `\bdotnet\s+(add|restore|format)\b`,
	`\b(set-content|add-content|out-file|new-item|remove-item|move-item|copy-item)\b`,
}, "|"))

// devNullRe and fdRedirRe are redirections that write no file: > /dev/null, 2>&1, > nul.
var (
	devNullRe = regexp.MustCompile(`\d*>>?\s*(/dev/null|nul)\b`)
	fdRedirRe = regexp.MustCompile(`\d*>&\d`)
	fileRedir = regexp.MustCompile(`(^|[^-=<>])>>?\s*[^\s&|>]`)
)

// pureShellEdits is true for a shell command that may change files: an editing command, or output sent to a file.
func pureShellEdits(cmd string) bool {
	if shellEditRe.MatchString(cmd) {
		return true
	}
	c := fdRedirRe.ReplaceAllString(devNullRe.ReplaceAllString(cmd, ""), "")
	return fileRedir.MatchString(c)
}

// allNew reports whether every earlier call the latest call matched ran and brought back a result none of the others
// did: repeated calls that are still producing something.
func (g *loopGuard) allNew() bool {
	if len(g.last) == 0 {
		return false
	}
	seen := map[string]bool{}
	for _, i := range g.last {
		r := g.calls[i].res
		if r == "" || seen[r] {
			return false
		}
		seen[r] = true
	}
	return true
}

// loopVerdictFor is loopVerdict for the latest call seen: a block becomes a note while every earlier similar call
// brought back something new, up to loopHardBlockAt.
func (g *loopGuard) loopVerdictFor(n int) string {
	v := loopVerdict(n)
	if v == "block" && n+1 < loopHardBlockAt && g.allNew() {
		return "note"
	}
	return v
}

// readSimilarity compares two file_read calls by what they read (Unreleased): 0 for other files, otherwise how much
// their line ranges overlap (shared lines over all lines). Arguments are read in any of the shapes models send
// (start_line/end_line, view_range …). Calls whose arguments can't be read are compared by letters, as before.
func readSimilarity(a, b string) float64 {
	pa, fa, la, oka := readSpan(a)
	pb, fb, lb, okb := readSpan(b)
	if !oka || !okb {
		return argSimilarity(a, b)
	}
	if pa != pb {
		return 0
	}
	lo, hi := max(fa, fb), min(la, lb)
	if hi < lo {
		return 0
	}
	return float64(hi-lo+1) / float64(max(la, lb)-min(fa, fb)+1)
}

// readSpan is a file_read call's files (sorted, joined) and its first and last line.
func readSpan(canon string) (paths string, first, last int, ok bool) {
	var v struct {
		Path   string   `json:"path"`
		Paths  []string `json:"paths"`
		Offset int      `json:"offset"`
		Limit  int      `json:"limit"`
	}
	if json.Unmarshal([]byte(pureFileArgsFor(pureReadName, "", canon)), &v) != nil {
		return "", 0, 0, false
	}
	ps := append([]string{}, v.Paths...)
	if v.Path != "" {
		ps = append(ps, v.Path)
	}
	if len(ps) == 0 {
		return "", 0, 0, false
	}
	for i, p := range ps {
		ps[i] = strings.TrimPrefix(filepath.ToSlash(filepath.Clean(p)), "./")
	}
	sort.Strings(ps)
	first, n := max(v.Offset, 1), v.Limit
	if n <= 0 {
		n = pureReadLines
	}
	return strings.Join(ps, "\x00"), first, first + n - 1, true
}

// loopPct is the similarity as a whole percent, for the result line and the screen.
func loopPct(sim float64) int { return int(math.Round(sim * 100)) }

// loopNoteLine is the fact appended to the result of a call that ran as a repeat.
func loopNoteLine(n int, sim float64) string {
	alike := fmt.Sprintf("~%d%% alike", loopPct(sim))
	if loopPct(sim) >= 100 {
		alike = "identical"
	}
	return fmt.Sprintf("[Same as %d earlier call%s this turn (%s).]", n, plural(n), alike)
}

// loopBlockLine is the result of a call the guard didn't run.
func loopBlockLine(n int) string {
	return fmt.Sprintf("Not run: this call matches %d earlier call%s this turn.", n, plural(n))
}

// canonArgs is the call's arguments as canonical JSON (keys sorted, no spacing), lower case with runs of white space
// made one space, so the same call written two ways compares equal.
func canonArgs(raw string) string {
	raw = strings.TrimSpace(raw)
	var v any
	s := raw
	if raw != "" && json.Unmarshal([]byte(raw), &v) == nil {
		if b, err := json.Marshal(v); err == nil {
			s = string(b)
		}
	}
	return strings.Join(strings.Fields(strings.ToLower(s)), " ")
}

// argSimilarity is how alike two canonical argument strings are, from 0 to 1: a normalised Levenshtein ratio for
// short ones, the overlap of their words (counted with repeats) for long ones.
func argSimilarity(a, b string) float64 {
	if a == b {
		return 1
	}
	if a == "" || b == "" {
		return 0
	}
	if len(a) > loopLevenMax || len(b) > loopLevenMax {
		return tokenBagRatio(a, b)
	}
	ra, rb := []rune(a), []rune(b)
	d := levenshtein(ra, rb)
	return 1 - float64(d)/float64(max(len(ra), len(rb)))
}

func levenshtein(a, b []rune) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

// tokenBagRatio compares two long strings by their words counted with repeats: shared words over all words
// (a weighted Jaccard), so a whole file that differs in one word is still ~100% alike.
func tokenBagRatio(a, b string) float64 {
	bag := func(s string) map[string]int {
		m := map[string]int{}
		for _, w := range strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
			m[w]++
		}
		return m
	}
	ba, bb := bag(a), bag(b)
	both, all := 0, 0
	for w, n := range ba {
		both += min(n, bb[w])
		all += max(n, bb[w])
	}
	for w, n := range bb {
		if _, ok := ba[w]; !ok {
			all += n
		}
	}
	if all == 0 {
		return 1
	}
	return float64(both) / float64(all)
}

// searchSimilarity compares two web_search calls by the words of their queries (the owner, 3 Dec 2026: count near-duplicate
// searches, "moderate and fair"). Word order, quotes, operators, years and amounts (2024, K500) don't make a new
// search; cost, price and fee are one word; plurals and "Zambian"/"Zambia" are one word. The score is shared words
// over all words. Calls whose query can't be read are compared as before.
func searchSimilarity(a, b string) float64 {
	wa, wb := searchWords(a), searchWords(b)
	if wa == nil || wb == nil {
		return argSimilarity(a, b)
	}
	both, all := 0, len(wa)
	for w := range wb {
		if wa[w] {
			both++
		} else {
			all++
		}
	}
	if all == 0 {
		return 1
	}
	return float64(both) / float64(all)
}

var searchStop = map[string]bool{}

func init() {
	for _, w := range strings.Fields("a an the of in on for and or to is are what how much does do current latest best site with from by at") {
		searchStop[w] = true
	}
}

var searchSame = map[string]string{"cost": "fee", "price": "fee", "charge": "fee"}

// searchWords is the set of a web_search call's query words, normalised; nil when the arguments hold no query.
func searchWords(canon string) map[string]bool {
	var v struct {
		Query string `json:"query"`
	}
	if json.Unmarshal([]byte(canon), &v) != nil || strings.TrimSpace(v.Query) == "" {
		return nil
	}
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(v.Query), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if searchStop[w] || isAmount(w) {
			continue
		}
		switch {
		case strings.HasSuffix(w, "ian"):
			w = strings.TrimSuffix(w, "n")
		case len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss"):
			w = strings.TrimSuffix(w, "s")
		}
		if t, ok := searchSame[w]; ok {
			w = t
		}
		out[w] = true
	}
	return out
}

// isAmount: a number or a kwacha-style amount (2024, 500, k500).
func isAmount(w string) bool {
	w = strings.TrimPrefix(w, "k")
	if w == "" {
		return false
	}
	for _, r := range w {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// Held-out desktop jobs (5 Dec 2026): screen_act calls are short JSON, so clicks at different points read as 88% alike
// by letters ({"x":150,"y":500} against {"x":427,"y":640}), and in one run five clicks on different menu items didn't
// run. A screen call is the same as another only when it does the same steps: the same actions, keys and text, with
// every point within loopScreenNear pixels. Then it scores 1, otherwise 0.
const loopScreenNear = 12

func screenStepsSimilarity(a, b string) float64 {
	if a == b {
		return 1
	}
	var x, y struct {
		Steps []map[string]any `json:"steps"`
	}
	if json.Unmarshal([]byte(a), &x) != nil || json.Unmarshal([]byte(b), &y) != nil || len(x.Steps) == 0 || len(x.Steps) != len(y.Steps) {
		return 0
	}
	for i := range x.Steps {
		p, q := x.Steps[i], y.Steps[i]
		if len(p) != len(q) {
			return 0
		}
		for k, v := range p {
			w, ok := q[k]
			if !ok {
				return 0
			}
			fv, okv := v.(float64)
			fw, okw := w.(float64)
			if okv && okw && (k == "x" || k == "y" || strings.HasSuffix(k, "_x") || strings.HasSuffix(k, "_y")) {
				if math.Abs(fv-fw) > loopScreenNear {
					return 0
				}
				continue
			}
			if fmt.Sprint(v) != fmt.Sprint(w) {
				return 0
			}
		}
	}
	return 1
}
