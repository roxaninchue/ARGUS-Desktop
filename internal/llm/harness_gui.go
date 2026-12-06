package llm

// Desktop apps added as programs (Unreleased). A windowed app (an AppImage, a .app, a Windows GUI .exe, an ELF that
// links a toolkit) has no stdin/stdout to chat through, and starting it with ACP arguments can open its window. So
// before any probe, Add a program reads the file without running it, and when it is a desktop app it looks for a side
// door instead: a command-line tool the app ships (checked with the ACP handshake), or a local API the app serves
// while open (an OpenAI-style /v1/models on 127.0.0.1), which the user adds under Custom. With neither, the error says
// so and names what would work. Nothing here reaches past this computer: the API check only dials loopback.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/hidecmd"
)

// ProgramError is a failed check with a next step, shown as the form's error and hint.
type ProgramError struct{ Msg, Hint string }

func (e *ProgramError) Error() string { return e.Msg }

// desktopApp is what reading the file said about it.
type desktopApp struct {
	GUI     bool
	Root    string // the folder the app's files live in (the .app, the exe's folder, the AppImage's extracted tree)
	Kind    string // "AppImage", "macOS app", "Windows app", "desktop app"
	Unsure  bool   // an AppImage Argus couldn't look inside; assumed windowed, as nearly all are
	ownPath string
}

// guiToolkits are libraries only windowed programs link.
var guiToolkits = []string{"libgtk-", "libgdk-", "libqt5widgets", "libqt6widgets", "libqt5gui", "libqt6gui", "libx11.so",
	"libxcb.so", "libwayland-client", "libsdl2", "libwebkit2gtk", "libelectron", "libnw.so"}

// readDesktopApp reads path without running it (an AppImage's own runtime is asked to unpack it, which starts nothing).
func readDesktopApp(ctx context.Context, path string) desktopApp {
	app := desktopApp{ownPath: path, Root: filepath.Dir(path)}
	if slash := filepath.ToSlash(path); strings.Contains(slash, ".app/Contents/MacOS/") {
		app.GUI, app.Kind, app.Root = true, "macOS app", filepath.FromSlash(slash[:strings.Index(slash, ".app/Contents/MacOS/")+4])
		return app
	}
	if isAppImage(path) {
		app.Kind = "AppImage"
		root, err := unpackAppImage(ctx, path)
		if err != nil {
			app.GUI, app.Unsure, app.Root = true, true, ""
			return app
		}
		app.Root = root
		app.GUI = !desktopFileSaysTerminal(root)
		return app
	}
	if f, err := elf.Open(path); err == nil {
		libs, _ := f.ImportedLibraries()
		f.Close()
		app.GUI, app.Kind = linksToolkit(libs), "desktop app"
		return app
	}
	if f, err := pe.Open(path); err == nil {
		switch h := f.OptionalHeader.(type) {
		case *pe.OptionalHeader64:
			app.GUI = h.Subsystem == pe.IMAGE_SUBSYSTEM_WINDOWS_GUI
		case *pe.OptionalHeader32:
			app.GUI = h.Subsystem == pe.IMAGE_SUBSYSTEM_WINDOWS_GUI
		}
		f.Close()
		app.Kind = "Windows app"
		return app
	}
	if f, err := macho.Open(path); err == nil {
		libs, _ := f.ImportedLibraries()
		f.Close()
		for _, l := range libs {
			if strings.Contains(l, "AppKit.framework") || strings.Contains(l, "Cocoa.framework") {
				app.GUI, app.Kind = true, "macOS app"
			}
		}
		return app
	}
	return app // a script or something unknown: treated as a command, as before
}

func linksToolkit(libs []string) bool {
	for _, l := range libs {
		low := strings.ToLower(l)
		for _, t := range guiToolkits {
			if strings.HasPrefix(low, t) {
				return true
			}
		}
	}
	return false
}

// isAppImage is an ELF carrying the AppImage magic ("AI" and a type byte at offset 8).
func isAppImage(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	b := make([]byte, 11)
	if _, err := io.ReadFull(f, b); err != nil {
		return false
	}
	return bytes.Equal(b[:4], []byte("\x7fELF")) && b[8] == 'A' && b[9] == 'I' && (b[10] == 1 || b[10] == 2)
}

// unpackAppImage unpacks once into the user cache (keyed by path, size and time) and returns the tree.
func unpackAppImage(ctx context.Context, path string) (string, error) {
	st, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	sum := sha1.Sum([]byte(fmt.Sprintf("%s|%d|%d", path, st.Size(), st.ModTime().UnixNano())))
	dir := filepath.Join(cache, "argus", "apps", norm(filepath.Base(path))+"-"+hex.EncodeToString(sum[:6]))
	root := filepath.Join(dir, "squashfs-root")
	if isDir(root) {
		return root, nil
	}
	_ = os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	cctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	c := hidecmd.Hide(exec.CommandContext(cctx, path, "--appimage-extract"))
	c.Dir, c.Stdout, c.Stderr = dir, io.Discard, io.Discard
	c.WaitDelay = 2 * time.Second
	if err := c.Run(); err != nil || !isDir(root) {
		_ = os.RemoveAll(dir)
		return "", fmt.Errorf("couldn't unpack it")
	}
	return root, nil
}

// desktopFileSaysTerminal is true when the AppImage's .desktop entry says it runs in a terminal.
func desktopFileSaysTerminal(root string) bool {
	ms, _ := filepath.Glob(filepath.Join(root, "*.desktop"))
	for _, m := range ms {
		f, err := os.Open(m)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			if l := strings.ReplaceAll(strings.ToLower(sc.Text()), " ", ""); l == "terminal=true" {
				f.Close()
				return true
			}
		}
		f.Close()
	}
	return false
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// helperNames are files desktop apps ship that are never the app's own agent.
var helperNames = []string{"chrome-sandbox", "chrome_crashpad_handler", "crashpad", "helper", "apprun", "squirrel",
	"update", "elevate", "uninstall", "installer", "rg", "git", "node", "python", "esbuild", "ffmpeg", "xdg-open",
	"desktop-file", "notify", "reporter", "launcher", "spawn-helper"}

// bundledTools are runnable files inside the app (and its PATH shims) that look like its command-line tool, best first.
func bundledTools(app desktopApp, appName string) []string {
	words := nameWords(appName)
	type cand struct {
		path  string
		score int
	}
	var cs []cand
	seen := map[string]bool{}
	consider := func(p string) {
		real, err := filepath.EvalSymlinks(p)
		if err != nil || seen[real] || real == app.ownPath || samePath(real, app.ownPath) {
			return
		}
		seen[real] = true
		base := strings.ToLower(stripExt(filepath.Base(p)))
		if strings.Contains(base, ".so") || strings.HasSuffix(base, ".dylib") || strings.HasSuffix(base, ".dll") {
			return
		}
		for _, h := range helperNames {
			if base == h || strings.Contains(base, h) && len(h) > 4 {
				return
			}
		}
		score := 0
		if strings.Contains(base, "acp") {
			score += 3
		}
		if strings.Contains(base, "cli") || strings.Contains(base, "agent") {
			score += 2
		}
		for _, w := range words {
			if strings.Contains(norm(base), w) {
				score += 2
				break
			}
		}
		if score >= 2 {
			cs = append(cs, cand{p, score})
		}
	}
	if app.Root != "" {
		n := 0
		_ = filepath.WalkDir(app.Root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || n > 20000 {
				return filepath.SkipDir
			}
			n++
			if d.IsDir() {
				if strings.Count(strings.TrimPrefix(p, app.Root), string(filepath.Separator)) > 6 || d.Name() == "node_modules" && !strings.Contains(p, "unpacked") || d.Name() == "locales" {
					return filepath.SkipDir
				}
				return nil
			}
			if looksRunnableTool(p) {
				consider(p)
			}
			return nil
		})
	}
	// shims an app installs on PATH (an app called "Acme Code" putting "acme" in /usr/local/bin)
	if len(words) > 0 {
		for _, d := range filepath.SplitList(os.Getenv("PATH")) {
			es, _ := os.ReadDir(d)
			for _, e := range es {
				if strings.HasPrefix(norm(e.Name()), words[0]) && !e.IsDir() && looksRunnableTool(filepath.Join(d, e.Name())) {
					consider(filepath.Join(d, e.Name()))
				}
			}
		}
	}
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].score > cs[j].score })
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		out = append(out, c.path)
	}
	return out
}

func looksRunnableTool(p string) bool {
	st, err := os.Stat(p)
	if err != nil || st.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		low := strings.ToLower(p)
		return strings.HasSuffix(low, ".exe") || strings.HasSuffix(low, ".cmd")
	}
	return st.Mode()&0o111 != 0
}

func samePath(a, b string) bool {
	sa, ea := os.Stat(a)
	sb, eb := os.Stat(b)
	return ea == nil && eb == nil && os.SameFile(sa, sb)
}

// nameWords are the app's name in pieces worth matching ("DeepAI-Code" → "deepaicode", "deepai").
func nameWords(name string) []string {
	name = stripExt(filepath.Base(name))
	if i := strings.IndexAny(name, "0123456789"); i > 2 {
		name = name[:i] // drop a version: Acme-1.4.2-x86_64
	}
	var out []string
	if w := norm(strings.TrimRight(name, "-_. ")); len(w) >= 3 {
		out = append(out, w)
	}
	for _, f := range strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return r == '-' || r == '_' || r == ' ' || r == '.' }) {
		if len(f) >= 4 && f != "code" && f != "desktop" && f != "app" && f != "linux" {
			out = append(out, f)
		}
	}
	return uniq(out)
}

// commonAPIPorts are where desktop AI apps usually serve a local API, used when Argus can't see which ports the app
// itself holds (everywhere but Linux, or when it isn't open).
var commonAPIPorts = []int{1234, 1337, 4891, 8080, 8000, 5000, 3000, 8765} // not Ollama's 11434: that's Ollama, not the app

// localAPIs are loopback addresses answering an OpenAI-style model list: first the ports the app's own processes
// listen on (Linux), then the usual ports. owned says whether the first answer is known to be the app's.
func localAPIs(ctx context.Context, app desktopApp) (urls []string, owned bool) {
	ports := appPorts(app)
	owned = len(ports) > 0
	if !owned {
		ports = commonAPIPorts
	}
	cl := &http.Client{Timeout: 1500 * time.Millisecond, Transport: &http.Transport{Proxy: nil,
		DialContext: (&net.Dialer{Timeout: 700 * time.Millisecond}).DialContext}}
	for _, p := range ports {
		if ctx.Err() != nil {
			break
		}
		for _, path := range []string{"/v1/models", "/models"} {
			base := "http://127.0.0.1:" + strconv.Itoa(p) + strings.TrimSuffix(path, "/models")
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+strconv.Itoa(p)+path, nil)
			r, err := cl.Do(req)
			if err != nil {
				break // nothing listening: skip the port
			}
			var body struct {
				Data []json.RawMessage `json:"data"`
			}
			ok := r.StatusCode == 200 && json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body) == nil && body.Data != nil
			r.Body.Close()
			if ok {
				urls = append(urls, base)
				break
			}
		}
	}
	return urls, owned && len(urls) > 0
}

// appPorts are TCP ports in LISTEN held by the app's running processes (Linux /proc; empty elsewhere).
func appPorts(app desktopApp) []int {
	if runtime.GOOS != "linux" {
		return nil
	}
	inodes := map[string]int{}
	for _, f := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for _, l := range strings.Split(string(b), "\n")[1:] {
			fs := strings.Fields(l)
			if len(fs) < 10 || fs[3] != "0A" {
				continue
			}
			if i := strings.LastIndex(fs[1], ":"); i > 0 {
				if port, err := strconv.ParseInt(fs[1][i+1:], 16, 32); err == nil {
					inodes[fs[9]] = int(port)
				}
			}
		}
	}
	if len(inodes) == 0 {
		return nil
	}
	pids, _ := filepath.Glob("/proc/[0-9]*")
	var ports []int
	seen := map[int]bool{}
	for _, pd := range pids {
		if !processIsApp(pd, app) {
			continue
		}
		fds, _ := filepath.Glob(pd + "/fd/*")
		for _, fd := range fds {
			l, err := os.Readlink(fd)
			if err != nil || !strings.HasPrefix(l, "socket:[") {
				continue
			}
			if p, ok := inodes[strings.TrimSuffix(strings.TrimPrefix(l, "socket:["), "]")]; ok && !seen[p] {
				seen[p] = true
				ports = append(ports, p)
			}
		}
	}
	sort.Ints(ports)
	return ports
}

func processIsApp(pd string, app desktopApp) bool {
	if env, err := os.ReadFile(pd + "/environ"); err == nil {
		for _, kv := range bytes.Split(env, []byte{0}) {
			if v, ok := bytes.CutPrefix(kv, []byte("APPIMAGE=")); ok && samePath(string(v), app.ownPath) {
				return true
			}
		}
	}
	exe, err := os.Readlink(pd + "/exe")
	if err != nil {
		return false
	}
	if samePath(exe, app.ownPath) {
		return true
	}
	return app.Kind != "AppImage" && app.Root != "" && strings.HasPrefix(exe, app.Root+string(filepath.Separator))
}

// sideDoor is what CheckProgram does with a desktop app: a bundled tool that speaks ACP to use instead, or an error
// that names the local API to add under Custom, or what would work.
func sideDoor(ctx context.Context, app desktopApp, name string) (Harness, string, error) {
	label := name
	tools := bundledTools(app, filepath.Base(app.ownPath))
	for i, t := range tools {
		if i == 4 || ctx.Err() != nil {
			break
		}
		if readDesktopApp(ctx, t).GUI {
			continue
		}
		if args, ok := probeACP(ctx, scanCandidate{Name: name, Bin: filepath.Base(t), Path: t}); ok {
			note := label + " is a desktop app, so Argus uses the command-line tool it ships: " + t
			return Harness{Path: t, Args: args, Kind: KindACP}, note, nil
		}
	}
	what := "a " + app.Kind
	if app.Kind == "desktop app" || app.Kind == "" {
		what = "a desktop app"
	}
	msg := label + " is " + what + " with a window, not a chat program, so Argus can't talk to it directly"
	if app.Unsure {
		msg = label + " looks like " + what + " with a window (Argus couldn't look inside it), so Argus can't talk to it directly"
	}
	if urls, owned := localAPIs(ctx, app); len(urls) > 0 {
		if owned {
			return Harness{}, "", &ProgramError{Msg: msg + ". But it's serving a local API at " + urls[0] + ".",
				Hint: "Add it under Custom with the address " + urls[0] + " and no key. It only works while " + label + " is open."}
		}
		return Harness{}, "", &ProgramError{Msg: msg + ". Something on this computer serves a local API at " + urls[0] + "; it may be this app.",
			Hint: "If that's " + label + "'s server, add it under Custom with the address " + urls[0] + "."}
	}
	hint := "Three things work: its command-line tool, if it has one (add that file instead); its local API server, if it has one (switch it on in the app's settings, leave the app open, and check again); or the AI service it uses, added under Providers with your own key."
	if len(tools) > 0 {
		hint = "It ships " + filepath.Base(tools[0]) + ", which didn't answer as an ACP agent. If that's its command-line chat, add it as a plain command. " +
			"Otherwise: switch on a local API server in the app's settings and check again, or add the AI service it uses under Providers."
	}
	return Harness{}, "", &ProgramError{Msg: msg + ". It has no command-line tool Argus could use and no local API running.", Hint: hint}
}
