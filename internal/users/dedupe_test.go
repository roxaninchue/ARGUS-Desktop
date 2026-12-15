package users

import (
	"os"
	"path/filepath"
	"testing"
)

// 2026-12-11: the same account signed in as two separate users split its chats and memory.
func TestOneUserPerAccount(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ARGUS_USERS_FILE", filepath.Join(dir, "users.json"))
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	home := filepath.Join(dir, ".argus")
	os.MkdirAll(home, 0o700)
	Seen(home)
	SetProfile(home, Profile{Name: "Lena", Email: "lena@example.org", SignedIn: true})
	if _, ok := Removable("main"); ok {
		t.Fatal("the first user can never be removed")
	}
	in, _ := Add(KindInstance, "main")
	if _, dup := DuplicateOf(in.ID, "lena@example.org"); dup {
		t.Fatal("an instance shares its account on purpose")
	}
	acct, _ := Add(KindAccount, "")
	if _, ok := Removable(acct.ID); !ok {
		t.Fatal("a new account that isn't set up can be removed")
	}
	SetProfile(acct.Home, Profile{Name: "Lena", Email: "Lena@example.org", SignedIn: true})
	o, dup := DuplicateOf(acct.ID, "lena@example.org")
	if !dup || o.ID != "main" {
		t.Fatalf("duplicate not found: %+v", o)
	}
	if _, dup := DuplicateOf("main", "lena@example.org"); !dup {
		t.Fatal("the original sees the copy too (the copy is the one removed)")
	}
	other, _ := Add(KindAccount, "")
	SetProfile(other.Home, Profile{Name: "Sam", Email: "sam@x.io", SignedIn: true})
	if _, ok := Removable(other.ID); !ok {
		t.Fatal("a different, set-up account can be removed from the picker too (15 Dec 2026)")
	}
	os.WriteFile(filepath.Join(acct.Home, "chat.db"), []byte("x"), 0o600)
	last, err := Remove(acct.ID, "opened Lena")
	if err != nil || last == acct.ID || last == "" {
		t.Fatalf("remove: %q %v", last, err)
	}
	if _, ok := Get(acct.ID); ok {
		t.Fatal("still listed")
	}
	if TakeNotice() != "opened Lena" || TakeNotice() != "" {
		t.Fatal("notice shows once")
	}
	Prune(acct.Home) // the removed user's own Argus still runs there: kept for now
	if _, err := os.Stat(acct.Home); err != nil {
		t.Fatal("deleted the home an Argus runs in")
	}
	Prune(home)
	if _, err := os.Stat(acct.Home); !os.IsNotExist(err) {
		t.Fatal("removed user's home not deleted")
	}
	for _, h := range []string{home, in.Home, other.Home} {
		if _, err := os.Stat(h); err != nil {
			t.Fatalf("Prune touched %s", h)
		}
	}
	// A bogus Removed entry outside the users' folder is never deleted.
	outside := filepath.Join(dir, "keep")
	os.MkdirAll(outside, 0o700)
	update(func(l *List) error { l.Removed = []string{outside, home}; return nil })
	Prune("")
	if _, err := os.Stat(outside); err != nil {
		t.Fatal("deleted outside the users' folder")
	}
	if _, err := os.Stat(home); err != nil {
		t.Fatal("deleted the first user's home")
	}
}
