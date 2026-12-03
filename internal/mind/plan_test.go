package mind

import "testing"

// 0.38.0 candidate: Plan says what Save would do, writes nothing, and agrees with Save every time.
func TestPlanMatchesSave(t *testing.T) {
	d := open(t)
	cases := []Memory{
		{Kind: "profile", Subject: "user", Text: "Lives in Lusaka"},                   // added
		{Kind: "profile", Subject: "me", Text: "Lives in Lusaka"},                     // same (the user's one subject)
		{Kind: "profile", Subject: "user", Text: "Lives in Lusaka, Kabulonga"},        // updated
		{Kind: "person", Subject: "Mwila", Text: "Mwila is a nurse in Ndola"},         // added
		{Kind: "fact", Subject: "user", Text: "Drives a blue Corolla"},                // added
		{Kind: "fact", Subject: "user", Text: "Drives a red Corolla", Replaces: 0},    // updated (near-duplicate)
		{Kind: "person", Subject: "Mwila", Text: "Mwila moved to Kitwe", Replaces: 2}, // updated by id
		{Kind: "fact", Subject: "x", Text: "   "},                                     // empty
	}
	want := []string{"added", "same", "updated", "added", "added", "updated", "updated", ""}
	for i, m := range cases {
		before := d.Count()
		p := d.Plan(m)
		if p.Action != want[i] {
			t.Fatalf("%d: plan %q, want %q", i, p.Action, want[i])
		}
		if d.Count() != before {
			t.Fatalf("%d: Plan wrote", i)
		}
		r, err := d.Save(m)
		if p.Action == "" {
			if err == nil {
				t.Fatalf("%d: an empty line saved", i)
			}
			continue
		}
		if err != nil || r.Action != p.Action || r.ID != p.ID && p.Action != "added" || r.Old != p.Old {
			t.Fatalf("%d: plan %+v, save %+v (%v)", i, p, r, err)
		}
	}
	if d.Count() != 3 {
		t.Fatalf("lines: %+v", d.All())
	}
}

// 0.38.0 candidate: RelevantQuery keeps a question's meaning words; SearchRelevant doesn't match on filler.
func TestRelevantQuery(t *testing.T) {
	if q := RelevantQuery("Where do I live?"); q != `"live"` {
		t.Fatalf("%s", q)
	}
	if q := RelevantQuery("the a"); q != FTSQuery("the a") {
		t.Fatalf("all filler: %s", q)
	}
	d := open(t)
	_, _ = d.Save(Memory{Kind: "profile", Subject: "user", Text: "Lives in Lusaka"})
	_, _ = d.Save(Memory{Kind: "fact", Subject: "work", Text: "Where the team meets does vary"})
	if hits := d.SearchRelevant("where does the user live", "", 10); len(hits) != 1 || hits[0].Text != "Lives in Lusaka" {
		t.Fatalf("%+v", hits)
	}
}
