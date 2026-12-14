package main

// save_secret (Unreleased): the agent saves a secret it already holds (a login it signed in with, an API key, a
// client id and secret it was given) straight into the keychain, so the user doesn't type it again on a form.
//
//   - The values go to the same store the secure form saves to (vault.Save), with the same host restriction: a login
//     is only ever sent to its host.
//   - They never come back: the call's arguments are sealed as soon as the model's reply is read (vault.SealFor), so
//     the history, the tool events, the trace and the next request to the model hold only the field names; the
//     result says "Saved <label>, only sent to <host>" or "Not saved: <reason>". A seal is good only for the turn
//     and call it was made in.
//   - The host is one site: never a public suffix ("co.uk", "github.io") or localhost.
//   - A save that replaces a saved secret (the same label, or the same site and account, which the vault would fold
//     it into) says so on the card, with the old secret's kind and hosts and the hosts that will be saved; it keeps
//     the old kind, scope and access, and never replaces a card or an SSH key. Any other save is a new secret.
//   - The user says yes first, on a card that asks in every mode, Full access included (Argus_Loop.md Invariant 7's
//     floor, next to permanent deletes and publishing). A no, Stop, or no answer in floorWait is "Not saved".

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/vault"
	"golang.org/x/net/publicsuffix"
)

const pureSaveSecretName = vault.SaveToolName

// secretMask stands for every secret value on the card: the same length whatever the value.
const secretMask = "••••••••"

func pureSaveSecretTool() llm.Tool {
	strs := func(desc string) map[string]any {
		return map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": desc}
	}
	return pureTool(pureSaveSecretName, "Save a secret you already hold (a login you signed in with, an API key or token, a client id and secret the user gave you) to the user's keychain, so they don't have to type it into a form. "+
		"The user confirms on a card first, in every mode. The values are taken out of this call as soon as it is sent and don't come back: the result says whether it was saved, and its id. "+
		"A saved one works as {{secret:<id>.<field>}}, like a secret from "+pureReqSecretName+". A value you don't hold comes from "+pureReqSecretName+"'s form instead.",
		map[string]any{
			"label":   str("What the user sees, e.g. \"Kitani AI login\" or \"GitHub OAuth app\""),
			"kind":    map[string]any{"type": "string", "enum": []string{"login", "api_key", "multi"}, "description": "login (username or email, password, …), api_key (one key or token), multi (several named values, e.g. client_id and client_secret)"},
			"host":    str("The site's plain hostname, e.g. \"kitani.ai\" (no https://, path or port). Required for a login: it is only sent there"),
			"values":  map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": "The values by field name. login: username (or email, phone) and password (or pin); api_key: {\"key\": …}; multi: any lower_snake_case names"},
			"plain":   strs("multi only: the fields that aren't secret (e.g. [\"client_id\"]); every other field is masked and scrubbed"),
			"purpose": str("One short line on what it's for"),
			"service": str("The service, e.g. github, gitlab, stripe"),
		}, "label", "kind", "values")
}

// hostnameRe is a plain hostname: labels of letters, digits and hyphens, at least one dot.
var hostnameRe = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,61}[a-z0-9]$`)

// plainHost is the host lower-cased, or "" when it is not a plain hostname (a URL, a path, a port, a wildcard, an
// IP, localhost).
func plainHost(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	if len(h) <= 253 && hostnameRe.MatchString(h) {
		return h
	}
	return ""
}

// siteHost reports whether a plain host names one site: it has a registrable domain (eTLD+1) and is not itself a
// public suffix ("co.uk", "github.io"), which HostAllowed would match every site under.
func siteHost(h string) bool {
	if h == "" || h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return false
	}
	reg, err := publicsuffix.EffectiveTLDPlusOne(h)
	if err != nil || reg == "" {
		return false
	}
	suffix, _ := publicsuffix.PublicSuffix(h)
	return suffix != h
}

type saveSecretArgs struct {
	Label   string   `json:"label"`
	Name    string   `json:"name"`
	Title   string   `json:"title"`
	Kind    string   `json:"kind"`
	Type    string   `json:"type"`
	Host    string   `json:"host"`
	Hosts   []string `json:"hosts"`
	Values  string   `json:"values"` // sealed by the time it is read: "sealed:<ref>"
	Plain   []string `json:"plain"`
	Purpose string   `json:"purpose"`
	Service string   `json:"service"`
}

// saveSecretKind maps the tool's kinds onto the vault's.
func saveSecretKind(k string) string {
	switch strings.ToLower(strings.TrimSpace(k)) {
	case "login", "password", "credentials", "account":
		return vault.KindLogin
	case "api_key", "apikey", "key", "token", "access_token":
		return vault.KindAPIKey
	case "multi", "custom", "multiple":
		return vault.KindCustom
	}
	return ""
}

func saveSecretKindWord(k string) string {
	switch k {
	case vault.KindLogin:
		return "login"
	case vault.KindAPIKey:
		return "API key"
	case vault.KindCard:
		return "card"
	case vault.KindSSH:
		return "SSH key"
	case vault.KindOAuth:
		return "OAuth client"
	}
	return "multi-value secret"
}

// pureSaveSecret runs save_secret. Nothing it returns holds a value.
func (a *App) pureSaveSecret(ctx context.Context, s *session, c llm.ToolCall) string {
	if a.workMode() == "plan" {
		return "Not saved: Plan mode changes nothing, the keychain included."
	}
	rest, raw, ok := vault.SplitValues(c.Function.Arguments)
	if !ok {
		return "Not saved: the call's arguments can't be read. Call " + pureSaveSecretName + " again with a complete JSON object."
	}
	var in saveSecretArgs
	rb, _ := json.Marshal(rest)
	_ = json.Unmarshal(rb, &in)
	if strings.HasPrefix(in.Values, vault.SealPrefix) {
		// Sealed when the model's reply was read: only this turn's own call gets them back (vault.TakeSealed).
		owner, callID := vault.SealCallFrom(ctx)
		sealed, ok := vault.TakeSealed(in.Values, owner, callID)
		if !ok {
			return "Not saved: the call's values are gone (they are used once, by the call they came with). Call " + pureSaveSecretName + " again with the values."
		}
		for k, x := range raw { // values beside the ref that the seal didn't take (a call that reached us unsealed)
			if _, has := sealed[k]; !has {
				sealed[k] = x
			}
		}
		raw = sealed
	}
	for _, x := range raw {
		if vault.HasRef(x) {
			return "Not saved: give the value itself, not a {{secret:…}} reference (a saved secret stays where it is)."
		}
	}
	label := strings.TrimSpace(firstNonEmpty(in.Label, firstNonEmpty(in.Name, in.Title)))
	if label == "" {
		return "Not saved: give a label, e.g. \"Kitani AI login\"."
	}
	kind := saveSecretKind(firstNonEmpty(in.Kind, in.Type))
	if kind == "" {
		return "Not saved: kind must be login, api_key or multi."
	}
	var hosts []string
	for _, h := range append([]string{in.Host}, in.Hosts...) {
		if strings.TrimSpace(h) == "" {
			continue
		}
		p := plainHost(h)
		if p == "" {
			return fmt.Sprintf("Not saved: %q is not a plain hostname. Give just the host, e.g. \"kitani.ai\" (no https://, path, port, wildcard, IP or localhost).", clipStr(strings.TrimSpace(h), 80))
		}
		if !siteHost(p) {
			return fmt.Sprintf("Not saved: %q is a public suffix that many sites share, not one site. Give the site's own host, e.g. \"kitani.ai\".", clipStr(p, 80))
		}
		if !contains(hosts, p) {
			hosts = append(hosts, p)
		}
	}
	vals := map[string]string{}
	var fields []vault.Field
	switch kind {
	case vault.KindLogin:
		var asked []vault.Field
		for k, v := range raw {
			n := vault.LoginFieldName(k)
			if n == "" {
				return fmt.Sprintf("Not saved: a login has no field %q (it can have %s).", clipStr(k, 40), strings.Join(vault.LoginFieldNames, ", "))
			}
			if strings.TrimSpace(v) == "" {
				continue
			}
			vals[n] = v
			asked = append(asked, vault.Field{Name: n})
		}
		var err error
		if fields, err = vault.FieldsFor(kind, asked); err != nil || len(asked) == 0 {
			return "Not saved: give the login's values, e.g. {\"username\": …, \"password\": …}."
		}
		hasSecret := false
		for _, f := range fields {
			hasSecret = hasSecret || f.Secret
		}
		if !hasSecret {
			return "Not saved: a login needs its password (or PIN)."
		}
	case vault.KindAPIKey:
		if len(raw) != 1 {
			return "Not saved: an api_key holds one value ({\"key\": …}); use kind multi for several."
		}
		for _, v := range raw {
			vals["key"] = v
		}
		fields, _ = vault.FieldsFor(kind, nil)
	default:
		plain := map[string]bool{}
		for _, p := range in.Plain {
			plain[strings.ToLower(strings.TrimSpace(p))] = true
		}
		names := make([]string, 0, len(raw))
		for k := range raw {
			names = append(names, k)
		}
		sort.Strings(names)
		var asked []vault.Field
		for _, k := range names {
			n := strings.ToLower(strings.TrimSpace(k))
			vals[n] = raw[k]
			asked = append(asked, vault.Field{Name: n, Secret: !plain[n]})
		}
		var err error
		if fields, err = vault.FieldsFor(kind, asked); err != nil {
			return "Not saved: " + err.Error() + "."
		}
	}
	if bad := vault.Validate(kind, fields, vals, time.Now()); len(bad) > 0 {
		var why []string
		for _, f := range fields {
			if m := bad[f.Name]; m != "" {
				why = append(why, f.Name+": "+m)
			}
		}
		return "Not saved: " + strings.Join(why, " ") // the vault's messages name fields, never values
	}
	spec, err := vault.Normalize(vault.Secret{Kind: kind, Title: label, Purpose: in.Purpose, Service: in.Service, Hosts: hosts, Fields: fields})
	if err != nil {
		return "Not saved: " + err.Error() + "."
	}
	v := a.secrets()
	old, replaces, why := saveSecretTarget(v, spec, vals)
	if why != "" {
		return why
	}
	// What Save will keep: a replaced secret keeps its id, scope and access (Allow); its hosts are the ones given,
	// joined with the old ones when it was found by site and account (Save's own fold), the old ones when none are
	// given. A new secret gets a fresh id, so Save never folds it into another one the card didn't name.
	final := hosts
	if replaces {
		spec.ID, spec.Scope, spec.Allow = old.ID, old.Scope, old.Allow
		switch {
		case len(hosts) == 0:
			final = append([]string(nil), old.Hosts...)
		case !strings.EqualFold(strings.TrimSpace(old.Title), strings.TrimSpace(spec.Title)):
			for _, h := range old.Hosts {
				if !contains(final, h) {
					final = append(final, h)
				}
			}
		}
		spec.Title = old.Title
		if len(final) > 0 {
			spec.Hosts = final
		} else {
			spec.Hosts = nil
		}
	} else {
		spec.ID = vault.NewID(spec.Title)
	}
	if kind == vault.KindLogin && len(final) == 0 {
		return "Not saved: a login needs its host (e.g. \"kitani.ai\"), so it is only ever sent there."
	}
	sentTo := "any site (no host given)"
	if len(final) > 0 {
		sentTo = strings.Join(final, ", ")
	}

	// The card: label, kind, the hosts it will be sent to, a login's username, what it replaces; every secret value
	// masked.
	rows := []map[string]string{{"label": "Label", "value": spec.Title}, {"label": "Kind", "value": saveSecretKindWord(kind)},
		{"label": "Only sent to", "value": sentTo}}
	parts := []string{spec.Title, saveSecretKindWord(kind)}
	if len(final) > 0 {
		parts = append(parts, "only sent to "+sentTo)
	}
	for _, f := range spec.Fields {
		val := secretMask
		if !f.Secret && (kind != vault.KindLogin || f.Name == "username" || f.Name == "email" || f.Name == "phone") {
			val = clipStr(strings.TrimSpace(vals[f.Name]), 48)
		}
		if val == "" {
			continue
		}
		rows = append(rows, map[string]string{"label": f.Label, "value": val, "secret": fmt.Sprint(f.Secret)})
		parts = append(parts, strings.ToLower(f.Label)+": "+val)
	}
	extra := map[string]any{"kind": "save_secret", "rows": rows, "yes": "Save", "no": "Not now"}
	replaced := ""
	if replaces {
		oldHosts := "any site"
		if len(old.Hosts) > 0 {
			oldHosts = strings.Join(old.Hosts, ", ")
		}
		replaced = "your saved " + old.Title + " (" + saveSecretKindWord(old.Kind) + ", " + oldHosts + ")"
		extra["replaces"] = "Replaces " + replaced
		parts = append(parts, "replaces "+replaced)
	}
	title := "Save " + spec.Title + "?"
	if replaces {
		title = "Replace " + spec.Title + "?"
	}
	because := brand.NAME + " keeps it in your keychain so you don't have to type it again"
	if len(final) > 0 {
		because += "; it is only ever sent to " + sentTo
	}
	switch yes, how := a.pureFloorCard(ctx, title, strings.Join(parts, " · "), because+".", extra); {
	case yes:
	case how == "stopped":
		return "Not saved: the turn was stopped before the user answered."
	case how == "expired":
		return fmt.Sprintf("Not saved: no answer in %d minutes, which counts as no.", int(floorWait.Minutes()))
	default:
		return "Not saved: the user said no."
	}
	if ctx.Err() != nil { // a yes that lands with Stop: Stop wins
		return "Not saved: the turn was stopped."
	}
	saved, bad, err := v.Save(spec, vals)
	if len(bad) > 0 {
		var why []string
		for n, m := range bad {
			why = append(why, n+": "+m)
		}
		sort.Strings(why)
		return "Not saved: " + strings.Join(why, " ")
	}
	if err != nil {
		return "Not saved: " + v.Scrub(err.Error()) + "."
	}
	out := "Saved " + saved.Title
	if len(saved.Hosts) > 0 {
		out += ", only sent to " + strings.Join(saved.Hosts, ", ")
	}
	if replaces {
		out += " (it replaced " + replaced + ")"
	}
	var refs []string
	for _, f := range saved.Fields {
		refs = append(refs, "{{secret:"+saved.ID+"."+f.Name+"}}")
	}
	return out + ". Secret id " + saved.ID + ": use " + strings.Join(refs, ", ") + "; the values are filled in when a tool runs and you never see them."
}

// saveSecretTarget is the saved secret a save_secret replaces: the same label, else the one Save itself would fold
// it into (vault.RepeatOf: the same kind, site or service, and account; subdomains and parents count as the same
// site). why is a refusal: a replacement that would change the secret's kind, replace a card or an SSH key, or
// replace a secret Argus can't use.
func saveSecretTarget(v *vault.Vault, spec vault.Secret, vals map[string]string) (old vault.Secret, replaces bool, why string) {
	mine := v.ListFor(vault.AgentArgus)
	for _, s := range mine {
		if strings.EqualFold(strings.TrimSpace(s.Title), strings.TrimSpace(spec.Title)) {
			old, replaces = s, true
			break
		}
	}
	if !replaces {
		old, replaces = v.RepeatOf(spec, vals)
	}
	if !replaces {
		return vault.Secret{}, false, ""
	}
	visible := false
	for _, s := range mine {
		visible = visible || s.ID == old.ID
	}
	switch {
	case !visible:
		return vault.Secret{}, false, "Not saved: it would replace a saved secret " + brand.NAME + " isn't allowed to use. The user can update it in Secrets."
	case old.Kind == vault.KindCard || old.Kind == vault.KindSSH:
		return vault.Secret{}, false, "Not saved: \"" + old.Title + "\" is a saved " + saveSecretKindWord(old.Kind) + ", which " + pureSaveSecretName + " never replaces. Use another label."
	case old.Kind != spec.Kind:
		return vault.Secret{}, false, "Not saved: \"" + old.Title + "\" is a saved " + saveSecretKindWord(old.Kind) + ", not a " + saveSecretKindWord(spec.Kind) + "; a replacement keeps its kind. Use another label, or the same kind."
	}
	return old, true, ""
}

// ---------------- the floor card ----------------

type floorAskerKey struct{}

// withFloorAsker routes a floor card to whoever runs the tool (a background agent's card, a bot's thread). Unlike
// withAsker's gate, a floor asker never approves by itself in Full access.
func withFloorAsker(ctx context.Context, f asker) context.Context {
	return context.WithValue(ctx, floorAskerKey{}, f)
}

func floorAskerFrom(ctx context.Context) asker {
	if ctx == nil {
		return nil
	}
	f, _ := ctx.Value(floorAskerKey{}).(asker)
	return f
}

// pureFloorCard asks the user on a card in every mode, Full access included, and waits at most floorWait. It returns
// yes, or why not: "no", "expired" (no answer in time) or "stopped" (Stop, or the app closing).
func (a *App) pureFloorCard(ctx context.Context, title, detail, why string, extra map[string]any) (bool, string) {
	if pureConfirmHook != nil { // tests
		if pureConfirmHook(detail) {
			return true, ""
		}
		return false, "no"
	}
	if a.approval() == "autopilot" {
		emit(a.ctx, "ap_floor", map[string]string{"title": title, "detail": detail, "why": why})
	}
	if f := floorAskerFrom(ctx); f != nil { // a background agent or a bot: its own card, which blocks only it
		fc, cancel := context.WithTimeout(ctx, floorWait)
		defer cancel()
		if f(fc, title, detail) {
			return true, ""
		}
		switch {
		case ctx.Err() != nil:
			return false, "stopped"
		case fc.Err() != nil:
			return false, "expired"
		}
		return false, "no"
	}
	id := newID()
	ch := make(chan int, 1)
	a.mu.Lock()
	if a.pending == nil {
		a.pending = map[string]chan int{}
	}
	a.pending[id] = ch
	a.mu.Unlock()
	defer func() { a.mu.Lock(); delete(a.pending, id); a.mu.Unlock() }()
	payload := map[string]any{"id": id, "title": title, "detail": detail, "why": why, "floor": true}
	for k, v := range extra {
		payload[k] = v
	}
	emit(a.ctx, "confirm", payload)
	a.needsYou(a.curID(), brand.NAME+" needs your OK", cardLine(title, detail))
	if confirmShown != nil {
		confirmShown(id)
	}
	t := time.NewTimer(floorWait)
	defer t.Stop()
	done := context.Background().Done()
	if a.ctx != nil {
		done = a.ctx.Done()
	}
	select {
	case v := <-ch:
		if v > 0 {
			return true, ""
		}
		if ctx.Err() != nil { // Stop answers every open card with 0 after cancelling the turn: that's not a no
			emit(a.ctx, "confirm_gone", map[string]any{"id": id})
			return false, "stopped"
		}
		return false, "no"
	case <-t.C:
		emit(a.ctx, "confirm_expired", map[string]any{"id": id})
		return false, "expired"
	case <-ctx.Done():
		emit(a.ctx, "confirm_gone", map[string]any{"id": id})
		return false, "stopped"
	case <-done:
		emit(a.ctx, "confirm_gone", map[string]any{"id": id})
		return false, "stopped"
	}
}

// askAgentWithin is a background agent's approval card with a limit: unanswered by then, it is a no.
func (a *App) askAgentWithin(ctx context.Context, handle, title, detail string, limit time.Duration) bool {
	c, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	return a.askAgentCtx(c, handle, title, detail)
}

// botAskWithin is a bot's approval card on its thread with a limit: unanswered by then, it is a no.
func (a *App) botAskWithin(ctx context.Context, id, title, detail string, limit time.Duration) bool {
	if ctx == nil {
		ctx = context.Background()
	}
	c, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	return a.botAsk(c, id, title, detail)
}
