package llm

// Models from installed agent CLIs ("harnesses"): Claude Code, Codex, Gemini CLI, OpenCode,
// and any agent that speaks ACP (the Agent Client Protocol), known or not.
//
// Argus stays the agent. A harness is only a model source: each step, Argus sends its own
// system prompt, the conversation and its own tool list; the harness runs one reply with its
// built-in tools switched off (or, where a CLI can't switch them off, in an empty folder with
// every permission refused), and Argus reads tool calls out of the reply text and runs them
// through its own tools, cards and checks. The user's subscription to that CLI pays for it;
// no key is stored in Argus.
//
// Each harness is a provider with id "cli-<name>" (config.IsHarness), registered at startup
// when its program is found.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/hidecmd"
)

// Harness kinds: how a program is driven.
const (
	KindClaude = "claude" // claude -p --output-format json --tools ""
	KindCodex  = "codex"  // codex exec … -o file
	KindGemini = "gemini" // gemini -p "" --output-format json
	KindACP    = "acp"    // any Agent Client Protocol agent over stdio
	KindPi     = "pi"     // pi -p --no-session --no-tools
	KindCrush  = "crush"  // crush run -q, in a folder whose crush.json turns its tools off
	KindCmd    = "cmd"    // a plain command: the prompt on stdin, the reply on stdout
	KindPerch  = "perch"  // perch run --json --mode ask --no-local-tools: its ACP mode can't list or pick models
)

// Harness is one installed agent CLI.
type Harness struct {
	ID     string            `json:"id"`   // "cli-claude"
	Name   string            `json:"name"` // "Claude Code"
	Kind   string            `json:"kind"`
	Path   string            `json:"path"`           // the program, resolved
	Args   []string          `json:"args,omitempty"` // launch arguments (ACP: what starts the agent, e.g. ["acp"])
	Env    map[string]string `json:"env,omitempty"`
	Models []string          `json:"models,omitempty"` // known model names; "" or "default" means the CLI's own default
	List   []string          `json:"-"`                // arguments that print the model list, one per line
	pre    []string          // arguments before everything else (tests run a helper this way)
}

// spec is a harness Argus knows how to find.
type spec struct {
	id, name, kind string
	bins           []string // program names to look for
	args           []string
	env            map[string]string
	models         []string
	list           []string
	npm            string // an npm package whose programs are the agent (registry agents shipped through npx)
}

// knownHarnesses are the CLIs with their own driver, then ACP agents by program name. The ACP
// registry (cdn.agentclientprotocol.com) adds the ones that came out after this list.
var knownHarnesses = []spec{
	{id: "claude", name: "Claude Code", kind: KindClaude, bins: []string{"claude"}, models: []string{"sonnet", "opus", "haiku"}},
	{id: "codex", name: "Codex", kind: KindCodex, bins: []string{"codex"}, models: []string{"default"}},
	{id: "gemini", name: "Gemini CLI", kind: KindGemini, bins: []string{"gemini"}, models: []string{"default"}, list: []string{"--list-models"}},
	{id: "antigravity", name: "Antigravity", kind: KindACP, bins: []string{"agy", "antigravity-cli"}, args: []string{"acp"}, list: []string{"models"}},
	{id: "opencode", name: "OpenCode", kind: KindACP, bins: []string{"opencode"}, args: []string{"acp"}, list: []string{"models"},
		env: map[string]string{"OPENCODE_CONFIG_CONTENT": `{"permission":{"*":"deny"}}`}},
	{id: "pi", name: "Pi", kind: KindPi, bins: []string{"pi"}, list: []string{"--list-models"}},
	{id: "omp", name: "Oh My Pi", kind: KindACP, bins: []string{"omp"}, args: []string{"acp"}, list: []string{"--list-models"}},
	{id: "crush", name: "Crush", kind: KindCrush, bins: []string{"crush"}, list: []string{"models"}},
	{id: "perch", name: "Perch", kind: KindPerch, bins: []string{"perch"}, list: perchListArgs}, // perchai-cli (Dec 2026); see harness_models.go
	{id: "kimi", name: "Kimi Code", kind: KindACP, bins: []string{"kimi"}, args: []string{"acp"}},
	{id: "cursor", name: "Cursor Agent", kind: KindACP, bins: []string{"cursor-agent"}, args: []string{"acp"}, list: []string{"models"}},
	{id: "copilot", name: "GitHub Copilot CLI", kind: KindACP, bins: []string{"copilot"}, args: []string{"--acp"}},
	{id: "qwen", name: "Qwen Code", kind: KindACP, bins: []string{"qwen"}, args: []string{"--acp"}},
	{id: "goose", name: "goose", kind: KindACP, bins: []string{"goose"}, args: []string{"acp"}},
	{id: "kiro", name: "Kiro CLI", kind: KindACP, bins: []string{"kiro-cli"}, args: []string{"acp"}},
	{id: "grok", name: "Grok Build", kind: KindACP, bins: []string{"grok"}, args: []string{"agent", "stdio"}},
	{id: "kilo", name: "Kilo", kind: KindACP, bins: []string{"kilo"}, args: []string{"acp"}},
	{id: "auggie", name: "Auggie", kind: KindACP, bins: []string{"auggie"}, args: []string{"--acp"}},
	{id: "cline", name: "Cline", kind: KindACP, bins: []string{"cline"}, args: []string{"--acp"}},
	{id: "droid", name: "Factory Droid", kind: KindACP, bins: []string{"droid"}, args: []string{"exec", "--output-format", "acp-daemon"}},
	{id: "devin", name: "Devin", kind: KindACP, bins: []string{"devin"}, args: []string{"acp"}},
	{id: "muse", name: "Muse Code", kind: KindACP, bins: []string{"muse"}, args: []string{"acp"}, env: map[string]string{"MUSE_EXPERIMENTAL_ACP": "on"}},
	{id: "qoder", name: "Qoder CLI", kind: KindACP, bins: []string{"qodercli"}, args: []string{"--acp"}},
	{id: "codebuddy", name: "CodeBuddy Code", kind: KindACP, bins: []string{"codebuddy"}, args: []string{"--acp"}},
	{id: "autohand", name: "Autohand Code", kind: KindACP, bins: []string{"autohand"}, args: []string{"--acp"}},
	{id: "vibe", name: "Mistral Vibe", kind: KindACP, bins: []string{"vibe-acp"}},
	{id: "claude-acp", name: "Claude Agent (ACP)", kind: KindACP, bins: []string{"claude-agent-acp", "claude-code-acp"}},
	{id: "codex-acp", name: "Codex (ACP)", kind: KindACP, bins: []string{"codex-acp"}},
	{id: "pi-acp", name: "Pi (ACP)", kind: KindACP, bins: []string{"pi-acp"}},
	{id: "amp", name: "Amp", kind: KindACP, bins: []string{"amp-acp"}},
}

// KnownHarnessID is the provider id of the agent program Argus knows by this program name ("perch" → "cli-perch"),
// or "" when it knows none by that name.
func KnownHarnessID(bin string) string {
	bin = strings.ToLower(strings.TrimSpace(bin))
	for _, s := range knownHarnesses {
		for _, b := range s.bins {
			if b == bin || s.id == bin {
				return config.HarnessPrefix + s.id
			}
		}
	}
	return ""
}

// memoModels keeps a harness's model list for a few minutes (listing starts the program).
type memoModels struct {
	ids []string
	at  time.Time
}

var (
	harnessMu sync.RWMutex
	harnesses = map[string]*Harness{}
	modelMemo = map[string]memoModels{}
)

// Harnesses lists the registered harnesses by name.
func Harnesses() []Harness {
	harnessMu.RLock()
	defer harnessMu.RUnlock()
	var out []Harness
	for _, h := range harnesses {
		out = append(out, *h)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// HarnessByID is a registered harness.
func HarnessByID(id string) (*Harness, bool) {
	harnessMu.RLock()
	defer harnessMu.RUnlock()
	h, ok := harnesses[id]
	return h, ok
}

// AddHarness registers h as a provider (tests and the user's own commands use it directly).
func AddHarness(h Harness) {
	if !strings.HasPrefix(h.ID, config.HarnessPrefix) {
		h.ID = config.HarnessPrefix + h.ID
	}
	adoptKnown(&h)
	harnessMu.Lock()
	harnesses[h.ID] = &h
	harnessMu.Unlock()
	def := harnessDefaultModel(h.Models)
	config.Register(config.Provider{ID: h.ID, Name: h.Name + " (installed)", BaseURL: "cli:" + h.ID, DefaultModel: def, KeyHint: "(no key: uses the program's own sign-in)", Free: true})
}

// searchDirs are where agent CLIs install besides PATH. A desktop app started from the Dock or
// Start menu often has a short PATH, so these are looked at too.
func searchDirs() []string {
	home, _ := os.UserHomeDir()
	ds := []string{".local/bin", ".npm-global/bin", ".bun/bin", ".opencode/bin", ".cargo/bin", ".claude/local", ".volta/bin", "go/bin", "bin"}
	var out []string
	for _, d := range ds {
		out = append(out, filepath.Join(home, d))
	}
	if runtime.GOOS == "windows" {
		if a := os.Getenv("APPDATA"); a != "" {
			out = append(out, filepath.Join(a, "npm"))
		}
		if l := os.Getenv("LOCALAPPDATA"); l != "" {
			out = append(out, filepath.Join(l, "Programs"))
		}
	} else {
		out = append(out, "/usr/local/bin", "/opt/homebrew/bin", "/usr/bin")
	}
	if p := os.Getenv("NVM_BIN"); p != "" {
		out = append(out, p)
	}
	return out
}

// findProgram is the full path of a program on PATH or in searchDirs, or "".
func findProgram(name string) string {
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	exts := []string{""}
	if runtime.GOOS == "windows" {
		exts = []string{".exe", ".cmd", ".bat", ""}
	}
	for _, d := range searchDirs() {
		for _, e := range exts {
			p := filepath.Join(d, name+e)
			if st, err := os.Stat(p); err == nil && !st.IsDir() && (runtime.GOOS == "windows" || st.Mode()&0o111 != 0) {
				return p
			}
		}
	}
	return ""
}

// DiscoverHarnesses finds the installed agent CLIs (the known list, the cached ACP registry,
// and the user's own commands in harnesses.json) and registers each one found. It only looks
// for files, so it is quick enough for startup.
func DiscoverHarnesses() []Harness {
	seen := map[string]bool{} // ids and programs already registered
	hidden := readHidden()    // 0.33.2: found programs the user removed stay removed
	add := func(s spec) {
		if seen[s.id] || hidden[strings.TrimPrefix(s.id, config.HarnessPrefix)] {
			return
		}
		if len(s.bins) == 0 && s.npm != "" {
			s.bins = npmBins(s.npm)
		}
		for _, b := range s.bins {
			if p := findProgram(b); p != "" && !seen[p] {
				seen[s.id], seen[p] = true, true
				AddHarness(Harness{ID: s.id, Name: s.name, Kind: s.kind, Path: p, Args: s.args, Env: s.env, Models: s.models, List: s.list})
				return
			}
		}
	}
	for _, s := range knownHarnesses {
		add(s)
	}
	for _, s := range registrySpecs(readRegistryCache()) {
		add(s)
	}
	for _, u := range userHarnesses() {
		if seen[u.ID] || hidden[strings.TrimPrefix(u.ID, config.HarnessPrefix)] {
			continue
		}
		if u.Path = resolveUserPath(u.Path); u.Path != "" {
			seen[u.ID] = true
			AddHarness(u)
		}
	}
	return Harnesses()
}

// npmBins are the program names of a globally installed npm package.
func npmBins(pkg string) []string {
	for _, nm := range nodeModuleDirs() {
		b, err := os.ReadFile(filepath.Join(nm, filepath.FromSlash(pkg), "package.json"))
		if err != nil {
			continue
		}
		var p struct {
			Name string          `json:"name"`
			Bin  json.RawMessage `json:"bin"`
		}
		if json.Unmarshal(b, &p) != nil {
			continue
		}
		var one string
		if json.Unmarshal(p.Bin, &one) == nil {
			n := p.Name
			if i := strings.LastIndex(n, "/"); i >= 0 {
				n = n[i+1:]
			}
			return []string{n}
		}
		bins := map[string]string{}
		_ = json.Unmarshal(p.Bin, &bins)
		var out []string
		for k := range bins {
			out = append(out, k)
		}
		sort.Strings(out)
		return out
	}
	return nil
}

// ---------------- the user's own harnesses ----------------

// HarnessFile holds commands the user added by hand: any program, ACP or plain.
//
//	[{"id":"mybot","name":"My bot","kind":"acp","path":"mybot","args":["--acp"]},
//	 {"id":"local","name":"Local script","kind":"cmd","path":"/opt/ai/ask","args":["--model","{model}"],"models":["small","big"]}]
func HarnessFile() string { return filepath.Join(config.Dir(), "desktop", "harnesses.json") }

func userHarnesses() []Harness {
	b, err := os.ReadFile(HarnessFile())
	if err != nil {
		return nil
	}
	var hs []Harness
	if json.Unmarshal(b, &hs) != nil {
		return nil
	}
	var out []Harness
	for _, h := range hs {
		if h.ID == "" || h.Path == "" {
			continue
		}
		if h.Kind != KindACP && h.Kind != KindClaude && h.Kind != KindCodex && h.Kind != KindGemini && h.Kind != KindPi && h.Kind != KindCrush && h.Kind != KindPerch {
			h.Kind = KindCmd
		}
		if h.Name == "" {
			h.Name = h.ID
		}
		out = append(out, h)
	}
	return out
}

func resolveUserPath(p string) string {
	if filepath.IsAbs(p) {
		if _, err := os.Stat(p); err == nil {
			return p
		}
		return ""
	}
	return findProgram(p)
}

// ---------------- models ----------------

// HarnessModels lists a harness's models: what its own list command prints, else the known names.
func HarnessModels(ctx context.Context, id string) ([]ModelInfo, error) {
	h, ok := HarnessByID(id)
	if !ok {
		return nil, fmt.Errorf("%s isn't installed", id)
	}
	ids, err := listHarnessModels(ctx, h)
	if err != nil {
		return nil, err
	}
	var out []ModelInfo
	for _, m := range ids {
		out = append(out, ModelInfo{ID: m, Name: m, Tools: Unknown, Free: true})
	}
	return out, nil
}

func listHarnessModels(ctx context.Context, h *Harness) ([]string, error) {
	harnessMu.RLock()
	memo, ok := modelMemo[h.ID]
	harnessMu.RUnlock()
	if ok && time.Since(memo.at) < 5*time.Minute {
		return memo.ids, nil
	}
	var ids []string
	var why error
	switch h.Kind {
	case KindACP:
		ids, why = acpModels(ctx, h)
	case KindPerch:
		ids, why = perchModels(ctx, h)
	}
	if len(ids) == 0 && len(h.List) > 0 && h.Kind != KindPerch {
		lctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		c := harnessCmd(lctx, h, "", h.List...)
		out, err := runOut(c, "", h.Name)
		cancel()
		got := modelLines(string(out))
		if len(got) == 0 {
			got = proseModelList(string(out))
		}
		if len(got) == 0 && err != nil {
			got = proseModelList(err.Error()) // listed as part of an error
		}
		if len(got) > 0 {
			ids, why = got, nil
		} else if why == nil && err != nil {
			why = err
		}
	}
	if len(ids) == 0 && h.Kind != KindCmd {
		// The program's --help often names its model choices (Copilot CLI: --model (choices: …)).
		if got := helpModels(ctx, h); len(got) > 0 {
			ids, why = got, nil
		}
	}
	if len(ids) == 0 {
		ids = append(ids, h.Models...)
	}
	if len(ids) == 0 {
		if why != nil {
			return nil, why // say why: not signed in, didn't start…
		}
		ids = []string{"default"}
	}
	harnessMu.Lock()
	modelMemo[h.ID] = memoModels{ids: ids, at: time.Now()}
	harnessMu.Unlock()
	return ids, nil
}

// modelLines picks model names out of a list command's output: one name per line, the first
// word of the line, skipping headings and blank lines.
func modelLines(s string) []string {
	var out []string
	seen := map[string]bool{}
	prov, mod := -1, -1 // a table with provider and model columns (pi --list-models)
	for _, ln := range strings.Split(s, "\n") {
		if f := strings.Fields(strings.ToLower(ln)); prov < 0 && len(f) >= 2 {
			for i, w := range f {
				if w == "provider" {
					prov = i
				} else if w == "model" || w == "id" || w == "model_id" {
					mod = i
				}
			}
			if prov >= 0 && mod >= 0 {
				continue
			}
			prov, mod = -1, -1
		}
		if prov >= 0 {
			f := strings.Fields(ln)
			if len(f) > prov && len(f) > mod {
				if w := f[prov] + "/" + f[mod]; !seen[w] {
					seen[w] = true
					out = append(out, w)
				}
			}
			continue
		}
		f := strings.Fields(strings.TrimLeft(strings.TrimSpace(ln), "-*• "))
		if len(f) == 0 {
			continue
		}
		w := strings.Trim(f[0], "`,:")
		if w == "" || strings.HasSuffix(f[0], ":") || !strings.ContainsAny(w, "-/._0123456789") || seen[w] {
			continue
		}
		seen[w] = true
		out = append(out, w)
	}
	return out
}

// ---------------- one reply ----------------

// harnessChat answers one step through a harness. The reply text is read for tool calls the
// way a plain-text model's is (ExtractTextCalls).
func harnessChat(ctx context.Context, p config.Provider, model string, msgs []Message, tools []Tool, onText func(string)) (*Result, error) {
	h, ok := HarnessByID(p.ID)
	if !ok {
		return nil, &HTTPError{Code: 404, Body: p.Name + " isn't installed on this computer any more"}
	}
	if model == "default" {
		model = ""
	}
	sys, convo := harnessPrompt(msgs, tools)
	dir, err := os.MkdirTemp("", "argus-harness-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	var text string
	var usage *Usage
	switch h.Kind {
	case KindClaude:
		text, usage, err = runClaude(ctx, h, model, sys, convo, dir)
	case KindCodex:
		text, err = runCodex(ctx, h, model, sys+"\n\n"+convo, dir)
	case KindGemini:
		text, err = runGemini(ctx, h, model, sys+"\n\n"+convo, dir)
	case KindACP:
		text, err = runACP(ctx, h, model, sys+"\n\n"+convo, dir)
	case KindPi:
		text, err = runPi(ctx, h, model, sys, convo, dir)
	case KindCrush:
		text, err = runCrush(ctx, h, model, sys+"\n\n"+convo, dir)
	case KindPerch:
		text, err = runPerch(ctx, h, model, sys+"\n\n"+convo, dir)
	default:
		text, err = runCmd(ctx, h, model, sys+"\n\n"+convo, dir)
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, t := range tools {
		names = append(names, t.Function.Name)
	}
	rest, calls := ExtractTextCalls(text, names)
	rest = strings.TrimSpace(rest)
	if onText != nil && rest != "" {
		onText(rest)
	}
	r := &Result{Text: rest, ToolCalls: calls, Provider: p.ID, Model: model, Usage: usage, Finish: "stop"}
	if model == "" {
		r.Model = "default"
	}
	r.Route = h.Name + " · " + r.Model
	if len(calls) > 0 {
		r.Finish = "tool_calls"
	}
	return r, nil
}

// harnessPrompt turns the conversation into a system text (Argus's own system messages plus how
// to call its tools) and a transcript ending where the reply goes.
func harnessPrompt(msgs []Message, tools []Tool) (string, string) {
	var sys []string
	var rest []Message
	for _, m := range msgs {
		if m.Role == "system" {
			sys = append(sys, m.Content)
		} else {
			rest = append(rest, m)
		}
	}
	if len(tools) > 0 {
		var b strings.Builder
		b.WriteString("# Tools\nYour own built-in tools are switched off here. These are the only tools, and the app runs them for you:\n\n")
		for _, t := range tools {
			params, _ := json.Marshal(t.Function.Parameters)
			fmt.Fprintf(&b, "## %s\n%s\nParameters (JSON Schema): %s\n\n", t.Function.Name, strings.TrimSpace(t.Function.Description), params)
		}
		b.WriteString("To call a tool, write one block per call and nothing after the last block:\n" +
			"<tool_call>{\"name\": \"tool_name\", \"arguments\": {…}}</tool_call>\n" +
			"You may write a short sentence before the blocks. The results come back in the next message. " +
			"When no tool is needed, answer normally with no block.")
		sys = append(sys, b.String())
	}
	var t strings.Builder
	for _, m := range Flatten(rest) {
		role := "User"
		if m.Role == "assistant" {
			role = "Assistant"
		}
		c := strings.TrimSpace(m.Content)
		for _, a := range m.Attach {
			if a.Kind == "image" {
				c += "\n[An image was attached here; this model can't see images through its program.]"
				break
			}
		}
		fmt.Fprintf(&t, "### %s\n%s\n\n", role, c)
	}
	t.WriteString("### Assistant\n")
	return strings.Join(sys, "\n\n"), "Continue this conversation. Write only the assistant's next message.\n\n" + t.String()
}

func harnessEnv(h *Harness) []string {
	env := os.Environ()
	for k, v := range h.Env {
		env = append(env, k+"="+v)
	}
	return env
}

func harnessCmd(ctx context.Context, h *Harness, dir string, args ...string) *exec.Cmd {
	c := hidecmd.Hide(exec.CommandContext(ctx, h.Path, append(append([]string(nil), h.pre...), args...)...))
	c.Dir = dir
	c.Env = harnessEnv(h)
	c.WaitDelay = 3 * time.Second
	return c
}

// runOut runs c with stdin and returns stdout. A failed run still returns what it printed
// (some CLIs print their error as JSON), with an error carrying the end of stderr.
func runOut(c *exec.Cmd, stdin string, name string) ([]byte, error) {
	c.Stdin = strings.NewReader(stdin)
	var out, errb bytes.Buffer
	c.Stdout, c.Stderr = &out, &errb
	if err := c.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = strings.TrimSpace(out.String())
		}
		if len(msg) > 600 {
			msg = msg[len(msg)-600:]
		}
		return out.Bytes(), harnessErr(name, firstNonEmpty(msg, err.Error()))
	}
	return out.Bytes(), nil
}

// harnessErr says plainly when the program isn't signed in.
func harnessErr(name, msg string) error {
	l := strings.ToLower(msg)
	for _, w := range []string{"not logged in", "/login", "unauthorized", "401", "auth method", "sign in", "log in", "api key", "credential"} {
		if strings.Contains(l, w) {
			return &HTTPError{Code: 401, Body: name + " isn't signed in on this computer. Sign in to it once in a terminal, then try again. (" + msg + ")"}
		}
	}
	return &HTTPError{Code: 502, Body: name + " failed: " + msg}
}

func runClaude(ctx context.Context, h *Harness, model, sys, convo, dir string) (string, *Usage, error) {
	sf := filepath.Join(dir, "system.md")
	if err := os.WriteFile(sf, []byte(sys), 0o600); err != nil {
		return "", nil, err
	}
	args := []string{"-p", "--output-format", "json", "--tools", "", "--no-session-persistence", "--strict-mcp-config", "--system-prompt-file", sf}
	if model != "" {
		args = append(args, "--model", model)
	}
	out, runErr := runOut(harnessCmd(ctx, h, dir, args...), convo, h.Name)
	var r struct {
		Result  string `json:"result"`
		IsError bool   `json:"is_error"`
		Usage   struct {
			In  int `json:"input_tokens"`
			Out int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(lastJSON(out), &r); err != nil || (r.Result == "" && !r.IsError) {
		if runErr != nil {
			return "", nil, runErr
		}
		return strings.TrimSpace(string(out)), nil, nil
	}
	if r.IsError {
		return "", nil, harnessErr(h.Name, r.Result)
	}
	return r.Result, &Usage{Prompt: r.Usage.In, Completion: r.Usage.Out}, nil
}

func runCodex(ctx context.Context, h *Harness, model, prompt, dir string) (string, error) {
	of := filepath.Join(dir, "reply.txt")
	args := []string{"exec", "--skip-git-repo-check", "--ephemeral", "--sandbox", "read-only", "-C", dir, "-o", of}
	if model != "" {
		args = append(args, "-m", model)
	}
	args = append(args, "-")
	if _, err := runOut(harnessCmd(ctx, h, dir, args...), prompt, h.Name); err != nil {
		return "", err
	}
	b, err := os.ReadFile(of)
	if err != nil {
		return "", &HTTPError{Code: 502, Body: h.Name + " gave no reply"}
	}
	return string(b), nil
}

func runGemini(ctx context.Context, h *Harness, model, prompt, dir string) (string, error) {
	args := []string{"-p", "", "--output-format", "json", "--approval-mode", "plan"}
	if model != "" {
		args = append(args, "-m", model)
	}
	out, runErr := runOut(harnessCmd(ctx, h, dir, args...), prompt, h.Name)
	var r struct {
		Response string `json:"response"`
		Error    *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(lastJSON(out), &r) != nil || (r.Response == "" && r.Error == nil) {
		if runErr != nil {
			return "", runErr
		}
		return strings.TrimSpace(string(out)), nil
	}
	if r.Error != nil {
		return "", harnessErr(h.Name, r.Error.Message)
	}
	return r.Response, nil
}

func runPi(ctx context.Context, h *Harness, model, sys, convo, dir string) (string, error) {
	args := []string{"-p", "--no-session", "--no-tools", "--system-prompt", sys}
	if model != "" {
		args = append(args, "--model", model)
	}
	out, err := runOut(harnessCmd(ctx, h, dir, args...), convo, h.Name)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// crushNoTools is a project config that switches every Crush tool off.
const crushNoTools = `{"options":{"disabled_tools":["bash","download","edit","multiedit","fetch","agentic_fetch","glob","grep","ls","sourcegraph","view","write","agent","diagnostics","references","job_output","job_kill","todos","lsp_restart"]},"permissions":{"allowed_tools":[]}}`

func runCrush(ctx context.Context, h *Harness, model, prompt, dir string) (string, error) {
	for _, n := range []string{"crush.json", ".crush.json"} {
		_ = os.WriteFile(filepath.Join(dir, n), []byte(crushNoTools), 0o600)
	}
	args := []string{"run", "-q"}
	if model != "" {
		args = append(args, "-m", model)
	}
	args = append(args, "--cwd", dir)
	out, err := runOut(harnessCmd(ctx, h, dir, args...), prompt, h.Name)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// runCmd runs a plain command: {model} in its arguments becomes the model, the prompt goes on
// stdin, the reply is stdout.
func runCmd(ctx context.Context, h *Harness, model, prompt, dir string) (string, error) {
	var args []string
	for _, a := range h.Args {
		if a == "{model}" && model == "" {
			if n := len(args); n > 0 && strings.HasPrefix(args[n-1], "-") {
				args = args[:n-1] // "--model {model}" with no model: drop both
			}
			continue
		}
		args = append(args, strings.ReplaceAll(a, "{model}", model))
	}
	out, err := runOut(harnessCmd(ctx, h, dir, args...), prompt, h.Name)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// lastJSON is the last top-level JSON object in out (CLIs may print warnings first).
func lastJSON(out []byte) []byte {
	s := bytes.TrimSpace(out)
	if len(s) > 0 && s[0] == '{' && json.Valid(s) {
		return s
	}
	lines := bytes.Split(s, []byte("\n"))
	for i := len(lines) - 1; i >= 0; i-- {
		l := bytes.TrimSpace(lines[i])
		if len(l) > 0 && l[0] == '{' && json.Valid(l) {
			return l
		}
	}
	if i := bytes.IndexByte(s, '{'); i >= 0 && json.Valid(s[i:]) {
		return s[i:]
	}
	return s
}

var errNoReply = errors.New("the agent ended without a reply")

// harnessDefaultModel picks the model Argus uses when the user hasn't chosen one. An agent often lists its
// slowest effort first (Antigravity 1.5: gemini-4-neon-high, then -xhigh, -medium, -low), and Argus calls the
// model once per step, so a high-effort default made every turn several times slower (live, 7 Dec 2026: one
// tool step plus one answer took 22.7 s on neon-high and 6.9 s on hydrogen-medium). When the list has
// effort variants, the first "-medium" one is the default; otherwise the agent's own first choice.
func harnessDefaultModel(models []string) string {
	if len(models) == 0 {
		return ""
	}
	for _, m := range models {
		if strings.HasSuffix(strings.ToLower(m), "-medium") {
			return m
		}
	}
	return models[0]
}
