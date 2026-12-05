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
	KindCmd    = "cmd"    // a plain command: the prompt on stdin, the reply on stdout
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
}

// knownHarnesses are the CLIs with their own driver, then ACP agents by program name. The ACP
// registry (cdn.agentclientprotocol.com) adds the ones that came out after this list.
var knownHarnesses = []spec{
	{id: "claude", name: "Claude Code", kind: KindClaude, bins: []string{"claude"}, models: []string{"sonnet", "opus", "haiku"}},
	{id: "codex", name: "Codex", kind: KindCodex, bins: []string{"codex"}, models: []string{"default"}},
	{id: "gemini", name: "Gemini CLI", kind: KindGemini, bins: []string{"gemini"}, models: []string{"default"}, list: []string{"--list-models"}},
	{id: "opencode", name: "OpenCode", kind: KindACP, bins: []string{"opencode"}, args: []string{"acp"}, list: []string{"models"},
		env: map[string]string{"OPENCODE_CONFIG_CONTENT": `{"permission":{"*":"deny"}}`}},
	{id: "antigravity", name: "Antigravity", kind: KindACP, bins: []string{"agy_acp_server", "agy-acp-server", "agy"}, args: nil},
	{id: "cursor", name: "Cursor Agent", kind: KindACP, bins: []string{"cursor-agent"}, args: []string{"acp"}},
	{id: "copilot", name: "GitHub Copilot CLI", kind: KindACP, bins: []string{"copilot"}, args: []string{"--acp"}},
	{id: "qwen", name: "Qwen Code", kind: KindACP, bins: []string{"qwen"}, args: []string{"--acp"}},
	{id: "goose", name: "goose", kind: KindACP, bins: []string{"goose"}, args: []string{"acp"}},
	{id: "kiro", name: "Kiro CLI", kind: KindACP, bins: []string{"kiro-cli"}, args: []string{"acp"}},
	{id: "kimi", name: "Kimi", kind: KindACP, bins: []string{"kimi"}, args: []string{"acp"}},
	{id: "grok", name: "Grok Build", kind: KindACP, bins: []string{"grok"}, args: []string{"agent", "stdio"}},
	{id: "kilo", name: "Kilo", kind: KindACP, bins: []string{"kilo"}, args: []string{"acp"}},
	{id: "auggie", name: "Auggie", kind: KindACP, bins: []string{"auggie"}, args: []string{"--acp"}},
	{id: "cline", name: "Cline", kind: KindACP, bins: []string{"cline"}, args: []string{"--acp"}},
	{id: "droid", name: "Factory Droid", kind: KindACP, bins: []string{"droid"}, args: []string{"exec", "--output-format", "acp-daemon"}},
	{id: "devin", name: "Devin", kind: KindACP, bins: []string{"devin"}, args: []string{"acp"}},
	{id: "muse", name: "Muse Code", kind: KindACP, bins: []string{"muse"}, args: []string{"acp"}, env: map[string]string{"MUSE_EXPERIMENTAL_ACP": "on"}},
	{id: "vibe", name: "Mistral Vibe", kind: KindACP, bins: []string{"vibe-acp"}},
	{id: "claude-acp", name: "Claude Agent (ACP)", kind: KindACP, bins: []string{"claude-agent-acp"}},
	{id: "codex-acp", name: "Codex (ACP)", kind: KindACP, bins: []string{"codex-acp"}},
}

var (
	harnessMu       sync.RWMutex
	harnesses = map[string]*Harness{}
	modelMemo = map[string][]string{}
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
	harnessMu.Lock()
	harnesses[h.ID] = &h
	harnessMu.Unlock()
	def := ""
	if len(h.Models) > 0 {
		def = h.Models[0]
	}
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
	add := func(s spec) {
		if seen[s.id] {
			return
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
		if seen[u.ID] {
			continue
		}
		if u.Path = resolveUserPath(u.Path); u.Path != "" {
			seen[u.ID] = true
			AddHarness(u)
		}
	}
	return Harnesses()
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
		if h.Kind != KindACP && h.Kind != KindClaude && h.Kind != KindCodex && h.Kind != KindGemini {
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
	ids := listHarnessModels(ctx, h)
	var out []ModelInfo
	for _, m := range ids {
		out = append(out, ModelInfo{ID: m, Name: m, Tools: Unknown, Free: true})
	}
	return out, nil
}

func listHarnessModels(ctx context.Context, h *Harness) []string {
	harnessMu.RLock()
	memo, ok := modelMemo[h.ID]
	harnessMu.RUnlock()
	if ok {
		return memo
	}
	ids := append([]string(nil), h.Models...)
	if len(h.List) == 0 && h.Kind == KindACP {
		if got := acpModels(ctx, h); len(got) > 0 {
			ids = got
		}
	} else if len(h.List) > 0 {
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		c := hidecmd.Hide(exec.CommandContext(ctx, h.Path, append(append([]string(nil), h.pre...), h.List...)...))
		c.Env = harnessEnv(h)
		if out, err := c.Output(); err == nil {
			if got := modelLines(string(out)); len(got) > 0 {
				ids = got
			}
		}
	}
	if len(ids) == 0 {
		ids = []string{"default"}
	}
	harnessMu.Lock()
	modelMemo[h.ID] = ids
	harnessMu.Unlock()
	return ids
}

// modelLines picks model names out of a list command's output: one name per line, the first
// word of the line, skipping headings and blank lines.
func modelLines(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, ln := range strings.Split(s, "\n") {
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
