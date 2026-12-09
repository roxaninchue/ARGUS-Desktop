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
	"strings"
	"sync"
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
	b, _ := json.MarshalIndent(l, "", "  ")
	tmp := f + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, f)
}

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

// Sorted is the picker's order: the order users were added.
func Sorted(l List) []User {
	out := append([]User(nil), l.Users...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Created < out[j].Created })
	return out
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
