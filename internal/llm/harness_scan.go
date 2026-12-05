package llm

// Finding agents nobody listed: a program counts as an agent by what it is, not by its name.
// Installed npm and Python packages are read, and any package built on an Agent Client Protocol
// library (or tagged with it) is an ACP agent candidate. Each candidate is started once with
// the usual ACP arguments until one answers the ACP handshake; the answer is cached, so a
// program is probed again only when it changes.

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
)

// acpLibraries are the ACP SDK packages an agent is built on.
var acpLibraries = []string{"@agentclientprotocol/sdk", "@zed-industries/agent-client-protocol", "agent-client-protocol", "acp-sdk"}

// acpLaunches are the arguments agents use to start their ACP mode, most common first.
var acpLaunches = [][]string{{"acp"}, {"--acp"}, {}, {"--experimental-acp"}, {"--mode", "acp"}, {"serve", "acp"}, {"agent", "stdio"}}

// scanCandidate is a program that may be an ACP agent.
type scanCandidate struct {
	Name string // shown name, from the package
	Bin  string // program name
	Path string
}

type scanRecord struct {
	Size  int64     `json:"size"`
	Mod   time.Time `json:"mod"`
	Name  string    `json:"name"`
	Args  []string  `json:"args"`
	Agent bool      `json:"agent"`
}

func scanCachePath() string { return filepath.Join(config.Dir(), "desktop", "harness-scan.json") }

var scanMu sync.Mutex

// ScanForAgents finds ACP agents among installed packages and registers each one that answers.
// It starts programs, so it runs in the background after startup.
func ScanForAgents(ctx context.Context) []Harness {
	scanMu.Lock()
	defer scanMu.Unlock()
	cache := map[string]scanRecord{}
	if b, err := os.ReadFile(scanCachePath()); err == nil {
		_ = json.Unmarshal(b, &cache)
	}
	known := map[string]bool{}
	for _, h := range Harnesses() {
		known[h.Path] = true
		if rp, err := filepath.EvalSymlinks(h.Path); err == nil {
			known[rp] = true
		}
	}
	self, _ := os.Executable()
	var found []Harness
	changed := false
	for _, c := range scanCandidates() {
		rp, err := filepath.EvalSymlinks(c.Path)
		if err != nil {
			rp = c.Path
		}
		if known[c.Path] || known[rp] || (self != "" && rp == self) {
			continue
		}
		known[rp] = true
		st, err := os.Stat(rp)
		if err != nil {
			continue
		}
		rec, ok := cache[c.Path]
		if !ok || rec.Size != st.Size() || !rec.Mod.Equal(st.ModTime()) {
			rec = scanRecord{Size: st.Size(), Mod: st.ModTime(), Name: c.Name}
			if args, ok := probeACP(ctx, c); ok {
				rec.Agent, rec.Args = true, args
			}
			cache[c.Path] = rec
			changed = true
		}
		if rec.Agent {
			h := Harness{ID: "scan-" + c.Bin, Name: rec.Name, Kind: KindACP, Path: c.Path, Args: rec.Args}
			AddHarness(h)
			found = append(found, h)
		}
	}
	if changed {
		b, _ := json.MarshalIndent(cache, "", " ")
		_ = os.MkdirAll(filepath.Dir(scanCachePath()), 0o755)
		_ = os.WriteFile(scanCachePath(), b, 0o644)
	}
	return found
}

// probeACP starts the program with each usual set of ACP arguments until one answers
// initialize. Nothing is sent but the handshake.
func probeACP(ctx context.Context, c scanCandidate) ([]string, bool) {
	launches := acpLaunches
	if strings.HasSuffix(c.Bin, "-acp") || strings.HasSuffix(c.Bin, "_acp") {
		launches = append([][]string{{}}, acpLaunches...)
	}
	for _, args := range launches {
		h := &Harness{Name: c.Name, Path: c.Path, Args: args}
		pctx, cancel := context.WithTimeout(ctx, 6*time.Second)
		ok := acpHandshake(pctx, h)
		cancel()
		if ok {
			return args, true
		}
		if ctx.Err() != nil {
			break
		}
	}
	return nil, false
}

// acpHandshake is true when the program answers an ACP initialize.
func acpHandshake(ctx context.Context, h *Harness) bool {
	dir, err := os.MkdirTemp("", "argus-probe-")
	if err != nil {
		return false
	}
	defer os.RemoveAll(dir)
	cmd := harnessCmd(ctx, h, dir, h.Args...)
	in, err := cmd.StdinPipe()
	if err != nil {
		return false
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return false
	}
	if cmd.Start() != nil {
		return false
	}
	c := &acpConn{w: in, pending: map[string]chan rpcMsg{}, done: make(chan struct{})}
	go c.read(out)
	res, err := c.call(ctx, "initialize", map[string]any{"protocolVersion": 1,
		"clientCapabilities": map[string]any{"fs": map[string]any{"readTextFile": false, "writeTextFile": false}, "terminal": false}})
	_ = in.Close()
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	_ = cmd.Wait()
	var r struct {
		ProtocolVersion json.RawMessage `json:"protocolVersion"`
	}
	return err == nil && json.Unmarshal(res, &r) == nil && len(r.ProtocolVersion) > 0
}

// ---------------- where packages live ----------------

func globAll(patterns ...string) []string {
	var out []string
	for _, p := range patterns {
		m, _ := filepath.Glob(p)
		out = append(out, m...)
	}
	return out
}

// nodeModuleDirs are global node_modules folders (npm, Homebrew node, nvm, volta, bun, pnpm).
func nodeModuleDirs() []string {
	home, _ := os.UserHomeDir()
	h := func(p string) string { return filepath.Join(home, p) }
	ds := []string{"/usr/lib/node_modules", "/usr/local/lib/node_modules", "/opt/homebrew/lib/node_modules",
		h(".npm-global/lib/node_modules"), h(".bun/install/global/node_modules"), h(".local/lib/node_modules")}
	ds = append(ds, globAll(h(".nvm/versions/node/*/lib/node_modules"), h(".volta/tools/image/packages/*/lib/node_modules"),
		h(".local/share/pnpm/global/*/node_modules"), h("Library/pnpm/global/*/node_modules"), h(".local/share/fnm/node-versions/*/installation/lib/node_modules"))...)
	if runtime.GOOS == "windows" {
		if a := os.Getenv("APPDATA"); a != "" {
			ds = append(ds, filepath.Join(a, "npm", "node_modules"))
		}
		if l := os.Getenv("LOCALAPPDATA"); l != "" {
			ds = append(ds, globAll(filepath.Join(l, "pnpm", "global", "*", "node_modules"))...)
		}
	}
	if p := os.Getenv("NVM_BIN"); p != "" {
		ds = append(ds, filepath.Join(filepath.Dir(p), "lib", "node_modules"))
	}
	return ds
}

// pythonSitePackages are where pipx, uv tools and user pip installs keep packages.
func pythonSitePackages() []string {
	home, _ := os.UserHomeDir()
	h := func(p string) string { return filepath.Join(home, p) }
	return globAll(h(".local/share/uv/tools/*/lib/python*/site-packages"), h(".local/pipx/venvs/*/lib/python*/site-packages"),
		h(".local/share/pipx/venvs/*/lib/python*/site-packages"), h(".local/lib/python*/site-packages"),
		h("AppData/Roaming/uv/tools/*/Lib/site-packages"), h("pipx/venvs/*/Lib/site-packages"))
}

// scanCandidates lists programs from packages that use an ACP library or say they speak ACP.
func scanCandidates() []scanCandidate {
	var out []scanCandidate
	for _, nm := range nodeModuleDirs() {
		pkgs := globAll(filepath.Join(nm, "*", "package.json"), filepath.Join(nm, "@*", "*", "package.json"))
		for _, pj := range pkgs {
			out = append(out, npmCandidates(pj)...)
		}
	}
	for _, sp := range pythonSitePackages() {
		for _, meta := range globAll(filepath.Join(sp, "*.dist-info", "METADATA")) {
			out = append(out, pyCandidates(meta)...)
		}
	}
	return out
}

func npmCandidates(pj string) []scanCandidate {
	b, err := os.ReadFile(pj)
	if err != nil {
		return nil
	}
	var p struct {
		Name     string            `json:"name"`
		Desc     string            `json:"description"`
		Keywords []string          `json:"keywords"`
		Deps     map[string]string `json:"dependencies"`
		Opt      map[string]string `json:"optionalDependencies"`
		Bin      json.RawMessage   `json:"bin"`
	}
	if json.Unmarshal(b, &p) != nil || len(p.Bin) == 0 {
		return nil
	}
	acp := false
	for _, l := range acpLibraries {
		_, d := p.Deps[l]
		_, o := p.Opt[l]
		acp = acp || d || o
	}
	for _, k := range p.Keywords {
		k = strings.ToLower(k)
		acp = acp || k == "acp" || k == "agent-client-protocol"
	}
	if !acp {
		return nil
	}
	bins := map[string]string{}
	var one string
	if json.Unmarshal(p.Bin, &one) == nil {
		bins[filepath.Base(strings.TrimPrefix(p.Name, "@"))] = one
	} else {
		_ = json.Unmarshal(p.Bin, &bins)
	}
	var out []scanCandidate
	for bin := range bins {
		if path := findProgram(bin); path != "" {
			out = append(out, scanCandidate{Name: prettyName(p.Name, bin), Bin: bin, Path: path})
		}
	}
	return out
}

func pyCandidates(meta string) []scanCandidate {
	f, err := os.Open(meta)
	if err != nil {
		return nil
	}
	name, acp := "", false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		l := sc.Text()
		if l == "" {
			break // headers end at the first blank line
		}
		if strings.HasPrefix(l, "Name: ") {
			name = strings.TrimPrefix(l, "Name: ")
		}
		if strings.HasPrefix(l, "Requires-Dist: ") {
			dep := strings.ToLower(strings.TrimPrefix(l, "Requires-Dist: "))
			acp = acp || strings.HasPrefix(dep, "agent-client-protocol")
		}
	}
	f.Close()
	if !acp {
		return nil
	}
	ep, err := os.ReadFile(filepath.Join(filepath.Dir(meta), "entry_points.txt"))
	if err != nil {
		return nil
	}
	var out []scanCandidate
	in := false
	for _, l := range strings.Split(string(ep), "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "[") {
			in = l == "[console_scripts]"
			continue
		}
		if in && strings.Contains(l, "=") {
			bin := strings.TrimSpace(strings.SplitN(l, "=", 2)[0])
			if path := findProgram(bin); path != "" {
				out = append(out, scanCandidate{Name: prettyName(name, bin), Bin: bin, Path: path})
			}
		}
	}
	return out
}

// prettyName turns "@acme/deep-code" (bin "deepcode") into "Deep Code".
func prettyName(pkg, bin string) string {
	n := pkg
	if i := strings.LastIndex(n, "/"); i >= 0 {
		n = n[i+1:]
	}
	if n == "" {
		n = bin
	}
	n = strings.TrimSuffix(strings.TrimSuffix(n, "-cli"), "-acp")
	words := strings.FieldsFunc(n, func(r rune) bool { return r == '-' || r == '_' || r == '.' })
	for i, w := range words {
		if len(w) <= 3 && strings.ToLower(w) == w && (w == "ai" || w == "cli" || w == "acp") {
			words[i] = strings.ToUpper(w)
		} else if w != "" {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}

// BackgroundHarnesses refreshes the ACP registry and scans installed packages for agents.
func BackgroundHarnesses(ctx context.Context) {
	RefreshRegistry(ctx)
	ScanForAgents(ctx)
}
