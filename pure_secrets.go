package main

// 0.40.0 secure forms in the pure chat: request_secret, list_secrets, update_secret and remove_secret, and pureCall,
// which fills {{secret:…}} references for every tool the chat runs and scrubs every result.
//
// The model never sees a value: request_secret returns the id, the fields and a preview once the user saves the card;
// list_secrets returns metadata; a reference is resolved inside the executor at run time (internal/vault Fill).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
	"github.com/lacksonkapapahue/argus-desktop/internal/vault"
)

// pureSecretsOn sends the four secret tools in the pure chat.
var pureSecretsOn = true

const (
	pureReqSecretName  = "request_secret"
	pureListSecretName = "list_secrets"
	pureUpdSecretName  = "update_secret"
	pureRmSecretName   = "remove_secret"
)

func isPureSecret(n string) bool {
	return n == pureReqSecretName || n == pureListSecretName || n == pureUpdSecretName || n == pureRmSecretName
}

// pureSecretTools are the schemas. They say what each does and returns.
func pureSecretTools() []llm.Tool {
	fields := map[string]any{"type": "array", "description": "Only for type custom: the fields, each {name, label, secret}",
		"items": map[string]any{"type": "object", "properties": map[string]any{"name": str("lower_snake_case"), "label": str("What the user sees"), "secret": boolSchema("Masked and never shown")}}}
	strs := func(desc string) map[string]any {
		return map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": desc}
	}
	return []llm.Tool{
		pureTool(pureReqSecretName, "Show the user a secure form for a credential and wait until they save it. The values go from the form to the system keychain; you get back only the secret's id, its fields and a preview (last 4, a username), not the values. "+
			"Use a saved secret as {{secret:<id>.<field>}} in run_shell or fetch_page, or in browser_type's text; in run_code read its environment variable. It is filled in when the tool runs. "+
			"Only this call puts the form in front of the user: asking for a password, key or form in your reply shows nothing. For a sign-up, call it too (the user fills in the email and password they want). A login form asks first how the user signs in when the page offers Google, GitHub and the like.",
			map[string]any{
				"type":      map[string]any{"type": "string", "enum": vault.Kinds, "description": "api_key (one key or token), login (username, password, site), card, oauth (client id and secret), ssh_key, custom"},
				"title":     str("A few words, e.g. \"GitLab access token\""),
				"purpose":   str("One short line on what it's for, e.g. \"Your GitLab personal access token for work.\""),
				"service":   str("The service, e.g. gitlab, github, stripe"),
				"hosts":     strs("Hosts the value may be sent to, e.g. [\"gitlab.com\"]"),
				"scope":     map[string]any{"type": "string", "enum": []string{vault.ScopeTeam, vault.ScopePrivate}, "description": "team (default: Argus and the user's bots) or private (only Argus, not the user's bots)"},
				"fields":    fields,
				"from_page": boolSchema("A login: build the form from what the browser's current page asks for (one page of a sign-in at a time)"),
				"add_to":    str("A saved login's id: ask only for the fields it lacks and add them to it"),
				"ways":      strs("A login: other ways the site signs in besides email, e.g. [\"google\", \"github\"] (from_page finds them)"),
				"another":   boolSchema("Only when the user said this is a second, different account or key for a site that already has one saved"),
			}, "type", "title", "purpose"),
		pureTool(pureListSecretName, "List the saved secrets you can use: id, type, title, purpose, fields with their placeholders and environment variables, preview. Values are not included.",
			map[string]any{}),
		pureTool(pureUpdSecretName, "Rename a saved secret, change its purpose or who may use it, or (new_value true) show the user a fresh form to replace its value. "+
			"type \"login\" saves a sign-in the user filed under another type (e.g. an OAuth client holding their email and password) again as a login, after the user says yes; its values move inside the vault, out of your sight. hosts limits it to sites, e.g. [\"google.com\"].",
			map[string]any{"id": str("The secret's id"), "title": str("New title"), "purpose": str("New purpose"),
				"type":  map[string]any{"type": "string", "enum": []string{vault.KindLogin}, "description": "Save it again as this type (login)"},
				"hosts": strs("With type: the sites the login is for, e.g. [\"google.com\"]"),
				"scope": map[string]any{"type": "string", "enum": []string{vault.ScopeTeam, vault.ScopePrivate}}, "allow": strs("Who may use it: \"argus\", \"bot:<id>\"; empty = the whole team"),
				"new_value": boolSchema("Ask the user for a new value")}, "id"),
		pureTool(pureRmSecretName, "Delete a saved secret from the keychain, after the user confirms.",
			map[string]any{"id": str("The secret's id")}, "id"),
	}
}

// pureSecretArgs reads a request_secret call.
type pureSecretArgs struct {
	Type     string          `json:"type"`
	Kind     string          `json:"kind"`
	Title    string          `json:"title"`
	Name     string          `json:"name"`
	Purpose  string          `json:"purpose"`
	Desc     string          `json:"description"`
	Service  string          `json:"service"`
	Hosts    []string        `json:"hosts"`
	Scope    string          `json:"scope"`
	Fields   json.RawMessage `json:"fields"`
	FromPage bool            `json:"from_page"`
	AddTo    string          `json:"add_to"`
	ID       string          `json:"id"`
	Allow    []string        `json:"allow"`
	NewValue bool            `json:"new_value"`
	Another  bool            `json:"another"`
	Ways     []string        `json:"ways"`
}

// pureSecretRun answers one of the four tools.
func (a *App) pureSecretRun(ctx context.Context, s *session, c llm.ToolCall) string {
	var in pureSecretArgs
	_ = json.Unmarshal([]byte(c.Function.Arguments), &in)
	v := a.secrets()
	switch c.Function.Name {
	case pureListSecretName:
		return secretList(v.ListFor(vault.AgentArgus))
	case pureReqSecretName:
		spec := vault.Secret{Kind: firstNonEmpty(in.Type, in.Kind), Title: firstNonEmpty(in.Title, in.Name), Purpose: firstNonEmpty(in.Purpose, in.Desc),
			Service: in.Service, Hosts: in.Hosts, Scope: in.Scope, Fields: secretFieldsArg(in.Fields)}
		conv := ""
		if s != nil {
			conv = s.id
		}
		if in.FromPage || in.AddTo != "" {
			if k := strings.ToLower(spec.Kind); k != "" && k != vault.KindLogin {
				return "Not saved: from_page and add_to are for a login; give an api key's or card's fields by name."
			}
			spec.Kind = vault.KindLogin
		}
		if in.FromPage { // the form asks what the browser's page asks (pure_signin.go)
			p, err := signinPageFields(ctx)
			if err != nil {
				return "Not shown: couldn't read the browser's page (" + err.Error() + "). Give the fields by name instead."
			}
			fields, code := loginFromPage(p)
			if len(fields) == 0 && len(p.Ways) > 0 && !code {
				fields = []vault.Field{{Name: "email"}, {Name: "password"}} // only "Continue with …" buttons: ask how first
			}
			in.Ways = append(in.Ways, p.Ways...)
			if len(fields) == 0 {
				where := strings.TrimPrefix(strings.TrimPrefix(p.Page, "https://"), "http://")
				if code {
					return "Not saved: the browser's page (" + where + ") asks only for a one-time code, and codes aren't kept."
				}
				return "Not shown: the browser's page (" + where + ") asks for nothing a login keeps."
			}
			spec.Fields = fields
			if h := pageHost(p.Page); h != "" && len(spec.Hosts) == 0 {
				spec.Hosts = []string{h}
			}
		}
		list := v.ListFor(vault.AgentArgus)
		if in.AddTo == "" && !in.Another && strings.EqualFold(spec.Kind, vault.KindLogin) {
			// A sign-in in a browser profile: only the logins used in this profile count as already saved, and a site
			// whose logins all belong to other profiles asks the user which to use here (secrets_profiles.go).
			if prof, ok := notableProfile(ctx); ok {
				mine, others := loginsForProfile(list, spec, prof)
				if _, has := vault.Existing(mine, spec); !has && len(others) > 0 {
					return profileChoice(prof, spec, others)
				}
				list = mine
			}
		}
		if in.AddTo == "" && !in.Another {
			if old, ok := vault.Existing(list, spec); ok {
				if old.Kind != vault.KindLogin || len(spec.Fields) == 0 || !lacksField(old, spec.Fields) {
					return secretAlready(old)
				}
				in.AddTo = old.ID // the same login, one more page of its sign-in: add to it, don't make a second
			}
		}
		if in.AddTo != "" {
			o, err := a.askAddFields(ctx, in.AddTo, spec.Fields, spec.Purpose, vault.AgentArgus, conv)
			if err == nil && o.Saved {
				a.noteLoginProfile(ctx, o.Secret.ID)
			}
			return secretOutcome(o, err, false)
		}
		var via []string
		if strings.EqualFold(spec.Kind, vault.KindLogin) {
			via = signinVia(in.Ways)
		}
		o, err := a.askSecretVia(ctx, spec, via, vault.AgentArgus, conv)
		if err == nil && o.Saved && strings.EqualFold(o.Secret.Kind, vault.KindLogin) {
			a.noteLoginProfile(ctx, o.Secret.ID)
		}
		return secretOutcome(o, err, false) + viaLine(o, spec)
	case pureUpdSecretName:
		if a.workMode() == "plan" { // Plan changes nothing on disk, the keychain included
			return "Not saved: Plan mode."
		}
		old, ok := v.Get(strings.TrimSpace(in.ID))
		if !ok {
			return "Not saved: there is no saved secret " + fmt.Sprintf("%q", in.ID) + ". " + pureListSecretName + " shows the ids."
		}
		if t := strings.ToLower(strings.TrimSpace(firstNonEmpty(in.Type, in.Kind))); t != "" && t != old.Kind {
			if t != vault.KindLogin {
				return "Not changed: a secret can only be saved again as a login for now."
			}
			detail := old.Title + " · saved as " + old.Kind
			if old.Preview != "" {
				detail += " · " + old.Preview
			}
			if !a.pureConfirmCard(ctx, "Save this as a "+t+"?", detail, "It looks like a sign-in saved under another type. Argus moves its values into a "+t+" so it finds it for sign-ins; it still never sees them.") {
				if ctx.Err() != nil {
					return "Not changed: the turn was stopped."
				}
				return "Not changed: the user kept it as " + old.Kind + "."
			}
			now, err := v.Retype(old.ID, t, in.Hosts)
			if err != nil {
				return "Not changed: " + err.Error() + "."
			}
			return "Saved " + now.Title + " again as a " + now.Kind + " (" + now.ID + "). " + secretLine(now) + " Type it with {{secret:" + now.ID + ".username}} and {{secret:" + now.ID + ".password}}."
		}
		p := vault.Patch{}
		if in.Title != "" {
			p.Title = &in.Title
		}
		if in.Purpose != "" {
			p.Purpose = &in.Purpose
		}
		if in.Scope != "" {
			p.Scope = &in.Scope
		}
		if in.Allow != nil {
			p.Allow = &in.Allow
		}
		if p != (vault.Patch{}) {
			if _, err := v.Update(old.ID, p); err != nil {
				return "Not saved: " + err.Error() + "."
			}
		}
		if in.NewValue {
			conv := ""
			if s != nil {
				conv = s.id
			}
			o, err := a.askSecret(ctx, vault.Secret{}, old.ID, vault.AgentArgus, conv)
			return secretOutcome(o, err, true)
		}
		if p == (vault.Patch{}) {
			return "Not saved: nothing to change. Give a title, purpose, scope, allow, type, or new_value true."
		}
		now, _ := v.Get(old.ID)
		return "Updated " + now.Title + " (" + now.ID + "). " + secretAccess(now)
	case pureRmSecretName:
		if a.workMode() == "plan" {
			return "Not removed: Plan mode."
		}
		old, ok := v.Get(strings.TrimSpace(in.ID))
		if !ok {
			return "Not removed: there is no saved secret " + fmt.Sprintf("%q", in.ID) + "."
		}
		detail := old.Title + " · " + old.Kind
		if old.Preview != "" {
			detail += " · " + old.Preview
		}
		if !a.pureConfirmCard(ctx, "Delete this saved secret?", detail, "It is removed from your keychain. Anything that uses it stops working.") {
			if ctx.Err() != nil {
				return "Not removed: the turn was stopped."
			}
			return "Not removed: the user kept it."
		}
		if err := v.Delete(old.ID); err != nil {
			return "Not removed: " + err.Error() + "."
		}
		return "Deleted " + old.Title + " (" + old.ID + ") from the keychain."
	}
	return "Not run: there is no tool called " + c.Function.Name + "."
}

// lacksField: old has none of some field asked for.
func lacksField(old vault.Secret, asked []vault.Field) bool {
	have := map[string]bool{}
	for _, f := range old.Fields {
		have[f.Name] = true
	}
	for _, f := range asked {
		if !have[f.Name] {
			return true
		}
	}
	return false
}

// secretAlready answers a request_secret that would repeat a saved secret (vault.Existing): no second form, no
// second copy. The model uses the saved one, replaces its value in place, or asks for another account on purpose.
func secretAlready(old vault.Secret) string {
	return "No form shown: " + old.Title + " (" + old.Kind + ") is already saved as secret " + old.ID + ". " + secretLine(old) + " " +
		"Use it as {{secret:" + old.ID + "." + vault.Primary(old) + "}}" + func() string {
		if old.Kind == vault.KindLogin {
			return " (and {{secret:" + old.ID + ".username}})"
		}
		return ""
	}() + ". If it's wrong or out of date, " + pureUpdSecretName + " with id " + old.ID + " and new_value true replaces it in place. " +
		"Only if the user says this is a second, different account or key, call " + pureReqSecretName + " again with another true."
}

func secretOutcome(o vault.Outcome, err error, replaced bool) string {
	switch {
	case errors.Is(err, vault.ErrLocked):
		return "Not saved: " + err.Error() + "."
	case errors.Is(err, context.Canceled):
		return "Not saved: the turn was stopped before the form was filled in."
	case errors.Is(err, context.DeadlineExceeded):
		return "Not saved: the form waited " + fmt.Sprint(int(secretFormWait.Minutes())) + " minutes with no answer and closed."
	case err != nil:
		return "Not saved: " + err.Error() + "."
	case o.Cancelled || !o.Saved:
		return "Not saved: the user closed the form without saving."
	}
	sec := o.Secret
	verb := "Saved"
	if replaced {
		verb = "Replaced the value of"
	}
	return verb + " " + sec.Title + " (" + sec.Kind + ") as secret " + sec.ID + ". " + secretLine(sec) + " " +
		"Values are filled in when a tool runs: {{secret:" + sec.ID + "." + vault.Primary(sec) + "}} in run_shell (as an environment variable), http_request or browser_type's text; in run_code read " + vault.EnvName(sec.ID, vault.Primary(sec)) + ". You never see the value."
}

// viaLine tells the model how the user signs in when the form asked: with a provider, the site's own button is the
// way in, and the saved login is the provider's.
func viaLine(o vault.Outcome, spec vault.Secret) string {
	pv, ok := signinProviders[o.Via]
	if !o.Saved || !ok {
		return ""
	}
	site := firstNonEmpty(strings.Join(spec.Hosts, ", "), "the site")
	return " The user signs in to " + site + " with " + pv.Name + ": click the page's " + pv.Name + " button, and when " + pv.Name + "'s own sign-in page asks, type this login's fields there (" + pv.Host + " only)."
}

// secretLine is one secret's facts: preview, fields, hosts and who may use it.
func secretLine(s vault.Secret) string {
	var f []string
	for _, x := range s.Fields {
		kind := ""
		if x.Secret {
			kind = ", secret"
		}
		f = append(f, x.Name+" ("+vault.EnvName(s.ID, x.Name)+kind+")")
	}
	line := ""
	if s.Preview != "" {
		line = "Preview: " + s.Preview + ". "
	}
	line += "Fields: " + strings.Join(f, "; ") + "."
	if len(s.Hosts) > 0 {
		line += " Only sent to " + strings.Join(s.Hosts, ", ") + "."
	}
	return line + profilesLine(s) + " " + secretAccess(s)
}

func secretAccess(s vault.Secret) string {
	switch {
	case s.Scope == vault.ScopePrivate:
		return "Private to Argus's chat."
	case len(s.Allow) > 0:
		return "Shared with " + strings.Join(s.Allow, ", ") + "."
	}
	return "Shared with the team."
}

// secretList is list_secrets' answer for one agent.
func secretList(l []vault.Secret) string {
	if len(l) == 0 {
		return "No saved secrets yet. request_secret shows the user a form for one."
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d saved secret", len(l))
	if len(l) != 1 {
		b.WriteString("s")
	}
	b.WriteString(" (values are never shown; use {{secret:<id>.<field>}} or the environment variable):\n")
	for _, s := range l {
		fmt.Fprintf(&b, "- %s · %s · id %s", s.Title, s.Kind, s.ID)
		if s.Purpose != "" {
			b.WriteString(" · " + s.Purpose)
		}
		b.WriteString("\n  " + secretLine(s) + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// ---------------- filling references for every pure call ----------------

// pureCall runs one call with saved secrets filled in and every result scrubbed. A call that names no secret runs
// as before (its result is still scrubbed: a command can print a stored value it was never given).
func (a *App) pureCall(ctx context.Context, s *session, c llm.ToolCall) string {
	if isPureSecret(c.Function.Name) {
		return a.pureSecretRun(ctx, s, c)
	}
	if !tools.HasSecretRef(c.Function.Arguments) {
		return a.scrubSecrets(a.pureRun(ctx, s, c))
	}
	shell := ""
	if e := a.tenv(s); e != nil && e.Shell != nil {
		shell = e.Shell.Kind()
	}
	r := vault.Request{Agent: vault.AgentArgus, Tool: c.Function.Name, Args: c.Function.Arguments, Shell: shell}
	if c.Function.Name == pureBTypeName {
		r.Host = browserHost()
	}
	v := a.secrets()
	f, err := v.Fill(r)
	if err != nil {
		return "Not run: " + v.Scrub(err.Error()) + "."
	}
	typed := c.Function.Arguments
	c.Function.Arguments = f.Args // the history keeps the call as the model wrote it; only this run sees the fill
	out := f.Scrub(v, a.pureRun(tools.WithEnv(ctx, f.Env), s, c))
	if c.Function.Name == pureBTypeName && !strings.HasPrefix(out, "Not ") {
		a.noteTypedProfiles(ctx, typed) // a login typed in a profile is that profile's too
	}
	return out
}

// signInHint is what a sign-in page's result adds (vault.SignInHint): the saved secrets that may be its sign-in.
func signInHint(page string, list []vault.Secret) string {
	if vault.IsGoogleSignIn(page) {
		if id, _ := detourInstance(); id != "" { // in the virtual desktop browser: a saved Google login may be typed
			return vault.SignInHint(page, list, pureUpdSecretName)
		}
		return googleSignInNote
	}
	return vault.SignInHint(page, list, pureUpdSecretName)
}

// googleSignInNote replaces the saved-secret list on Google's sign-in: Google refuses passwords typed in any
// embedded browser, so typing one only fails (and can lock the account for a while). Google's account is
// reached through the Google connector instead, which signs in in the user's own browser.
const googleSignInNote = "\nThis is Google's sign-in. Google refuses sign-in inside " + brand.NAME + "'s browser (it blocks embedded browsers), so don't type a Google password or a saved secret here, even one that looks like it. " +
	"For the user's YouTube (their channel, subscriptions, playlists, likes, liking, subscribing, adding to a playlist) or Gmail, use the Google connector: load its tools with connector_tools (group youtube or gmail). " +
	"If Google isn't connected, call suggest_connector with connector google: it signs in in the user's own browser, and " + brand.NAME + " never sees the password. " +
	"A signed-in youtube.com tab needs the user's own browser; say so in one line if that's what they want."
