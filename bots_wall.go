package main

// Agent chat is Argus chat (the owner, 2026-12-04: "make agent chat also like Argus chat so everything is consistent,
// with some rules like agents not being allowed to access my pc or other agent desktops").
//
// Same tools: a bot's file, web and memory tools are Argus's own, by the same names and the same short schemas
// (file_read, file_list, file_search, file_write, file_edit, web_search, fetch_page, recall, remember, forget,
// run_shell, argus_status), run by the same code as the main chat (pureFileRun, pureWriteRun, pureWebRun,
// pureMemoryRun), with the same call repairs (pureFixCalls). Approvals those runners ask for land on the bot's own
// thread (withAsker), not the main chat.
//
// The wall, enforced here in code (no prompt rule):
//   - no terminal on the user's computer: run_shell exists only in a bot's own Linux computer (the Terminal kit
//     needs one, like the desktop kit);
//   - a bot without its own computer has one folder, its workspace, and nothing else: a path outside it is refused
//     with no card to approve it;
//   - a bot with its own computer reads and writes inside it only; if the computer isn't available, file tools stop
//     rather than fall back to this computer's disk;
//   - no fetch to this computer or its network (localhost, LAN, link-local), and redirects there are refused too;
//   - no other bot's computer, folder or desktop: an argument naming one is refused;
//   - no Argus browser (it holds the user's own sessions) and no view of the user's screen: no kit carries them.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// ---------------- approvals routed by the caller ----------------

type askerKey struct{}

// asker answers an approval card for whoever runs the tool (a bot's thread); nil = the main chat's card.
type asker func(ctx context.Context, title, detail string) bool

func withAsker(ctx context.Context, f asker) context.Context {
	return context.WithValue(ctx, askerKey{}, f)
}

func askerFrom(ctx context.Context) asker {
	if ctx == nil {
		return nil
	}
	f, _ := ctx.Value(askerKey{}).(asker)
	return f
}

// ---------------- Argus's schemas on the team ----------------

// botPureSchemas are Argus's own tool schemas by name: a bot with one of these names gets Argus's schema.
func botPureSchemas() map[string]llm.Tool {
	m := map[string]llm.Tool{}
	add := func(ts []llm.Tool) {
		for _, t := range ts {
			m[t.Function.Name] = t
		}
	}
	add([]llm.Tool{pureShellTool()})
	add(pureFileTools())
	add(pureWriteTools())
	add(pureDocTools())
	add(pureWebTools())
	add(pureMemoryTools())
	add(pureStatusTools())
	add(pureManualTools())
	return m
}

// botRunsPure: this call runs through the main chat's own runner.
func botRunsPure(name string) bool {
	return isPureFile(name) || isPureWrite(name) || isPureDoc(name) || isPureWeb(name) || isPureMemory(name)
}

// botFileTool: a tool whose arguments name a path on disk.
func botFileTool(name string) bool {
	return isPureFile(name) || isPureWrite(name) || isPureDoc(name) || name == "csv_report" || name == "csv_summary"
}

// botPathKeys are the argument names that hold a path.
var botPathKeys = []string{"path", "file", "folder", "dir", "root", "csv", "input", "output", "out", "src", "dest"}

// ---------------- the wall ----------------

// botWall says why a bot's call is refused ("" = it may run). env is the bot's tool env.
func (a *App) botWall(ctx context.Context, x *botBox, name, args string) string {
	b := x.bot
	if why := botOthersWall(b, args); why != "" {
		return why
	}
	m := parseArgsMap(args)
	if name == pureFetchName {
		raw, _ := m["url"].(string)
		raw = strings.TrimSpace(raw)
		if !strings.Contains(raw, "://") {
			raw = "https://" + raw
		}
		if u, err := url.Parse(raw); err == nil && u.Hostname() != "" && botPrivateHost(ctx, u.Hostname()) {
			return "Not fetched: " + u.Host + " is on the user's computer or its network, which " + b.Name + " can't reach. Public web addresses work."
		}
	}
	if !botFileTool(name) {
		return ""
	}
	if botPlace(b) == "sandbox" {
		if _, err := x.instance(ctx); err != nil {
			return "Not run: " + b.Name + "'s Linux computer isn't available (" + err.Error() + "), and its files live only there."
		}
		return "" // paths map into its own computer (internal/tools/workspace.go): nothing reaches this one
	}
	env := x.envFor(ctx)
	root := botFolder(b)
	for _, k := range botPathKeys {
		p, ok := m[k].(string)
		if !ok || strings.TrimSpace(p) == "" {
			continue
		}
		full, ok := env.LocalPath(p)
		if !ok || !botInsideReal(root, full) {
			return "Not run: " + p + " is outside " + b.Name + "'s workspace (" + root + "). " + b.Name + " reaches only that folder on the user's computer."
		}
	}
	return ""
}

// botOthersWall refuses an argument that names another bot's computer or folder.
func botOthersWall(b Bot, args string) string {
	if strings.TrimSpace(args) == "" {
		return ""
	}
	low := strings.ToLower(filepath.ToSlash(args))
	for _, o := range loadBotsStore().Bots {
		if o.ID == b.ID || o.ID == botManagerID {
			continue
		}
		if o.InstanceID != "" && o.InstanceID != b.InstanceID && strings.Contains(args, o.InstanceID) {
			return "Not run: that is " + o.Name + "'s computer. Each bot works only in its own."
		}
		if d := strings.ToLower(filepath.ToSlash(botDir(o.ID))); d != "" && strings.Contains(low, d) {
			return "Not run: that is " + o.Name + "'s folder. Each bot works only in its own."
		}
	}
	return ""
}

// botInsideReal: p is in root once both are resolved through symlinks (the deepest part of p that exists).
func botInsideReal(root, p string) bool {
	r, err := filepath.EvalSymlinks(filepath.Clean(root))
	if err != nil {
		r = filepath.Clean(root)
	}
	q := filepath.Clean(p)
	rest := ""
	for {
		if real, err := filepath.EvalSymlinks(q); err == nil {
			q = filepath.Join(real, rest)
			break
		}
		parent := filepath.Dir(q)
		if parent == q {
			break
		}
		rest = filepath.Join(filepath.Base(q), rest)
		q = parent
	}
	rel, err := filepath.Rel(r, q)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// botPrivateHost is tools.PrivateHost (localhost, LAN, link-local, a name that resolves there); a hook in tests.
var botPrivateHost = func(ctx context.Context, host string) bool {
	if pureHostHook != nil {
		return pureHostHook(host)
	}
	return tools.PrivateHost(ctx, host)
}

// ---------------- running a call the way the main chat does ----------------

// session is the bot's stand-in chat for the main chat's runners: its id, and its own env (folder or computer).
func (x *botBox) session(ctx context.Context) *session {
	x.mu.Lock()
	s := x.sess
	x.mu.Unlock()
	if s != nil {
		return s
	}
	env := x.envFor(ctx)
	s = &session{id: "bot:" + x.bot.ID, env: env, folder: env.Root}
	x.mu.Lock()
	x.sess = s
	x.mu.Unlock()
	return s
}

// botPureRun runs a file, web or memory call through the main chat's runner, with its cards on the bot's thread.
func (a *App) botPureRun(ctx context.Context, x *botBox, name, args string) string {
	id := x.bot.ID
	ctx = withAsker(ctx, func(c context.Context, title, detail string) bool {
		if isPureWrite(name) || isPureDocWrite(name) {
			return true // the wall already kept the path inside its own folder or computer: nothing of the user's changes
		}
		return a.botGate(c, id, title, detail) // memory is the user's: the card asks on the bot's thread
	})
	ctx = withFloorAsker(ctx, func(c context.Context, title, detail string) bool { // the floor asks even in Full access
		return a.botAskWithin(c, id, title, detail, floorWait)
	})
	s := x.session(ctx)
	c := llm.ToolCall{ID: "bot", Type: "function"}
	c.Function.Name, c.Function.Arguments = name, args
	var out string
	switch {
	case isPureDoc(name):
		out = a.pureDocRun(ctx, s, c)
	case isPureWrite(name):
		out = a.pureWriteRun(ctx, s, c)
	case isPureFile(name):
		out = a.pureFileRun(ctx, s, c)
	case isPureWeb(name):
		out = a.pureWebRun(ctx, s, c)
	case isPureMemory(name):
		out = a.pureMemoryRun(ctx, s, c)
	default:
		return "Not run: there is no tool called " + name + "."
	}
	return out
}

// botShell is run_shell in the bot's own computer, the way the main chat runs it: one command, the same
// "never runs" list, the same output cap. The env's gate (botGate) asks on the bot's thread.
func (a *App) botShell(ctx context.Context, x *botBox, args string) string {
	if botPlace(x.bot) != "sandbox" {
		return "Not run: " + x.bot.Name + " has no terminal on the user's computer. Commands run only in a bot's own Linux computer."
	}
	cmd := pureCommand(args)
	if cmd == "" {
		return "Not run: the call had no command. " + pureShellName + " takes {\"command\": \"…\"}."
	}
	if why := tools.Blocked(cmd); why != "" {
		return "Not run: " + why + "."
	}
	if a.workMode() == "plan" && !(readOnlyCmd(cmd) || versionCheck.MatchString(cmd)) {
		return "Not run: Plan mode, where only commands that read run. Nothing was changed."
	}
	if _, err := x.instance(ctx); err != nil {
		return "Not run: " + x.bot.Name + "'s Linux computer isn't available: " + err.Error()
	}
	b, _ := json.Marshal(map[string]any{"command": cmd, "timeout_s": pureShellTimeout})
	return capOutput(tools.RunCtx(ctx, x.envFor(ctx), pureShellName, string(b)), pureOutCap)
}

// botWallLine is the fact on the system line about what a bot reaches.
func botWallLine(b Bot) string {
	if botPlace(b) == "sandbox" {
		return fmt.Sprintf("%s reaches its own Linux computer and the public web; the user's computer, the user's local network and the other bots' computers are outside its reach.", b.Name)
	}
	if botWantsComputer(b.Kits) {
		return fmt.Sprintf("On the user's computer %s reaches its workspace folder %s and nothing else: no terminal runs there, and the user's local network and the other bots' folders are outside its reach.", b.Name, botFolder(b))
	}
	return fmt.Sprintf("%s has no files or terminal; the user's computer and the other bots' computers are outside its reach.", b.Name)
}
