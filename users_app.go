package main

// The user picker (2026-12-09): ARGUS as an operating system. Every launch after a user's first
// sign-in opens on a picker: the user's badge in a circle in the middle of the screen, the name their
// Argus knows them by under it, and arrows either side to switch users (a plus either side when they
// are the only one, to add another). The first sign-in (Google, GitHub, email, a code) stays exactly
// as it was: a user with no account yet still sees the sign-in screen, and the Windows Hello / Touch ID
// lock still follows the picker when it is on. internal/users keeps the list and each user's home.
//
// Switching to another user starts Argus again in that user's home (--user=<id>), because every part
// of the app reads its folder from ARGUS_HOME once. A launch with --user goes straight in: the picker
// was just used.

import (
	"os"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/keystore"
	"github.com/lacksonkapapahue/argus-desktop/internal/mind"
	"github.com/lacksonkapapahue/argus-desktop/internal/users"
)

var userPick struct {
	mu     sync.Mutex
	id     string // this Argus's user
	chosen bool   // the picker is done for this run (or skipped by --user)
}

// chooseHome runs in main before anything reads config.Dir(): it points ARGUS_HOME at the user this
// launch is for. --user=<id> picks them; otherwise a plain launch opens as whoever used Argus last
// (the picker can switch). An ARGUS_HOME the user set themselves (a portable install, tests) wins.
func chooseHome(f startFlags) {
	if f.user != "" {
		if u, ok := users.Get(f.user); ok && u.Home != "" {
			_ = os.MkdirAll(u.Home, 0o700)
			os.Setenv(brandHomeEnv(), u.Home)
			os.Setenv(keystore.NSEnv, u.KeyNS) // a separate account's keys and session are its own
			userPick.chosen = !f.pick          // --pick: the user this Argus ran as was removed, so the picker comes up
			return
		}
	}
	if os.Getenv(brandHomeEnv()) != "" {
		return
	}
	l := users.Load()
	if l.Last == "" {
		return
	}
	if u, ok := users.Get(l.Last); ok && u.Home != "" {
		if _, err := os.Stat(u.Home); err == nil {
			os.Setenv(brandHomeEnv(), u.Home)
			os.Setenv(keystore.NSEnv, u.KeyNS)
		}
	}
}

func brandHomeEnv() string { return brand.UPPER + "_HOME" } // what config.Dir() reads

// startUsers records this Argus's user in the list (startup).
func (a *App) startUsers() {
	id, err := users.Seen(config.Dir())
	if err != nil {
		return
	}
	userPick.mu.Lock()
	userPick.id = id
	userPick.mu.Unlock()
	users.Prune(config.Dir()) // the folders of users removed from the picker
	a.syncUserProfile()
}

// syncUserProfile keeps the picker's name and picture for this user current (startup and every
// account change).
func (a *App) syncUserProfile() {
	if a.cloud == nil {
		return
	}
	a.cloud.mu.Lock()
	u := a.cloud.user
	a.cloud.mu.Unlock()
	p := users.Profile{SignedIn: u != nil}
	if u != nil {
		p.Email, p.Avatar = u.Email, u.AvatarURL
		p.Name = userNickname(mindDB(), u.Name, u.Email)
	}
	before, _ := users.ByHome(config.Dir())
	_ = users.SetProfile(config.Dir(), p)
	// One user per account: a separate user's first sign-in to an account another user already has opens that
	// user instead, so the account's chats, history and memory stay in one place.
	if u != nil && before.ID != "" && !before.SignedIn {
		if orig, dup := users.DuplicateOf(before.ID, u.Email); dup {
			a.openExistingUser(before.ID, orig)
		}
	}
}

// openExistingUser removes the just-signed-in duplicate user id and starts Argus as orig.
func (a *App) openExistingUser(id string, orig users.User) {
	name := firstNonEmpty(orig.Name, firstNonEmpty(strings.SplitN(orig.Email, "@", 2)[0], "That account"))
	notice := name + " (" + orig.Email + ") is already on this computer, so " + brand.NAME + " opened it instead of making a second copy with its own chats and memory."
	if _, err := users.Remove(id, notice); err != nil {
		return
	}
	_ = a.switchTo(orig.ID)
}

// nickRe finds the name the user asked to be called in a memory line ("Goes by Kofi", "Prefers to be
// called Kofs", "Call me K.", "Nickname: Kofi").
var nickRe = regexp.MustCompile(`(?i)\b(?:goes by|prefers? to be called|wants? to be called|likes? to be called|call (?:me|him|her|them)|nickname(?: is|:)?)\s+["“']?([\p{L}][\p{L}'’.-]{0,23})`)

// userNickname is what the picker calls the user: the name their Argus remembers them by (a memory
// about what to call them), else the account's first name, else the email's name part.
func userNickname(d *mind.DB, accountName, email string) string {
	if d != nil {
		for _, m := range d.All() {
			if !mind.IsUser(m.Subject) && !strings.Contains(strings.ToLower(m.Subject), "name") {
				continue
			}
			if g := nickRe.FindStringSubmatch(m.Text); g != nil {
				if n := strings.TrimRight(g[1], ".’'"); n != "" && !nickStop[strings.ToLower(n)] {
					return n
				}
			}
		}
	}
	if f := strings.Fields(accountName); len(f) > 0 {
		return f[0]
	}
	if i := strings.Index(email, "@"); i > 0 {
		return email[:i]
	}
	return ""
}

var nickStop = map[string]bool{"the": true, "a": true, "by": true, "their": true, "his": true, "her": true, "my": true}

// ---------------- bound to the frontend ----------------

// UserCard is one user on the picker.
type UserCard struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Avatar   string `json:"avatar"`
	HasPIN   bool   `json:"has_pin"`
	SignedIn bool   `json:"signed_in"`
	Current  bool   `json:"current"` // the user this Argus is running as
	Kind     string `json:"kind"`    // "", account, instance
	Num      int    `json:"num"`     // an instance's number (2, 3…)
	Label    string `json:"label"`   // what tells this user apart (users.User.Label); "" for the default
	Of       string `json:"of"`      // the user id an instance copies, "" for anyone else
	Copies   int    `json:"copies"`  // how many instances this user has (an original with copies says so)
	// Removable: the picker offers Remove (a separate user that never finished signing in, or a duplicate of
	// another user's account); Dup names the user it duplicates.
	Removable bool   `json:"removable"`
	Dup       string `json:"dup,omitempty"`
}

// UsersView is the picker.
type UsersView struct {
	Show    bool       `json:"show"`    // put the picker up now
	Current string     `json:"current"` // this Argus's user
	Users   []UserCard `json:"users"`
	Notice  string     `json:"notice,omitempty"` // shown once (users.List.Notice)
}

func (a *App) usersView() UsersView {
	userPick.mu.Lock()
	id, chosen := userPick.id, userPick.chosen
	userPick.mu.Unlock()
	v := UsersView{Current: id}
	signedIn := false
	sn := users.Snap() // read, surveyed and sorted once per change to the list, not once per ask
	facts := sn.Facts()
	for _, u := range users.Trim(sn.Sorted(), id) {
		c := a.userCard(u, id, facts)
		if c.Current {
			signedIn = u.SignedIn
		}
		v.Users = append(v.Users, c)
	}
	// The picker opens once this user has finished their first sign-in (before that the sign-in
	// screen is their first boot), or when there are other users to pick instead.
	v.Show = !chosen && id != "" && (signedIn || len(v.Users) > 1)
	return v
}

// userCard is how the picker shows user u.
func (a *App) userCard(u users.User, current string, facts users.Facts) UserCard {
	c := UserCard{ID: u.ID, Name: u.Name, Email: u.Email, Avatar: u.Avatar, HasPIN: u.HasPIN(), SignedIn: u.SignedIn, Current: u.ID == current, Kind: u.Kind, Num: u.Num, Label: u.Label, Copies: facts.Copies[u.ID]}
	if u.Kind == users.KindInstance {
		c.Of = u.Of
	}
	if c.Name == "" {
		c.Name = firstNonEmpty(strings.SplitN(u.Email, "@", 2)[0], "User")
	}
	c.Removable = facts.Removable[u.ID]
	if u.SignedIn {
		if o, dup := facts.Dup[u.ID]; dup {
			c.Dup = firstNonEmpty(o.Name, o.Email)
		}
	}
	return c
}

// UsersPage is one page of a user's instances (UsersFind).
type UsersPage struct {
	Total int        `json:"total"`
	Users []UserCard `json:"users"`
}

// UsersFind pages through user of's instances for the picker's "all instances" sheet and for arrowing past
// the first users.Window of them: query is a number ("1204", "#12") or part of a label; blank lists them all.
func (a *App) UsersFind(of, query string, offset, limit int) UsersPage {
	a.waitReady()
	userPick.mu.Lock()
	id := userPick.id
	userPick.mu.Unlock()
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	sn := users.Snap()
	facts := sn.Facts()
	page, total := sn.Find(of, query, offset, limit)
	out := UsersPage{Total: total, Users: make([]UserCard, 0, len(page))}
	for _, u := range page {
		out.Users = append(out.Users, a.userCard(u, id, facts))
	}
	return out
}

// UsersState is the picker's state (asked on load).
func (a *App) UsersState() UsersView {
	a.waitReady()
	v := a.usersView()
	v.Notice = users.TakeNotice()
	return v
}

// UsersRemove takes a user off this computer from the picker: any user but the computer's first (15 Dec 2026: it
// was only a new account never set up, or a copy of another). Another user's account with a PIN goes only with that
// PIN; without one it returns "pin" and the picker asks for it. Removing the user this Argus runs as opens the user
// it duplicates, else whoever used Argus last.
func (a *App) UsersRemove(id, pin string) string {
	a.waitReady()
	u, ok := users.Removable(id)
	if !ok {
		if u.ID == "" {
			return "That user isn't on this computer anymore."
		}
		return u.Name + " is this computer's first account, so it can't be removed."
	}
	// A set-up account with a PIN goes only with that PIN: someone else at the picker can't wipe it.
	userPick.mu.Lock()
	self := id == userPick.id
	userPick.mu.Unlock()
	if !self && u.HasPIN() && !users.CheckPIN(u, pin) {
		if pin == "" {
			return "pin"
		}
		return "That PIN isn't right."
	}
	next := ""
	if o, dup := users.DuplicateOf(u.ID, u.Email); dup {
		next = o.ID
	}
	last, err := users.Remove(id, "")
	if err != nil {
		return err.Error()
	}
	if !self {
		return ""
	}
	if next == "" {
		next = last
	}
	if next == "" {
		return "Removed. There's no other user to open, so add one from the picker."
	}
	// The user this Argus ran as is gone: start again on the picker (in the next user's home, so the desktop behind it
	// is theirs), not straight into another user's desktop.
	return a.relaunch(next, true)
}

// UsersEnter opens Argus as user id, checking their PIN when they have one. For this Argus's own user
// the picker just goes away; another user's Argus starts in their home and this one quits.
func (a *App) UsersEnter(id, pin string) string {
	a.waitReady()
	u, ok := users.Get(id)
	if !ok {
		return "That user isn't on this computer anymore."
	}
	if !users.CheckPIN(u, pin) {
		time.Sleep(600 * time.Millisecond) // no quick guessing
		return "That PIN isn't right."
	}
	userPick.mu.Lock()
	self := id == userPick.id
	if self {
		userPick.chosen = true
	}
	userPick.mu.Unlock()
	if self {
		return ""
	}
	return a.switchTo(id)
}

// UsersAdd makes a new user and starts Argus as them. kind "instance" is another instance of user `of` (the
// same account and model keys, its own chats and memory, no sign-in); anything else is a separate account,
// whose first boot is the sign-in screen (Google, GitHub, email, a code).
func (a *App) UsersAdd(kind, of string) string {
	a.waitReady()
	if of == "" {
		userPick.mu.Lock()
		of = userPick.id
		userPick.mu.Unlock()
	}
	u, err := users.Add(kind, of)
	if err != nil {
		return "Couldn't add a user: " + err.Error()
	}
	return a.switchTo(u.ID)
}

// UsersSetPIN sets this user's picker PIN ("" removes it).
func (a *App) UsersSetPIN(pin string) string {
	userPick.mu.Lock()
	id := userPick.id
	userPick.mu.Unlock()
	if id == "" {
		return "Argus doesn't know which user you are yet."
	}
	if err := users.SetPIN(id, strings.TrimSpace(pin)); err != nil {
		return err.Error()
	}
	return ""
}

// UsersLabel names a user on the picker ("Work", "Testing"), so two of the same name are easy to tell apart.
// "" goes back to the default. Any user may be labelled; the picker offers it on every user with a twin.
func (a *App) UsersLabel(id, label string) string {
	if err := users.SetLabel(id, label); err != nil {
		return err.Error()
	}
	return ""
}

// UsersSwitch puts the picker up again (the "Switch user" command), so another user can come in.
func (a *App) UsersSwitch() UsersView {
	a.waitReady()
	userPick.mu.Lock()
	userPick.chosen = false
	userPick.mu.Unlock()
	v := a.usersView()
	v.Show = len(v.Users) > 0
	return v
}

// relaunchAs is how another user's Argus starts (swappable in tests). pick puts the picker up in it. The new Argus
// waits for this one to exit (--after) before it takes the single-instance lock: with a fixed wait, a slow shutdown
// (agents, jobs, the browser) still held the lock, so the new launch was handed to the closing Argus and the user
// was left on its frozen window.
var relaunchAs = func(id string, pick bool) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	argv := relaunchArgv(runtime.GOOS, exe)
	args := append([]string{}, argv[1:]...)
	if argv[0] == "open" {
		args = append(args, "--args")
	}
	args = append(args, "--relaunch", "--user="+id, "--after="+strconv.Itoa(os.Getpid()))
	if pick {
		args = append(args, "--pick")
	}
	c := detached(argv[0], args...)
	c.Env = withoutEnv(os.Environ(), brandHomeEnv()) // the new Argus finds the home from --user
	return c.Start()
}

func withoutEnv(env []string, key string) []string {
	out := env[:0:0]
	for _, e := range env {
		if !strings.HasPrefix(e, key+"=") {
			out = append(out, e)
		}
	}
	return out
}

// quitForSwitch ends this Argus once the next one is starting (swappable in tests).
var quitForSwitch = func(a *App) { go func() { time.Sleep(300 * time.Millisecond); a.quit() }() }

func (a *App) switchTo(id string) string { return a.relaunch(id, false) }

func (a *App) relaunch(id string, pick bool) string {
	if err := relaunchAs(id, pick); err != nil {
		return "Couldn't switch users: " + err.Error()
	}
	quitForSwitch(a)
	return ""
}
