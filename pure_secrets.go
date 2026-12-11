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
	fields := map[string]any{"type": "array", "description": "For type custom: the fields, each {name, label, secret}. For type login: the fields the sign-in asks for, by name: username, email, phone, password, pin, otp_secret, recovery_code, url (default username, password, url)",
		"items": map[string]any{"type": "object", "properties": map[string]any{"name": str("lower_snake_case"), "label": str("What the user sees"), "secret": boolSchema("Masked and never shown")}}}
	strs := func(desc string) map[string]any {
		return map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": desc}
	}
	return []llm.Tool{
		pureTool(pureReqSecretName, "Show the user a secure form for a credential and wait until they save it. The values go from the form to the system keychain; you get back only the secret's id, its fields and a preview (last 4, a username), not the values. "+
			"Use a saved secret as {{secret:<id>.<field>}} in run_shell or http_request, or in browser_type's text; in run_code read its environment variable. It is filled in when the tool runs.",
			map[string]any{
				"type":      map[string]any{"type": "string", "enum": vault.Kinds, "description": "api_key (one key or token), login (username, password, site), card, oauth (client id and secret), ssh_key, custom"},
				"title":     str("A few words, e.g. \"GitLab access token\""),
				"purpose":   str("One short line on what it's for, e.g. \"Your GitLab personal access token for work.\""),
				"service":   str("The service, e.g. gitlab, github, stripe"),
				"hosts":     strs("Hosts the value may be sent to, e.g. [\"gitlab.com\"]"),
				"scope":     map[string]any{"type": "string", "enum": []string{vault.ScopeTeam, vault.ScopePrivate}, "description": "team (default: Argus and the user's bots) or private (only this chat)"},
				"fields":    fields,
				"from_page": boolSchema("Only for type login: the form's fields are the ones the browser's current page asks for (email, username, phone, password, pin)"),
				"add_to":    str("Only for type login: a saved login's id. The form asks only for the fields it doesn't have yet, and they are added to it"),
			}, "type", "title", "purpose"),
		pureTool(pureListSecretName, "List the saved secrets you can use: id, type, title, purpose, fields with their placeholders and environment variables, preview. Values are not included.",
			map[string]any{}),
		pureTool(pureUpdSecretName, "Rename a saved secret, change its purpose or who may use it, or (new_value true) show the user a fresh form to replace its value.",
			map[string]any{"id": str("The secret's id"), "title": str("New title"), "purpose": str("New purpose"),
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
	Fields   json.RawMessage `json:"fields"` // names or {name, label, secret} objects (secretFieldsArg)
	FromPage bool            `json:"from_page"`
	AddTo    string          `json:"add_to"`
	ID       string          `json:"id"`
	Allow    []string        `json:"allow"`
	NewValue bool            `json:"new_value"`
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
		login := in.AddTo != "" || in.FromPage
		if login && spec.Kind == "" {
			spec.Kind = vault.KindLogin
		}
		if n, _ := vault.Normalize(vault.Secret{Kind: spec.Kind, Title: "x"}); login && n.Kind != vault.KindLogin {
			return "Not saved: from_page and add_to are for a login, not " + spec.Kind + "."
		}
		code := false
		if in.FromPage { // Unreleased: the form asks what the page asks (pure_signin.go)
			p, err := signinPageFields(ctx)
			if err != nil {
				return "Not saved: the browser's page couldn't be read: " + pureBrowserErr(err.Error())
			}
			spec.Fields, code = loginFromPage(p)
			if len(spec.Fields) == 0 && code {
				return "Not saved: the browser's page (" + browserShortURL(p.Page) + ") asks only for a one-time code, and codes aren't kept."
			}
			if len(spec.Fields) == 0 {
				return "Not saved: the browser's page (" + browserShortURL(p.Page) + ") asks for no sign-in field."
			}
			if spec.Service == "" {
				spec.Service = strings.Split(strings.TrimPrefix(pageHost(p.Page), "www."), ".")[0]
			}
		}
		var o vault.Outcome
		var err error
		if in.AddTo != "" {
			o, err = a.askAddFields(ctx, strings.TrimSpace(in.AddTo), spec.Fields, spec.Purpose, vault.AgentArgus, conv)
		} else {
			o, err = a.askSecret(ctx, spec, "", vault.AgentArgus, conv)
		}
		out := secretOutcome(o, err, false)
		if code && o.Saved {
			out += " The page also asks for a one-time code, which isn't kept."
		}
		return out
	case pureUpdSecretName:
		old, ok := v.Get(strings.TrimSpace(in.ID))
		if !ok {
			return "Not saved: there is no saved secret " + fmt.Sprintf("%q", in.ID) + ". " + pureListSecretName + " shows the ids."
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
			return "Not saved: nothing to change. Give a title, purpose, scope, allow, or new_value true."
		}
		now, _ := v.Get(old.ID)
		return "Updated " + now.Title + " (" + now.ID + "). " + secretAccess(now)
	case pureRmSecretName:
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
	return line + " " + secretAccess(s)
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
	c.Function.Arguments = f.Args // the history keeps the call as the model wrote it; only this run sees the fill
	return f.Scrub(v, a.pureRun(tools.WithEnv(ctx, f.Env), s, c))
}
