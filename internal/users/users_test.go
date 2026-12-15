package users

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUsersList(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ARGUS_USERS_FILE", filepath.Join(dir, "users.json"))
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	home := filepath.Join(dir, ".argus")
	id, err := Seen(home)
	if err != nil || id != "main" {
		t.Fatalf("first user: %q %v", id, err)
	}
	if again, _ := Seen(home); again != "main" {
		t.Fatalf("same home must stay one user, got %q", again)
	}
	if err := SetProfile(home, Profile{Name: "Kofi", Email: "f@x.io", SignedIn: true}); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(home, "desktop"), 0o700)
	os.WriteFile(filepath.Join(home, "keys.json"), []byte(`{"groq":"k"}`), 0o600)
	os.WriteFile(filepath.Join(home, "desktop", "account.json"), []byte(`{"id":"1"}`), 0o600)
	in, err := Add(KindInstance, "main")
	if err != nil || in.Of != "main" || in.Num != 2 || in.KeyNS != "" || in.Name != "Kofi" || !in.SignedIn {
		t.Fatalf("instance: %+v %v", in, err)
	}
	if b, _ := os.ReadFile(filepath.Join(in.Home, "keys.json")); string(b) != `{"groq":"k"}` {
		t.Fatal("an instance keeps the model keys")
	}
	if _, err := os.Stat(filepath.Join(in.Home, "desktop", "account.json")); err != nil {
		t.Fatal("an instance starts signed in")
	}
	in3, _ := Add(KindInstance, in.ID)
	if in3.Of != "main" || in3.Num != 3 {
		t.Fatalf("instance of an instance: %+v", in3)
	}
	u, err := Add(KindAccount, "")
	if err != nil || u.Home == home || u.Name != "New user" || u.KeyNS != u.ID || u.SignedIn {
		t.Fatalf("add: %+v %v", u, err)
	}
	l := Load()
	if _, err := os.Stat(filepath.Join(u.Home, "keys.json")); err == nil {
		t.Fatal("a separate account must not get the first user's keys")
	}
	if len(l.Users) != 4 || l.Last != "main" {
		t.Fatalf("list: %+v", l)
	}
	if s := Sorted(l); s[0].ID != "main" || s[3].ID != u.ID {
		t.Fatalf("order: %+v", s)
	}
	if got, ok := ByHome(home); !ok || got.Name != "Kofi" || !got.SignedIn {
		t.Fatalf("by home: %+v", got)
	}
}

func TestPIN(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ARGUS_USERS_FILE", filepath.Join(dir, "users.json"))
	Seen(filepath.Join(dir, "h"))
	if err := SetPIN("main", "12a4"); err == nil {
		t.Fatal("letters must be refused")
	}
	if err := SetPIN("main", "4821"); err != nil {
		t.Fatal(err)
	}
	u, _ := Get("main")
	if !u.HasPIN() || !CheckPIN(u, "4821") || CheckPIN(u, "4822") {
		t.Fatal("pin check")
	}
	if u.PINHash == "4821" {
		t.Fatal("pin stored in the clear")
	}
	SetPIN("main", "")
	u, _ = Get("main")
	if u.HasPIN() || !CheckPIN(u, "") {
		t.Fatal("pin removed")
	}
}
