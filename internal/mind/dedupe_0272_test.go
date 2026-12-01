package mind

import "testing"

// 0.27.2, from Mark's live test (1 Dec 2026): the copies and stale lines the store kept.
func TestSaveDedupe0272(t *testing.T) {
	d := open(t)
	UserNames = []string{"Roxan"}
	defer func() { UserNames = nil }()
	save := func(kind, subj, text string) Saved {
		r, err := d.Save(Memory{Kind: kind, Subject: subj, Text: text})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	save("preference", "answers", "User prefers answers in bullet points")
	if r := save("preference", "Python KeyError Fix", "User prefers short paragraphs, no bullet points"); r.Action != "updated" {
		t.Fatalf("a changed preference should replace the old one, got %s", r.Action)
	}
	save("preference", "Roxan — diet", "Roxan is vegetarian; keep all food suggestions and recipes vegetarian.")
	if r := save("profile", "User", "User is vegetarian; keep all food suggestions and recipes vegetarian"); r.Action == "added" {
		t.Fatal("the same line under another subject was added again")
	}
	if n := d.Count(); n != 2 {
		for _, m := range d.All() {
			t.Log(m.Kind, m.Subject, m.Text)
		}
		t.Fatalf("want 2 memories, have %d", n)
	}
	for _, m := range d.All() {
		if m.Kind == "preference" && m.Text[:4] == "User" && m.Subject != "answers" && m.Subject != "user" {
			t.Errorf("the user's own line should have subject user, got %q", m.Subject)
		}
	}
	// different facts that share a word stay apart
	save("person", "Thandi", "Thandi loves pottery and hates public surprises")
	save("person", "Thandi", "Thandi hates early mornings; no sunrise tours")
	save("fact", "Livingstone trip", "Livingstone trip budget is about 6,000 kwacha for 3 nights")
	save("fact", "Thandi gift", "Gift budget for Thandi is 800 kwacha")
	if n := d.Count(); n != 6 {
		t.Fatalf("distinct facts merged: %d", n)
	}
	// a correction names the line it replaces
	r := save("person", "Lina", "User's sister Lina lives in Ndola and is a nurse")
	r2, _ := d.Save(Memory{Kind: "person", Subject: "Lina", Text: "Lina moved to Kitwe last month; nurse", Replaces: r.ID})
	if r2.ID != r.ID || r2.Action != "updated" {
		t.Fatalf("replaces should rewrite #%d: %+v", r.ID, r2)
	}
}

func TestParseExtractOps(t *testing.T) {
	ms := ParseExtract(`[{"kind":"person","subject":"Lina","text":"Lives in Kitwe","replaces":"#7"},{"forget":12},{"forget":"#3"}]`)
	if len(ms) != 3 || ms[0].Replaces != 7 || ms[1].Forget != 12 || ms[2].Forget != 3 {
		t.Fatalf("%+v", ms)
	}
}

func TestIsUser(t *testing.T) {
	UserNames = []string{"Roxan"}
	defer func() { UserNames = nil }()
	for _, s := range []string{"User", "user's", "me", "Roxan", "Roxan — diet", "roxan: food"} {
		if !IsUser(s) {
			t.Errorf("%q is the user", s)
		}
	}
	for _, s := range []string{"Lina", "Roxanne's shop", "Thandi"} {
		if IsUser(s) {
			t.Errorf("%q is not the user", s)
		}
	}
}
