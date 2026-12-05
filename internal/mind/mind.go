// Package mind is Argus's "one mind" memory (v0.16+): one continuous main conversation
// whose every turn goes into a journal (SQLite FTS5), and a memories table that is the
// source of truth for what Argus knows. The prompt carries only a pinned core and an
// index of subjects; everything else is looked up with memory_search / search_chat.
//
// It lives in its own database (~/.argus/desktop/mind.db): Argus CLI shares argus.db and
// refuses a newer schema, so the new tables can't go there. The schema and the shared
// prompt text are in docs/plans/plan-one-mind.md so Argus Android can mirror them.
package mind

import (
	"database/sql"
	"fmt"
	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
)

// Kinds of memory, in pinned-core order.
var Kinds = []string{"profile", "preference", "person", "project", "decision", "fact"}

// Schema is the whole database (shared with Android; see plan-one-mind.md).
const Schema = `
CREATE TABLE IF NOT EXISTS journal(
  id INTEGER PRIMARY KEY,
  conv TEXT NOT NULL,             -- 'main', a project chat id, or an archived chat id
  turn INTEGER NOT NULL,          -- position in that conversation
  role TEXT NOT NULL,             -- user | assistant | tool
  content TEXT NOT NULL,
  at INTEGER NOT NULL,            -- unix seconds
  reviewed INTEGER NOT NULL DEFAULT 0,
  UNIQUE(conv, turn)
);
CREATE INDEX IF NOT EXISTS journal_unreviewed ON journal(reviewed, id);
CREATE VIRTUAL TABLE IF NOT EXISTS journal_fts USING fts5(content, content='journal', content_rowid='id', tokenize='porter unicode61');
CREATE TRIGGER IF NOT EXISTS journal_ai AFTER INSERT ON journal BEGIN
  INSERT INTO journal_fts(rowid, content) VALUES (new.id, new.content);
END;
CREATE TABLE IF NOT EXISTS memories(
  id INTEGER PRIMARY KEY,
  kind TEXT NOT NULL,             -- profile | preference | person | project | decision | fact
  subject TEXT NOT NULL,          -- who/what it is about: 'Ada', 'HomeGlow', 'food'
  text TEXT NOT NULL,             -- one line, the user's conditions kept; '(inferred)' when inferred
  related TEXT NOT NULL DEFAULT '', -- comma-separated subjects
  source_turn INTEGER NOT NULL DEFAULT 0, -- journal.id it came from (0 = typed or imported)
  created INTEGER NOT NULL,
  updated INTEGER NOT NULL,
  mirror INTEGER NOT NULL DEFAULT 0, -- argus.db memories.id kept in step for ` + brand.NAME + ` CLI
  source TEXT NOT NULL DEFAULT '',    -- 0.38.0: user_stated | user_confirmed | agent_inferred | tool_observed
  last_confirmed INTEGER NOT NULL DEFAULT 0, -- 0.38.0: unix seconds the line was last stated or confirmed
  expires INTEGER NOT NULL DEFAULT 0,  -- 0.38.0: unix seconds it stops being true (0 = never)
  status TEXT NOT NULL DEFAULT 'active', -- 0.38.0: active | superseded | archived
  superseded_by INTEGER NOT NULL DEFAULT 0 -- 0.38.0: the line that replaced it (status superseded)
);
CREATE INDEX IF NOT EXISTS memories_subject ON memories(kind, subject);
CREATE VIRTUAL TABLE IF NOT EXISTS memories_fts USING fts5(subject, text, content='memories', content_rowid='id', tokenize='porter unicode61');
CREATE TRIGGER IF NOT EXISTS memories_ai AFTER INSERT ON memories BEGIN
  INSERT INTO memories_fts(rowid, subject, text) VALUES (new.id, new.subject, new.text);
END;
CREATE TRIGGER IF NOT EXISTS memories_ad AFTER DELETE ON memories BEGIN
  INSERT INTO memories_fts(memories_fts, rowid, subject, text) VALUES ('delete', old.id, old.subject, old.text);
END;
CREATE TRIGGER IF NOT EXISTS memories_au AFTER UPDATE OF subject, text ON memories BEGIN
  INSERT INTO memories_fts(memories_fts, rowid, subject, text) VALUES ('delete', old.id, old.subject, old.text);
  INSERT INTO memories_fts(rowid, subject, text) VALUES (new.id, new.subject, new.text);
END;
CREATE TABLE IF NOT EXISTS meta(key TEXT PRIMARY KEY, value TEXT NOT NULL);`

type DB struct {
	sql  *sql.DB
	Path string
	mu   sync.Mutex
}

var (
	defMu sync.Mutex
	defDB *DB
)

// Now is the clock (tests move it).
var Now = time.Now

// Default opens config.Dir()/desktop/mind.db (once per config dir).
func Default() (*DB, error) {
	defMu.Lock()
	defer defMu.Unlock()
	p := filepath.Join(config.Dir(), "desktop", "mind.db")
	if defDB != nil && defDB.Path == p {
		return defDB, nil
	}
	if defDB != nil {
		_ = defDB.sql.Close()
	}
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	ownerOnly(p) // conversations/memory: 0600 even when ~/.argus predates 0700
	d, err := Open(p)
	if err != nil {
		return nil, err
	}
	defDB = d
	return d, nil
}

// CloseDefault closes the shared database (tests: Windows can't delete an open file).
func CloseDefault() {
	defMu.Lock()
	defer defMu.Unlock()
	if defDB != nil {
		_ = defDB.sql.Close()
		defDB = nil
	}
}

// Open opens or creates a mind database.
func Open(path string) (*DB, error) {
	s, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)")
	if err != nil {
		return nil, err
	}
	s.SetMaxOpenConns(1)
	if testing.Testing() {
		// Tests: an idle connection closes soon after its last query, so Windows can delete each
		// test's TempDir (an open handle made t.TempDir's cleanup fail with "used by another
		// process"; testing retries the removal for 2 s). Tests that use an App also close the shared
		// databases in their cleanup. 0.21.0 dropped idle connections altogether, which reopened the
		// file on every query and made a first turn take 1.3-2.8 s on the Windows runner.
		s.SetConnMaxIdleTime(200 * time.Millisecond)
	}
	if _, err := s.Exec(Schema); err != nil {
		s.Close()
		return nil, fmt.Errorf("mind.db: %w", err)
	}
	if err := migrateRecords(s); err != nil {
		s.Close()
		return nil, fmt.Errorf("mind.db: %w", err)
	}
	return &DB{sql: s, Path: path}, nil
}

func (d *DB) Close() error { return d.sql.Close() }

// ---------- meta ----------

func (d *DB) Meta(k string) string {
	var v string
	_ = d.sql.QueryRow(`SELECT value FROM meta WHERE key=?`, k).Scan(&v)
	return v
}

func (d *DB) SetMeta(k, v string) error {
	_, err := d.sql.Exec(`INSERT INTO meta(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, k, v)
	return err
}

// ---------- journal ----------

// Turn is one journal row.
type Turn struct {
	ID       int64  `json:"id"`
	Conv     string `json:"conv"`
	Turn     int    `json:"turn"`
	Role     string `json:"role"`
	Content  string `json:"content"`
	At       int64  `json:"at"`
	Reviewed bool   `json:"reviewed"`
}

// Msg is a message to journal.
type Msg struct {
	Turn    int
	Role    string
	Content string
	At      time.Time
}

// Journal adds messages of conv; a (conv, turn) already there is left as it is, so
// importing twice never duplicates. Returns how many rows were added.
func (d *DB) Journal(conv string, msgs []Msg) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	tx, err := d.sql.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	n := 0
	for _, m := range msgs {
		c := strings.TrimSpace(m.Content)
		if c == "" {
			continue
		}
		if len(c) > 8000 {
			c = c[:8000]
		}
		at := m.At
		if at.IsZero() {
			at = Now()
		}
		r, err := tx.Exec(`INSERT OR IGNORE INTO journal(conv, turn, role, content, at) VALUES (?,?,?,?,?)`, conv, m.Turn, m.Role, c, at.Unix())
		if err != nil {
			return n, err
		}
		if k, _ := r.RowsAffected(); k > 0 {
			n++
		}
	}
	return n, tx.Commit()
}

// Journaled is the highest turn of conv in the journal, or -1.
func (d *DB) Journaled(conv string) int {
	var n sql.NullInt64
	_ = d.sql.QueryRow(`SELECT max(turn) FROM journal WHERE conv=?`, conv).Scan(&n)
	if !n.Valid {
		return -1
	}
	return int(n.Int64)
}

// Unreviewed returns the oldest unreviewed journal turns that fit maxChars.
func (d *DB) Unreviewed(maxChars int) []Turn {
	rows, err := d.sql.Query(`SELECT id, conv, turn, role, content, at FROM journal WHERE reviewed=0 AND role IN ('user','assistant') ORDER BY id LIMIT 400`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []Turn
	used := 0
	for rows.Next() {
		var t Turn
		if rows.Scan(&t.ID, &t.Conv, &t.Turn, &t.Role, &t.Content, &t.At) != nil {
			continue
		}
		if used+len(t.Content) > maxChars && len(out) > 0 {
			break
		}
		used += len(t.Content)
		out = append(out, t)
	}
	return out
}

// CountUnreviewed is how many user/assistant turns wait for the idle review.
func (d *DB) CountUnreviewed() int {
	var n int
	_ = d.sql.QueryRow(`SELECT count(*) FROM journal WHERE reviewed=0 AND role IN ('user','assistant')`).Scan(&n)
	return n
}

// MarkReviewed marks turns reviewed (and every tool row up to the last of them in the
// same conversations, which the review never needs).
func (d *DB) MarkReviewed(ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	tx, err := d.sql.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	max := int64(0)
	for _, id := range ids {
		if _, err := tx.Exec(`UPDATE journal SET reviewed=1 WHERE id=?`, id); err != nil {
			return err
		}
		if id > max {
			max = id
		}
	}
	_, _ = tx.Exec(`UPDATE journal SET reviewed=1 WHERE role='tool' AND id<=?`, max)
	return tx.Commit()
}

var nonWord = regexp.MustCompile(`[^\p{L}\p{N}_]+`)

// FTSQuery turns free text into an FTS5 OR query of quoted words (no syntax errors).
func FTSQuery(q string) string {
	var ws []string
	for _, w := range nonWord.Split(strings.ToLower(q), -1) {
		if len([]rune(w)) >= 2 {
			ws = append(ws, `"`+w+`"`)
		}
	}
	return strings.Join(ws, " OR ")
}

// SearchJournal finds past turns across every conversation (conv "" = all), best first.
func (d *DB) SearchJournal(q, conv string, limit int) []Turn {
	fq := FTSQuery(q)
	if fq == "" {
		return nil
	}
	if limit <= 0 || limit > 30 {
		limit = 8
	}
	query := `SELECT j.id, j.conv, j.turn, j.role, snippet(journal_fts, 0, '[', ']', ' … ', 24), j.at FROM journal_fts JOIN journal j ON j.id = journal_fts.rowid WHERE journal_fts MATCH ?`
	args := []any{fq}
	if conv != "" {
		query += ` AND j.conv = ?`
		args = append(args, conv)
	}
	query += ` ORDER BY rank LIMIT ?`
	args = append(args, limit)
	rows, err := d.sql.Query(query, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []Turn
	for rows.Next() {
		var t Turn
		if rows.Scan(&t.ID, &t.Conv, &t.Turn, &t.Role, &t.Content, &t.At) == nil {
			out = append(out, t)
		}
	}
	return out
}

// JournalTurn reads one full journal row.
func (d *DB) JournalTurn(id int64) (Turn, bool) {
	var t Turn
	var rv int
	err := d.sql.QueryRow(`SELECT id, conv, turn, role, content, at, reviewed FROM journal WHERE id=?`, id).Scan(&t.ID, &t.Conv, &t.Turn, &t.Role, &t.Content, &t.At, &rv)
	t.Reviewed = rv == 1
	return t, err == nil
}

// ---------- memories ----------

// Memory is one line Argus knows.
type Memory struct {
	ID         int64  `json:"id"`
	Kind       string `json:"kind"`
	Subject    string `json:"subject"`
	Text       string `json:"text"`
	Related    string `json:"related,omitempty"`
	SourceTurn int64  `json:"source_turn,omitempty"`
	Created    int64  `json:"created"`
	Updated    int64  `json:"updated"`
	Mirror     int64  `json:"mirror,omitempty"`
	// 0.38.0 candidate (records.go): where the line came from, when it was last stated or confirmed, when it stops
	// being true, and whether it is still the current line.
	Source        string `json:"source,omitempty"`
	LastConfirmed int64  `json:"last_confirmed,omitempty"`
	Expires       int64  `json:"expires,omitempty"`
	Status        string `json:"status,omitempty"`
	SupersededBy  int64  `json:"superseded_by,omitempty"`
	// Replaces is a memory id this line supersedes (the after-turn pass saw it change);
	// Forget marks an id to delete instead of a line to save. Neither is stored. 0.27.2.
	Replaces int64 `json:"-"`
	Forget   int64 `json:"-"`
}

// NormKind maps a free word onto a kind ("" or unknown = fact).
func NormKind(k string) string {
	k = strings.ToLower(strings.TrimSpace(k))
	k = strings.TrimSuffix(k, "s")
	for _, x := range Kinds {
		if k == x {
			return x
		}
	}
	switch k {
	case "pref", "like", "rule", "habit":
		return "preference"
	case "people", "contact":
		return "person"
	case "user", "me", "identity":
		return "profile"
	}
	return "fact"
}

func clean(s string) string { return strings.Join(strings.Fields(s), " ") }

const memCols = `id, kind, subject, text, related, source_turn, created, updated, mirror, source, last_confirmed, expires, status, superseded_by`

// mCols is memCols for a query that joins memories as m.
const mCols = `m.id, m.kind, m.subject, m.text, m.related, m.source_turn, m.created, m.updated, m.mirror, m.source, m.last_confirmed, m.expires, m.status, m.superseded_by`

func scan(rows *sql.Rows, err error) []Memory {
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []Memory
	for rows.Next() {
		var m Memory
		if rows.Scan(&m.ID, &m.Kind, &m.Subject, &m.Text, &m.Related, &m.SourceTurn, &m.Created, &m.Updated, &m.Mirror, &m.Source, &m.LastConfirmed, &m.Expires, &m.Status, &m.SupersededBy) == nil {
			out = append(out, m)
		}
	}
	return out
}

// All lists every memory, newest first.
func (d *DB) All() []Memory {
	return scan(d.sql.Query(`SELECT ` + memCols + ` FROM memories ORDER BY updated DESC, id DESC`))
}

// Get reads one memory.
func (d *DB) Get(id int64) (Memory, bool) {
	ms := scan(d.sql.Query(`SELECT `+memCols+` FROM memories WHERE id=?`, id))
	if len(ms) == 0 {
		return Memory{}, false
	}
	return ms[0], true
}

// Count is how many memories there are.
func (d *DB) Count() int {
	var n int
	_ = d.sql.QueryRow(`SELECT count(*) FROM memories`).Scan(&n)
	return n
}

func words(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range nonWord.Split(strings.ToLower(s), -1) {
		if len(w) > 2 {
			out[w] = true
		}
	}
	return out
}

// UserNames are the names the user goes by (the signed-in account's first name, set by the app):
// a line about "Roxan" is a line about the user, never about a third person. 0.27.2.
var UserNames []string

var userWords = map[string]bool{"user": true, "users": true, "user's": true, "me": true, "myself": true, "the user": true, "i": true, "you": true, "self": true}

// IsUser says whether a subject names the user ("User", "me", "Roxan", "Roxan — diet").
func IsUser(subject string) bool {
	s := strings.ToLower(clean(subject))
	if userWords[s] {
		return true
	}
	head := s
	if parts := strings.FieldsFunc(s, func(r rune) bool { return r == '—' || r == '-' || r == ':' || r == '(' || r == ',' || r == '/' }); len(parts) > 0 {
		head = strings.TrimSpace(parts[0])
	}
	head = strings.TrimSuffix(head, "'s")
	if userWords[head] {
		return true
	}
	for _, n := range UserNames {
		n = strings.ToLower(strings.TrimSpace(n))
		if n != "" && (head == n || strings.HasPrefix(head, n+" ")) {
			return true
		}
	}
	return false
}

// normSubject keeps one subject for the user, whatever the model called them.
func normSubject(s string) string {
	if s == "" {
		return ""
	}
	if IsUser(s) {
		return "user"
	}
	return s
}

// memStop are words that say nothing about what a line is about.
var memStop = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`the and for with that this from are was were has have had not but all any can will would should their they them his her its our your about into onto than then also just only very more most some such each every other when what which who whom whose where why how there here been being does did doing done user users user's prefers prefer preferred wants want likes like always never keep keeps must should no yes now from actually scrap thing things time times instead anymore`) {
		memStop[w] = true
	}
}

// content is a line's meaning words: 3+ letters, minus filler and the user's own names.
func content(s string) map[string]bool {
	out := map[string]bool{}
	for w := range words(s) {
		w = strings.TrimSuffix(w, "'s")
		if memStop[w] || userName(w) {
			continue
		}
		if len(w) > 4 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") {
			w = w[:len(w)-1]
		}
		out[w] = true
	}
	return out
}

func userName(w string) bool {
	for _, n := range UserNames {
		if strings.EqualFold(strings.TrimSpace(n), w) {
			return true
		}
	}
	return false
}

// similar is how much a and b say the same thing (0..1): their word overlap (Jaccard), or,
// when they share two or more meaning words, the share of the shorter line's meaning words the
// other one has ("prefers bullet points" and "short paragraphs, no bullet points"). 0.27.2: the
// old Jaccard alone kept 21 lines about being vegetarian (Mark's live test, 1 Dec 2026).
func similar(a, b string) float64 {
	wa, wb := words(a), words(b)
	if len(wa) == 0 || len(wb) == 0 {
		return 0
	}
	in := 0
	for w := range wa {
		if wb[w] {
			in++
		}
	}
	j := float64(in) / float64(len(wa)+len(wb)-in)
	ca, cb := content(a), content(b)
	shared := 0
	for w := range ca {
		if cb[w] {
			shared++
		}
	}
	if small := min(len(ca), len(cb)); shared >= 2 && small > 0 {
		if o := float64(shared) / float64(small) * 0.9; o > j {
			return o
		}
	}
	return j
}

// Similar is similar for callers outside the package (the topic carry list).
func Similar(a, b string) float64 { return similar(a, b) }

// SameScore is how similar two lines must be to count as one (the newer wins).
const SameScore = 0.5

// Saved says what Save did.
type Saved struct {
	ID     int64  `json:"id"`
	Action string `json:"action"` // added | updated | same
	Old    string `json:"old,omitempty"`
}

// Save adds a memory, or rewrites the line it repeats or supersedes (same kind and
// subject and mostly the same words), so there are no duplicates and the newest wins.
func (d *DB) Save(m Memory) (Saved, error) {
	m = normMemory(m)
	if m.Text == "" {
		return Saved{}, fmt.Errorf("empty memory")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	now := Now().Unix()
	target, plan := d.pick(m)
	switch plan.Action {
	case "same":
		return plan, nil
	case "updated":
		if target.ID == m.Replaces {
			// 0.27.2: a line the caller says supersedes one (a correction: "Lina moved to Kitwe") rewrites it.
			if _, err := d.sql.Exec(`UPDATE memories SET kind=?, subject=?, text=?, updated=?, last_confirmed=? WHERE id=?`, m.Kind, m.Subject, m.Text, now, now, target.ID); err != nil {
				return Saved{}, err
			}
			d.dropSimilar(target.ID, m.Text)
			return plan, nil
		}
		rel := target.Related
		if m.Related != "" {
			rel = m.Related
		}
		src := target.SourceTurn
		if m.SourceTurn != 0 {
			src = m.SourceTurn
		}
		if _, err := d.sql.Exec(`UPDATE memories SET text=?, related=?, source_turn=?, updated=?, last_confirmed=? WHERE id=?`, m.Text, rel, src, now, now, target.ID); err != nil {
			return Saved{}, err
		}
		d.dropSimilar(target.ID, m.Text)
		return plan, nil
	}
	created := m.Created
	if created == 0 {
		created = now
	}
	r, err := d.sql.Exec(`INSERT INTO memories(kind, subject, text, related, source_turn, created, updated, mirror, source, last_confirmed, expires) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		m.Kind, m.Subject, m.Text, m.Related, m.SourceTurn, created, now, m.Mirror, sourceFor(m), now, m.Expires)
	if err != nil {
		return Saved{}, err
	}
	id, _ := r.LastInsertId()
	return Saved{ID: id, Action: "added"}, nil
}

// Plan says what Save(m) would do, without writing anything: "added", "updated" (with the id and the line it would
// replace) or "same" (with the id of the line that already says it). Action "" = an empty line, which Save refuses.
// 0.38.0 candidate: the pure chat's remember tool shows this on its approval card before anything is written.
func (d *DB) Plan(m Memory) Saved {
	m = normMemory(m)
	if m.Text == "" {
		return Saved{}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	_, plan := d.pick(m)
	return plan
}

// normMemory is a memory as Save stores it: a known kind, the user's one subject, single-spaced text.
func normMemory(m Memory) Memory {
	m.Kind, m.Subject, m.Text, m.Related = NormKind(m.Kind), normSubject(clean(m.Subject)), clean(m.Text), clean(m.Related)
	if m.Subject == "" {
		m.Subject = "general"
	}
	return m
}

// pick finds the line a normalised memory lands on (called with d.mu held): the line it replaces by id, else the
// line that says the same thing, else none ("added").
func (d *DB) pick(m Memory) (Memory, Saved) {
	if m.Replaces > 0 {
		if old := scan(d.sql.Query(`SELECT `+memCols+` FROM memories WHERE id=?`, m.Replaces)); len(old) == 1 {
			return old[0], Saved{ID: old[0].ID, Action: "updated", Old: old[0].Text}
		}
	}
	// Any line that says the same thing is the same memory, whatever kind or subject the model
	// gave it this time (0.27.2: "Roxan — diet", "food", "User" and "Livingstone trip" all held
	// "vegetarian"). Same-subject lines still match on the looser word overlap.
	cands := scan(d.sql.Query(`SELECT `+memCols+` FROM memories WHERE `+activeWhere(""), Now().Unix()))
	best, bestS := Memory{}, 0.0
	for _, c := range cands {
		s := similar(c.Text, m.Text)
		if !strings.EqualFold(c.Subject, m.Subject) {
			s -= 0.05 // across subjects it must be a little clearer
		}
		if s > bestS {
			best, bestS = c, s
		}
	}
	if bestS >= SameScore {
		if strings.EqualFold(best.Text, m.Text) {
			return best, Saved{ID: best.ID, Action: "same"}
		}
		return best, Saved{ID: best.ID, Action: "updated", Old: best.Text}
	}
	return Memory{}, Saved{Action: "added"}
}

// Dropped lists memories Save removed as copies of the line it kept (their argus.db
// mirrors go too). Read and cleared by the app after each Save. 0.27.2.
var dropped []Memory

// TakeDropped returns and clears what the last saves removed.
func (d *DB) TakeDropped() []Memory {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := dropped
	dropped = nil
	return out
}

// dropSimilar deletes other lines that say the same as the line kept (a store that already
// holds copies heals as it is used). Called with d.mu held.
func (d *DB) dropSimilar(keep int64, text string) {
	for _, c := range scan(d.sql.Query(`SELECT `+memCols+` FROM memories WHERE id<>? AND `+activeWhere(""), keep, Now().Unix())) {
		if similar(c.Text, text) >= SameScore+0.1 {
			if _, err := d.sql.Exec(`DELETE FROM memories WHERE id=?`, c.ID); err == nil {
				dropped = append(dropped, c)
			}
		}
	}
}

// Insert stores one memory exactly as given (no dedupe), keeping its times (unix seconds; 0 =
// now). Cloud sync uses it: a line that arrives from another device was already deduplicated
// there, and merging it into a similar line here would change that line's sync id and delete
// it on the other devices.
func (d *DB) Insert(m Memory) (int64, error) {
	m.Kind, m.Subject, m.Text, m.Related = NormKind(m.Kind), clean(m.Subject), clean(m.Text), clean(m.Related)
	if m.Text == "" {
		return 0, fmt.Errorf("empty memory")
	}
	if m.Subject == "" {
		m.Subject = "general"
	}
	now := Now().Unix()
	if m.Updated <= 0 {
		m.Updated = now
	}
	if m.Created <= 0 {
		m.Created = m.Updated
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	r, err := d.sql.Exec(`INSERT INTO memories(kind, subject, text, related, source_turn, created, updated, mirror, source, last_confirmed, expires) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		m.Kind, m.Subject, m.Text, m.Related, m.SourceTurn, m.Created, m.Updated, m.Mirror, sourceFor(m), m.Updated, m.Expires)
	if err != nil {
		return 0, err
	}
	return r.LastInsertId()
}

// Update rewrites one memory's line (and optionally its kind/subject).
func (d *DB) Update(id int64, text, kind, subject string) error {
	m, ok := d.Get(id)
	if !ok {
		return fmt.Errorf("no memory %d", id)
	}
	if t := clean(text); t != "" {
		m.Text = t
	}
	if kind != "" {
		m.Kind = NormKind(kind)
	}
	if s := clean(subject); s != "" {
		m.Subject = s
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	_, err := d.sql.Exec(`UPDATE memories SET text=?, kind=?, subject=?, updated=? WHERE id=?`, m.Text, m.Kind, m.Subject, Now().Unix(), id)
	return err
}

// SetMirror records the argus.db row kept in step with this memory.
func (d *DB) SetMirror(id, mirror int64) {
	_, _ = d.sql.Exec(`UPDATE memories SET mirror=? WHERE id=?`, mirror, id)
}

// Delete forgets one memory.
func (d *DB) Delete(id int64) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	_, err := d.sql.Exec(`DELETE FROM memories WHERE id=?`, id)
	return err
}

// Search finds memories by words in subject or text, best first (kind "" = any).
func (d *DB) Search(q, kind string, limit int) []Memory {
	if limit <= 0 || limit > 40 {
		limit = 10
	}
	fq := FTSQuery(q)
	if fq == "" {
		return nil
	}
	query := `SELECT ` + mCols + ` FROM memories_fts JOIN memories m ON m.id = memories_fts.rowid WHERE memories_fts MATCH ? AND ` + activeWhere("m.")
	args := []any{fq, Now().Unix()}
	if kind != "" {
		query += ` AND m.kind = ?`
		args = append(args, NormKind(kind))
	}
	query += ` ORDER BY bm25(memories_fts, 2.0, 1.0) LIMIT ?`
	args = append(args, limit)
	return scan(d.sql.Query(query, args...))
}

// RelevantQuery is q's meaning words as an FTS5 OR query: words of 3+ letters that aren't filler (memStop: "where",
// "does", "the", "user" …). When q has none, it is FTSQuery(q). 0.38.0 candidate: "where do I live" searches "live",
// so a line that only shares "do" or "where" with the question isn't returned.
func RelevantQuery(q string) string {
	var ws []string
	seen := map[string]bool{}
	for _, w := range nonWord.Split(strings.ToLower(q), -1) {
		if len([]rune(w)) >= 3 && !memStop[w] && !seen[w] {
			seen[w] = true
			ws = append(ws, `"`+w+`"`)
		}
	}
	if len(ws) == 0 {
		return FTSQuery(q)
	}
	return strings.Join(ws, " OR ")
}

// SearchRelevant is Search on q's meaning words (RelevantQuery), best first (bm25, subject weighted 2:1), at most
// limit lines (1 to 40, default 10).
func (d *DB) SearchRelevant(q, kind string, limit int) []Memory {
	if limit <= 0 || limit > 40 {
		limit = 10
	}
	fq := RelevantQuery(q)
	if fq == "" {
		return nil
	}
	query := `SELECT ` + mCols + ` FROM memories_fts JOIN memories m ON m.id = memories_fts.rowid WHERE memories_fts MATCH ? AND ` + activeWhere("m.")
	args := []any{fq, Now().Unix()}
	if kind != "" {
		query += ` AND m.kind = ?`
		args = append(args, NormKind(kind))
	}
	query += ` ORDER BY bm25(memories_fts, 2.0, 1.0) LIMIT ?`
	args = append(args, limit)
	return scan(d.sql.Query(query, args...))
}

// Core is the pinned core for the system prompt: every profile line and the newest
// standing preferences, within maxChars.
func (d *DB) Core(maxChars int) []Memory {
	var out []Memory
	used := 0
	add := func(ms []Memory) {
		for _, m := range ms {
			if used+len(m.Text) > maxChars {
				return
			}
			used += len(m.Text) + 12
			out = append(out, m)
		}
	}
	now := Now().Unix()
	add(scan(d.sql.Query(`SELECT `+memCols+` FROM memories WHERE kind='profile' AND `+activeWhere("")+` ORDER BY updated DESC LIMIT 20`, now)))
	add(scan(d.sql.Query(`SELECT `+memCols+` FROM memories WHERE kind='preference' AND `+activeWhere("")+` ORDER BY updated DESC LIMIT 12`, now)))
	return out
}

// CoreFor is Core for one turn (0.26.3): profile lines always, and a preference unless it
// belongs to one piece of work (scoped says so: a design, a project) that query doesn't
// mention. The owner's Downloads tidy-up got the bake sale page's preferences because Core was
// simply the newest twelve. scoped nil = keep every preference, as Core does.
func (d *DB) CoreFor(maxChars int, query string, scoped func(subject string) bool) []Memory {
	var out []Memory
	used := 0
	for _, m := range d.Core(maxChars * 2) {
		if m.Kind == "preference" && scoped != nil && scoped(m.Subject) && !SubjectIn(m.Subject, query) {
			continue
		}
		if used+len(m.Text) > maxChars {
			break
		}
		used += len(m.Text) + 12
		out = append(out, m)
	}
	return out
}

// Words splits a subject or name into lower-case words of 4+ letters, minus the ones every
// piece of work shares ("page", "design").
func Words(s string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r > 127) }) {
		if len([]rune(w)) >= 4 && !commonWords[w] {
			out = append(out, w)
		}
	}
	return out
}

var commonWords = map[string]bool{"page": true, "pages": true, "design": true, "designs": true, "site": true, "website": true,
	"project": true, "app": true, "landing": true, "file": true, "files": true, "folder": true, "work": true, "school": true, "primary": true}

// SubjectIn: a word of the subject appears in the query.
func SubjectIn(subject, query string) bool {
	q := " " + strings.ToLower(query) + " "
	for _, w := range Words(subject) {
		if strings.Contains(q, w) {
			return true
		}
	}
	return false
}

// Index lists the subjects Argus knows about, per kind with counts ("person: Gloria (3), Mutale (1)").
func (d *DB) Index(maxPerKind int) map[string][]string {
	rows, err := d.sql.Query(`SELECT kind, subject, count(*), max(updated) FROM memories WHERE `+activeWhere("")+` GROUP BY kind, lower(subject) ORDER BY max(updated) DESC`, Now().Unix())
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var k, s string
		var n int
		var u int64
		if rows.Scan(&k, &s, &n, &u) != nil {
			continue
		}
		if len(out[k]) < maxPerKind {
			out[k] = append(out[k], fmt.Sprintf("%s (%d)", s, n))
		}
	}
	for k := range out {
		sort.Strings(out[k])
	}
	return out
}

// ownerOnly makes the database file (and any WAL/SHM beside it) readable by the user
// only. SQLite creates files 0644 and copies the db's mode to its journals, so
// pre-creating the db as 0600 keeps every file it writes private.
func ownerOnly(p string) {
	if f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0o600); err == nil {
		f.Close()
	}
	for _, s := range []string{"", "-wal", "-shm"} {
		_ = os.Chmod(p+s, 0o600)
	}
}
