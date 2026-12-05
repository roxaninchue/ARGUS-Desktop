package mind

// 0.38.0 candidate: typed memory records with provenance, and the confirm / merge / supersede logic the pure chat's
// remember tool writes through (pure_memory.go). The owner (2026-12-03): "A good memory system for an agent … decides
// what is worth keeping, stores it in a structure that can be searched and updated, retrieves only what's relevant
// to the current task, and forgets or corrects what goes stale."
//
// A record is a row of memories with five more columns (added by migrateRecords to an existing mind.db, with
// defaults, so Argus Android and older desktops still read the table):
//
//	source          user_stated | user_confirmed | agent_inferred | tool_observed. Rows that predate it are
//	                user_stated when they were typed or imported (source_turn 0) and agent_inferred when the
//	                after-turn pass took them from a chat.
//	last_confirmed  when the line was last stated or confirmed (unix seconds); recency in ranking reads it.
//	expires         when it stops being true (0 = never). Past it the line is archived and no longer recalled.
//	status          active | superseded | archived. Only active, unexpired lines are searched, recalled, put in the
//	                old loop's pinned core or index, or synced; the others are kept as history.
//	superseded_by   the line that replaced a superseded one, so the history of a fact can be read back.
//
// Provenance: user_stated and user_confirmed rank 3, tool_observed 2, agent_inferred 1. A lower-ranked line never
// supersedes or merges into a higher-ranked one (Decide returns "conflict" and nothing is written), and in recall a
// stated line outranks an inferred one that matches as well.

import (
	"database/sql"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// Sources, best first.
var Sources = []string{"user_stated", "user_confirmed", "tool_observed", "agent_inferred"}

// NormSource maps a free word onto a source ("" = user_stated, unknown = agent_inferred).
func NormSource(s string) string {
	s = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(s, "-", "_")))
	s = strings.ReplaceAll(s, " ", "_")
	switch s {
	case "", "user_stated", "stated", "user", "explicit", "user_said", "told":
		return "user_stated"
	case "user_confirmed", "confirmed":
		return "user_confirmed"
	case "tool_observed", "observed", "tool", "tool_output":
		return "tool_observed"
	}
	return "agent_inferred"
}

// SourceRank orders provenance: stated and confirmed 3, observed 2, inferred 1.
func SourceRank(s string) int {
	switch s {
	case "user_stated", "user_confirmed":
		return 3
	case "tool_observed":
		return 2
	}
	return 1
}

// sourceFor is the source a row is stored with when the caller set none.
func sourceFor(m Memory) string {
	if m.Source != "" {
		return NormSource(m.Source)
	}
	if m.SourceTurn != 0 {
		return "agent_inferred"
	}
	return "user_stated"
}

// activeWhere is the SQL condition for a current line: active and not past its expiry (one ? for now).
func activeWhere(p string) string {
	return "(" + p + "status='active' AND (" + p + "expires=0 OR " + p + "expires>?))"
}

// IsActive says whether a line is current at now.
func (m Memory) IsActive(now time.Time) bool {
	return (m.Status == "" || m.Status == "active") && (m.Expires == 0 || m.Expires > now.Unix())
}

// migrateRecords adds the 0.38.0 columns to a mind.db made before them and fills them for the rows already there.
func migrateRecords(s *sql.DB) error {
	have := map[string]bool{}
	rows, err := s.Query(`PRAGMA table_info(memories)`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var cid, notnull, pk int
		var name, typ string
		var def any
		if rows.Scan(&cid, &name, &typ, &notnull, &def, &pk) == nil {
			have[name] = true
		}
	}
	rows.Close()
	cols := []struct{ name, def string }{
		{"source", "TEXT NOT NULL DEFAULT ''"},
		{"last_confirmed", "INTEGER NOT NULL DEFAULT 0"},
		{"expires", "INTEGER NOT NULL DEFAULT 0"},
		{"status", "TEXT NOT NULL DEFAULT 'active'"},
		{"superseded_by", "INTEGER NOT NULL DEFAULT 0"},
	}
	for _, c := range cols {
		if !have[c.name] {
			if _, err := s.Exec(`ALTER TABLE memories ADD COLUMN ` + c.name + ` ` + c.def); err != nil {
				return err
			}
		}
	}
	_, err = s.Exec(`UPDATE memories SET source = CASE WHEN source_turn=0 THEN 'user_stated' ELSE 'agent_inferred' END WHERE source='';
UPDATE memories SET last_confirmed = updated WHERE last_confirmed=0;
CREATE INDEX IF NOT EXISTS memories_status ON memories(status, expires);`)
	return err
}

// ---------------- deciding what a new line does ----------------

// Outcome is what Remember did (or, from Decide, would do) with a line.
//
//	added       a new line (ID).
//	confirmed   the same fact was already there (ID): its last_confirmed moves to now, and an inferred line the
//	            user states becomes user_confirmed. Its text stays.
//	merged      the new line adds detail to line ID (Old is its text before): the line now holds the new text.
//	superseded  the new line (ID) replaces Old, which says something else about the same thing: Old is kept as
//	            history (status superseded, superseded_by ID). Never a silent overwrite.
//	conflict    Old says otherwise and has better provenance than the new line, so nothing is written.
//	gone        the line named by Replaces doesn't exist, or is no longer current (Old, when it exists).
type Outcome struct {
	Action  string   `json:"action"`
	ID      int64    `json:"id,omitempty"`
	Old     Memory   `json:"old,omitempty"`
	Why     string   `json:"why,omitempty"`     // what matched: "same words", "adds detail", "changed value" …
	Related []Memory `json:"related,omitempty"` // added: other current lines on the same subject sharing its words
}

// Decide says what Remember(m) would do, writing nothing.
func (d *DB) Decide(m Memory) Outcome {
	m = normRecord(m)
	if m.Text == "" {
		return Outcome{Action: ""}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.decide(m, Now())
}

// normRecord is normMemory with a source.
func normRecord(m Memory) Memory {
	m = normMemory(m)
	m.Source = NormSource(m.Source)
	return m
}

// orderedContent is a line's meaning words (as content), in the order they appear.
func orderedContent(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, w := range nonWord.Split(strings.ToLower(s), -1) {
		if len(w) >= 3 && !memStop[w] && !userName(w) && !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
	}
	return out
}

// stem is a crude stem for comparing words: lower case, a plural s and the common suffixes off, at most 5 letters
// kept (lives/live/lived, nurse/nursing). It only compares; nothing stored is stemmed.
func stem(w string) string {
	w = strings.ToLower(w)
	for _, suf := range []string{"ing", "ed", "es", "s"} {
		if len(w) > len(suf)+3 && strings.HasSuffix(w, suf) {
			w = strings.TrimSuffix(w, suf)
			break
		}
	}
	if r := []rune(w); len(r) > 5 {
		w = string(r[:5])
	}
	return w
}

func stems(ws []string) map[string]bool {
	out := map[string]bool{}
	for _, w := range ws {
		out[stem(w)] = true
	}
	return out
}

// subset is a ⊆ b.
func subset(a, b map[string]bool) bool {
	for w := range a {
		if !b[w] {
			return false
		}
	}
	return true
}

func sameText(a, b string) bool {
	norm := func(s string) string { return strings.Join(nonWord.Split(strings.ToLower(s), -1), " ") }
	return strings.TrimSpace(norm(a)) == strings.TrimSpace(norm(b))
}

// predicateConflict: two short lines on the same subject that open with the same meaning word and share nothing
// else ("Lives in Lusaka" / "Lives in Kitwe now", "Works at UTH" / "Works at Levy Mall clinic"). Lines whose shared
// opening word is filler never count (memStop has like, likes, prefers, has …), so "Likes tea" and "Likes coffee"
// both stay.
func predicateConflict(a, b []string) bool {
	if len(a) == 0 || len(b) == 0 || len(a) > 4 || len(b) > 4 || stem(a[0]) != stem(b[0]) {
		return false
	}
	sa, sb := stems(a[1:]), stems(b[1:])
	if len(sa) == 0 || len(sb) == 0 {
		return false
	}
	for w := range sa {
		if sb[w] {
			return false
		}
	}
	return true
}

// decide is Decide with d.mu held and m normalised.
func (d *DB) decide(m Memory, now time.Time) Outcome {
	nw := orderedContent(m.Text)
	ns := stems(nw)
	rankN := SourceRank(m.Source)
	verdict := func(old Memory, action, why string) Outcome {
		if action != "confirmed" && rankN < SourceRank(old.Source) {
			return Outcome{Action: "conflict", ID: old.ID, Old: old, Why: why}
		}
		return Outcome{Action: action, ID: old.ID, Old: old, Why: why}
	}
	if m.Replaces > 0 {
		old := scan(d.sql.Query(`SELECT `+memCols+` FROM memories WHERE id=?`, m.Replaces))
		if len(old) == 0 {
			return Outcome{Action: "gone", ID: m.Replaces}
		}
		o := old[0]
		if !o.IsActive(now) {
			return Outcome{Action: "gone", ID: o.ID, Old: o, Why: o.Status}
		}
		if sameText(o.Text, m.Text) {
			return verdict(o, "confirmed", "same words")
		}
		return verdict(o, "superseded", "named by replaces")
	}
	cands := scan(d.sql.Query(`SELECT `+memCols+` FROM memories WHERE `+activeWhere(""), now.Unix()))
	// 1. The same words anywhere: the same fact.
	for _, c := range cands {
		if sameText(c.Text, m.Text) {
			return verdict(c, "confirmed", "same words")
		}
	}
	// 2. The closest line by word overlap (mind's own similar, as Save uses it).
	best, bestS := Memory{}, 0.0
	for _, c := range cands {
		s := similar(c.Text, m.Text)
		if !strings.EqualFold(c.Subject, m.Subject) {
			s -= 0.05
		}
		if s > bestS {
			best, bestS = c, s
		}
	}
	if bestS >= SameScore {
		os := stems(orderedContent(best.Text))
		switch {
		case len(ns) > 0 && subset(ns, os) && subset(os, ns):
			return verdict(best, "confirmed", "same meaning words")
		case len(os) > 0 && subset(os, ns):
			return verdict(best, "merged", "adds detail")
		case len(ns) > 0 && subset(ns, os):
			return verdict(best, "confirmed", "already said in more detail")
		}
		return verdict(best, "superseded", "changed value")
	}
	// 3. A short line on the same subject that opens with the same word and says something else.
	for _, c := range cands {
		if strings.EqualFold(c.Subject, m.Subject) && predicateConflict(orderedContent(c.Text), nw) {
			return verdict(c, "superseded", "same subject, other value")
		}
	}
	// 4. New. Other current lines on the subject that share a meaning word are named, not changed.
	var rel []Memory
	for _, c := range cands {
		if !strings.EqualFold(c.Subject, m.Subject) {
			continue
		}
		for w := range stems(orderedContent(c.Text)) {
			if ns[w] {
				rel = append(rel, c)
				break
			}
		}
	}
	sort.SliceStable(rel, func(i, j int) bool { return similar(rel[i].Text, m.Text) > similar(rel[j].Text, m.Text) })
	if len(rel) > 3 {
		rel = rel[:3]
	}
	return Outcome{Action: "added", Related: rel}
}

// Remember writes a line the way Decide says: added, confirmed (last_confirmed now; an inferred line the user states
// becomes user_confirmed), merged (the line takes the new text), superseded (a new line, the old one kept as history)
// or nothing (conflict, gone, an empty line). It never deletes and never silently overwrites.
func (d *DB) Remember(m Memory) (Outcome, error) {
	m = normRecord(m)
	if m.Text == "" {
		return Outcome{}, fmt.Errorf("empty memory")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	now := Now()
	o := d.decide(m, now)
	t := now.Unix()
	switch o.Action {
	case "confirmed":
		src := o.Old.Source
		if SourceRank(src) < 3 && SourceRank(m.Source) == 3 {
			src = "user_confirmed" // an inferred or observed line the user now states
		}
		exp := o.Old.Expires
		if m.Expires > 0 {
			exp = m.Expires
		}
		_, err := d.sql.Exec(`UPDATE memories SET last_confirmed=?, source=?, expires=? WHERE id=?`, t, src, exp, o.ID)
		return o, err
	case "merged":
		src := m.Source // decide returned conflict when the old line ranks higher
		exp := o.Old.Expires
		if m.Expires > 0 {
			exp = m.Expires
		}
		_, err := d.sql.Exec(`UPDATE memories SET text=?, kind=?, updated=?, last_confirmed=?, source=?, expires=? WHERE id=?`, m.Text, m.Kind, t, t, src, exp, o.ID)
		return o, err
	case "added", "superseded":
		r, err := d.sql.Exec(`INSERT INTO memories(kind, subject, text, related, source_turn, created, updated, mirror, source, last_confirmed, expires) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
			m.Kind, m.Subject, m.Text, m.Related, m.SourceTurn, t, t, 0, m.Source, t, m.Expires)
		if err != nil {
			return Outcome{}, err
		}
		id, _ := r.LastInsertId()
		if o.Action == "superseded" {
			if _, err := d.sql.Exec(`UPDATE memories SET status='superseded', superseded_by=?, updated=? WHERE id=?`, id, t, o.Old.ID); err != nil {
				return Outcome{}, err
			}
		}
		o.ID = id
		return o, nil
	}
	return o, nil
}

// ExpireDue archives the current lines past their expiry and returns them.
func (d *DB) ExpireDue() []Memory {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := Now().Unix()
	due := scan(d.sql.Query(`SELECT `+memCols+` FROM memories WHERE status='active' AND expires>0 AND expires<=?`, now))
	for _, m := range due {
		_, _ = d.sql.Exec(`UPDATE memories SET status='archived', updated=? WHERE id=?`, now, m.ID)
	}
	return due
}

// History is every line a line replaced, directly or through others, newest first.
func (d *DB) History(id int64) []Memory {
	var out []Memory
	seen := map[int64]bool{id: true}
	next := []int64{id}
	for len(next) > 0 {
		cur := next[0]
		next = next[1:]
		for _, m := range scan(d.sql.Query(`SELECT `+memCols+` FROM memories WHERE superseded_by=? ORDER BY updated DESC`, cur)) {
			if !seen[m.ID] {
				seen[m.ID] = true
				out = append(out, m)
				next = append(next, m.ID)
			}
		}
	}
	return out
}

// BySource lists lines with one source (all statuses when history), newest first.
func (d *DB) BySource(source string, history bool) []Memory {
	q := `SELECT ` + memCols + ` FROM memories WHERE source=?`
	args := []any{NormSource(source)}
	if !history {
		q += ` AND ` + activeWhere("")
		args = append(args, Now().Unix())
	}
	return scan(d.sql.Query(q+` ORDER BY last_confirmed DESC, id DESC`, args...))
}

// CountActive is how many current lines there are.
func (d *DB) CountActive() int {
	var n int
	_ = d.sql.QueryRow(`SELECT count(*) FROM memories WHERE `+activeWhere(""), Now().Unix()).Scan(&n)
	return n
}

// ---------------- ranked recall ----------------

// RecallOpts narrows a recall.
type RecallOpts struct {
	Limit   int    // lines returned (1 to 40, default 8)
	Source  string // only lines with this source ("" = any)
	Kind    string // only lines of this kind ("" = any)
	History bool   // superseded and archived lines too (ranked below current ones)
}

// Hit is a recalled line and its score (0..1).
type Hit struct {
	Memory
	Score float64 `json:"score"`
}

// Weights (named so tests and the header can cite them).
var (
	kindWeight   = map[string]float64{"profile": 1.0, "preference": 1.0, "person": 0.95, "decision": 0.95, "project": 0.9, "fact": 0.9}
	sourceWeight = map[string]float64{"user_stated": 1.0, "user_confirmed": 1.0, "tool_observed": 0.85, "agent_inferred": 0.7}
)

const (
	recallPool     = 80         // FTS candidates scored per query
	recallFloor    = 0.35       // a hit below this share of the best hit's score is dropped
	recallHalfLife = 180 * 24.0 // hours: recency weight falls from 1.0 toward 0.75 with this time constant
	historyWeight  = 0.6        // a superseded or archived line's score is multiplied by this
)

// Recall ranks lines for q: keyword relevance (FTS5 bm25 over subject 2:1 text, porter-stemmed) blended with how many
// of q's meaning words the line holds, times a kind weight, a provenance weight (stated 1.0, observed 0.85, inferred
// 0.7) and a recency weight (from last_confirmed). Lines scoring under recallFloor of the best are dropped, then the
// top Limit are returned, best first. An empty q lists the newest current lines (by last_confirmed). mind.db has no
// embeddings, so there is no vector similarity; nothing here calls a model.
func (d *DB) Recall(q string, o RecallOpts) []Hit {
	if o.Limit <= 0 {
		o.Limit = 8
	}
	if o.Limit > 40 {
		o.Limit = 40
	}
	now := Now()
	filter, args := "", []any{}
	if !o.History {
		filter += ` AND ` + activeWhere("m.")
		args = append(args, now.Unix())
	}
	if o.Source != "" {
		filter += ` AND m.source=?`
		args = append(args, NormSource(o.Source))
	}
	if o.Kind != "" {
		filter += ` AND m.kind=?`
		args = append(args, NormKind(o.Kind))
	}
	qw := orderedContent(q)
	if len(qw) == 0 {
		for _, w := range nonWord.Split(strings.ToLower(q), -1) {
			if len(w) >= 3 && !memStop[w] {
				qw = append(qw, w) // the user's own name, which content leaves out
			}
		}
	}
	if len(qw) == 0 && strings.TrimSpace(q) != "" {
		return nil // only filler ("where does the …"): nothing is relevant to it
	}
	if len(qw) == 0 {
		ms := scan(d.sql.Query(`SELECT `+mCols+` FROM memories m WHERE 1=1`+filter+` ORDER BY (m.status='active') DESC, m.last_confirmed DESC, m.id DESC LIMIT ?`, append(args, o.Limit)...))
		out := make([]Hit, len(ms))
		for i, m := range ms {
			out[i] = Hit{Memory: m, Score: 1}
		}
		return out
	}
	fq := RelevantQuery(strings.Join(qw, " "))
	rows, err := d.sql.Query(`SELECT `+mCols+`, bm25(memories_fts, 2.0, 1.0) FROM memories_fts JOIN memories m ON m.id = memories_fts.rowid WHERE memories_fts MATCH ?`+filter+` ORDER BY bm25(memories_fts, 2.0, 1.0) LIMIT ?`,
		append(append([]any{fq}, args...), recallPool)...)
	if err != nil {
		return nil
	}
	type cand struct {
		m  Memory
		bm float64
	}
	var cs []cand
	minBM := 0.0
	for rows.Next() {
		var m Memory
		var bm float64
		if rows.Scan(&m.ID, &m.Kind, &m.Subject, &m.Text, &m.Related, &m.SourceTurn, &m.Created, &m.Updated, &m.Mirror, &m.Source, &m.LastConfirmed, &m.Expires, &m.Status, &m.SupersededBy, &bm) == nil {
			cs = append(cs, cand{m, bm})
			if bm < minBM {
				minBM = bm
			}
		}
	}
	rows.Close()
	qs := stems(qw)
	var hits []Hit
	for _, c := range cs {
		kw := 1.0
		if minBM < 0 {
			kw = c.bm / minBM // bm25 is negative; the best is minBM
		}
		ls := stems(orderedContent(c.m.Subject + " " + c.m.Text))
		got := 0
		for w := range qs {
			if ls[w] {
				got++
			}
		}
		cov := float64(got) / float64(len(qs))
		s := 0.55*kw + 0.45*cov
		if w, ok := kindWeight[c.m.Kind]; ok {
			s *= w
		} else {
			s *= 0.9
		}
		if w, ok := sourceWeight[c.m.Source]; ok {
			s *= w
		} else {
			s *= 0.8
		}
		last := max(c.m.LastConfirmed, c.m.Updated)
		age := now.Sub(time.Unix(last, 0)).Hours()
		if age < 0 {
			age = 0
		}
		s *= 0.75 + 0.25*math.Exp(-age/recallHalfLife)
		if !c.m.IsActive(now) {
			s *= historyWeight
		}
		hits = append(hits, Hit{Memory: c.m, Score: s})
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
	if len(hits) > 0 {
		top := hits[0].Score
		k := 0
		for _, h := range hits {
			if h.Score >= recallFloor*top {
				hits[k] = h
				k++
			}
		}
		hits = hits[:k]
	}
	if len(hits) > o.Limit {
		hits = hits[:o.Limit]
	}
	return hits
}
