// Package users is the list of people who use Argus on this computer: the user picker that opens
// every launch after a user's first sign-in (Finn, 2026-12-09: "make this more into an operating
// system ... a circle in the middle of the screen with their user badge ... arrows to switch users
// ... a plus icon so they can add a new user").
//
// Each user has a home of their own (what ARGUS_HOME points at: config, chats, memory, keys). The
// first user keeps the home Argus always had (~/.argus), so nothing moves. Added users get
// ~/.argus-users/<id>. The list itself sits outside every home, in the OS config folder, so each
// user's Argus can read it: <UserConfigDir>/argus/users.json (ARGUS_USERS_FILE overrides it in tests).
//
// A user may set a PIN for the picker. It is kept as a salted PBKDF2-SHA256 hash, never the PIN.
package users

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// User is one person on this computer.
type User struct {
	ID       string `json:"id"`
	Name     string `json:"name"`             // what the picker calls them: their nickname, else the account's first name
	Email    string `json:"email,omitempty"`  // the Argus account's email, once signed in
	Avatar   string `json:"avatar,omitempty"` // the account picture (URL or data URL)
	Home     string `json:"home"`             // their ARGUS_HOME
	SignedIn bool   `json:"signed_in"`        // finished the first sign-in; until then their launch shows the sign-in screen
	Kind     string `json:"kind,omitempty"`   // "" the first user, KindAccount a separate account, KindInstance another instance of a user
	Of       string `json:"of,omitempty"`     // KindInstance: the user it is an instance of
	Num      int    `json:"num,omitempty"`    // KindInstance: 2, 3… (the first user's own Argus is 1)
	// Label tells a user apart from others with the same name (Finn, 2026-12-15: "keeping them both named Roxan
	// is difficult"): "Work", "School", "Testing". Set from the picker; "" shows the default ("Instance 2").
	Label    string `json:"label,omitempty"`
	KeyNS    string `json:"key_ns,omitempty"` // keychain namespace (ARGUS_KEYCHAIN_NS); "" is the keychain Argus always used
	PINSalt  string `json:"pin_salt,omitempty"`
	PINHash  string `json:"pin_hash,omitempty"`
	Created  int64  `json:"created"`
	LastUsed int64  `json:"last_used"`
}

// HasPIN says whether the picker asks this user for a PIN.
func (u User) HasPIN() bool { return u.PINHash != "" }

// List is users.json.
type List struct {
	Users []User `json:"users"`
	Last  string `json:"last,omitempty"` // who used Argus last: a plain launch opens as them
	// Notice is a line the next launch shows once ("Roxan is already on this computer, so Argus opened that
	// user"), for a switch the user didn't pick themselves.
	Notice string `json:"notice,omitempty"`
	// Removed are the homes of users removed from the picker, deleted by Prune once no Argus runs in them.
	Removed []string `json:"removed,omitempty"`
}

var mu sync.Mutex

// File is where the list is kept.
func File() string {
	if f := os.Getenv("ARGUS_USERS_FILE"); f != "" {
		return f
	}
	d, err := os.UserConfigDir()
	if err != nil || d == "" {
		h, _ := os.UserHomeDir()
		d = filepath.Join(h, ".config")
	}
	return filepath.Join(d, "argus", "users.json")
}

// DefaultHome is the home Argus always had, kept by the first user.
func DefaultHome() string {
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".argus")
}

// AddedHome is where a user added from the picker keeps their things.
func AddedHome(id string) string {
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".argus-users", id)
}

// Load reads the list (empty when there is none yet).
func Load() List {
	mu.Lock()
	defer mu.Unlock()
	return load()
}

func load() List {
	var l List
	if b, err := os.ReadFile(File()); err == nil {
		_ = json.Unmarshal(b, &l)
	}
	return l
}

func save(l List) error {
	f := File()
	if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
		return err
	}
	var b []byte
	if len(l.Users) > 200 {
		b, _ = json.Marshal(l) // a big list: indenting it only makes every save slower
	} else {
		b, _ = json.MarshalIndent(l, "", "  ")
	}
	tmp := f + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	err := os.Rename(tmp, f)
	saves.Add(1) // Snap reads the list again
	return err
}

var saves atomic.Int64 // this process's saves; with the file's size and time, what a Snapshot is of

// update changes the list under the lock and saves it.
func update(fn func(*List) error) error {
	mu.Lock()
	defer mu.Unlock()
	l := load()
	if err := fn(&l); err != nil {
		return err
	}
	return save(l)
}

func samePath(a, b string) bool {
	ca, cb := filepath.Clean(a), filepath.Clean(b)
	if ea, err := filepath.Abs(ca); err == nil {
		ca = ea
	}
	if eb, err := filepath.Abs(cb); err == nil {
		cb = eb
	}
	return strings.EqualFold(ca, cb)
}

// Get finds a user by id.
func Get(id string) (User, bool) {
	for _, u := range Load().Users {
		if u.ID == id {
			return u, true
		}
	}
	return User{}, false
}

// ByHome finds the user whose home is dir.
func ByHome(dir string) (User, bool) {
	for _, u := range Load().Users {
		if samePath(u.Home, dir) {
			return u, true
		}
	}
	return User{}, false
}

// Sorted is the picker's order: users in the order they were added, each followed by its own instances
// (2, 3…), so an instance always sits beside the user it copies.
func Sorted(l List) []User {
	byID := make(map[string]int, len(l.Users))
	for i, u := range l.Users {
		byID[u.ID] = i
	}
	// One key per user, worked out once (a million instances sort in about a second).
	type key struct {
		hc      int64
		hid     string
		num     int
		created int64
		at      int
	}
	keys := make([]key, len(l.Users))
	for i, u := range l.Users {
		h := u
		if j, ok := byID[root(u)]; ok {
			h = l.Users[j] // the user an instance belongs to, when it is still on the list
		}
		n := u.Num
		if u.ID == h.ID {
			n = 1
		}
		keys[i] = key{h.Created, h.ID, n, u.Created, i}
	}
	sort.SliceStable(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if a.hid != b.hid {
			if a.hc != b.hc {
				return a.hc < b.hc
			}
			return a.hid < b.hid
		}
		if a.num != b.num {
			return a.num < b.num
		}
		return a.created < b.created
	})
	out := make([]User, len(keys))
	for i, k := range keys {
		out[i] = l.Users[k.at]
	}
	return out
}

// MaxLabel is the longest label the picker keeps, in characters.
const MaxLabel = 24

// CleanLabel trims a label to one line of at most MaxLabel characters.
func CleanLabel(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > MaxLabel {
		s = strings.TrimSpace(string(r[:MaxLabel]))
	}
	return s
}

// SetLabel names user id for the picker ("" goes back to the default).
func SetLabel(id, label string) error {
	label = CleanLabel(label)
	return update(func(l *List) error {
		for i := range l.Users {
			if l.Users[i].ID == id {
				l.Users[i].Label = label
				return nil
			}
		}
		return errors.New("That user isn't on this computer anymore.")
	})
}

func newID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "u" + hex.EncodeToString(b)
}

// Seen records that home's user is the one using Argus now, adding them when the list doesn't know
// that home yet (the first user, the first time this version runs). It returns their id.
func Seen(home string) (string, error) {
	var id string
	err := update(func(l *List) error {
		now := time.Now().Unix()
		for i := range l.Users {
			if samePath(l.Users[i].Home, home) {
				l.Users[i].LastUsed = now
				id = l.Users[i].ID
				l.Last = id
				return nil
			}
		}
		id = "main"
		for _, u := range l.Users {
			if u.ID == id {
				id = newID()
			}
		}
		l.Users = append(l.Users, User{ID: id, Home: home, Created: now, LastUsed: now})
		l.Last = id
		return nil
	})
	return id, err
}

// Profile is what a signed-in Argus tells the list about its user.
type Profile struct {
	Name, Email, Avatar string
	SignedIn            bool
}

// SetProfile keeps home's user's name, email and picture current.
func SetProfile(home string, p Profile) error {
	return update(func(l *List) error {
		for i := range l.Users {
			if samePath(l.Users[i].Home, home) {
				u := &l.Users[i]
				if p.Name != "" {
					u.Name = p.Name
				}
				if p.Email != "" {
					u.Email = p.Email
				}
				if p.Avatar != "" {
					u.Avatar = p.Avatar
				}
				u.SignedIn = p.SignedIn
				return nil
			}
		}
		return errors.New("no user has that home")
	})
}

// The two ways the picker's plus adds a user (Finn, 2026-12-09: "create a new instance of the same user (they
// keep model keys) or they can do a full other account (the one with code, google, github)").
const (
	KindAccount  = "account"  // a different person: their own keychain, the sign-in screen on first launch
	KindInstance = "instance" // the same person again: same account and model keys, its own chats and memory
)

// instanceFiles are what an instance copies from its user's home so it starts signed in with the same keys
// (the keychain entries are shared through the same namespace; these are the no-keychain fallbacks and the
// cached account).
var instanceFiles = []string{"keys.json", "keys.meta.json", filepath.Join("desktop", "account.json"), filepath.Join("desktop", "account-keys.json")}

// Add makes a new user with a home of their own. A separate account's first launch shows the sign-in
// screen; an instance of user `of` starts signed in to the same account, with the same model keys.
func Add(kind, of string) (User, error) {
	if kind != KindInstance {
		kind = KindAccount
	}
	var u User
	err := update(func(l *List) error {
		id := newID()
		u = User{ID: id, Name: "New user", Home: AddedHome(id), Created: time.Now().Unix(), Kind: kind}
		if kind == KindAccount {
			u.KeyNS = id
		} else {
			var src *User
			for i := range l.Users {
				if l.Users[i].ID == of {
					src = &l.Users[i]
				}
			}
			if src == nil {
				return errors.New("That user isn't on this computer anymore.")
			}
			root := src.ID
			if src.Kind == KindInstance && src.Of != "" {
				root = src.Of // an instance of an instance is another instance of the same user
			}
			n := 1
			for _, x := range l.Users {
				if x.Of == root && x.Num > n {
					n = x.Num
				}
			}
			u.Of, u.Num, u.KeyNS, u.Name, u.Email, u.Avatar, u.SignedIn = root, n+1, src.KeyNS, src.Name, src.Email, src.Avatar, src.SignedIn
			if err := os.MkdirAll(filepath.Join(u.Home, "desktop"), 0o700); err != nil {
				return err
			}
			for _, f := range instanceFiles {
				if b, err := os.ReadFile(filepath.Join(src.Home, f)); err == nil {
					_ = os.WriteFile(filepath.Join(u.Home, f), b, 0o600)
				}
			}
		}
		if err := os.MkdirAll(u.Home, 0o700); err != nil {
			return err
		}
		l.Users = append(l.Users, u)
		return nil
	})
	return u, err
}

// ---------------- PIN ----------------

const pinRounds = 120000

// pbkdf2 is PBKDF2-HMAC-SHA256 with one 32-byte block (all a PIN check needs).
func pbkdf2(pin, salt []byte) []byte {
	m := hmac.New(sha256.New, pin)
	m.Write(salt)
	m.Write([]byte{0, 0, 0, 1})
	u := m.Sum(nil)
	out := append([]byte(nil), u...)
	for i := 1; i < pinRounds; i++ {
		m.Reset()
		m.Write(u)
		u = m.Sum(nil)
		for j := range out {
			out[j] ^= u[j]
		}
	}
	return out
}

// ValidPIN: 4 to 12 digits.
func ValidPIN(pin string) bool {
	if len(pin) < 4 || len(pin) > 12 {
		return false
	}
	for _, r := range pin {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// SetPIN sets (or with "" removes) a user's PIN.
func SetPIN(id, pin string) error {
	if pin != "" && !ValidPIN(pin) {
		return errors.New("A PIN is 4 to 12 digits.")
	}
	return update(func(l *List) error {
		for i := range l.Users {
			if l.Users[i].ID != id {
				continue
			}
			if pin == "" {
				l.Users[i].PINSalt, l.Users[i].PINHash = "", ""
				return nil
			}
			salt := make([]byte, 16)
			if _, err := rand.Read(salt); err != nil {
				return err
			}
			l.Users[i].PINSalt = hex.EncodeToString(salt)
			l.Users[i].PINHash = hex.EncodeToString(pbkdf2([]byte(pin), salt))
			return nil
		}
		return errors.New("That user isn't on this computer.")
	})
}

// CheckPIN says whether pin opens u (true when u has no PIN).
func CheckPIN(u User, pin string) bool {
	if !u.HasPIN() {
		return true
	}
	salt, err1 := hex.DecodeString(u.PINSalt)
	want, err2 := hex.DecodeString(u.PINHash)
	if err1 != nil || err2 != nil {
		return false
	}
	return hmac.Equal(pbkdf2([]byte(pin), salt), want)
}

// ---------------- one user per account (Finn, 2026-12-11) ----------------
//
// Signing in to the same account as a second separate user split that account's chats, history and memory
// across users. A separate account (KindAccount) that signs in to an account another user already has is a
// duplicate: its first sign-in opens the existing user instead (users_app.go), and older duplicates can be
// removed from the picker. Instances (KindInstance) share their user's account on purpose and never count.

// root is the user an instance belongs to, else the user itself.
func root(u User) string {
	if u.Kind == KindInstance && u.Of != "" {
		return u.Of
	}
	return u.ID
}

// DuplicateOf finds the user that already has this account (by email) when user id is a separate user signed
// in to the same one: the earliest-made such user that isn't id itself, an instance, or id's own instance.
func DuplicateOf(id, email string) (User, bool) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return User{}, false
	}
	l := Load()
	var me User
	for _, u := range l.Users {
		if u.ID == id {
			me = u
		}
	}
	if me.ID == "" || me.Kind == KindInstance {
		return User{}, false
	}
	var best User
	for _, u := range l.Users {
		if u.ID == id || u.Kind == KindInstance || root(u) == root(me) || !u.SignedIn || strings.ToLower(strings.TrimSpace(u.Email)) != email {
			continue
		}
		if best.ID == "" || u.Created < best.Created || (u.Created == best.Created && u.Kind == "") {
			best = u
		}
	}
	return best, best.ID != ""
}

// Removable says whether the picker may remove user id: a separate user added from the picker (never the
// first user, whose home is the one Argus always had) that never finished signing in, or that duplicates
// another user's account.
func Removable(id string) (User, bool) {
	u, ok := Get(id)
	if !ok || u.Kind == "" || samePath(u.Home, DefaultHome()) {
		return u, false
	}
	if !u.SignedIn {
		return u, true
	}
	_, dup := DuplicateOf(u.ID, u.Email)
	return u, dup
}

// Remove takes user id off the list (and its instances with it). Its home is deleted by Prune on a later
// launch, when no Argus runs in it. It returns who a plain launch opens as now.
func Remove(id, notice string) (string, error) {
	var last string
	err := update(func(l *List) error {
		keep := l.Users[:0]
		found := false
		for _, u := range l.Users {
			if u.ID == id || (u.Kind == KindInstance && u.Of == id) {
				found = true
				l.Removed = append(l.Removed, u.Home)
				continue
			}
			keep = append(keep, u)
		}
		if !found {
			return errors.New("That user isn't on this computer anymore.")
		}
		l.Users = keep
		if l.Last == id || !hasUser(*l, l.Last) {
			l.Last = ""
			var at int64 = -1
			for _, u := range l.Users {
				if u.LastUsed > at {
					at, l.Last = u.LastUsed, u.ID
				}
			}
		}
		l.Notice = notice
		last = l.Last
		return nil
	})
	return last, err
}

func hasUser(l List, id string) bool {
	for _, u := range l.Users {
		if u.ID == id {
			return true
		}
	}
	return false
}

// TakeNotice returns the pending notice and clears it.
func TakeNotice() string {
	if Snap().List.Notice == "" {
		return "" // nothing to take: no rewrite of the whole list (the app asks this from several places at boot)
	}
	var n string
	_ = update(func(l *List) error {
		n, l.Notice = l.Notice, ""
		return nil
	})
	return n
}

// Prune deletes the homes of removed users (List.Removed), only inside the added users' folder and never
// except, the home this Argus runs in, or a home a user on the list still has.
func Prune(except string) {
	base := filepath.Dir(AddedHome("x"))
	_ = update(func(l *List) error {
		var later []string
		for _, dir := range l.Removed {
			if samePath(dir, except) || hasHome(*l, dir) {
				if samePath(dir, except) {
					later = append(later, dir)
				}
				continue
			}
			if rel, err := filepath.Rel(base, dir); err != nil || rel == "." || strings.HasPrefix(rel, "..") || strings.ContainsAny(rel, `/\`) {
				continue // only a user's own folder directly under the added users' folder
			}
			_ = os.RemoveAll(dir)
		}
		l.Removed = later
		return nil
	})
}

func hasHome(l List, dir string) bool {
	for _, u := range l.Users {
		if samePath(u.Home, dir) {
			return true
		}
	}
	return false
}

// ---------------- many users ----------------
//
// Finn, 2026-12-15: "consider how it would look if I made millions of instances of one account". The picker
// must never do per-user work that reads the list again (DuplicateOf and Removable each Load the file, so
// calling them for every user was quadratic), and never hand the whole list to the page.

// Facts is what the picker shows about each user, worked out in one pass over the list.
type Facts struct {
	Copies    map[string]int  // instances per user
	Dup       map[string]User // the user a separate account duplicates (DuplicateOf)
	Removable map[string]bool // what Removable says
}

// Survey works out Facts for every user at once; it agrees with DuplicateOf and Removable.
func Survey(l List) Facts {
	f := Facts{Copies: map[string]int{}, Dup: map[string]User{}, Removable: map[string]bool{}}
	better := func(u, b User) bool { // DuplicateOf's choice: the earliest made, a plain first user on a tie
		return b.ID == "" || u.Created < b.Created || (u.Created == b.Created && u.Kind == "")
	}
	best := map[string][2]User{} // per email, the best two signed-in separate users
	for _, u := range l.Users {
		if u.Kind == KindInstance && u.Of != "" {
			f.Copies[u.Of]++
		}
		e := strings.ToLower(strings.TrimSpace(u.Email))
		if u.Kind == KindInstance || !u.SignedIn || e == "" {
			continue
		}
		b := best[e]
		if better(u, b[0]) {
			b[0], b[1] = u, b[0]
		} else if better(u, b[1]) {
			b[1] = u
		}
		best[e] = b
	}
	def := DefaultHome()
	for _, u := range l.Users {
		e := strings.ToLower(strings.TrimSpace(u.Email))
		if u.Kind != KindInstance && e != "" {
			b := best[e]
			o := b[0]
			if o.ID == u.ID {
				o = b[1]
			}
			if o.ID != "" {
				f.Dup[u.ID] = o
			}
		}
		if u.Kind != "" {
			if _, dup := f.Dup[u.ID]; (!u.SignedIn || dup) && !samePath(u.Home, def) { // samePath last: it asks the disk
				f.Removable[u.ID] = true
			}
		}
	}
	return f
}

// Window is how many instances of each user the picker gets up front; the rest come a page at a time (Find).
const Window = 24

// Trim keeps every user who isn't an instance, the first Window instances of each (in Sorted order), and the
// users named in keep, so the picker's list stays small however many instances there are. Order is kept.
func Trim(sorted []User, keep ...string) []User {
	want := map[string]bool{}
	for _, k := range keep {
		want[k] = true
	}
	seen := map[string]int{}
	out := make([]User, 0, len(sorted))
	for _, u := range sorted {
		if u.Kind == KindInstance && u.Of != "" && !want[u.ID] {
			if seen[u.Of] >= Window {
				continue
			}
			seen[u.Of]++
		}
		out = append(out, u)
	}
	return out
}

// Find is one page of user of's instances, in number order: those whose number starts with query's digits, or
// whose label contains query (any case); every instance when query is blank. It returns the page (at most 500;
// a negative limit is every match) and how many match in all.
func Find(l List, of, query string, offset, limit int) ([]User, int) {
	q := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(query), "#")))
	digits := q != "" && strings.Trim(q, "0123456789,. ") == ""
	if digits {
		q = strings.NewReplacer(",", "", ".", "", " ", "").Replace(q)
	}
	var all []User
	for _, u := range l.Users {
		if u.Kind != KindInstance || u.Of != of {
			continue
		}
		if q != "" {
			if digits {
				if !strings.HasPrefix(strconv.Itoa(u.Num), q) {
					continue
				}
			} else if !strings.Contains(strings.ToLower(u.Label), q) {
				continue
			}
		}
		all = append(all, u)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].Num < all[j].Num }) // #12 before #120 before #1200
	if limit == 0 || limit > 500 {
		limit = 500
	}
	return page(all, offset, limit), len(all) // limit < 0: every match (Snapshot keeps them)
}

// ---------------- reading the list once ----------------
//
// Finn, 2026-12-15: "the resources must go to what's necessary". The picker asks for the list on every open,
// refresh and page of the instances sheet; with a big list each of those used to read and parse the whole file
// again, then survey and sort it. Snap keeps the parsed list and what is worked out from it until the file
// changes (its size or modified time), so a page of the sheet is a slice of a list already sorted.

// Snapshot is the list as it is on disk, with what the picker needs worked out at most once per change.
type Snapshot struct {
	List  List
	stamp string

	once   sync.Once
	facts  Facts
	sorted []User

	fmu   sync.Mutex
	finds map[string][]User // of + query → matches in number order, the newest few
	order []string
}

var snap struct {
	mu sync.Mutex
	s  *Snapshot
}

func stampOf() string {
	fi, err := os.Stat(File())
	if err != nil {
		return "none:" + strconv.FormatInt(saves.Load(), 10)
	}
	return strconv.FormatInt(saves.Load(), 10) + ":" + strconv.FormatInt(fi.Size(), 10) + ":" + strconv.FormatInt(fi.ModTime().UnixNano(), 10)
}

// Snap returns the current Snapshot, reading the file only when it changed since the last one. Don't change
// what it returns: it is shared.
func Snap() *Snapshot {
	snap.mu.Lock()
	defer snap.mu.Unlock()
	st := stampOf()
	if snap.s != nil && snap.s.stamp == st {
		return snap.s
	}
	snap.s = &Snapshot{List: Load(), stamp: st}
	return snap.s
}

func (s *Snapshot) work() {
	s.once.Do(func() {
		s.facts = Survey(s.List)
		s.sorted = Sorted(s.List)
	})
}

// Facts is Survey of the snapshot.
func (s *Snapshot) Facts() Facts { s.work(); return s.facts }

// Sorted is Sorted of the snapshot.
func (s *Snapshot) Sorted() []User { s.work(); return s.sorted }

// Find is the package's Find over the snapshot; the matches for a search are kept, so paging through them
// costs a slice.
func (s *Snapshot) Find(of, query string, offset, limit int) ([]User, int) {
	k := of + "\x00" + strings.ToLower(strings.TrimSpace(query))
	s.fmu.Lock()
	all, ok := s.finds[k]
	s.fmu.Unlock()
	if !ok {
		all, _ = Find(s.List, of, query, 0, -1)
		s.fmu.Lock()
		if s.finds == nil {
			s.finds = map[string][]User{}
		}
		s.finds[k] = all
		s.order = append(s.order, k)
		if len(s.order) > 8 { // a few searches back is plenty
			delete(s.finds, s.order[0])
			s.order = s.order[1:]
		}
		s.fmu.Unlock()
	}
	return page(all, offset, limit), len(all)
}

func page(all []User, offset, limit int) []User {
	if offset < 0 {
		offset = 0
	}
	if offset > len(all) {
		offset = len(all)
	}
	end := len(all)
	if limit >= 0 && offset+limit < end {
		end = offset + limit
	}
	return all[offset:end]
}
