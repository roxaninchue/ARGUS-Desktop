package flashcards

import (
	"testing"
	"time"
)

func TestLearnAppManage(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	Now = func() time.Time { return now }
	defer func() { Now = time.Now }()

	c, err := AddOne("BIO101", "What makes ATP?", "Mitochondria")
	if err != nil || c.ID == "" || c.Deck != "BIO101" {
		t.Fatalf("add one: %+v %v", c, err)
	}
	if _, err := AddOne("BIO101", "What makes ATP?", "dup"); err == nil {
		t.Fatal("a duplicate front should be refused")
	}
	n, skipped, err := Import("BIO101", "Cell wall?\tPlants only\n- Osmosis :: water across a membrane\nno separator here\n")
	if err != nil || n != 2 || skipped != 1 {
		t.Fatalf("import: %d %d %v", n, skipped, err)
	}
	if got := len(Cards("BIO101")); got != 3 {
		t.Fatalf("cards: %d", got)
	}
	due := Due("BIO101", 10)
	if len(due[0].Next) != 4 || due[0].Next[2] != 1 || due[0].Next[3] != 2 {
		t.Fatalf("next intervals on a new card: %v", due[0].Next)
	}
	if c, _ = Update(c.ID, "Which organelle makes ATP?", "The mitochondria"); c.Front != "Which organelle makes ATP?" {
		t.Fatalf("update: %+v", c)
	}
	if c, _ = Star(c.ID, true); !c.Starred {
		t.Fatal("star")
	}
	if p := Practice("BIO101", 10, true); len(p) != 1 || p[0].ID != c.ID {
		t.Fatalf("starred practice: %+v", p)
	}
	Review(c.ID, 2)
	Review(due[1].ID, 0)
	st := GetStats()
	if st.Today != 2 || st.Streak != 1 || st.Retention != 50 || st.Total != 3 || len(st.Days) != 84 || len(st.Weak) != 1 {
		t.Fatalf("stats: %+v", st)
	}
	if st.Forecast[1] != 1 {
		t.Fatalf("forecast: %v", st.Forecast)
	}
	now = now.AddDate(0, 0, 1)
	if st = GetStats(); st.Streak != 1 || st.Today != 0 {
		t.Fatalf("streak holds through the next day before reviewing: %+v", st)
	}
	if c, _ = Reset(c.ID); c.Reps != 0 || c.Interval != 0 {
		t.Fatalf("reset: %+v", c)
	}
	if err := RenameDeck("BIO101", "Biology"); err != nil || len(Cards("Biology")) != 3 {
		t.Fatal("rename", err)
	}
	if err := DeleteDeck("Biology"); err != nil || len(Cards("")) != 0 {
		t.Fatal("delete deck", err)
	}
}
