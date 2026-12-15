package users

import (
	"path/filepath"
	"testing"
)

// Finn, 2026-12-15: two users both called Roxan were hard to tell apart, and an instance sat wherever it was
// made. Instances now follow their original in the picker's order, and any user can carry a label.
func TestLabelsAndGroupedOrder(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ARGUS_USERS_FILE", filepath.Join(dir, "users.json"))
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	l := List{Users: []User{
		{ID: "main", Name: "Roxan", Created: 1},
		{ID: "b", Name: "Ana", Kind: KindAccount, Created: 2},
		{ID: "i3", Name: "Roxan", Kind: KindInstance, Of: "main", Num: 3, Created: 5},
		{ID: "bi", Name: "Ana", Kind: KindInstance, Of: "b", Num: 2, Created: 4},
		{ID: "i2", Name: "Roxan", Kind: KindInstance, Of: "main", Num: 2, Created: 3},
		{ID: "lost", Name: "Old", Kind: KindInstance, Of: "gone", Num: 2, Created: 0},
	}}
	got := ""
	for _, u := range Sorted(l) {
		got += u.ID + " "
	}
	if want := "lost main i2 i3 b bi "; got != want {
		t.Fatalf("order %q, want %q", got, want)
	}
	if err := save(l); err != nil {
		t.Fatal(err)
	}
	if err := SetLabel("i2", "  Work   laptop "); err != nil {
		t.Fatal(err)
	}
	if u, _ := Get("i2"); u.Label != "Work laptop" {
		t.Fatalf("label %q", u.Label)
	}
	if err := SetLabel("i2", "abcdefghijklmnopqrstuvwxyz0123"); err != nil {
		t.Fatal(err)
	}
	if u, _ := Get("i2"); len([]rune(u.Label)) != MaxLabel {
		t.Fatalf("long label kept whole: %q", u.Label)
	}
	if err := SetLabel("i2", ""); err != nil {
		t.Fatal(err)
	}
	if u, _ := Get("i2"); u.Label != "" {
		t.Fatal("an empty label goes back to the default")
	}
	if SetLabel("nobody", "x") == nil {
		t.Fatal("labelling a missing user must fail")
	}
}
