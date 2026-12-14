package main

// 0.40.0 Secure forms (internal/vault). Argus asks for a credential with an inline form card; the card posts the
// values straight here (SecretFormSubmit), they go to the OS keychain, and the agent only ever gets the secret's id
// and a safe preview. Tools use a secret by reference ({{secret:<id>.<field>}} or ARGUS_SECRET_<ID>_<FIELD>), filled
// in inside the executor (tools.Run, pureCall) and scrubbed from every result. Settings › Secrets and the Bots view
// list them (metadata only) and manage them: rename, replace the value through a fresh form, delete, and choose who
// may use each one. Design and data flow: HANDOFF-secure-forms.md.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
	"github.com/lacksonkapapahue/argus-desktop/internal/vault"
)

var (
	vaultOnce  sync.Once
	vaultStore *vault.Vault
	vaultForms *vault.Forms
	// vaultHook replaces the vault in tests (nil = ~/.argus/desktop/secrets.json and the OS keychain).
	vaultHook func() *vault.Vault
)

// secrets is the vault: metadata in ~/.argus/desktop/secrets.json, values in the keychain via internal/keystore.
func (a *App) secrets() *vault.Vault {
	if vaultHook != nil {
		v := vaultHook()
		if vaultForms == nil || vaultForms.V != v {
			vaultForms = &vault.Forms{V: v, C: accountCaps}
		}
		return v
	}
	vaultOnce.Do(func() {
		vaultStore = vault.Open(filepath.Join(config.Dir(), "desktop"), config.Keys())
		vaultStore.Locked = func() bool { return a != nil && a.cloud != nil && a.cloud.lock != nil && a.cloud.lock.Locked() }
		vaultStore.Changed = func() { emit(a.ctx, "secrets_changed", nil) }
		vaultForms = &vault.Forms{V: vaultStore, C: accountCaps} // C: the browser's captured sign-ins (browser_accounts.go)
		go mergeVaultCopies(vaultStore)
	})
	return vaultStore
}

// mergeVaultCopies folds secrets saved more than once into one (vault.MergeDuplicates), once per launch, waiting
// for the lock screen when Argus starts locked.
func mergeVaultCopies(v *vault.Vault) {
	for i := 0; i < 40; i++ {
		n, err := v.MergeDuplicates()
		if err != vault.ErrLocked {
			if n > 0 {
				log.Printf("vault: merged %d duplicate secret(s)", n)
			}
			return
		}
		time.Sleep(15 * time.Second)
	}
}

func (a *App) forms() *vault.Forms { a.secrets(); return vaultForms }

// vaultFiller is tools.SecretFiller over the vault (every tools.Env the app makes gets one).
type vaultFiller struct{ a *App }

func (f vaultFiller) FillCall(agent, tool, raw, shell string) (string, []string, func(string) string, error) {
	v := f.a.secrets()
	r := vault.Request{Agent: agent, Tool: tool, Args: raw, Shell: shell}
	if tool == "browser" {
		r.Host = browserHost()
	}
	got, err := v.Fill(r)
	if err != nil {
		return "", nil, nil, err
	}
	return got.Args, got.Env, func(s string) string { return got.Scrub(nil, s) }, nil
}

func (f vaultFiller) ScrubAll(s string) string { return f.a.secrets().Scrub(s) }

func (a *App) secretFiller() tools.SecretFiller { return vaultFiller{a} }

// browserHostHook decides the built-in browser's page in tests.
var browserHostHook func() string

// browserHost is the host of the page the built-in browser shows (a secret bound to hosts is only typed there).
func browserHost() string {
	if browserHostHook != nil {
		return browserHostHook()
	}
	if h := detourHost(); h != "" { // the virtual desktop browser holds the page (browser_detour.go)
		return h
	}
	u, err := url.Parse(hostBrowser.view().URL)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// scrubSecrets hides every stored value in s (chat results, bot steps, traces).
func (a *App) scrubSecrets(s string) string {
	if s == "" || !strings.ContainsAny(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789") {
		return s
	}
	return a.secrets().Scrub(s)
}

// ---------------- the form, from an agent ----------------

// secretFormWait is how long a form waits for the user before the tool call gives up.
var secretFormWait = 15 * time.Minute

// askSecret shows a form card and waits for it. Only metadata comes back.
func (a *App) askSecret(ctx context.Context, spec vault.Secret, replace, agent, conv string) (vault.Outcome, error) {
	fs := a.forms()
	f, err := fs.NewForm(spec, replace)
	if err != nil {
		return vault.Outcome{}, err
	}
	return a.askForm(ctx, f, agent, conv)
}

// askSecretVia is askSecret with the ways the site signs in: the card asks how first when there is more than one.
func (a *App) askSecretVia(ctx context.Context, spec vault.Secret, via []string, agent, conv string) (vault.Outcome, error) {
	f, err := a.forms().NewForm(spec, "")
	if err != nil {
		return vault.Outcome{}, err
	}
	f.Via = via
	return a.askForm(ctx, f, agent, conv)
}

// askAddFields shows a form for the fields a saved login lacks (Unreleased, pure_signin.go) and waits for it.
func (a *App) askAddFields(ctx context.Context, id string, asked []vault.Field, purpose, agent, conv string) (vault.Outcome, error) {
	fs := a.forms()
	if old, ok := a.secrets().Get(id); ok && !vault.Allowed(old, agent) {
		return vault.Outcome{}, fmt.Errorf("%q (%s) isn't shared with you", old.Title, id)
	}
	f, err := fs.NewAddForm(id, asked, purpose)
	if err != nil {
		return vault.Outcome{}, err
	}
	return a.askForm(ctx, f, agent, conv)
}

// askForm shows a made form card and waits for it.
func (a *App) askForm(ctx context.Context, f vault.Form, agent, conv string) (vault.Outcome, error) {
	fs := a.forms()
	f.Agent, f.Conv = agent, conv
	if a.secrets().Locked != nil && a.secrets().Locked() {
		return vault.Outcome{}, vault.ErrLocked
	}
	fs.Open(f)
	emit(a.ctx, "secret_form", f)
	o, err := fs.Wait(ctx, f.ID, secretFormWait)
	if err != nil {
		emit(a.ctx, "secret_form_gone", map[string]any{"id": f.ID})
		return o, err
	}
	done := map[string]any{"id": f.ID, "saved": o.Saved, "cancelled": o.Cancelled}
	if o.Saved {
		done["secret"] = secretView(o.Secret)
	}
	emit(a.ctx, "secret_form_done", done)
	return o, nil
}

// ---------------- Wails bindings (the form card, Settings › Secrets, Bots) ----------------

// SecretView is one row in Settings › Secrets and the Bots view. Never a value.
type SecretView struct {
	vault.Secret
	Where  string   `json:"where"`  // "your system keychain" or the fallback file
	Env    []string `json:"env"`    // each field's environment variable
	Refs   []string `json:"refs"`   // each field's placeholder
	Agents []string `json:"agents"` // who may use it, by name ("Argus", "Nova")
}

func secretView(s vault.Secret) SecretView {
	v := SecretView{Secret: s}
	for _, f := range s.Fields {
		v.Env = append(v.Env, vault.EnvName(s.ID, f.Name))
		v.Refs = append(v.Refs, "{{secret:"+s.ID+"."+f.Name+"}}")
	}
	v.Agents = []string{"Argus"}
	if s.Scope == vault.ScopePrivate {
		return v
	}
	for _, b := range loadBotsStore().Bots {
		if b.ID == botManagerID {
			continue
		}
		if vault.Allowed(s, "bot:"+b.ID) {
			v.Agents = append(v.Agents, b.Name)
		}
	}
	return v
}

// Secrets lists every saved secret (metadata only).
func (a *App) Secrets() []SecretView {
	out := []SecretView{}
	for _, s := range a.secrets().List() {
		sv := secretView(s)
		sv.Where = config.Keys().Where(vault.AccountPrefix + s.ID)
		out = append(out, sv)
	}
	return out
}

// SecretAgent is someone a secret can be shared with.
type SecretAgent struct {
	ID    string `json:"id"` // "argus" | "bot:<id>"
	Name  string `json:"name"`
	Label string `json:"label,omitempty"`
}

// SecretAgents is everyone on the team, for the "who may use it" list.
func (a *App) SecretAgents() []SecretAgent {
	out := []SecretAgent{{ID: vault.AgentArgus, Name: "Argus", Label: "Lead"}}
	for _, b := range loadBotsStore().Bots {
		if b.ID == botManagerID {
			continue
		}
		out = append(out, SecretAgent{ID: "bot:" + b.ID, Name: b.Name, Label: b.Label})
	}
	return out
}

// SecretFormSubmit is the card's Save: the values go from the form to the keychain, never through the model.
func (a *App) SecretFormSubmit(id string, values map[string]string) vault.SubmitResult {
	r := a.forms().Submit(id, values)
	for k := range values { // drop the copies the binding made as soon as we can
		values[k] = ""
	}
	return r
}

// SecretFormVia is the card's answer to "How do you sign in?" (Dec 2026). email keeps the site's own fields. A provider
// (google, github …) is answered by a saved login for that provider when there is one, which ends the form; otherwise
// the form turns into that provider's login (email and password, sent only to its site).
type SecretFormViaResult struct {
	Form   *vault.Form   `json:"form,omitempty"`
	Done   bool          `json:"done,omitempty"`
	Secret *vault.Secret `json:"secret,omitempty"`
	Error  string        `json:"error,omitempty"`
}

func (a *App) SecretFormVia(id, via string) SecretFormViaResult {
	fs := a.forms()
	f, ok := fs.Pending(id)
	if !ok {
		return SecretFormViaResult{Error: "This form is closed. Ask for a new one."}
	}
	via = strings.ToLower(strings.TrimSpace(via))
	if via == "email" || via == "" {
		nf, _ := fs.Retarget(id, func(x *vault.Form) { x.Via, x.Chosen = nil, "email" })
		return SecretFormViaResult{Form: &nf}
	}
	pv, ok := signinProviders[via]
	if !ok {
		return SecretFormViaResult{Error: "Unknown way to sign in."}
	}
	agent := firstNonEmpty(f.Agent, vault.AgentArgus)
	if old, ok := vault.Existing(a.secrets().ListFor(agent), vault.Secret{Kind: vault.KindLogin, Title: pv.Name + " account", Hosts: []string{pv.Host}}); ok && old.Kind == vault.KindLogin {
		fs.Finish(id, vault.Outcome{Saved: true, Secret: old, Via: via})
		return SecretFormViaResult{Done: true, Secret: &old}
	}
	site := strings.Join(f.Hosts, ", ")
	nf, _ := fs.Retarget(id, func(x *vault.Form) {
		x.Via, x.Chosen = nil, via
		x.Title = pv.Name + " account"
		x.Hosts = []string{pv.Host}
		x.Fields = []vault.Field{{Name: "email", Label: "Email", Input: "email"}, {Name: "password", Label: "Password", Secret: true}}
		x.Purpose = "Signing in to " + firstNonEmpty(site, "the site") + " with " + pv.Name
	})
	return SecretFormViaResult{Form: &nf}
}

// SecretFormCancel closes a form without saving.
func (a *App) SecretFormCancel(id string) { a.forms().Cancel(id) }

// SecretFormOpen is a card to show (or why there is none).
type SecretFormOpen struct {
	Form  *vault.Form `json:"form,omitempty"`
	Error string      `json:"error,omitempty"`
}

// SecretNew opens a form from Settings or the Bots view (no agent is waiting). It returns the card to show.
func (a *App) SecretNew(kind, title, purpose string, custom []vault.Field) SecretFormOpen {
	return a.openUserForm(vault.Secret{Kind: kind, Title: title, Purpose: purpose, Fields: custom}, "")
}

// SecretReplace opens a fresh form for an existing secret's value. The old value stays until the form is saved.
func (a *App) SecretReplace(id string) SecretFormOpen { return a.openUserForm(vault.Secret{}, id) }

func (a *App) openUserForm(spec vault.Secret, replace string) SecretFormOpen {
	if a.secrets().Locked != nil && a.secrets().Locked() {
		return SecretFormOpen{Error: vault.ErrLocked.Error() + "."}
	}
	f, err := a.forms().NewForm(spec, replace)
	if err != nil {
		return SecretFormOpen{Error: err.Error()}
	}
	f.Agent = "user"
	a.forms().Open(f)
	return SecretFormOpen{Form: &f}
}

// SecretUpdate renames a secret, changes its purpose, scope or who may use it ("" = saved).
func (a *App) SecretUpdate(id string, p vault.Patch) string {
	_, err := a.secrets().Update(id, p)
	return errText(err)
}

// SecretDelete removes a secret from the keychain and the list ("" = done).
func (a *App) SecretDelete(id string) string {
	err := a.secrets().Delete(id)
	if errors.Is(err, vault.ErrNotFound) {
		return ""
	}
	return errText(err)
}

// ---------------- bots ----------------

const vaultAgentArgus = vault.AgentArgus

// botSecretTool is list_secrets for a bot: the secrets shared with it, metadata only.
func botSecretTool() llm.Tool {
	return teamTool(pureListSecretName, "List the saved secrets (API keys, logins, cards…) the user shared with you: id, type, title, purpose, fields with their placeholders and environment variables. Values are not included.", map[string]any{})
}

// botSecretsBlock tells a bot which secrets it may use and how (names and ids only).
func botSecretsBlock(b Bot) string {
	l := theSecrets().ListFor("bot:" + b.ID)
	if len(l) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("\nSAVED SECRETS YOU CAN USE (the user saved them in a secure form; you never see the values)\n")
	for i, s := range l {
		if i == 12 {
			fmt.Fprintf(&sb, "- and %d more (list_secrets)\n", len(l)-12)
			break
		}
		fmt.Fprintf(&sb, "- %s (%s), id %s", s.Title, s.Kind, s.ID)
		if s.Purpose != "" {
			sb.WriteString(": " + s.Purpose)
		}
		sb.WriteString("\n")
	}
	sb.WriteString("Use one as {{secret:<id>.<field>}} in run_shell or http_request (it is filled in when the tool runs), or read its environment variable ARGUS_SECRET_<ID>_<FIELD> in run_code. Never ask the user to paste a secret into the chat.\n")
	return sb.String()
}

// theSecrets is the vault outside a method (prompts built before the App is handy).
func theSecrets() *vault.Vault {
	if theApp != nil {
		return theApp.secrets()
	}
	return (&App{}).secrets()
}
