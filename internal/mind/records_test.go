package mind

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func rem(t *testing.T, d *DB, m Memory) Outcome {
	t.Helper()
	o, err := d.Remember(m)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func at(t *testing.T, when time.Time) {
	t.Helper()
	old := Now
	Now = func() time.Time { return when }
	t.Cleanup(func() { Now = old })
}

// A mind.db made before 0.38.0 gains the record columns; old rows get a source from how they came in.
func TestMigrateRecords(t *testing.T) {
	p := filepath.Join(t.TempDir(), "mind.db")
	s, err := sql.Open("sqlite", "file:"+filepath.ToSlash(p))
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Exec(`CREATE TABLE memories(id INTEGER PRIMARY KEY, kind TEXT NOT NULL, subject TEXT NOT NULL, text TEXT NOT NULL, related TEXT NOT NULL DEFAULT '', source_turn INTEGER NOT NULL DEFAULT 0, created INTEGER NOT NULL, updated INTEGER NOT NULL, mirror INTEGER NOT NULL DEFAULT 0);
INSERT INTO memories(kind, subject, text, source_turn, created, updated) VALUES ('profile','user','Lives in Lusaka',0,100,200),('fact','user','Has a dog',42,100,300);`)
	s.Close()
	if err != nil {
		t.Fatal(err)
	}
	d, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	a, _ := d.Get(1)
	b, _ := d.Get(2)
	if a.Source != "user_stated" || b.Source != "agent_inferred" || a.Status != "active" || a.LastConfirmed != 200 || b.LastConfirmed != 300 {
		t.Fatalf("%+v %+v", a, b)
	}
	// Opening again changes nothing.
	d.Close()
	d2, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer d2.Close()
	if a2, _ := d2.Get(1); a2.Source != "user_stated" {
		t.Fatalf("%+v", a2)
	}
}

// The same fact is confirmed, a refinement merged, a changed value supersedes (history kept), and a short line on
// the same subject with another value supersedes too; a lower-provenance line never replaces a stated one.
func TestDecideConfirmMergeSupersede(t *testing.T) {
	d := open(t)
	t0 := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	at(t, t0)
	o := rem(t, d, Memory{Kind: "profile", Subject: "user", Text: "Lives in Lusaka"})
	if o.Action != "added" || o.ID != 1 {
		t.Fatalf("add: %+v", o)
	}
	at(t, t0.Add(48*time.Hour))
	for _, txt := range []string{"lives in Lusaka.", "Lives in Lusaka"} {
		if o := rem(t, d, Memory{Kind: "fact", Subject: "me", Text: txt}); o.Action != "confirmed" || o.ID != 1 || o.Why != "same words" {
			t.Fatalf("confirm %q: %+v", txt, o)
		}
	}
	if m, _ := d.Get(1); m.LastConfirmed != t0.Add(48*time.Hour).Unix() || m.Text != "Lives in Lusaka" || m.Created != t0.Unix() {
		t.Fatalf("confirm kept/bumped: %+v", m)
	}
	// Refinement: adds detail.
	if o := rem(t, d, Memory{Kind: "profile", Subject: "user", Text: "Lives in Lusaka, Kabulonga"}); o.Action != "merged" || o.ID != 1 || o.Old.Text != "Lives in Lusaka" {
		t.Fatalf("merge: %+v", o)
	}
	// Less detail than what's there: confirmed, the richer line stays.
	if o := rem(t, d, Memory{Kind: "profile", Subject: "user", Text: "Lives in Lusaka"}); o.Action != "confirmed" || o.Why != "already said in more detail" {
		t.Fatalf("less detail: %+v", o)
	}
	// Changed value with strong overlap: superseded, kept as history.
	o = rem(t, d, Memory{Kind: "profile", Subject: "user", Text: "Lives in Lusaka, Woodlands"})
	if o.Action != "superseded" || o.Old.ID != 1 || o.ID == 1 {
		t.Fatalf("supersede: %+v", o)
	}
	old, _ := d.Get(1)
	if old.Status != "superseded" || old.SupersededBy != o.ID {
		t.Fatalf("history: %+v", old)
	}
	// Same subject, same opening word, other value: superseded.
	o2 := rem(t, d, Memory{Kind: "profile", Subject: "user", Text: "Lives in Kitwe now"})
	if o2.Action != "superseded" || o2.Old.ID != o.ID || o2.Why != "same subject, other value" {
		t.Fatalf("predicate: %+v", o2)
	}
	if h := d.History(o2.ID); len(h) != 2 || h[0].ID != o.ID || h[1].ID != 1 {
		t.Fatalf("chain: %+v", h)
	}
	if d.CountActive() != 1 || d.Count() != 3 {
		t.Fatalf("active %d all %d", d.CountActive(), d.Count())
	}
	// Two things that can both be true stay two lines.
	rem(t, d, Memory{Kind: "preference", Subject: "user", Text: "Likes tea"})
	if o := rem(t, d, Memory{Kind: "preference", Subject: "user", Text: "Likes coffee"}); o.Action != "added" {
		t.Fatalf("likes: %+v", o)
	}
	// Different subjects never supersede by the opening word.
	rem(t, d, Memory{Kind: "person", Subject: "Mwila", Text: "Lives in Ndola"})
	if m, _ := d.Get(o2.ID); m.Status != "active" {
		t.Fatalf("Mwila's line superseded the user's: %+v", m)
	}
}

// Provenance in conflicts: an inferred line doesn't supersede or merge into a stated one; a stated line supersedes
// an inferred one; an inferred line the user states becomes user_confirmed.
func TestDecideProvenance(t *testing.T) {
	d := open(t)
	rem(t, d, Memory{Kind: "profile", Subject: "user", Text: "Lives in Lusaka", Source: "user_stated"})
	o := rem(t, d, Memory{Kind: "profile", Subject: "user", Text: "Lives in Ndola", Source: "agent_inferred"})
	if o.Action != "conflict" || o.Old.ID != 1 || d.Count() != 1 {
		t.Fatalf("inferred over stated: %+v", o)
	}
	if o := rem(t, d, Memory{Kind: "profile", Subject: "user", Text: "Lives in Lusaka, Kabulonga", Source: "agent_inferred"}); o.Action != "conflict" {
		t.Fatalf("inferred merge into stated: %+v", o)
	}
	rem(t, d, Memory{Kind: "preference", Subject: "food", Text: "Probably vegetarian", Source: "agent_inferred"})
	if o := rem(t, d, Memory{Kind: "preference", Subject: "food", Text: "probably vegetarian", Source: "user_stated"}); o.Action != "confirmed" {
		t.Fatalf("confirm inferred: %+v", o)
	}
	if m, _ := d.Get(2); m.Source != "user_confirmed" {
		t.Fatalf("not upgraded: %+v", m)
	}
	rem(t, d, Memory{Kind: "fact", Subject: "car", Text: "Drives a Toyota Hilux", Source: "tool_observed"})
	if o := rem(t, d, Memory{Kind: "fact", Subject: "car", Text: "Drives a Mazda", Source: "user_stated"}); o.Action != "superseded" {
		t.Fatalf("stated over observed: %+v", o)
	}
	// An inferred line confirming another inferred line stays inferred.
	rem(t, d, Memory{Kind: "fact", Subject: "work", Text: "Works late on Fridays", Source: "agent_inferred"})
	rem(t, d, Memory{Kind: "fact", Subject: "work", Text: "Works late on Fridays", Source: "agent_inferred"})
	if ms := d.BySource("agent_inferred", false); len(ms) != 1 || ms[0].Text != "Works late on Fridays" {
		t.Fatalf("inferred list: %+v", ms)
	}
}

// replaces names the line to correct: superseded with history; a missing or already superseded line is "gone".
func TestRememberReplaces(t *testing.T) {
	d := open(t)
	rem(t, d, Memory{Kind: "fact", Subject: "user", Text: "Works at UTH as a nurse"})
	o := rem(t, d, Memory{Kind: "fact", Subject: "user", Text: "Moved to Levy clinic in 2026", Replaces: 1})
	if o.Action != "superseded" || o.Old.ID != 1 || o.Why != "named by replaces" {
		t.Fatalf("%+v", o)
	}
	if o := rem(t, d, Memory{Text: "x y z", Replaces: 1}); o.Action != "gone" || o.Old.Status != "superseded" {
		t.Fatalf("again: %+v", o)
	}
	if o := rem(t, d, Memory{Text: "x y z", Replaces: 99}); o.Action != "gone" || o.Old.ID != 0 {
		t.Fatalf("missing: %+v", o)
	}
	// Decide writes nothing.
	n := d.Count()
	if o := d.Decide(Memory{Text: "Plays chess on Sundays"}); o.Action != "added" || d.Count() != n {
		t.Fatalf("decide wrote: %+v", o)
	}
}

// Expiry: an expired line isn't searched or recalled, and ExpireDue archives it.
func TestExpiry(t *testing.T) {
	d := open(t)
	t0 := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	at(t, t0)
	rem(t, d, Memory{Kind: "fact", Subject: "user", Text: "Visiting Livingstone this week", Expires: t0.Add(72 * time.Hour).Unix()})
	rem(t, d, Memory{Kind: "fact", Subject: "user", Text: "Livingstone is the user's favourite town"})
	if hs := d.Recall("Livingstone", RecallOpts{}); len(hs) != 2 {
		t.Fatalf("before: %+v", hs)
	}
	at(t, t0.Add(73*time.Hour))
	if hs := d.Recall("Livingstone", RecallOpts{}); len(hs) != 1 || strings.Contains(hs[0].Text, "Visiting") {
		t.Fatalf("after: %+v", hs)
	}
	if len(d.Search("Visiting", "", 5)) != 0 {
		t.Fatal("search found an expired line")
	}
	if due := d.ExpireDue(); len(due) != 1 {
		t.Fatalf("due: %+v", due)
	}
	if m, _ := d.Get(1); m.Status != "archived" {
		t.Fatalf("%+v", m)
	}
	if hs := d.Recall("Livingstone", RecallOpts{History: true}); len(hs) != 2 || hs[0].ID != 2 {
		t.Fatalf("history ranks the current line first: %+v", hs)
	}
}

// Ranking: keyword and coverage first; with equal text, stated beats inferred and recent beats old; filler doesn't
// match; weak matches under the floor are dropped; superseded lines only with history; bounded by Limit.
func TestRecallRanking(t *testing.T) {
	d := open(t)
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	at(t, t0)
	_, _ = d.Insert(Memory{Kind: "fact", Subject: "drinks", Text: "Drinks rooibos tea every evening", Source: "agent_inferred"})
	_, _ = d.Insert(Memory{Kind: "fact", Subject: "drinks", Text: "Drinks rooibos tea every morning", Source: "user_stated"})
	hs := d.Recall("rooibos tea", RecallOpts{})
	if len(hs) != 2 || hs[0].Source != "user_stated" {
		t.Fatalf("provenance: %+v", hs)
	}
	at(t, t0.Add(400*24*time.Hour))
	_, _ = d.Insert(Memory{Kind: "fact", Subject: "drinks", Text: "Drinks rooibos tea at lunch", Source: "user_stated"})
	if hs := d.Recall("rooibos tea", RecallOpts{}); hs[0].Text != "Drinks rooibos tea at lunch" {
		t.Fatalf("recency: %+v", hs)
	}
	// Coverage: the line holding both words outranks lines holding one.
	_, _ = d.Insert(Memory{Kind: "person", Subject: "Mwila", Text: "Mwila is a nurse in Kitwe"})
	_, _ = d.Insert(Memory{Kind: "fact", Subject: "travel", Text: "Took the bus to Kitwe in 2025"})
	_, _ = d.Insert(Memory{Kind: "fact", Subject: "work", Text: "Trained as a nurse"})
	hs = d.Recall("which nurse lives in Kitwe", RecallOpts{})
	if len(hs) == 0 || !strings.Contains(hs[0].Text, "Mwila") {
		t.Fatalf("coverage: %+v", hs)
	}
	// Filler alone matches nothing; a stemmed word still matches.
	if hs := d.Recall("where does the user", RecallOpts{}); len(hs) != 0 {
		t.Fatalf("filler: %+v", hs)
	}
	if hs := d.Recall("nursing", RecallOpts{}); len(hs) == 0 {
		t.Fatal("stem")
	}
	// Bounded.
	for i := 0; i < 30; i++ {
		_, _ = d.Insert(Memory{Kind: "fact", Subject: "tea", Text: "Tea note about a blend"})
	}
	if hs := d.Recall("tea blend", RecallOpts{Limit: 5}); len(hs) != 5 {
		t.Fatalf("limit: %d", len(hs))
	}
	if hs := d.Recall("tea", RecallOpts{Limit: 500}); len(hs) > 40 {
		t.Fatalf("cap: %d", len(hs))
	}
	// Source filter and listing with no query.
	if hs := d.Recall("", RecallOpts{Source: "agent_inferred"}); len(hs) != 1 || hs[0].Source != "agent_inferred" {
		t.Fatalf("source: %+v", hs)
	}
	// Superseded only with history.
	o := rem(t, d, Memory{Kind: "person", Subject: "Mwila", Text: "Mwila is a nurse in Ndola", Source: "user_stated"})
	if o.Action != "superseded" {
		t.Fatalf("%+v", o)
	}
	for _, h := range d.Recall("Mwila nurse", RecallOpts{}) {
		if h.Status != "active" {
			t.Fatalf("superseded recalled: %+v", h)
		}
	}
	found := false
	for _, h := range d.Recall("Mwila nurse", RecallOpts{History: true}) {
		found = found || h.Status == "superseded"
	}
	if !found {
		t.Fatal("history missing")
	}
}

// The old loop's Save and pinned core read current lines only.
func TestSaveAndCoreSkipHistory(t *testing.T) {
	d := open(t)
	rem(t, d, Memory{Kind: "profile", Subject: "user", Text: "Lives in Lusaka, Kabulonga"})
	rem(t, d, Memory{Kind: "profile", Subject: "user", Text: "Lives in Lusaka, Woodlands"})
	for _, m := range d.Core(2000) {
		if strings.Contains(m.Text, "Kabulonga") {
			t.Fatal("core has a superseded line")
		}
	}
	r, _ := d.Save(Memory{Kind: "profile", Subject: "user", Text: "Lives in Lusaka, Kabulonga"})
	if r.ID == 1 {
		t.Fatal("Save updated a superseded line")
	}
}
