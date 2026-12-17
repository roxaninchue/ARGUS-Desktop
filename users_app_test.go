package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/users"
)

func TestNickname(t *testing.T) {
	if n := userNickname(nil, "Orrin Quorrel", "x@y.z"); n != "Orrin" {
		t.Fatalf("first name: %q", n)
	}
	if n := userNickname(nil, "", "kofi@y.z"); n != "kofi" {
		t.Fatalf("email: %q", n)
	}
	for in, want := range map[string]string{"Goes by Kofi.": "Kofi", "Prefers to be called \"Blaze\"": "Blaze", "Nickname: Lena": "Lena"} {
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
	users.SetProfile(home, users.Profile{Name: "Kofi", SignedIn: true})
	v := a.usersView()
	if !v.Show || v.Users[0].Name != "Kofi" || !v.Users[0].Current {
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
	relaunchAs = func(id string, _ bool) error { started = id; return nil }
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

// 2026-12-11: a new account's first sign-in to an account another user has opens that user; the picker
// can remove a user that was never set up.
func TestUsersOneUserPerAccount(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ARGUS_USERS_FILE", filepath.Join(dir, "users.json"))
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	home := filepath.Join(dir, ".argus")
	users.Seen(home)
	users.SetProfile(home, users.Profile{Name: "Lena", Email: "lena@example.org", SignedIn: true})
	var to []string
	r0, q0 := relaunchAs, quitForSwitch
	relaunchAs = func(id string, _ bool) error { to = append(to, id); return nil }
	quitForSwitch = func(*App) {}
	t.Cleanup(func() { relaunchAs, quitForSwitch = r0, q0 })
	acct, _ := users.Add(users.KindAccount, "")
	t.Setenv("ARGUS_HOME", acct.Home)
	a := NewApp()
	close(a.ready)
	userPick.id, userPick.chosen = "", false
	a.startUsers()
	v := a.usersView()
	var mine UserCard
	for _, c := range v.Users {
		if c.Current {
			mine = c
		}
	}
	if !mine.Removable || mine.SignedIn {
		t.Fatalf("new account: %+v", mine)
	}
	// Signing in to Lena's account again opens Lena instead.
	a.openExistingUser(acct.ID, mustUser(t, "main"))
	if len(to) != 1 || to[0] != "main" {
		t.Fatalf("switched to %v", to)
	}
	if _, ok := users.Get(acct.ID); ok {
		t.Fatal("the copy is still a user")
	}
	if n := a.UsersState().Notice; n == "" {
		t.Fatal("no notice for the switch")
	}
	if e := a.UsersRemove("main", ""); e == "" {
		t.Fatal("removed the first user")
	}
}

func mustUser(t *testing.T, id string) users.User {
	u, ok := users.Get(id)
	if !ok {
		t.Fatal("no user " + id)
	}
	return u
}

// 15 Dec 2026: every account but the computer's first can be removed from the picker, and another user's account
// with a PIN goes only with that PIN.
func TestUsersRemoveAnySetUpAccountWithItsPIN(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ARGUS_USERS_FILE", filepath.Join(dir, "users.json"))
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	home := filepath.Join(dir, ".argus")
	users.Seen(home)
	users.SetProfile(home, users.Profile{Name: "Lena", Email: "lena@example.org", SignedIn: true})
	sam, _ := users.Add(users.KindAccount, "")
	users.SetProfile(sam.Home, users.Profile{Name: "Sam", Email: "sam@example.org", SignedIn: true})
	if err := users.SetPIN(sam.ID, "4821"); err != nil {
		t.Fatal(err)
	}
	ada, _ := users.Add(users.KindAccount, "")
	users.SetProfile(ada.Home, users.Profile{Name: "Ada", Email: "ada@example.org", SignedIn: true})
	t.Setenv("ARGUS_HOME", home)
	a := NewApp()
	close(a.ready)
	userPick.id, userPick.chosen = "main", false
	t.Cleanup(func() { userPick.id = "" })
	for _, c := range a.usersView().Users {
		if c.ID != "main" && !c.Removable {
			t.Errorf("%s (set up, not a copy) should offer Remove", c.Name)
		}
		if c.ID == "main" && c.Removable {
			t.Error("the first user offers Remove")
		}
	}
	if e := a.UsersRemove(sam.ID, ""); e != "pin" {
		t.Fatalf("an account with a PIN asks for it first, got %q", e)
	}
	if e := a.UsersRemove(sam.ID, "0000"); e == "" || e == "pin" {
		t.Fatalf("a wrong PIN removes nothing, got %q", e)
	}
	if _, ok := users.Get(sam.ID); !ok {
		t.Fatal("removed with a wrong PIN")
	}
	if e := a.UsersRemove(sam.ID, "4821"); e != "" {
		t.Fatalf("the right PIN: %q", e)
	}
	if _, ok := users.Get(sam.ID); ok {
		t.Fatal("still listed after the right PIN")
	}
	if e := a.UsersRemove(ada.ID, ""); e != "" {
		t.Fatalf("an account with no PIN: %q", e)
	}
	if e := a.UsersRemove("main", ""); e == "" {
		t.Fatal("removed the first user")
	}
}

// 17 Dec 2026: removing the instance this Argus runs as closed the app and reopened another user's desktop, frozen,
// instead of the picker. The relaunch now asks for the picker (--pick) and waits for this Argus to exit (--after), and
// a launch that lands on an Argus that is quitting doesn't pull its window back up.
func TestRemovingYourselfOpensThePicker(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ARGUS_USERS_FILE", filepath.Join(dir, "users.json"))
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	home := filepath.Join(dir, ".argus")
	users.Seen(home)
	users.SetProfile(home, users.Profile{Name: "Lena", Email: "lena@example.org", SignedIn: true})
	inst, err := users.Add(users.KindInstance, "main")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARGUS_HOME", inst.Home)
	type launch struct {
		id   string
		pick bool
	}
	var got []launch
	r0, q0 := relaunchAs, quitForSwitch
	relaunchAs = func(id string, pick bool) error { got = append(got, launch{id, pick}); return nil }
	quitForSwitch = func(*App) {}
	t.Cleanup(func() { relaunchAs, quitForSwitch = r0, q0; userPick.id, userPick.chosen = "", false })
	a := NewApp()
	close(a.ready)
	userPick.id, userPick.chosen = inst.ID, true
	if e := a.UsersRemove(inst.ID, ""); e != "" {
		t.Fatal(e)
	}
	if len(got) != 1 || got[0].id != "main" || !got[0].pick {
		t.Fatalf("removing yourself should relaunch on the picker, got %+v", got)
	}
	// The relaunched Argus: --user with --pick opens that home with the picker up.
	f := parseFlags([]string{"--relaunch", "--user=main", "--after=4242", "--pick"})
	if !f.pick || f.after != 4242 || f.user != "main" {
		t.Fatalf("flags: %+v", f)
	}
	userPick.id, userPick.chosen = "main", false
	chooseHome(f)
	if userPick.chosen {
		t.Fatal("--pick should leave the picker up")
	}
	if !samePathT(os.Getenv("ARGUS_HOME"), home) {
		t.Fatalf("opened %q, want the next user's home", os.Getenv("ARGUS_HOME"))
	}
	if v := a.usersView(); !v.Show {
		t.Fatalf("picker not shown: %+v", v)
	}
	// A plain switch still goes straight in.
	chooseHome(parseFlags([]string{"--relaunch", "--user=main"}))
	if !userPick.chosen {
		t.Fatal("a switch without --pick goes past the picker")
	}
}

func samePathT(a, b string) bool { return filepath.Clean(a) == filepath.Clean(b) }

func TestRelaunchWaitsForTheOldProcess(t *testing.T) {
	alive := 3
	p0 := pidAlive
	pidAlive = func(int) bool { alive--; return alive > 0 }
	t.Cleanup(func() { pidAlive = p0 })
	begin := time.Now()
	waitForExit(99, time.Hour, 5*time.Second)
	if alive > 0 || time.Since(begin) > 2*time.Second {
		t.Fatalf("waited %v, alive %d", time.Since(begin), alive)
	}
	pidAlive = func(int) bool { return true }
	begin = time.Now()
	waitForExit(99, time.Hour, 300*time.Millisecond)
	if d := time.Since(begin); d < 300*time.Millisecond || d > 2*time.Second {
		t.Fatalf("limit not kept: %v", d)
	}
	if !processAlive(os.Getpid()) {
		t.Fatal("this process reads as gone")
	}
}

func TestASecondLaunchLeavesAQuittingArgusAlone(t *testing.T) {
	a := NewApp()
	close(a.ready)
	a.sh.mu.Lock()
	a.quitting = true
	a.sh.mu.Unlock()
	a.secondInstance([]string{"--relaunch", "--user=main"}) // must return without touching the (absent) window
	if !a.isQuitting() {
		t.Fatal("quitting flag lost")
	}
}
