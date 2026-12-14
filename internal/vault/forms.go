package vault

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"
)

// Form is a secure form card waiting for the user: what the card shows. No values, ever.
type Form struct {
	ID      string   `json:"id"`
	Kind    string   `json:"type"`
	Title   string   `json:"title"`
	Purpose string   `json:"purpose,omitempty"`
	Service string   `json:"service,omitempty"`
	Hosts   []string `json:"hosts,omitempty"`
	Scope   string   `json:"scope"`
	Fields  []Field  `json:"fields"`
	Replace string   `json:"replace,omitempty"` // the secret whose value this form replaces
	AddTo   string   `json:"add_to,omitempty"`  // the login these fields are added to (only the fields it lacks are asked)
	Agent   string   `json:"agent,omitempty"`   // who asked ("argus", "bot:<id>", "user" for Settings)
	Conv    string   `json:"conv,omitempty"`
	Created int64    `json:"created"`
	// Via are the ways the site signs in ("google", "github", "microsoft", "apple", "email"), when it offers more
	// than one: the card asks how first. Chosen is the one picked (a provider's own login is asked for then).
	Via    []string `json:"via,omitempty"`
	Chosen string   `json:"chosen,omitempty"`
	// A form opened on a sign-in the browser captured (capture.go): Capture is its id, Prefill the non-secret values
	// the card starts with (the username), Captured whether the password is already held (so the card never asks
	// to re-type it), Existing the other accounts saved for the host (the card asks update, keep or save both).
	Capture  string            `json:"capture,omitempty"`
	Prefill  map[string]string `json:"prefill,omitempty"`
	Captured bool              `json:"captured,omitempty"`
	Existing []Account         `json:"existing,omitempty"`
}

// Outcome is how a form ended.
type Outcome struct {
	Saved     bool   `json:"saved"`
	Cancelled bool   `json:"cancelled,omitempty"`
	Secret    Secret `json:"secret"`
	Via       string `json:"via,omitempty"` // how the user signs in, when the form asked ("google" … or "email")
}

// SubmitResult is what the card gets back from Submit.
type SubmitResult struct {
	OK     bool              `json:"ok"`
	Secret *Secret           `json:"secret,omitempty"`
	Fields map[string]string `json:"fields,omitempty"` // field -> what's wrong
	Error  string            `json:"error,omitempty"`
	// A capture form (account-migration): what saving did (saved, updated, kept), or, when the host already has an
	// account under another username and the card sent no choice, those accounts to choose from.
	Outcome  string    `json:"outcome,omitempty"`
	Existing []Account `json:"existing,omitempty"`
}

// Forms are the open secure forms. The card posts values to Submit; whoever opened the form waits in Wait.
type Forms struct {
	V *Vault
	// C are the browser's captured sign-ins a capture form keeps (nil: such forms can't be saved).
	C *Captures

	mu   sync.Mutex
	open map[string]*pending
}

type pending struct {
	f    Form
	done chan Outcome
}

// ErrFormGone: the form was answered, cancelled, or its turn ended.
var ErrFormGone = errors.New("this form is closed")

// NewForm checks what an agent asked for and makes the card. replace is an existing secret's id or "".
func (fs *Forms) NewForm(spec Secret, replace string) (Form, error) {
	if replace != "" {
		old, ok := fs.V.Get(replace)
		if !ok {
			return Form{}, ErrNotFound
		}
		if spec.Title == "" {
			spec.Title = old.Title
		}
		if spec.Purpose == "" {
			spec.Purpose = old.Purpose
		}
		if spec.Service == "" {
			spec.Service = old.Service
		}
		spec.Kind = old.Kind
		if old.Kind == KindCustom || old.Kind == KindLogin {
			spec.Fields = old.Fields
		}
		if spec.Hosts == nil {
			spec.Hosts = old.Hosts
		}
		spec.Scope = old.Scope
	}
	s, err := Normalize(spec)
	if err != nil {
		return Form{}, err
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	f := Form{ID: "sf_" + hex.EncodeToString(b), Kind: s.Kind, Title: s.Title, Purpose: s.Purpose, Service: s.Service,
		Hosts: s.Hosts, Scope: s.Scope, Fields: s.Fields, Replace: replace, Created: time.Now().UnixMilli()}
	return f, nil
}

// NewAddForm is the form for the fields a saved login lacks (11 Dec 2026): asked holds the fields the page wants;
// the ones the login already has are left out. It is an error when the login has them all.
func (fs *Forms) NewAddForm(id string, asked []Field, purpose string) (Form, error) {
	old, ok := fs.V.Get(id)
	if !ok {
		return Form{}, ErrNotFound
	}
	if old.Kind != KindLogin {
		return Form{}, errors.New("only a login takes more fields")
	}
	all, err := loginFields(asked)
	if err != nil {
		return Form{}, err
	}
	have := map[string]bool{}
	for _, f := range old.Fields {
		have[f.Name] = true
	}
	var missing []Field
	for _, f := range all {
		if !have[f.Name] {
			missing = append(missing, f)
		}
	}
	if len(missing) == 0 {
		return Form{}, errors.New(old.Title + " already has every field asked for")
	}
	if strings.TrimSpace(purpose) == "" {
		purpose = old.Purpose
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return Form{ID: "sf_" + hex.EncodeToString(b), Kind: old.Kind, Title: old.Title, Purpose: clip(oneLine(purpose), 140), Service: old.Service,
		Hosts: old.Hosts, Scope: old.Scope, Fields: missing, AddTo: id, Created: time.Now().UnixMilli()}, nil
}

// Open registers f; Submit and Cancel answer it.
func (fs *Forms) Open(f Form) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if fs.open == nil {
		fs.open = map[string]*pending{}
	}
	fs.open[f.ID] = &pending{f: f, done: make(chan Outcome, 1)}
}

// Pending is the form with that id, if it is still open.
func (fs *Forms) Pending(id string) (Form, bool) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	p, ok := fs.open[id]
	if !ok {
		return Form{}, false
	}
	return p.f, true
}

// Wait blocks until the form is saved or cancelled, ctx ends (Stop), or timeout passes. The form closes.
func (fs *Forms) Wait(ctx context.Context, id string, timeout time.Duration) (Outcome, error) {
	fs.mu.Lock()
	p, ok := fs.open[id]
	fs.mu.Unlock()
	if !ok {
		return Outcome{}, ErrFormGone
	}
	defer fs.close(id)
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case o := <-p.done:
		return o, nil
	case <-ctx.Done():
		return Outcome{}, ctx.Err()
	case <-t.C:
		return Outcome{}, context.DeadlineExceeded
	}
}

func (fs *Forms) close(id string) {
	fs.mu.Lock()
	delete(fs.open, id)
	fs.mu.Unlock()
}

// Submit saves the values the card posted. Bad fields come back for the card to show; the form stays open.
func (fs *Forms) Submit(id string, values map[string]string) SubmitResult {
	fs.mu.Lock()
	p, ok := fs.open[id]
	fs.mu.Unlock()
	if !ok {
		return SubmitResult{Error: "This form is closed. Ask for a new one."}
	}
	f := p.f
	if f.Capture != "" {
		return fs.submitCapture(p, values)
	}
	if f.AddTo != "" {
		s, bad, err := fs.V.AddFields(f.AddTo, f.Fields, values)
		if len(bad) > 0 {
			return SubmitResult{Fields: bad, Error: "Check the highlighted fields."}
		}
		if err != nil {
			return SubmitResult{Error: err.Error()}
		}
		select {
		case p.done <- Outcome{Saved: true, Secret: s}:
		default:
		}
		fs.close(id)
		return SubmitResult{OK: true, Secret: &s}
	}
	spec := Secret{ID: f.Replace, Kind: f.Kind, Title: f.Title, Purpose: f.Purpose, Service: f.Service, Hosts: f.Hosts, Scope: f.Scope, Fields: f.Fields}
	s, bad, err := fs.V.Save(spec, values)
	if len(bad) > 0 {
		return SubmitResult{Fields: bad, Error: "Check the highlighted fields."}
	}
	if err != nil {
		return SubmitResult{Error: err.Error()}
	}
	select {
	case p.done <- Outcome{Saved: true, Secret: s, Via: f.Chosen}:
	default:
	}
	fs.close(id)
	return SubmitResult{OK: true, Secret: &s}
}

// Retarget changes an open form (the way to sign in was picked) and returns it as it is now.
func (fs *Forms) Retarget(id string, change func(*Form)) (Form, bool) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	p, ok := fs.open[id]
	if !ok {
		return Form{}, false
	}
	change(&p.f)
	return p.f, true
}

// Finish ends an open form with o (a saved login answered it, so nothing new is typed).
func (fs *Forms) Finish(id string, o Outcome) bool {
	fs.mu.Lock()
	p, ok := fs.open[id]
	fs.mu.Unlock()
	if !ok {
		return false
	}
	select {
	case p.done <- o:
	default:
	}
	fs.close(id)
	return true
}

// Cancel closes the form without saving.
func (fs *Forms) Cancel(id string) {
	fs.mu.Lock()
	p, ok := fs.open[id]
	fs.mu.Unlock()
	if !ok {
		return
	}
	select {
	case p.done <- Outcome{Cancelled: true}:
	default:
	}
	fs.close(id)
}

// submitCapture saves a capture form: the card's values are edits to what the browser captured. "_mode" and
// "_target" carry the card's answer to "this site already has an account" (update, keep or add, and which one).
func (fs *Forms) submitCapture(p *pending, values map[string]string) SubmitResult {
	f := p.f
	if fs.C == nil {
		return SubmitResult{Error: "This form can't be saved here."}
	}
	edit := map[string]string{}
	allowed := map[string]bool{}
	for _, fl := range f.Fields {
		allowed[fl.Name] = true
	}
	for k, val := range values {
		if allowed[k] {
			edit[k] = val
		}
	}
	if f.Kind == KindLogin && strings.TrimSpace(edit["password"]) == "" && !f.Captured && allowed["password"] {
		return SubmitResult{Fields: map[string]string{"password": "Password is required."}, Error: "Check the highlighted fields."}
	}
	a, outcome, err := fs.C.SaveCapture(fs.V, f.Capture, values["_mode"], values["_target"], edit)
	var taken *HostTaken
	if errors.As(err, &taken) {
		return SubmitResult{Error: "This site already has an account saved. Update it, or keep the old one?", Existing: taken.Existing}
	}
	if err != nil {
		return SubmitResult{Error: err.Error()}
	}
	s, _ := fs.V.Get(a.ID)
	select {
	case p.done <- Outcome{Saved: outcome != SavedKept, Secret: s}:
	default:
	}
	fs.close(f.ID)
	return SubmitResult{OK: true, Secret: &s, Outcome: outcome}
}
