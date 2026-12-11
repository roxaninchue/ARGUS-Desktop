package vault

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

// Ref matches {{secret:<id>}} and {{secret:<id>.<field>}} (spaces inside the braces allowed). Models often write
// {{secret.<id>.<field>}} with a dot after "secret"; that is read the same way, so the placeholder is never typed
// into a page as literal text.
var Ref = regexp.MustCompile(`\{\{\s*secret[:.]([a-z0-9_]{1,40})(?:\.([a-z][a-z0-9_]{0,31}))?\s*\}\}`)

// EnvPrefix starts every secret's environment variable.
const EnvPrefix = "ARGUS_SECRET_"

var envRe = regexp.MustCompile(`ARGUS_SECRET_[A-Z0-9_]+`)

// EnvName is a field's environment variable: ARGUS_SECRET_GITLAB_ACCESS_TOKEN_3F9A_KEY.
func EnvName(id, field string) string {
	return EnvPrefix + strings.ToUpper(id) + "_" + strings.ToUpper(field)
}

// HasRef reports whether text mentions a secret, by placeholder or by its environment variable.
func HasRef(text string) bool {
	return strings.Contains(text, "{{") && Ref.MatchString(text) || strings.Contains(text, EnvPrefix)
}

// How a tool takes a secret.
const (
	modeShell   = "shell"   // placeholder -> environment variable reference; the process gets the variable
	modeCode    = "code"    // the code reads the environment variable; placeholders are refused
	modeLiteral = "literal" // the value goes in place, after the host check (HTTP, the browser's type action)
)

// toolModes are the tools that can take a secret. Anything else is refused, so a value never lands in a
// file, a memory line, a message or a tool this package doesn't know.
var toolModes = map[string]string{
	"run_shell": modeShell, "job_input": modeShell,
	"run_code":     modeCode,
	"http_request": modeLiteral, "fetch_page": modeLiteral, "download_file": modeLiteral, "browser": modeLiteral,
	// The built-in browser's own typing tool: the value is typed into the page's field after the host check against
	// the open page (Request.Host), and never comes back to the model (results are scrubbed).
	"browser_type": modeLiteral,
}

// Usable lists the tools Fill accepts references in (for docs and messages).
func Usable() []string {
	out := make([]string, 0, len(toolModes))
	for k := range toolModes {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Request is one tool call to fill.
type Request struct {
	Agent string // "argus" or "bot:<id>"
	Tool  string
	Args  string // the call's raw JSON arguments
	Shell string // run_shell's shell kind: bash, zsh, sh, pwsh, powershell
	// Host is the site a literal value would go to when the arguments don't say (the browser's open page).
	Host string
}

// Filled is a call ready to run.
type Filled struct {
	Args  string   // arguments with references resolved for the tool (no value inside for shell tools)
	Env   []string // NAME=value pairs for the process
	Used  []string // secret ids used
	vals  []string
	names map[string]string // value -> "[secret id.field]"
}

// Scrub hides the values this call used (any length), then every stored value.
func (f *Filled) Scrub(v *Vault, s string) string {
	if f != nil {
		s = replaceAll(s, f.vals, f.names)
	}
	if v != nil {
		s = v.Scrub(s)
	}
	return s
}

type use struct {
	s     Secret
	field string
	value string
}

// Fill resolves every secret reference in a call. A call with no reference comes back as it is (Used empty).
// Every refusal is an error whose text can go straight back to the model: it never holds a value.
func (v *Vault) Fill(r Request) (*Filled, error) {
	out := &Filled{Args: r.Args, names: map[string]string{}}
	if !HasRef(r.Args) {
		return out, nil
	}
	mode, ok := toolModes[r.Tool]
	if !ok {
		return nil, fmt.Errorf("saved secrets can't be used in %s. They work in %s: a terminal command or code gets them as environment variables, an HTTP request or the browser gets the value where the placeholder is", r.Tool, strings.Join(Usable(), ", "))
	}
	if v.locked() {
		return nil, ErrLocked
	}
	secrets := map[string]Secret{}
	for _, s := range v.List() {
		secrets[s.ID] = s
	}
	resolve := func(id, field string) (use, error) {
		s, ok := secrets[id]
		if !ok {
			return use{}, fmt.Errorf("there is no saved secret %q; list_secrets shows the ids", id)
		}
		if !Allowed(s, r.Agent) {
			return use{}, fmt.Errorf("%q (%s) isn't shared with you; the user can allow it in Settings › Secrets", s.Title, id)
		}
		if field == "" {
			field = Primary(s)
		}
		known := false
		for _, f := range s.Fields {
			known = known || f.Name == field
		}
		if !known {
			names := make([]string, 0, len(s.Fields))
			for _, f := range s.Fields {
				names = append(names, f.Name)
			}
			return use{}, fmt.Errorf("%s has no field %q (it has %s)", id, field, strings.Join(names, ", "))
		}
		v.mu.Lock()
		val := v.valuesLocked(id)[field]
		v.mu.Unlock()
		if val == "" {
			return use{}, fmt.Errorf("%s.%s is empty or missing from the keychain; ask the user to save it again", id, field)
		}
		return use{s: s, field: field, value: val}, nil
	}
	// Environment variables named outright: ARGUS_SECRET_<ID>_<FIELD>.
	envNames := map[string]string{} // ENV -> id.field
	for _, s := range secrets {
		for _, f := range s.Fields {
			envNames[EnvName(s.ID, f.Name)] = s.ID + "." + f.Name
		}
	}
	var uses []use
	var firstErr error
	add := func(u use) {
		for _, x := range uses {
			if x.s.ID == u.s.ID && x.field == u.field {
				return
			}
		}
		uses = append(uses, u)
	}
	args := Ref.ReplaceAllStringFunc(r.Args, func(m string) string {
		sm := Ref.FindStringSubmatch(m)
		u, err := resolve(sm[1], sm[2])
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			return m
		}
		add(u)
		switch mode {
		case modeShell:
			return envRef(r.Shell, EnvName(u.s.ID, u.field))
		case modeCode:
			if firstErr == nil {
				firstErr = fmt.Errorf("in run_code, read the value from the environment variable %s (os.environ in Python, process.env in Node.js, os.Getenv in Go) instead of a placeholder", EnvName(u.s.ID, u.field))
			}
			return m
		}
		return jsonInner(u.value)
	})
	if firstErr != nil {
		return nil, firstErr
	}
	if mode != modeLiteral {
		for _, name := range envRe.FindAllString(args, -1) {
			ref, ok := envNames[name]
			if !ok {
				continue
			}
			id, field, _ := strings.Cut(ref, ".")
			u, err := resolve(id, field)
			if err != nil {
				return nil, err
			}
			add(u)
		}
	}
	if mode == modeLiteral && len(uses) > 0 {
		host := r.Host
		var m map[string]any
		if json.Unmarshal([]byte(r.Args), &m) == nil {
			for _, k := range []string{"url", "uri"} {
				if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
					host = hostOf(s)
				}
			}
			if r.Tool == "browser" {
				act, _ := m["action"].(string)
				if act != "type" {
					return nil, errors.New("in the browser a saved secret can only be typed into a field: action \"type\" with the placeholder as text")
				}
			}
		}
		for _, u := range uses {
			if !HostAllowed(u.s.Hosts, host) {
				if host == "" {
					return nil, fmt.Errorf("%q may only be sent to %s, and it isn't clear where this goes", u.s.Title, strings.Join(u.s.Hosts, ", "))
				}
				return nil, fmt.Errorf("%q may only be sent to %s, not %s", u.s.Title, strings.Join(u.s.Hosts, ", "), host)
			}
		}
	}
	out.Args = args
	for _, u := range uses {
		out.Used = append(out.Used, u.s.ID)
		label := "[secret " + u.s.ID + "." + u.field + "]"
		out.vals = append(out.vals, u.value)
		out.names[u.value] = label
		if mode != modeLiteral {
			out.Env = append(out.Env, EnvName(u.s.ID, u.field)+"="+u.value)
		}
	}
	v.noteUse(dedupe(out.Used), r.Agent)
	return out, nil
}

// envRef is how the shell reads a variable. Double quotes keep it one word with spaces in the value.
func envRef(shell, name string) string {
	switch shell {
	case "pwsh", "powershell":
		return "$env:" + name
	}
	return "${" + name + "}"
}

// jsonInner is a value as it sits inside a JSON string (the placeholder was inside one).
func jsonInner(s string) string {
	b, _ := json.Marshal(s)
	return string(b[1 : len(b)-1])
}

func hostOf(raw string) string {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// HostAllowed: no hosts set means any; otherwise host must be one of them or under one (api.gitlab.com
// under gitlab.com).
func HostAllowed(hosts []string, host string) bool {
	if len(hosts) == 0 {
		return true
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "" {
		return false
	}
	for _, h := range hosts {
		if host == h || strings.HasSuffix(host, "."+h) {
			return true
		}
	}
	return false
}

// ---------------- scrubbing ----------------

// scrubMin: shorter stored values are only scrubbed from the calls that used them (a 3-digit CVC would
// otherwise blank every "123" in every output).
const scrubMin = 6

// Scrub replaces every stored secret value in s, and its common encodings (JSON-escaped, URL-encoded,
// base64, each line of a private key), with "[secret <id>.<field>]". It reads the keychain once per
// secret and keeps the values in memory.
func (v *Vault) Scrub(s string) string {
	if v == nil || s == "" {
		return s
	}
	list := v.List()
	if len(list) == 0 {
		return s
	}
	var vals []string
	names := map[string]string{}
	v.mu.Lock()
	for _, sec := range list {
		m := v.valuesLocked(sec.ID)
		for _, f := range sec.Fields {
			if !f.Secret {
				continue
			}
			val := strings.TrimSpace(m[f.Name])
			if len(val) < scrubMin {
				continue
			}
			vals = append(vals, val)
			names[val] = "[secret " + sec.ID + "." + f.Name + "]"
		}
	}
	v.mu.Unlock()
	return replaceAll(s, vals, names)
}

func replaceAll(s string, vals []string, names map[string]string) string {
	type pair struct{ from, to string }
	var ps []pair
	for _, val := range vals {
		label := names[val]
		t := strings.TrimSpace(val)
		if t == "" {
			continue
		}
		forms := []string{t, jsonInner(t), url.QueryEscape(t), url.PathEscape(t),
			base64.StdEncoding.EncodeToString([]byte(t)), base64.RawURLEncoding.EncodeToString([]byte(t))}
		if strings.Contains(t, "\n") {
			for _, line := range strings.Split(t, "\n") {
				if l := strings.TrimSpace(line); len(l) >= 16 && !strings.HasPrefix(l, "-----") {
					forms = append(forms, l)
				}
			}
		}
		for _, f := range forms {
			if len(f) >= 3 || f == t {
				ps = append(ps, pair{f, label})
			}
		}
	}
	// Longest first, so a value inside a longer one doesn't leave the rest of it behind.
	sort.SliceStable(ps, func(i, j int) bool { return len(ps[i].from) > len(ps[j].from) })
	for _, p := range ps {
		if strings.Contains(s, p.from) {
			s = strings.ReplaceAll(s, p.from, p.to)
		}
	}
	return s
}

// Forget drops the values kept in memory (the app locked, or a secret changed elsewhere).
func (v *Vault) Forget() {
	v.mu.Lock()
	v.cache = nil
	v.mu.Unlock()
}

func dedupe(l []string) []string {
	var out []string
	for _, x := range l {
		if !contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}
