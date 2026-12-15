package users

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func manyEnv(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ARGUS_USERS_FILE", filepath.Join(dir, "users.json"))
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
}

// Survey must say what DuplicateOf and Removable say, user by user, without reading the list again.
func TestSurveyAgrees(t *testing.T) {
	manyEnv(t)
	l := List{Users: []User{
		{ID: "main", Name: "Roxan", Email: "r@x.io", SignedIn: true, Home: DefaultHome(), Created: 1},
		{ID: "i2", Kind: KindInstance, Of: "main", Num: 2, Email: "r@x.io", SignedIn: true, Created: 2, Home: AddedHome("i2")},
		{ID: "dup", Kind: KindAccount, Email: " R@X.io", SignedIn: true, Created: 3, Home: AddedHome("dup")},
		{ID: "dup2", Kind: KindAccount, Email: "r@x.io", SignedIn: true, Created: 3, Home: AddedHome("dup2")},
		{ID: "new", Kind: KindAccount, Created: 4, Home: AddedHome("new")},
		{ID: "ana", Kind: KindAccount, Email: "a@x.io", SignedIn: true, Created: 5, Home: AddedHome("ana")},
		{ID: "ana0", Kind: KindAccount, Email: "a@x.io", SignedIn: false, Created: 0, Home: AddedHome("ana0")},
	}}
	if err := save(l); err != nil {
		t.Fatal(err)
	}
	f := Survey(l)
	for _, u := range l.Users {
		o, dup := DuplicateOf(u.ID, u.Email)
		if fo, fdup := f.Dup[u.ID]; fdup != dup || fo.ID != o.ID {
			t.Errorf("%s: Survey dup %v %q, DuplicateOf %v %q", u.ID, fdup, fo.ID, dup, o.ID)
		}
		if _, rm := Removable(u.ID); f.Removable[u.ID] != rm {
			t.Errorf("%s: Survey removable %v, Removable %v", u.ID, f.Removable[u.ID], rm)
		}
	}
	if f.Copies["main"] != 1 {
		t.Errorf("copies %d", f.Copies["main"])
	}
}

// Finn, 2026-12-15: "consider how it would look if I made millions of instances of one account". A million
// instances: the picker's list stays small, the counts are right, any one of them can be found by number or
// label, and it all takes well under a few seconds.
func TestAMillionInstances(t *testing.T) {
	if testing.Short() {
		t.Skip("big")
	}
	manyEnv(t)
	const n = 1000000
	l := List{Users: make([]User, 0, n+2)}
	l.Users = append(l.Users, User{ID: "main", Name: "Roxan", Email: "r@x.io", SignedIn: true, Created: 1})
	for i := n + 1; i >= 2; i-- { // made in any order
		u := User{ID: fmt.Sprintf("i%d", i), Name: "Roxan", Email: "r@x.io", SignedIn: true, Kind: KindInstance, Of: "main", Num: i, Created: int64(i)}
		if i == 777777 {
			u.Label = "Taxes 2026"
		}
		l.Users = append(l.Users, u)
	}
	l.Users = append(l.Users, User{ID: "ana", Name: "Ana", Kind: KindAccount, Email: "a@x.io", SignedIn: true, Created: 2})
	start := time.Now()
	f := Survey(l)
	t.Logf("survey %v", time.Since(start))
	sorted := Sorted(l)
	t.Logf("+sort %v", time.Since(start))
	shown := Trim(sorted, "i500000")
	if d := time.Since(start); d > 4*time.Second {
		t.Fatalf("survey+sort+trim took %v", d)
	}
	if f.Copies["main"] != n {
		t.Fatalf("copies %d", f.Copies["main"])
	}
	if len(shown) != 2+Window+1 {
		t.Fatalf("picker gets %d users, want %d", len(shown), 2+Window+1)
	}
	if shown[0].ID != "main" || shown[1].Num != 2 || shown[Window].Num != Window+1 || shown[len(shown)-1].ID != "ana" {
		t.Fatalf("order: %s %d … %s", shown[0].ID, shown[1].Num, shown[len(shown)-1].ID)
	}
	found := false
	for _, u := range shown {
		found = found || u.ID == "i500000"
	}
	if !found {
		t.Fatal("this Argus's own user is always kept")
	}
	t.Logf("+trim %v", time.Since(start))
	page, total := Find(l, "main", "", 999990, 50)
	if total != n || len(page) != 10 || page[9].Num != n+1 {
		t.Fatalf("last page: total %d, %d users, ends at %d", total, len(page), page[len(page)-1].Num)
	}
	page, total = Find(l, "main", "#77777", 0, 5)
	if total != 11 || page[0].Num != 77777 || page[1].Num != 777770 { // 77777, then 777770…777779
		t.Fatalf("by number: %d, first %d %d", total, page[0].Num, page[1].Num)
	}
	page, total = Find(l, "main", "taxes", 0, 5)
	if total != 1 || page[0].Num != 777777 {
		t.Fatalf("by label: %d", total)
	}
	if _, total = Find(l, "main", "1,000,001", 0, 5); total != 1 {
		t.Fatalf("with a comma: %d", total)
	}
}

// The list is read and sorted once per change, and paging through a search is a slice of it.
func TestSnapshotReadsOnce(t *testing.T) {
	manyEnv(t)
	l := List{Users: []User{{ID: "main", Name: "Roxan", Created: 1}}}
	for i := 2; i <= 3000; i++ {
		l.Users = append(l.Users, User{ID: fmt.Sprintf("i%d", i), Kind: KindInstance, Of: "main", Num: i, Created: int64(i)})
	}
	if err := save(l); err != nil {
		t.Fatal(err)
	}
	a := Snap()
	if b := Snap(); a != b {
		t.Fatal("an unchanged list is read again")
	}
	p1, n := a.Find("main", "", 0, 100)
	p2, _ := a.Find("main", "", 100, 100)
	if n != 2999 || len(p1) != 100 || p2[0].Num != 102 || len(a.finds) != 1 {
		t.Fatalf("pages: %d %d %d, %d searches kept", n, len(p1), p2[0].Num, len(a.finds))
	}
	if err := SetLabel("i2", "Work"); err != nil {
		t.Fatal(err)
	}
	c := Snap()
	if c == a {
		t.Fatal("a changed list isn't read again")
	}
	if p, _ := c.Find("main", "work", 0, 5); len(p) != 1 || p[0].ID != "i2" {
		t.Fatalf("label search after the change: %v", p)
	}
}

// Asking for the notice when there is none writes nothing (each write makes the next ask read the list again).
func TestTakeNoticeWritesOnlyWhenThereIsOne(t *testing.T) {
	manyEnv(t)
	if err := save(List{Users: []User{{ID: "main"}}, Notice: "Removed"}); err != nil {
		t.Fatal(err)
	}
	if TakeNotice() != "Removed" {
		t.Fatal("the notice")
	}
	before := saves.Load()
	for i := 0; i < 5; i++ {
		if TakeNotice() != "" {
			t.Fatal("taken twice")
		}
	}
	if saves.Load() != before {
		t.Fatalf("%d writes for no notice", saves.Load()-before)
	}
}
