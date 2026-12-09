package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/users"
)

func TestNickname(t *testing.T) {
	if n := userNickname(nil, "Lackson Kapapa", "x@y.z"); n != "Lackson" {
		t.Fatalf("first name: %q", n)
	}
	if n := userNickname(nil, "", "finn@y.z"); n != "finn" {
		t.Fatalf("email: %q", n)
	}
	for in, want := range map[string]string{"Goes by Finn.": "Finn", "Prefers to be called \"Blaze\"": "Blaze", "Nickname: Roxan": "Roxan"} {
		if g := nickRe.FindStringSubmatch(in); g == nil || g[1] != want && g[1] != want+"." {
			t.Fatalf("%q: %v", in, g)
		}
	}
}

func TestFlagsUser(t *testing.T) {
	if f := parseFlags([]string{"--relaunch", "--user=u12"}); f.user != "u12" || !f.relaunch {
		t.Fatalf("%+v", f)
	}
	if secondShows([]string{"--user=u1"}) != "main" {
		t.Fatal("a launch for a user brings the window forward")
	}
}

func TestUsersPicker(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ARGUS_USERS_FILE", filepath.Join(dir, "users.json"))
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	home := filepath.Join(dir, ".argus")
	t.Setenv("ARGUS_HOME", home)
	a := NewApp()
	close(a.ready)
	userPick.id, userPick.chosen = "", false
	a.startUsers()
	if v := a.usersView(); v.Show || len(v.Users) != 1 {
		t.Fatalf("first boot, not signed in: the sign-in screen, not the picker: %+v", v)
	}
	users.SetProfile(home, users.Profile{Name: "Finn", SignedIn: true})
	v := a.usersView()
	if !v.Show || v.Users[0].Name != "Finn" || !v.Users[0].Current {
		t.Fatalf("signed in: the picker: %+v", v)
	}
	users.SetPIN(v.Current, "2468")
	if e := a.UsersEnter(v.Current, "1111"); e == "" {
		t.Fatal("wrong PIN let in")
	}
	if e := a.UsersEnter(v.Current, "2468"); e != "" {
		t.Fatal(e)
	}
	if a.usersView().Show {
		t.Fatal("picker stays down after entering")
	}
	var started string
	relaunchAs = func(id string) error { started = id; return nil }
	quitForSwitch = func(*App) {}
	if e := a.UsersAdd("account", ""); e != "" || started == "" || started == v.Current {
		t.Fatalf("add: %q %q", e, started)
	}
	acct := started
	if e := a.UsersAdd("instance", ""); e != "" || started == acct {
		t.Fatalf("instance: %q", e)
	}
	if in, _ := users.Get(started); in.Of != v.Current || in.Num != 2 || in.KeyNS != "" {
		t.Fatalf("instance of this user: %+v", in)
	}
	if ac, _ := users.Get(acct); ac.KeyNS == "" {
		t.Fatal("a separate account gets its own keychain")
	}
	t.Setenv("ARGUS_KEYCHAIN_NS", "")
	chooseHome(startFlags{user: acct})
	if os.Getenv("ARGUS_KEYCHAIN_NS") != acct || os.Getenv("ARGUS_HOME") == home {
		t.Fatal("--user opens that user's home and keychain")
	}
	userPick.chosen = false
	if sv := a.UsersSwitch(); !sv.Show || len(sv.Users) != 3 {
		t.Fatalf("switch: %+v", sv)
	}
	if e := a.UsersEnter(acct, ""); e != "" {
		t.Fatal(e)
	}
}
