package main

// 0.31.0 Stage 1: the terminal comes back to the pure chat (the owner, 2 Dec 2026: "slowly and cautiously, start adding
// back the terminal features first"). One tool, run_shell, sent through the provider's own tool field. The rules
// (docs/PURE-MODELS.md, "Stage 1"):
//   - the system line says what is connected, built from the tools actually sent (a fact, never an instruction);
//   - a call and its result stay together in the history; narration with no call behind it is still dropped;
//   - a turn with no tool call is the same single model call as 0.30.1;
//   - at most pureMaxSteps model calls a turn;
//   - the composer's approval switch decides what asks first (Ask, Auto, Full access); disk-wiping commands never run;
//   - a reply that says it did work while no command ran this turn gets a "No command ran" tag.

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/connect"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// pureToolsOn switches Stage 1 on. Off, a pure turn is exactly 0.30.1 (no tools sent).
var pureToolsOn = true

const (
	pureShellName    = "run_shell"
	pureNudgeStep    = 8    // 0.37.0: the step whose last result carries pureNudgeLine
	pureShellTimeout = 60   // seconds a command may run
	pureOutCap       = 8000 // characters of output the model gets back (the end is kept)
)

// pureShellTool is the one tool Stage 1 sends: a command and nothing else (no background jobs yet: Stage 3).
func pureShellTool() llm.Tool {
	var t llm.Tool
	t.Type = "function"
	t.Function.Name = pureShellName
	t.Function.Description = "Run a command in the terminal on this computer and get back its exit code and output. The working folder stays the same between calls (cd sticks). Commands stop after " + fmt.Sprint(pureShellTimeout) + " seconds."
	t.Function.Parameters = map[string]any{
		"type": "object",
		"properties": map[string]any{
			"command": map[string]any{"type": "string", "description": "The command to run"},
			"reason":  map[string]any{"type": "string", "description": "Held delete: user's words"},
		},
		"required": []string{"command"},
	}
	return t
}

// pureToolsHook decides the tools in tests (nil = the real check).
var pureToolsHook func() []llm.Tool

// pureTools is what this turn sends: run_shell when the model that will answer can call tools, else nothing.
// The model answering is the first in the route; a model known or checked not to call tools keeps plain chat
// instead of the turn moving to another model.
func (a *App) pureTools() []llm.Tool { return a.pureToolsFor(a.cfg) }

// pureToolsFor is what a turn routed with cfg sends (Unreleased: the chat's own model, a.turnCfg, not the saved
// default; a chat on one model was judged by another model's verdict before, and sent no tools).
func (a *App) pureToolsFor(cfg *config.Config) []llm.Tool {
	if !pureToolsOn {
		return nil
	}
	if pureToolsHook != nil {
		return pureToolsHook()
	}
	if cfg == nil {
		return nil
	}
	list := llm.Targets(cfg, false)
	if len(list) == 0 {
		return nil
	}
	t := list[0]
	if !llm.CanUseTools(t.Provider, t.Model) || toolCheck(t.Provider, t.Model) == toolsChat {
		return nil
	}
	return a.withAppTools(a.withScreen(a.pureSees(pureSet())))
}

// withAppTools adds app_tools and app_run (0.34.0, internal/connect/hub.go) when the signed-in account has an app
// from the gateway that Argus can use now: two fixed tools for every connected app, so the list stays short.
func (a *App) withAppTools(set []llm.Tool) []llm.Tool {
	if !pureAppsOn || a.conn == nil {
		return set
	}
	return append(set, a.conn.AppTools()...)
}

// pureAppsOn switches the gateway apps into the pure chat (0.34.0).
var pureAppsOn = true

// pureSet is every tool a turn sends to a model that can call tools: run_shell (0.31.0), then the three that read
// files (0.32.0, pure_files.go), then the two that write them (0.34.0 candidate, pure_writes.go), then the three for
// long jobs (0.35.0 candidate, pure_jobs.go), with run_shell's description saying what becomes a job, then git,
// run_code and install_tool (0.36.0 candidate, pure_stage5.go), then web_search and fetch_page (0.37.0 candidate,
// pure_web.go), then recall, remember and forget (0.38.0 candidate, pure_memory.go), then the five browser tools
// (0.39.0 candidate, pure_browser.go), then argus_status, the secure forms and the three document tools (pure_docs.go).
func pureSet() []llm.Tool {
	out := pureBrowserSet()
	if pureFilesOn && pureWritesOn && pureJobsOn && pureStage5On && pureWebOn && pureMemoryOn && pureBrowserOn {
		out = append(out, pureBMediaTools()...)   // the page's pictures and media (browser_media.go)
		out = append(out, pureBGestureTools()...) // swipe and watch (pure_browser_gestures.go)
		out = append(out, pureBTabsTools()...)    // every tab: look and close (pure_browser_tabs.go)
		out = append(out, pureAttachTools()...)   // files in the reply (reply_files.go)
		out = append(out, pureExtrasTools()...)   // look, hear, clipboard, notify, checkpoints: one tool (pure_extras.go)
	}
	if pureFilesOn && pureWritesOn && pureJobsOn && pureStage5On && pureWebOn && pureMemoryOn && pureBrowserOn && pureStatusOn {
		out = append(out, pureStatusTools()...)  // Unreleased (plan step 3): Argus's own state in one call
		out = append(out, pureProgramTools()...) // Unreleased: an agent program on this computer as a model (pure_programs.go)
	}
	if pureFilesOn && pureWritesOn && pureJobsOn && pureStage5On && pureWebOn && pureMemoryOn && pureBrowserOn && pureManualOn {
		out = append(out, pureManualTools()...) // Unreleased: the built-in user guide (pure_manual.go)
	}
	if pureFilesOn && pureWritesOn && pureJobsOn && pureStage5On && pureWebOn && pureMemoryOn && pureBrowserOn && pureSecretsOn {
		out = append(out, pureSecretTools()...) // 0.40.0: secure forms (pure_secrets.go)
	}
	if pureFilesOn && pureWritesOn && pureJobsOn && pureStage5On && pureWebOn && pureMemoryOn && pureBrowserOn && pureDocsOn {
		out = append(out, pureDocTools()...) // PDF, Word, Excel and PowerPoint (pure_docs.go)
	}
	if pureFilesOn && pureWritesOn && pureJobsOn && pureStage5On && pureWebOn && pureMemoryOn && pureBrowserOn {
		out = pureSkillSet(out) // load_skill and write_skill (pure_skills.go), before the views, which stay last
	}
	if pureFilesOn && pureWritesOn && pureJobsOn && pureStage5On && pureWebOn && pureMemoryOn && pureBrowserOn && pureViewsOn {
		out = append(out, pureViewTools()...) // views and the players (pure_views.go)
	}
	return out
}

// pureBrowserSet is the 0.39.0 candidate set: the 0.38.0 set and, with pureBrowserOn, the browser tools.
func pureBrowserSet() []llm.Tool {
	out := pureMemorySet()
	if pureFilesOn && pureWritesOn && pureJobsOn && pureStage5On && pureWebOn && pureMemoryOn && pureBrowserOn {
		out = append(out, pureBrowserTools()...)
	}
	return out
}

// pureMemorySet is the 0.38.0 candidate set: the 0.37.0 set and, with pureMemoryOn, recall, remember and forget.
func pureMemorySet() []llm.Tool {
	out := pureWebSet()
	if pureFilesOn && pureWritesOn && pureJobsOn && pureStage5On && pureWebOn && pureMemoryOn {
		out = append(out, pureMemoryTools()...)
	}
	return out
}

// pureWebSet is the 0.37.0 candidate set: the 0.36.0 set and, with pureWebOn, web_search and fetch_page.
func pureWebSet() []llm.Tool {
	out := pureStage5Set()
	if pureFilesOn && pureWritesOn && pureJobsOn && pureStage5On && pureWebOn {
		out = append(out, pureWebTools()...)
	}
	return out
}

// pureStage5Set is the 0.36.0 candidate set: the 0.35.0 set and, with pureStage5On, git, run_code and install_tool.
func pureStage5Set() []llm.Tool {
	out := pureJobSet()
	if pureFilesOn && pureWritesOn && pureJobsOn && pureStage5On {
		out = append(out, pureStage5Tools()...)
	}
	return out
}

// pureJobSet is the 0.35.0 candidate set: the 0.34.0 set and, with pureJobsOn, the three job tools.
func pureJobSet() []llm.Tool {
	out := pureWriteSet()
	if pureFilesOn && pureWritesOn && pureJobsOn {
		out[0] = pureShellJobTool()
		out = append(out, pureJobTools()...)
	}
	return out
}

// pureWriteSet is the 0.34.0 candidate set: the 0.32.x set and, with pureWritesOn, the two writers.
func pureWriteSet() []llm.Tool {
	out := pureReadSet()
	if pureFilesOn && pureWritesOn {
		out = append(out, pureWriteTools()...)
	}
	return out
}

// pureReadSet is the 0.32.x set: run_shell and, with pureFilesOn, the three readers.
func pureReadSet() []llm.Tool {
	out := []llm.Tool{pureShellTool()}
	if pureFilesOn {
		out = append(out, pureFileTools()...)
	}
	return out
}

// ---------------- names and arguments every model can get right ----------------

// pureAliases are the names models trained on other agents use for a terminal tool (normalised: lower case,
// letters and digits only). 0.31.0: "read_file vs file_read" (the owner) is the same problem one tool later.
var pureAliases = map[string]string{
	"bash": pureShellName, "shell": pureShellName, "sh": pureShellName, "terminal": pureShellName, "zsh": pureShellName,
	"powershell": pureShellName, "pwsh": pureShellName, "cmd": pureShellName, "command": pureShellName,
	"exec": pureShellName, "execute": pureShellName, "run": pureShellName, "runcommand": pureShellName,
	"executecommand": pureShellName, "runterminalcmd": pureShellName, "runterminalcommand": pureShellName,
	"runshellcommand": pureShellName, "shellexec": pureShellName, "runbash": pureShellName, "bashtool": pureShellName,
	"executebash": pureShellName, "runcmd": pureShellName, "terminalexec": pureShellName, "runinterminal": pureShellName,
	"shellcommand": pureShellName, "localshell": pureShellName, "computer": "", // computer use is not a terminal
}

// pureArgKeys are argument names models use for the command.
var pureArgKeys = []string{"command", "cmd", "commands", "command_line", "commandLine", "script", "input", "code", "bash", "shell", "args", "argv"}

func normName(n string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(n) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// pureResolve maps a tool name a model wrote to run_shell ("" = not ours).
func pureResolve(name string) string {
	s := strings.TrimSpace(name)
	for _, sep := range []string{".", ":", "/"} {
		if i := strings.LastIndex(s, sep); i >= 0 {
			s = s[i+1:]
		}
	}
	if s == pureShellName || normName(s) == normName(pureShellName) {
		return pureShellName
	}
	if v, ok := pureAliases[normName(s)]; ok {
		return v
	}
	return llm.ResolveName(s, []string{pureShellName})
}

// pureCommand reads the command out of the arguments a model sent, whatever it called the field:
// {"command":"ls"}, {"cmd":"ls"}, {"command":["bash","-lc","ls"]}, {"commands":["cd x","ls"]} or a bare string.
func pureCommand(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var any0 any
	if json.Unmarshal([]byte(raw), &any0) != nil {
		if m, ok := llm.ParseArgs(raw); ok {
			any0 = m
		} else {
			return ""
		}
	}
	switch v := any0.(type) {
	case string:
		return strings.TrimSpace(v)
	case []any:
		return joinArgv(v)
	case map[string]any:
		for _, k := range pureArgKeys {
			switch x := v[k].(type) {
			case string:
				if strings.TrimSpace(x) != "" {
					return strings.TrimSpace(x)
				}
			case []any:
				if k == "commands" {
					parts := []string{}
					for _, p := range x {
						if s, ok := p.(string); ok && strings.TrimSpace(s) != "" {
							parts = append(parts, strings.TrimSpace(s))
						}
					}
					return strings.Join(parts, " && ")
				}
				if c := joinArgv(x); c != "" {
					return c
				}
			}
		}
		if len(v) == 1 { // one field, any name
			for _, x := range v {
				if s, ok := x.(string); ok {
					return strings.TrimSpace(s)
				}
			}
		}
	}
	return ""
}

// joinArgv turns ["bash","-lc","ls -la"] into "ls -la" and ["ls","-la"] into "ls -la".
func joinArgv(v []any) string {
	parts := []string{}
	for _, p := range v {
		if s, ok := p.(string); ok {
			parts = append(parts, s)
		}
	}
	if len(parts) >= 3 {
		switch strings.ToLower(filepath.Base(parts[0])) {
		case "bash", "sh", "zsh", "pwsh", "powershell", "powershell.exe", "cmd", "cmd.exe":
			if f := strings.ToLower(parts[1]); f == "-c" || f == "-lc" || f == "/c" || f == "-command" {
				return strings.TrimSpace(strings.Join(parts[2:], " "))
			}
		}
	}
	return strings.TrimSpace(strings.Join(parts, " "))
}

// pureFixCalls repairs the calls of one reply: an alias becomes run_shell and the arguments become {"command":…}.
// A call to anything else stays as it is, and is answered with the fact that no such tool is connected.
//
// sent names the tools the turn sent (none = run_shell alone, as in 0.31.0). 0.32.0: read_file, cat, ls, glob, grep
// and the other names agents use for reading files reach file_read, file_list or file_search the same way.
func pureFixCalls(calls []llm.ToolCall, sent ...string) (out []llm.ToolCall, repairs []string) {
	if len(sent) == 0 {
		sent = []string{pureShellName}
	}
	for i, c := range calls {
		if strings.TrimSpace(c.ID) == "" {
			c.ID = fmt.Sprintf("call_%d_%d", time.Now().UnixNano()%1e6, i)
		}
		c.Type = "function"
		if strings.HasPrefix(c.Function.Name, "app_") && !toolNamed(sent, c.Function.Name) && toolNamed(sent, connect.AppRunName) {
			// 0.34.0: an app tool called by its own name (app_gmail_list_messages) runs through app_run.
			inner := map[string]any{}
			_ = json.Unmarshal([]byte(c.Function.Arguments), &inner)
			b, _ := json.Marshal(map[string]any{"name": strings.TrimPrefix(c.Function.Name, "app_"), "arguments": inner})
			repairs = append(repairs, c.Function.Name+" → "+connect.AppRunName)
			c.Function.Name, c.Function.Arguments = connect.AppRunName, string(b)
			out = append(out, c)
			continue
		}
		n, alias := pureResolveIn(c.Function.Name, sent)
		if browserBare[alias] && toolNamed(sent, pureBOpenName) {
			if b := pureBrowserAction(c.Function.Arguments); b != "" {
				n = b // 0.39.0: the old loop's browser tool, browser-use and the like, with {"action": "click"}
			}
		}
		if isPureScreen(n) && toolNamed(sent, n) { // Stage 9: distro_desktop, computer, desktop_screenshot …
			if c.Function.Name != n {
				repairs = append(repairs, c.Function.Name+" → "+n)
			}
			c.Function.Name = n
			out = append(out, c)
			continue
		}
		if isPureBrowser(n) && toolNamed(sent, n) { // 0.39.0: browser_navigate, browser_snapshot, take_screenshot …
			if c.Function.Name != n {
				repairs = append(repairs, c.Function.Name+" → "+n)
			}
			c.Function.Name = n
			if a := pureBrowserArgsFor(n, c.Function.Arguments); a != c.Function.Arguments {
				c.Function.Arguments = a
				repairs = append(repairs, "arguments → "+n)
			}
			out = append(out, c)
			continue
		}
		if isPureWrite(n) || alias == "strreplaceeditor" || alias == "strreplacebasededittool" {
			n = pureWriteResolve(n, alias, c.Function.Arguments)
		}
		if isPureFile(n) || isPureWrite(n) { // a text-file tool on a .pdf, .docx, .xlsx or .pptx path: the document tool answers
			args := c.Function.Arguments
			if isPureFile(n) {
				args = pureFileArgsFor(n, alias, args)
			} else {
				args = pureWriteArgsFor(n, args)
			}
			if d := pureDocFor(n, args); d != "" && toolNamed(sent, d) {
				n, c.Function.Arguments = d, args
			}
		}
		if isPureDoc(n) && toolNamed(sent, n) { // read_pdf, create_docx, edit_excel …
			if c.Function.Name != n {
				repairs = append(repairs, c.Function.Name+" → "+n)
			}
			c.Function.Name = n
			if a := pureDocArgsFor(n, c.Function.Arguments); a != c.Function.Arguments {
				c.Function.Arguments = a
				repairs = append(repairs, "arguments → "+n)
			}
			out = append(out, c)
			continue
		}
		if isPureWrite(n) && toolNamed(sent, n) {
			if c.Function.Name != n {
				repairs = append(repairs, c.Function.Name+" → "+n)
			}
			c.Function.Name = n
			if a := pureWriteArgsFor(n, c.Function.Arguments); a != c.Function.Arguments {
				c.Function.Arguments = a
				repairs = append(repairs, "arguments → "+n)
			}
			out = append(out, c)
			continue
		}
		if isPureMemory(n) && (alias == "memory" || pureMemoryResolve(alias) != "") {
			n = pureMemoryAction(n, alias, c.Function.Arguments) // 0.38.0: {"action":"delete"} on a "memory" tool
		}
		if isPureMemory(n) && toolNamed(sent, n) { // 0.38.0: memory_search, save_memory, delete_memory …
			if c.Function.Name != n {
				repairs = append(repairs, c.Function.Name+" → "+n)
			}
			c.Function.Name = n
			if a := pureMemoryArgsFor(n, c.Function.Arguments); a != c.Function.Arguments {
				c.Function.Arguments = a
				repairs = append(repairs, "arguments → "+n)
			}
			out = append(out, c)
			continue
		}
		if isPureWeb(n) && toolNamed(sent, n) { // 0.37.0: google_search, fetch_url, browse …
			if c.Function.Name != n {
				repairs = append(repairs, c.Function.Name+" → "+n)
			}
			c.Function.Name = n
			if a := pureWebArgsFor(n, c.Function.Arguments); a != c.Function.Arguments {
				c.Function.Arguments = a
				repairs = append(repairs, "arguments → "+n)
			}
			out = append(out, c)
			continue
		}
		if isPureStage5(n) && toolNamed(sent, n) { // 0.36.0: git_status, execute_code, pip_install …
			if c.Function.Name != n {
				repairs = append(repairs, c.Function.Name+" → "+n)
			}
			c.Function.Name = n
			if a := pureStage5ArgsFor(n, alias, c.Function.Arguments); a != c.Function.Arguments {
				c.Function.Arguments = a
				repairs = append(repairs, "arguments → "+n)
			}
			out = append(out, c)
			continue
		}
		if isPureJob(n) && toolNamed(sent, n) { // 0.35.0: bash_output, kill_shell, send_input …
			if c.Function.Name != n {
				repairs = append(repairs, c.Function.Name+" → "+n)
			}
			c.Function.Name = n
			if a := pureJobArgsFor(n, c.Function.Arguments); a != c.Function.Arguments {
				c.Function.Arguments = a
				repairs = append(repairs, "arguments → "+n)
			}
			out = append(out, c)
			continue
		}
		if isPureFile(n) {
			if c.Function.Name != n {
				repairs = append(repairs, c.Function.Name+" → "+n)
			}
			c.Function.Name = n
			if a := pureFileArgsFor(n, alias, c.Function.Arguments); a != c.Function.Arguments {
				c.Function.Arguments = a
				repairs = append(repairs, "arguments → "+n)
			}
			out = append(out, c)
			continue
		}
		if n == pureShellName {
			if c.Function.Name != n {
				repairs = append(repairs, c.Function.Name+" → "+n)
			}
			c.Function.Name = n
			cmd := pureCommand(c.Function.Arguments)
			fixed := map[string]any{"command": cmd}
			if toolNamed(sent, pureLogName) && pureShellBackground(c.Function.Arguments) {
				fixed["background"] = true // 0.35.0: run_in_background and the like start a job at once
			}
			if r := delReason(c.Function.Arguments); r != "" {
				fixed["reason"] = r // Unreleased (live eval, 9 Dec 2026): the two-step delete reads it; dropping it here held every confirmed delete
			}
			b, _ := json.Marshal(fixed)
			if string(b) != c.Function.Arguments {
				repairs = append(repairs, "arguments → command")
			}
			c.Function.Arguments = string(b)
		} else if strings.TrimSpace(c.Function.Arguments) == "" {
			c.Function.Arguments = "{}"
		} else if _, ok := llm.ParseArgs(c.Function.Arguments); !ok {
			c.Function.Arguments = "{}"
		}
		out = append(out, c)
	}
	return out, repairs
}

// ---------------- what asks first ----------------

// readOnlyCmd is true for a command that only looks: every part of it (split on | ; && ||) starts with a known
// read-only program, and nothing writes a file or runs a command inside a command. Auto runs these without asking.
func readOnlyCmd(cmd string) bool {
	c := strings.TrimSpace(cmd)
	if in, ok := shellWrapped(c); ok { // Unreleased: sh -c 'pwd' is pwd (the owner's screenshot: every wrapped pwd asked)
		return readOnlyCmd(in)
	}
	if c == "" || strings.ContainsAny(c, "`\n") || strings.Contains(c, "$(") || strings.Contains(c, "<(") {
		return false
	}
	c = quietRedirect.ReplaceAllString(c, " ") // QA 2026-12-10 (G5): only whole redirections; "2>nulx" writes a file
	if strings.Contains(c, ">") {
		return false
	}
	if strings.Contains(strings.ReplaceAll(c, "&&", ""), "&") { // "ls & touch x": a lone & runs the rest in the background
		return false
	}
	if tools.Blocked(c) != "" {
		return false
	}
	// A fetch from this computer (curl http://localhost:8877/ checking a dev server) is a look too; the network
	// guard sees the rest of the command without it.
	var others []string
	for _, part := range splitCmdParts(c) {
		if !localFetch(part) {
			others = append(others, part)
		}
	}
	if tools.Risky(strings.Join(others, " ; ")) {
		return false
	}
	for _, part := range splitCmdParts(c) {
		f := strings.Fields(part)
		if len(f) == 0 {
			continue
		}
		if localFetch(part) {
			continue
		}
		prog := strings.ToLower(filepath.Base(f[0]))
		prog = strings.TrimSuffix(prog, ".exe")
		if !readOnlyProgs[prog] {
			return false
		}
		rest := " " + strings.ToLower(strings.Join(f[1:], " ")) + " "
		switch prog {
		case "find":
			for _, bad := range []string{" -delete", " -exec", " -execdir", " -ok", " -fprint", " -fls"} {
				if strings.Contains(rest, bad) {
					return false
				}
			}
		case "git":
			if len(f) < 2 || !readOnlyGit[strings.ToLower(f[1])] {
				return false
			}
			if roHasFlag(f[2:], "--output", "--ext-diff", "--textconv", "-O", "--open-files-in-pager") {
				return false // git diff/log/show --output=FILE writes; ext-diff/textconv/-O run programs
			}
			switch strings.ToLower(f[1]) {
			case "branch":
				if gitBranchChange.MatchString(rest) || (roHasValue(f[2:]) && !roHasFlag(f[2:], "-l", "--list", "--contains", "--no-contains", "--merged", "--no-merged", "--points-at")) {
					return false // "git branch evil" creates a branch
				}
			case "remote":
				r := f[2:]
				for len(r) > 0 && (r[0] == "-v" || r[0] == "--verbose") {
					r = r[1:]
				}
				if len(r) > 0 && r[0] != "show" && r[0] != "get-url" {
					return false // git remote add / set-url / remove / rename / prune
				}
			}
		case "sed":
			// Merge 2026-12-10: main's sedReadOnly split the script on spaces and ";" ("sed -n '/foo bar/p'" and
			// "{p;q}" asked); cmdWritesOrRuns below reads the quoted script and refuses w, W, e, r-to-pipe and -i.
			if strings.Contains(rest, " -i") || strings.Contains(rest, " --in-place") || !sedReadOnly(shellWords(part)[1:]) && argsWriteOrRun("sed", shellWords(part)[1:]) {
				return false
			}
		case "sort":
			if roHasFlag(f[1:], "-o", "--output", "--compress-program") {
				return false
			}
		case "tree":
			if roHasFlag(f[1:], "-o") {
				return false
			}
		case "rg":
			if roHasFlag(f[1:], "--pre") {
				return false // rg --pre CMD runs CMD on every file
			}
		case "fd":
			if roHasFlag(f[1:], "-x", "-X", "--exec", "--exec-batch") {
				return false
			}
		case "command":
			// QA 2026-12-10: "command touch f" runs touch; only command -v/-V (look a program up) is a look
			if len(f) < 2 || (f[1] != "-v" && f[1] != "-V") {
				return false
			}
		}
		if cmdWritesOrRuns(part) { // QA 2026-12-10: sed w/e/--in-place, sort --output, rg --pre, fd -x, git remote add …
			return false
		}
	}
	return true
}

// shellWrapped unwraps one command handed to a shell: "sh -c 'cd / && pwd'", "bash -lc \"ls\"",
// "exec /bin/bash --login -c '...'". It returns the inner command when the whole line is that and nothing else.
func shellWrapped(c string) (string, bool) {
	c = strings.TrimSpace(c)
	c = strings.TrimSpace(strings.TrimPrefix(c, "exec "))
	f := strings.Fields(c)
	if len(f) < 3 {
		return "", false
	}
	switch strings.TrimSuffix(strings.ToLower(filepath.Base(f[0])), ".exe") {
	case "sh", "bash", "dash", "zsh", "ash":
	default:
		return "", false
	}
	rest := strings.TrimSpace(c[len(f[0]):])
	for {
		switch {
		case strings.HasPrefix(rest, "--login "):
			rest = strings.TrimSpace(rest[len("--login "):])
			continue
		case strings.HasPrefix(rest, "-l "):
			rest = strings.TrimSpace(rest[len("-l "):])
			continue
		}
		break
	}
	switch {
	case strings.HasPrefix(rest, "-c "):
		rest = strings.TrimSpace(rest[3:])
	case strings.HasPrefix(rest, "-lc "):
		rest = strings.TrimSpace(rest[4:])
	default:
		return "", false
	}
	if len(rest) < 2 {
		return "", false
	}
	q := rest[0]
	if (q != '\'' && q != '"') || rest[len(rest)-1] != q {
		return "", false
	}
	in := rest[1 : len(rest)-1]
	if strings.ContainsRune(in, rune(q)) || (q == '"' && strings.ContainsAny(in, "$\\")) {
		return "", false // quoting games or expansion inside: not unwrapped, so it asks
	}
	return in, true
}

// roHasFlag is true when any argument is one of flags, alone, with =value, or (for a one-letter flag) with its value
// glued on ("-Ocmd", "-o/tmp/x").
func roHasFlag(args []string, flags ...string) bool {
	for _, a := range args {
		a = strings.Trim(a, `'"`)
		for _, fl := range flags {
			if a == fl || strings.HasPrefix(a, fl+"=") || (len(fl) == 2 && fl[1] != '-' && strings.HasPrefix(a, fl)) {
				return true
			}
		}
	}
	return false
}

// roHasValue is true when an argument isn't an option.
func roHasValue(args []string) bool {
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			return true
		}
	}
	return false
}

// sedReadOnly is true when every sed script only prints, deletes from the output or substitutes, with no e, w or W
// command or s///e, s///w flag (GNU sed runs a command for "e" and writes a file for "w"). A script file (-f) asks.
func sedReadOnly(args []string) bool {
	var scripts []string
	explicit := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-e" || a == "--expression":
			if i+1 >= len(args) {
				return false
			}
			scripts, explicit = append(scripts, args[i+1]), true
			i++
		case strings.HasPrefix(a, "--expression="):
			scripts, explicit = append(scripts, strings.TrimPrefix(a, "--expression=")), true
		case a == "-f" || strings.HasPrefix(a, "--file") || (strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.ContainsRune(a, 'f')):
			return false
		case strings.HasPrefix(a, "-"):
		default:
			if !explicit && len(scripts) == 0 {
				scripts = append(scripts, a)
			}
		}
	}
	for _, sc := range scripts {
		sc = strings.Trim(sc, `'"`)
		for _, cmd := range strings.Split(sc, ";") {
			if !sedCmdReadOnly(strings.TrimSpace(cmd)) {
				return false
			}
		}
	}
	return true
}

var sedAddrCmd = regexp.MustCompile(`^(\d+|\$)?(,(\d+|\$))?\s*[pdqn=]?$`)

func sedCmdReadOnly(c string) bool {
	if sedAddrCmd.MatchString(c) {
		return true
	}
	c = strings.TrimLeft(c, "0123456789,$ ")
	if len(c) < 2 || c[0] != 's' || strings.Contains(c, `\`) {
		return false
	}
	parts := strings.Split(c[2:], string(c[1]))
	if len(parts) != 3 {
		return false
	}
	for _, r := range parts[2] {
		if !strings.ContainsRune("gpiI0123456789", r) {
			return false // e runs the result, w writes a file
		}
	}
	return true
}

var gitBranchChange = regexp.MustCompile(`\s(-[dDmMcC]|--delete|--move|--copy|--set-upstream-to|-u|--unset-upstream)(\s|$)`)

var splitCmd = regexp.MustCompile(`\|\||&&|[|;]`)

// splitCmdParts splits a command line on | ; && || outside quotes, so grep -E ':8877|:8765' stays one part.
// An unclosed quote falls back to splitting everywhere (stricter).
func splitCmdParts(c string) []string {
	var parts []string
	var b strings.Builder
	var q rune
	rs := []rune(c)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case q != 0:
			if r == q {
				q = 0
			}
			b.WriteRune(r)
		case r == '\'' || r == '"':
			q = r
			b.WriteRune(r)
		case r == '|' || r == ';' || (r == '&' && i+1 < len(rs) && rs[i+1] == '&'):
			if (r == '|' || r == '&') && i+1 < len(rs) && rs[i+1] == r {
				i++
			}
			parts = append(parts, b.String())
			b.Reset()
		default:
			b.WriteRune(r)
		}
	}
	if q != 0 {
		return splitCmd.Split(c, -1)
	}
	return append(parts, b.String())
}

var readOnlyProgs = map[string]bool{
	"ls": true, "dir": true, "pwd": true, "cd": true, "cat": true, "head": true, "tail": true, "less": false, "wc": true,
	"grep": true, "egrep": true, "fgrep": true, "rg": true, "ag": true, "find": true, "fd": true, "tree": true, "stat": true,
	"file": true, "du": true, "df": true, "free": true, "uptime": true, "whoami": true, "id": true, "hostname": true,
	"uname": true, "date": true, "echo": true, "printf": true, "which": true, "where": true, "type": true, "command": true, // only "command -v/-V": the case "command" below refuses "command touch x" (security review + QA 2026-12-10)
	"ps": true, "top": false, "lscpu": true, "lsblk": true, "nproc": true, "sort": true, "uniq": true, "cut": true,
	"tr": true, "awk": false, "sed": true, "diff": true, "cmp": true, "md5sum": true, "sha256sum": true, "shasum": true,
	"basename": true, "dirname": true, "realpath": true, "readlink": true, "git": true, "true": true, "test": true,
	"sw_vers": true, "ver": true, "systeminfo": true, "get-childitem": true, "get-content": true, "get-location": true,
	"get-process": true, "select-string": true, "gci": true, "gc": true, "sls": true, "column": true, "jq": true,
	"node": false, "python": false, "python3": false, "go": false, // they can do anything: version checks below
	// Unreleased (the owner's screenshot, Auto asked for "ss -tlnp | grep 8877" and "sleep 1; curl … localhost"): open
	// ports and waiting are looks too.
	"ss": true, "netstat": true, "lsof": true, "sleep": true,
}

// localFetch is true for one curl or wget that reads a page on this computer and keeps nothing: every address is
// localhost, 127.x, 0.0.0.0 or ::1; no data, upload, method other than GET/HEAD, config file or cookie jar; and output
// only to the screen or /dev/null (wget only with --spider or -O - / -O /dev/null, since it saves by default).
func localFetch(part string) bool {
	f := strings.Fields(strings.TrimSpace(part))
	if len(f) < 2 {
		return false
	}
	prog := strings.TrimSuffix(strings.ToLower(filepath.Base(f[0])), ".exe")
	if prog != "curl" && prog != "wget" {
		return false
	}
	withValue := map[string]bool{"-w": true, "--write-out": true, "-H": true, "--header": true, "-m": true, "--max-time": true,
		"--connect-timeout": true, "-A": true, "--user-agent": true, "--retry": true, "--retry-delay": true,
		"-T": true, "--timeout": true, "--tries": true, "-t": true, "-e": true, "--referer": true}
	urls, saved := 0, prog == "wget"
	for i := 1; i < len(f); i++ {
		a := strings.Trim(f[i], `"'`)
		switch {
		case a == "-o" || a == "--output" || a == "-O" || a == "--output-document":
			if i+1 >= len(f) {
				return false
			}
			out := strings.Trim(f[i+1], `"'`)
			if out != "/dev/null" && out != "-" && !(prog == "curl" && out == "NUL") {
				return false
			}
			if prog == "curl" && a == "-O" {
				return false // curl -O names the file after the URL
			}
			saved = false
			i++
		case a == "--spider" && prog == "wget":
			saved = false
		case prog == "wget" && wgetQuietOut.MatchString(a):
			// -qO- or -qO /dev/null
			if strings.HasSuffix(a, "O") {
				if i+1 >= len(f) || (strings.Trim(f[i+1], `"'`) != "/dev/null" && strings.Trim(f[i+1], `"'`) != "-") {
					return false
				}
				i++
			}
			saved = false
		case a == "-X" || a == "--request":
			if i+1 >= len(f) {
				return false
			}
			if m := strings.ToUpper(strings.Trim(f[i+1], `"'`)); m != "GET" && m != "HEAD" {
				return false
			}
			i++
		case prog == "curl" && a == "-T":
			return false
		case withValue[a]:
			i++
		case strings.HasPrefix(a, "-"):
			for _, bad := range []string{"-d", "--data", "-F", "--form", "--upload", "-K", "--config", "-c", "--cookie-jar",
				"--post", "--body", "--method", "-r", "--recursive", "-m", "--mirror", "-P", "--directory-prefix", "--remote-name",
				"--output-dir", "-J", "--remote-header-name", "-D", "--dump-header", "--trace", "--stderr", "--unix-socket", "-x",
				"--proxy", "--libcurl", "--create-dirs", "-N", "--timestamping", "-c", "--continue", "-a", "--append-output", "--input-file", "-i"} {
				if a == bad || strings.HasPrefix(a, bad+"=") || (strings.HasPrefix(bad, "--") && strings.HasPrefix(a, bad)) {
					if !(prog == "curl" && a == "-i") { // curl -i only shows headers
						return false
					}
				}
			}
			if prog == "curl" && len(a) > 2 && a[1] != '-' && strings.ContainsAny(a[1:], "dFTKcoODrx") {
				return false // a bundle like -sSo or -fsSLO
			}
		default:
			if !loopbackURL(a) {
				return false
			}
			urls++
		}
	}
	return urls > 0 && !saved
}

var wgetQuietOut = regexp.MustCompile(`^-[qnv]+O-?$`)

// loopbackURL is true for an address on this computer, with or without a scheme: http://localhost:8765/,
// 127.0.0.1:3000/api, http://0.0.0.0:8877/, http://[::1]:80.
func loopbackURL(a string) bool {
	if !strings.Contains(a, "://") {
		a = "http://" + a
	}
	u, err := url.Parse(a)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	if h == "localhost" || h == "0.0.0.0" || h == "::1" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

var readOnlyGit = map[string]bool{"status": true, "log": true, "diff": true, "show": true, "branch": true, "remote": true,
	"rev-parse": true, "ls-files": true, "blame": true, "describe": true, "tag": false, "shortlog": true, "--version": true, "version": true}

// versionCheck is "python3 --version", "go version", "node -v" and the like: read-only, though the program isn't.
var versionCheck = regexp.MustCompile(`^\s*[\w.\-/]+\s+(--version|-v|-V|version)\s*$`)

// pureAsk decides whether this command asks first, from the composer's approval switch.
//
//	Ask (default)    every command asks.
//	Auto             read-only commands run; everything else asks.
//	Full access      everything runs (the old Autopilot), except what tools.Blocked refuses in every mode.
func pureAsk(mode, cmd string) bool {
	switch mode {
	case "autopilot":
		return false
	case "auto":
		return !(readOnlyCmd(cmd) || versionCheck.MatchString(cmd))
	default:
		return true
	}
}

// pureConfirm shows the approval card and waits for the user, or for Stop.
//
// 0.33.0: the card offers "Always allow <rule>" when the command has one (allowrules.go); choosing it saves the rule
// and runs this command.
func (a *App) pureConfirm(ctx context.Context, cmd string) bool {
	why := ""
	if tools.Risky(cmd) {
		why = "This command can change or delete things, or reach the internet."
	}
	rule := cmdRule(cmd)
	v := a.pureChoice(ctx, "Run this command?", cmd, why, rule)
	if v == 2 && rule != "" {
		a.addRule(rule)
	}
	return v > 0
}

// ---------------- the floor (Argus_Loop.md Invariant 7) ----------------
//
// Push B (2026-12-14): Full access ran run_shell, git, run_code and job_input with no card at all, so git push,
// npm publish and rm -rf ~/stuff ran without a yes, in the main chat, in background agents and in bots. Invariant 7:
// deleting the user's data and anything public always need a human yes, and no mode, rule or task removes that.
// pureFloor is that yes for the pure runner: whenever no card was shown (Full access, or a saved "Always allow"
// rule), a command tools.FloorReason puts on the floor shows one. It has no "Always allow", it waits floorWait and
// then counts as a no (confirm_expired folds it), and a no holds for the rest of the turn (declines), so the same
// command, or another form of it, isn't asked again or run.

// pureFloorTitle is the floor card's title for a command, code or job input.
const pureFloorTitle = "Run a risky command?"

type floorKey struct{}

// floorMark is what withFloor puts on the context: the floor's reason, and whether the asker's card expired (nobody
// answered within floorWait), so the result can say "nobody answered" rather than "the user declined".
type floorMark struct {
	why     string
	expired *atomic.Bool
}

// withFloor marks an approval as a floor card for the agent's or bot's asker (bgagents.go, bots_run.go): it asks
// in every mode, Full access included, says why and waits floorWait. why is the floor's reason.
func withFloor(ctx context.Context, why string) context.Context {
	return context.WithValue(ctx, floorKey{}, floorMark{why: why, expired: new(atomic.Bool)})
}

// floorFrom is the floor's reason when the card being asked is a floor card ("" = an ordinary card).
func floorFrom(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	m, _ := ctx.Value(floorKey{}).(floorMark)
	return m.why
}

// floorExpired records that a floor card asked through an asker got no answer in time (askAgentWithin, botAskWithin).
func floorExpired(ctx context.Context) {
	if ctx == nil {
		return
	}
	if m, ok := ctx.Value(floorKey{}).(floorMark); ok && m.expired != nil {
		m.expired.Store(true)
	}
}

// floorDidExpire is whether floorExpired was recorded on ctx.
func floorDidExpire(ctx context.Context) bool {
	m, ok := ctx.Value(floorKey{}).(floorMark)
	return ok && m.expired != nil && m.expired.Load()
}

// pureFloor shows the floor card for cmd when it is on the floor ("" = go on: not on the floor, or a yes). verb
// starts the result when it doesn't run ("Not run:", "Not sent:"); kind names it in a held result ("a command");
// extra goes on the card (its kind, a language, a job).
func (a *App) pureFloor(ctx context.Context, cmd, verb, kind string, extra map[string]any) string {
	why := tools.FloorReason(cmd)
	if why == "" {
		return ""
	}
	return a.pureFloorWhy(ctx, pureFloorTitle, cmd, why, verb, kind, extra)
}

// pureFloorWhy is pureFloor for a card whose reason the caller already knows (a browser click that buys or posts).
func (a *App) pureFloorWhy(ctx context.Context, title, detail, why, verb, kind string, extra map[string]any) string {
	d := turnDeclines(ctx)
	if d != nil && d.declined != "" {
		return d.heldLine(verb) // 0.32.2: one no holds for the turn, a floor no included
	}
	emit(a.ctx, "ap_floor", map[string]string{"title": title, "detail": detail, "why": why})
	v := a.pureFloorAsk(ctx, title, detail, why, extra)
	if v > 0 {
		return ""
	}
	if ctx.Err() != nil {
		return verb + " the turn was stopped."
	}
	if d != nil {
		d.declined, d.what = jobCmd(detail), kind
	}
	if v < 0 {
		return fmt.Sprintf("%s nobody answered the card within %s, so it counts as a no. Full access still needs the user's yes for this (%s). Do the rest of the work and report this as not done.", verb, pureFloorWaitWords(), why)
	}
	return verb + " the user declined this (" + why + "). Full access still asks before this, and the answer was no."
}

func pureFloorWaitWords() string {
	if m := int(floorWait.Minutes()); m >= 1 {
		return fmt.Sprintf("%d minute%s", m, plural(m))
	}
	return floorWait.Round(time.Millisecond).String()
}

// pureFloorAsk shows a floor card and waits: 1 yes, 0 no (or Stop), -1 nobody answered within floorWait. An agent's
// or a bot's card asks through its asker, marked withFloor so Full access doesn't approve it there.
func (a *App) pureFloorAsk(ctx context.Context, title, detail, why string, extra map[string]any) int {
	if pureConfirmHook != nil {
		if pureConfirmHook(detail) {
			return 1
		}
		return 0
	}
	if f := askerFrom(ctx); f != nil {
		fctx := withFloor(ctx, why)
		if f(fctx, title, detail) {
			return 1
		}
		if floorDidExpire(fctx) { // nobody answered the agent's or bot's card in time: say so, not "declined"
			return -1
		}
		return 0
	}
	id := newID()
	ch := make(chan int, 1)
	a.mu.Lock()
	a.pending[id] = ch
	a.mu.Unlock()
	defer func() { a.mu.Lock(); delete(a.pending, id); a.mu.Unlock() }()
	payload := map[string]any{"id": id, "title": title, "detail": detail, "kind": "floor"}
	for k, v := range extra {
		payload[k] = v
	}
	payload["why"], payload["floor"] = floorLine(why), true
	emit(a.ctx, "confirm", payload)
	a.needsYou(a.curID(), brand.NAME+" needs your OK", cardLine(title, detail))
	if confirmShown != nil {
		confirmShown(id)
	}
	done := context.Background().Done()
	if a.ctx != nil {
		done = a.ctx.Done()
	}
	t := time.NewTimer(floorWait)
	defer t.Stop()
	select {
	case v := <-ch:
		if v > 1 {
			v = 1 // no "Always allow" on the floor
		}
		return v
	case <-t.C:
		emit(a.ctx, "confirm_expired", map[string]any{"id": id})
		return -1
	case <-ctx.Done():
		emit(a.ctx, "confirm_gone", map[string]any{"id": id})
		return 0
	case <-done:
		return 0
	}
}

// appCtx marks an app_run call made in Plan mode, so connect refuses its writes and runs its reads.
func appCtx(ctx context.Context, mode string) context.Context {
	if mode == "plan" {
		return connect.WithPlan(ctx)
	}
	return ctx
}

// pureConfirmCard shows one approval card (a command, or a file tool's path) and waits for the user, or for Stop.
// 0.32.0: a card that Stop ends leaves the screen's waiting state ("confirm_gone"), so it can't be answered after
// the turn is over.
func (a *App) pureConfirmCard(ctx context.Context, title, detail, why string) bool {
	return a.pureChoice(ctx, title, detail, why, "") > 0
}

// pureChoice shows the card and returns 0 (no, or Stop), 1 (once) or 2 (always allow rule; only when rule != "").
func (a *App) pureChoice(ctx context.Context, title, detail, why, rule string) int {
	return a.pureChoiceWith(ctx, title, detail, why, rule, nil)
}

// pureChoiceWith is pureChoice with more fields on the card's payload (0.34.0: a file card's "diff").
func (a *App) pureChoiceWith(ctx context.Context, title, detail, why, rule string, extra map[string]any) int {
	if pureAlwaysHook != nil && rule != "" {
		return pureAlwaysHook(detail, rule)
	}
	if pureConfirmHook != nil {
		if pureConfirmHook(detail) {
			return 1
		}
		return 0
	}
	if f := askerFrom(ctx); f != nil { // agent chat (bots_wall.go): the card lands on the bot's own thread
		if f(ctx, title, detail) {
			return 1
		}
		return 0
	}
	id := newID()
	ch := make(chan int, 1)
	a.mu.Lock()
	a.pending[id] = ch
	a.mu.Unlock()
	defer func() { a.mu.Lock(); delete(a.pending, id); a.mu.Unlock() }()
	payload := map[string]any{"id": id, "title": title, "detail": detail}
	for k, v := range extra {
		payload[k] = v
	}
	if why != "" {
		payload["why"] = why
	}
	if rule != "" {
		payload["always"] = true
		payload["always_rule"] = rule
	}
	emit(a.ctx, "confirm", payload)
	a.needsYou(a.curID(), brand.NAME+" needs your OK", cardLine(title, detail))
	done := context.Background().Done()
	if a.ctx != nil {
		done = a.ctx.Done()
	}
	select {
	case v := <-ch:
		if v == 2 && rule == "" {
			v = 1
		}
		return v
	case <-ctx.Done():
		emit(a.ctx, "confirm_gone", map[string]any{"id": id})
		return 0
	case <-done:
		return 0
	}
}

// pureAlwaysHook answers a card that offers "Always allow" in tests: 0, 1 or 2 (nil = pureConfirmHook, or the card).
var pureAlwaysHook func(cmd, rule string) int

// pureConfirmHook answers approval cards in tests (nil = show the card).
var pureConfirmHook func(cmd string) bool

// ---------------- running a call ----------------

// pureStopGrace is how long Stop waits for a tool to notice before the turn moves on without it.
var pureStopGrace = 1500 * time.Millisecond

// pureRunHook replaces pureRun in tests of pureRunStoppable.
var pureRunHook func(ctx context.Context, s *session, c llm.ToolCall) string

// pureRunStoppable is pureRun with a guarantee: Stop ends the turn even when a tool doesn't look at ctx (the owner,
// 2026-12-04: "Hitting stop didn't stop the command or the agent"). The tool gets pureStopGrace to finish on its
// own (commands are killed through ctx); after that the turn records it as stopped and the tool's late result
// is dropped.
func (a *App) pureRunStoppable(ctx context.Context, s *session, c llm.ToolCall) string {
	done := make(chan string, 1)
	run := a.pureCall // 0.40.0: saved secrets filled in, every result scrubbed (pure_secrets.go)
	if pureRunHook != nil {
		run = pureRunHook
	}
	go func() { done <- run(ctx, s, c) }()
	select {
	case res := <-done:
		return res
	case <-ctx.Done():
	}
	select {
	case res := <-done:
		return res
	case <-time.After(pureStopGrace):
		return "Stopped by the user while " + c.Function.Name + " was running; its result was dropped."
	}
}

// pureRun answers one call. Every answer is a fact: what ran and what came back, or why it didn't run.
func (a *App) pureRun(ctx context.Context, s *session, c llm.ToolCall) string {
	if isPureAgentTool(c.Function.Name) {
		return a.pureAgentRun(ctx, s, c) // agents plan, step B (pure_agents.go)
	}
	if c.Function.Name == pureToCLIName {
		return a.pureToCLIRun(ctx, s, c) // Unreleased (handoff_cli.go): sent per turn (withHandoffTool), checked again there
	}
	if isPureWrite(c.Function.Name) || isPureDocWrite(c.Function.Name) {
		if held := a.claimHeld(s, c); held != "" {
			return held // a file a background agent is working on (pure_agents.go)
		}
	}
	sent := a.pureToolsFor(a.turnCfg(s))
	if c.Function.Name == pureFindName && pureLookupOn {
		a.mu.Lock()
		defer a.mu.Unlock()
		return pureFindRun(s, sent, c.Function.Arguments)
	}
	if connect.IsAppTool(c.Function.Name) && toolSent(sent, c.Function.Name) {
		return a.conn.RunAppTool(appCtx(ctx, a.workMode()), c.Function.Name, c.Function.Arguments)
	}
	if isPureBrowser(c.Function.Name) && toolSent(sent, c.Function.Name) {
		return a.pureBrowserRun(ctx, s, c)
	}
	if isPureScreen(c.Function.Name) && toolSent(sent, c.Function.Name) {
		return a.pureScreenRun(ctx, s, c) // Stage 9
	}
	if h := a.screenJobHeld(s, sent, c); h != "" {
		return h // held-out desktop jobs: a job asked for on the desktop is done there
	}
	if isPureSkill(c.Function.Name) && toolSent(sent, c.Function.Name) {
		return a.pureSkillRun(ctx, s, c) // pure_skills.go
	}
	if isPureMemory(c.Function.Name) && toolSent(sent, c.Function.Name) {
		return a.pureMemoryRun(ctx, s, c)
	}
	if isPureSecret(c.Function.Name) && toolSent(sent, c.Function.Name) {
		return a.pureSecretRun(ctx, s, c)
	}
	if isPureView(c.Function.Name) && (toolSent(sent, c.Function.Name) || c.Function.Name == pureCloseViewName && toolSent(sent, pureViewName)) {
		return a.pureViewRun(ctx, s, c)
	}
	if isPureWeb(c.Function.Name) && toolSent(sent, c.Function.Name) {
		return a.pureWebRun(ctx, s, c)
	}
	if isPureStage5(c.Function.Name) && toolSent(sent, c.Function.Name) {
		return a.pureStage5Run(ctx, s, c)
	}
	if isPureJob(c.Function.Name) && toolSent(sent, c.Function.Name) {
		return a.pureJobRun(ctx, s, c)
	}
	if isPureDoc(c.Function.Name) && toolSent(sent, c.Function.Name) {
		return a.pureDocRun(ctx, s, c)
	}
	if isPureExtras(c.Function.Name) && toolSent(sent, c.Function.Name) {
		return a.pureExtrasRun(ctx, s, c)
	}
	if isPureAttach(c.Function.Name) && toolSent(sent, c.Function.Name) {
		return a.pureAttachRun(ctx, s, c) // files in the reply (reply_files.go)
	}
	if isPureWrite(c.Function.Name) && toolSent(sent, c.Function.Name) {
		return a.pureWriteRun(ctx, s, c)
	}
	if isPureFile(c.Function.Name) && toolSent(sent, c.Function.Name) {
		return a.pureFileRun(ctx, s, c)
	}
	if c.Function.Name == pureStatusName && toolSent(sent, c.Function.Name) {
		return a.pureStatusRun(ctx, s)
	}
	if c.Function.Name == pureProgramName && toolSent(sent, c.Function.Name) {
		return a.pureProgramRun(ctx, s, c)
	}
	if c.Function.Name == pureManualName && toolSent(sent, c.Function.Name) {
		return a.pureManualRun(c)
	}
	if c.Function.Name != pureShellName {
		return "Not run: there is no tool called " + c.Function.Name + " in this chat. " + pureConnected(sent)
	}
	cmd := pureCommand(c.Function.Arguments)
	if cmd == "" {
		return "Not run: the call had no command. " + pureShellName + " takes {\"command\": \"…\"}."
	}
	if why := tools.Blocked(cmd); why != "" {
		return "Not run: " + why + ". " + brand.NAME + " doesn't run this in any mode."
	}
	if why := a.selfKillHeld(s, cmd); why != "" {
		return "Not run: " + why // Unreleased (pure_self.go): killing the app ends the turn
	}
	jobs := pureJobsSent(sent) // 0.35.0: a command that keeps running becomes a job
	if d, ok := pureSleepFor(cmd); ok && jobs {
		return a.pureSleepRun(ctx, s, d) // Unreleased: a sleep waits in the app, and ends when a job of this chat exits
	}
	if tools.LooksLikeServer(cmd) && !jobs {
		return "Not run: this looks like a server or another command that keeps running. Commands that keep running aren't available in this chat yet; each command stops after " + fmt.Sprint(pureShellTimeout) + " seconds."
	}
	if a.workMode() == "plan" && !(readOnlyCmd(cmd) || versionCheck.MatchString(cmd)) {
		return "Not run: the chat is in Plan mode, where only commands that read run. Nothing was changed."
	}
	if pureAsk(a.approval(), cmd) && a.allowedBy(cmd) == "" { // 0.33.0: a saved "Always allow" rule runs it
		d := turnDeclines(ctx)
		if d != nil && d.declined != "" {
			// 0.32.2: one no holds for the turn. A retry in another form (sh -c '…', bash -lc, tee) gets no second card.
			return d.heldLine("Not run:")
		}
		if !a.pureConfirm(ctx, cmd) {
			if ctx.Err() != nil {
				return "Not run: the turn was stopped."
			}
			if d != nil {
				d.declined, d.what = cmd, "a command"
			}
			return "Not run: the user declined this command, so its output is unknown."
		}
	} else if r := a.pureFloor(ctx, cmd, "Not run:", "a command", nil); r != "" {
		return r // no card was shown (Full access, or a saved rule): the floor still asks (Argus_Loop.md Invariant 7)
	}
	env := *a.tenv(s)
	pureCheckpoint(&env, cmd) // a repo's files can be put back (pure_extras.go)
	env.Yolo = true           // asked above (or Full access); tools.Blocked still refuses inside run_shell
	if ws := a.activeWorkspace(); jobs && env.Jobs != nil && env.Shell != nil && (ws == "" || ws == "host") {
		// On this computer. A selected Linux instance (ExecOverride) keeps 0.34.0's path, where the old handler
		// starts a server as that instance's job.
		return a.pureShellJob(ctx, s, &env, cmd, pureShellBackground(c.Function.Arguments))
	}
	b, _ := json.Marshal(map[string]any{"command": cmd, "timeout_s": pureShellTimeout})
	return capOutput(tools.RunCtx(ctx, &env, pureShellName, string(b)), pureOutCap)
}

// capOutput keeps the end of a long result (errors and summaries are at the end) and says how much was cut.
func capOutput(s string, n int) string {
	if len(s) <= n {
		return s
	}
	head := s[:min(len(s), 600)]
	if i := strings.IndexByte(head, '\n'); i > 0 {
		head = head[:i] // the first line: exit code and folder
	} else {
		head = ""
	}
	tail := s[len(s)-n:]
	if i := strings.IndexByte(tail, '\n'); i >= 0 && i < 200 {
		tail = tail[i+1:]
	}
	return strings.TrimSpace(head + fmt.Sprintf("\n[%d characters of output cut here]\n", len(s)-len(head)-len(tail)) + tail)
}

// ---------------- the claim check ----------------

// claimsWork is true for a reply that says it ran, made or changed something. On a turn where no command ran, the
// reply gets a "No command ran" tag on screen: a visible fact, not a prompt rule (0.31.0).
var claimRe = regexp.MustCompile(`(?i)\b(i(['’]ve| have| just| also)?|i['’]ll now have|we(['’]ve| have)?)\s+(now\s+|just\s+|already\s+|successfully\s+)?(ran|run|executed|created|wrote|written|saved|installed|deleted|removed|updated|edited|modified|built|compiled|tested|launched|started|opened|moved|renamed|copied|downloaded|cloned|committed|pushed|fixed)\b` +
	`|\b(has|have) been (successfully )?(created|saved|written|installed|deleted|removed|updated|run|executed|built|committed|pushed)\b` +
	`|\ball (\w+ )?(tests|checks) pass(ed)?\b` +
	`|\b(output|result) (was|is|shows):?\s*$`)

func claimsWork(text string) bool { return claimRe.MatchString(text) }

// ---------------- the usage log ----------------

// logToolUse adds one line per turn that sent tools to tool-usage.jsonl: what was asked and which tools ran. It is the
// test set (and later the training set) for picking tools from a request (the owner, 2 Dec 2026). Kept on this computer.
var usageMu sync.Mutex

type toolUse struct {
	At      string   `json:"at"`
	Conv    string   `json:"conv"`
	Model   string   `json:"model,omitempty"`
	Request string   `json:"request"`
	Sent    []string `json:"sent"`
	Called  []string `json:"called"`
	Steps   int      `json:"steps"`
	Claim   bool     `json:"claim_without_tool,omitempty"`
	// Unproven: the reply's claims no call backed (pure_receipt.go), for cmd/tool-usage and the eval.
	Unproven []string `json:"unproven,omitempty"`
}

func usageLogPath() string { return filepath.Join(config.Dir(), "tool-usage.jsonl") }

func logToolUse(u toolUse) {
	if u.Called == nil {
		u.Called = []string{}
	}
	if len(u.Request) > 500 {
		u.Request = u.Request[:500]
	}
	b, err := json.Marshal(u)
	if err != nil {
		return
	}
	usageMu.Lock()
	defer usageMu.Unlock()
	p := usageLogPath()
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	if st, err := os.Stat(p); err == nil && st.Size() > 20<<20 {
		_ = os.Rename(p, p+".1") // keep it bounded: one old file
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(b, '\n'))
}

// ---------------- the system line ----------------

// pureTerm is what the system line says about the terminal: facts the model needs to write a command that works.
type pureTerm struct{ Shell, OS, Dir, PM string }

func (a *App) pureTermFor(s *session) pureTerm {
	t := pureTerm{OS: osName(a.info.Get().OS), Shell: "sh"}
	if pmHook != nil {
		if l := pmHook(); len(l) > 0 {
			t.PM = l[0]
		}
	} else if len(a.info.Get().PkgManagers) > 0 {
		t.PM = a.info.Get().PkgManagers[0]
	}
	if e := a.tenv(s); e != nil && e.Shell != nil {
		t.Shell = e.Shell.Kind()
		t.Dir = e.Shell.Cwd()
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" && t.Dir != "" {
		if t.Dir == home {
			t.Dir = "~"
		} else if strings.HasPrefix(t.Dir, home+string(os.PathSeparator)) {
			t.Dir = "~" + t.Dir[len(home):]
		}
	}
	return t
}

func osName(goos string) string {
	if goos == "" {
		goos = runtime.GOOS
	}
	switch goos {
	case "darwin":
		return "macOS"
	case "windows":
		return "Windows"
	case "linux":
		return "Linux"
	}
	return goos
}

// pureToolsLine says which tools are connected. Facts only: what the tool does and where it runs.
//
// names are the tools the turn sends (none = run_shell alone, 0.31.0). 0.32.0 adds the file tools, one clause each.
func pureToolsLine(t pureTerm, names ...string) string {
	if len(names) == 0 {
		names = []string{pureShellName}
	}
	where := t.Shell + " on " + t.OS
	if t.Dir != "" {
		where += ", starting in " + t.Dir
	}
	var parts []string
	for _, n := range names {
		switch n {
		case pureShellName:
			shell := pureShellName + ", which runs a command in a terminal on this computer (" + where + ") and returns its exit code and output"
			if toolNamed(names, pureLogName) {
				shell += ", or the id of the job it keeps running as when it is a server or still runs after " + fmt.Sprint(pureShellTimeout) + " seconds"
			}
			parts = append(parts, shell)
		case pureReadName:
			parts = append(parts, pureReadName+", which returns a text file's lines with line numbers")
		case pureListName:
			parts = append(parts, pureListName+", which lists a folder as a tree")
		case pureSearchName:
			parts = append(parts, pureSearchName+", which searches the text of files under a folder")
		case pureWriteName:
			parts = append(parts, pureWriteName+", which creates or replaces a text file")
		case pureEditName:
			parts = append(parts, pureEditName+", which replaces one exact piece of text in a file")
		case pureDocReadName:
			parts = append(parts, pureDocReadName+", which reads a PDF, Word, Excel or PowerPoint file as text")
		case pureDocWriteName:
			parts = append(parts, pureDocWriteName+", which creates or replaces a PDF, Word, Excel or Markdown file")
		case pureDocEditName:
			parts = append(parts, pureDocEditName+", which changes a Word, Excel or Markdown file in place")
		case pureLogName:
			parts = append(parts, pureLogName+", which returns a job's recent output and whether it is running or exited with its code, after waiting up to wait seconds for it to exit when the call gives wait")
		case pureInputName:
			parts = append(parts, pureInputName+", which writes a line to a running job's stdin")
		case pureStopName:
			parts = append(parts, pureStopName+", which stops a job this chat started")
		case pureGitName:
			parts = append(parts, pureGitName+", which runs git with the given arguments in a repository and returns its exit code and output")
		case pureCodeName:
			parts = append(parts, pureCodeName+", which runs a Python, Node.js, Go or shell snippet from a temporary file in the working folder and returns its exit code and output, or the id of the job it keeps running as after "+fmt.Sprint(pureShellTimeout)+" seconds")
		case pureInstallName:
			with := "with npm, pip, pipx, go or cargo"
			if t.PM != "" {
				with = "with this computer's package manager (" + t.PM + ") or " + with
			}
			parts = append(parts, pureInstallName+", which installs packages "+with)
		case pureWebName:
			parts = append(parts, pureWebName+", which searches the web and returns titles, links and snippets")
		case pureFetchName:
			parts = append(parts, pureFetchName+", which reads a web page as plain text")
		case pureRecallName:
			parts = append(parts, pureRecallName+", which searches the user's memory (lines kept across chats) and returns the matching lines with their ids")
		case pureRememberName:
			parts = append(parts, pureRememberName+", which saves a line to the user's memory")
		case pureForgetName:
			parts = append(parts, pureForgetName+", which removes lines from the user's memory")
		case pureLoadSkillName:
			parts = append(parts, pureLoadSkillName+", which reads a skill (a playbook for a kind of task) from the user's skill library")
		case pureWriteSkillName:
			parts = append(parts, pureWriteSkillName+", which saves a skill to that library")
		case pureBOpenName:
			parts = append(parts, pureBOpenName+", which opens a web page in the app's built-in browser (a real browser with its own profile, which the user can watch and take over) and returns the page as text with numbered elements")
		case pureBReadName:
			parts = append(parts, pureBReadName+", which returns the browser's current page as text with numbered elements")
		case pureBClickName:
			parts = append(parts, pureBClickName+", which clicks a numbered element")
		case pureBTypeName:
			parts = append(parts, pureBTypeName+", which types into a numbered field and can press Enter")
		case pureBShotName:
			parts = append(parts, pureBShotName+", which takes a picture of the browser's page that you see with its result")
		case pureBAPIName:
			parts = append(parts, pureBAPIName+", which lists the XHR and fetch requests the browser's page made to its own site and calls such an endpoint from the page with its sign-in, returning the response")
		case pureBCloseName:
			parts = append(parts, pureBCloseName+", which closes the browser's current tab")
		case pureAttachName:
			parts = append(parts, pureAttachName+", which puts files from the computer this chat works on (the user's or the selected Linux instance) in the reply as cards the user can open")
		case pureShowScreenName:
			parts = append(parts, pureShowScreenName+", which shows a cloud PC's or remote desktop's screen in the reply as a screen card, from a screenshot you got from it, its live view link, or both")
		case pureBMediaName:
			parts = append(parts, pureBMediaName+", which lists the pictures, video and audio on the browser's page and can download them into this chat's files")
		case pureBTabsName:
			parts = append(parts, pureBTabsName+", which lists every browser tab with who opened it, whether a task still works in it, typed text not yet sent and the start of its text, and closes tabs by id")
		case pureBSwipeName:
			parts = append(parts, pureBSwipeName+", which swipes on the browser's page or one of its elements like a finger (carousels, galleries, maps, sideways lists)")
		case pureBWatchName:
			parts = append(parts, pureBWatchName+", which reads the browser's page for up to two minutes and returns only what changed, or the new page when it was replaced")
		case pureSLookName:
			parts = append(parts, pureSLookName+", which takes a picture of the selected Linux instance's desktop (its own virtual 1280x720 screen, not the user's) that you see with its result")
		case pureSActName:
			parts = append(parts, pureSActName+", which clicks, types, presses keys, scrolls, drags and opens programs or pages on that desktop")
		case pureStatusName:
			parts = append(parts, pureStatusName+", which returns "+brand.NAME+"'s own state: version, models, and where each API key is stored")
		case pureProgramName:
			parts = append(parts, pureProgramName+", which adds an agent program on this computer (such as perch) as a model source in the model picker")
		case pureManualName:
			parts = append(parts, pureManualName+", which searches "+brand.NAME+"'s built-in user guide (features, settings, commands, where things are stored, troubleshooting)")
		case pureReqSecretName:
			parts = append(parts, pureReqSecretName+", which shows the user a secure form for a credential and returns its id, never its value")
		case pureListSecretName:
			parts = append(parts, pureListSecretName+", which lists saved credentials without their values")
		case pureUpdSecretName:
			parts = append(parts, pureUpdSecretName+", which renames a saved credential, changes who may use it or asks for a new value")
		case pureRmSecretName:
			parts = append(parts, pureRmSecretName+", which deletes a saved credential")
		case pureViewName:
			parts = append(parts, pureViewName+", which switches the app's window to one of its views or closes one (close=true)")
		case pureMediaName:
			parts = append(parts, pureMediaName+", which plays and controls music and video in the app's players")
		case connect.AppConnectName:
			parts = append(parts, connect.AppConnectName+", which shows the user a card to connect an account or app that isn't connected yet")
		case connect.AppToolsName:
			parts = append(parts, connect.AppToolsName+", which lists the tools of the user's connected accounts and apps"+pureAppNames())
		case connect.AppRunName:
			parts = append(parts, connect.AppRunName+", which runs one of those tools")
		case pureExtrasName:
			parts = append(parts, pureExtrasName+", which looks at the user's screen, transcribes audio, reads or writes the clipboard, sends a notification, and lists or restores the checkpoints taken before commands that change files")
		case "ask_user":
			parts = append(parts, "ask_user, which shows the user a question (or several on one card, each with options to pick and a field to type their own answer) on this task's card and returns their answer")
		case pureAgentStartName:
			parts = append(parts, pureAgentStartName+", which starts a background agent ("+brand.NAME+" working on a brief on its own, with its own card in the chat) and returns its handle at once; its report comes back to this chat")
		case pureAgentName:
			parts = append(parts, pureAgentName+", which lists this chat's background agents or messages, stops, applies or discards one")
		case pureBrowserTaskName:
			parts = append(parts, pureBrowserTaskName+", which starts a background agent that works toward a goal in the built-in browser, signs in with the saved logins and asks the user on its own card for what it lacks; several run at once, each in its own tab, so independent parts get one task each; its report comes back to this chat")
		}
	}
	head := "One tool is connected in this chat: "
	if len(parts) > 1 {
		head = numberWord(len(parts)) + " tools are connected in this chat: "
		parts[len(parts)-1] = "and " + parts[len(parts)-1]
	}
	sep := ", "
	if len(parts) > 2 {
		sep = "; "
	}
	if toolNamed(names, pureExtrasName) {
		return head + strings.Join(parts, sep) + "." // extras can look at the screen
	}
	if toolNamed(names, pureBOpenName) {
		return head + strings.Join(parts, sep) + ". Nothing else is connected: you can't see the user's screen." // 0.39.0
	}
	return head + strings.Join(parts, sep) + ". Nothing else is connected: you can't see the user's screen or open a browser window."
}

func numberWord(n int) string {
	w := []string{"No", "One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight", "Nine", "Ten", "Eleven", "Twelve", "Thirteen", "Fourteen", "Fifteen", "Sixteen", "Seventeen", "Eighteen", "Nineteen", "Twenty"}
	if n < len(w) {
		return w[n]
	}
	return fmt.Sprint(n)
}

// pureConnected says which tools the chat has, for a call to one it doesn't.
func pureConnected(sent []llm.Tool) string {
	if len(sent) <= 1 {
		return "The one tool connected is " + pureShellName + "."
	}
	names := make([]string, 0, len(sent))
	for _, t := range sent {
		names = append(names, t.Function.Name)
	}
	return "The tools connected are " + strings.Join(names, ", ") + "."
}

func toolNamed(sent []string, name string) bool {
	for _, n := range sent {
		if n == name {
			return true
		}
	}
	return false
}

// pureNotRun is true for a result that says the call did nothing: "Not run: …", for a write "Not written: …", and for
// a job (0.35.0) "Not sent: …" or "No job 7 in this chat.", and for an install (0.36.0) "Not installed: …".
func pureNotRun(res string) bool {
	return strings.HasPrefix(res, "Not run:") || strings.HasPrefix(res, "Not written:") || strings.HasPrefix(res, "Not sent:") ||
		strings.HasPrefix(res, "Not installed:") || strings.HasPrefix(res, "Not fetched:") || strings.HasPrefix(res, "Not searched:") ||
		strings.HasPrefix(res, "Not saved:") || strings.HasPrefix(res, "Not removed:") ||
		strings.HasPrefix(res, "Not opened:") || strings.HasPrefix(res, "Not read:") || strings.HasPrefix(res, "Not clicked:") ||
		strings.HasPrefix(res, "Not typed:") || strings.HasPrefix(res, "Not taken:") || strings.HasPrefix(res, "Not called:") ||
		strings.HasPrefix(res, "Not closed:") || strings.HasPrefix(res, "Not attached:") || strings.HasPrefix(res, "Stopped by the user") || strings.HasPrefix(res, "Not started:") ||
		(strings.HasPrefix(res, "No job ") && strings.HasSuffix(res, " in this chat."))
}

func toolSent(sent []llm.Tool, name string) bool {
	for _, t := range sent {
		if t.Function.Name == name {
			return true
		}
	}
	return false
}

// declines is one turn's memory of a command the user declined (0.32.2). It lives in the turn's context, so it ends
// with the turn: the next message starts with no decline. Only commands that would show a card are held back; a
// command Auto runs without asking (it only reads) and the file tools still run.
//
// 0.34.0: what says what was declined ("a command" or "a file change"), so the held result names it.
//
// 0.39.0: hosts are the pages on this computer or its network the user said yes to this turn (pure_browser.go).
type declines struct {
	declined, what string
	hosts          map[string]bool
	held           int  // calls held after the no, this turn
	unasked        bool // the hold is a file write nobody asked for (fileAsked), not a no on a card
}

// heldLine is the result for a call held by the turn's no. 5 Dec 2026 (eval voice-you-plan, Nemotron 3 Ultra): after
// one declined write the model sent nine more commands, each held, and called the tools "blocked". The result now
// says how many were held and that reading still runs: facts in the result, nothing added to a description or the
// system line. 5 Dec 2026 (real-task eval, every card declined): after one no the model still sent six held calls,
// trying each form of the same command; the result now says the hold lasts until the user's next message.
func (d *declines) heldLine(verb string) string {
	d.held++
	if d.unasked {
		return verb + " the user didn't ask for a file, and this turn saves nothing (" + d.declined + " was held). No card " +
			"was shown. Give your answer in the chat; reading still runs: file_read, file_list and file_search."
	}
	s := verb + " the user declined " + d.whatOr() + " earlier in this turn (" + d.declined + "). No card was shown for this one."
	if d.held > 1 {
		s += fmt.Sprintf(" %d calls held this way so far.", d.held)
	}
	return s + " Commands, code and file changes stay held until the user's next message; reading still runs: file_read, file_list and file_search."
}

func (d *declines) whatOr() string {
	if d.what == "" {
		return "a command"
	}
	return d.what
}

type declinesKey struct{}

func withDeclines(ctx context.Context) context.Context {
	return context.WithValue(ctx, declinesKey{}, &declines{})
}

func turnDeclines(ctx context.Context) *declines {
	d, _ := ctx.Value(declinesKey{}).(*declines)
	return d
}

// 0.37.0 (the owner's screenshot, 3 Dec 2026: "Ndola restaurants", four searches and four reads, then "Stopped after 8
// steps." and no answer). The owner's call: some research needs more than 8 steps, so step 8 doesn't stop the turn. Its last
// result carries pureNudgeLine (the owner asked for this nudge in the tool result; it is not in a tool description), and
// the model chooses: answer, say nothing useful turned up, or keep going. The ceiling is pureMaxSteps: that step's
// last result says nothing more runs, and the model is called with no tools sent so it answers from what it found.
// A call it writes as text anyway gets pureLimitNotRun; after pureWrapTries wrap-ups the turn ends "Stopped after N
// steps." as before.
var (
	pureNudgeLine = fmt.Sprintf("That was tool step %d. If what you have answers the question, answer now. "+
		"If nothing useful turned up, say so plainly with what you did find. If the job really needs more, keep going.", pureNudgeStep)
	pureLimitNotRun = "Not run: this turn's tool steps are over."
)

// Unreleased (the owner, 5 Dec 2026, a Plan-mode review of his system that ended "Stopped after 20 steps." with no answer:
// "I can see it getting annoying for users to have to keep telling Argus to continue on long tasks"). A turn no longer
// stops at a fixed 20 steps. It runs while it makes progress, and wraps up (no tools sent, answer from what it found)
// when one of these is true:
//   - pureStallSteps steps in a row ran nothing new (every result one the turn had already seen, or not run);
//   - the turn has run for its time budget (Composer.TurnMinutes, default pureTurnMinutes);
//
// No step count ends a turn (Finn, 2026-12-13: "remove steps limit completely"). pureMaxSteps is noStepLimit; a
// runaway turn still ends on a stall, the time budget, today's spend cap, or Stop. Tests set it to a small number.
var (
	pureMaxSteps    = noStepLimit
	pureTurnMinutes = 30
	pureStallSteps  = 15 // 9 Dec 2026: was 5; with the loop guard no longer holding calls, only a turn truly stuck on one result wraps up
)

// noStepLimit is the step count every loop runs to: in effect none. A turn, a background agent, a bot or a phone
// request ends when its work is done, when it stalls, at a time budget, at today's spend cap, or on Stop; never at a
// count of steps (Finn, 2026-12-13). It is a count no loop reaches, not a sentinel, so arithmetic on it stays safe.
const noStepLimit = 1 << 30

// stallCheck spots a loop that has stopped getting anywhere, now that no step count ends one: a step "ran something
// new" when one of its calls got a result (for those arguments) the loop hadn't seen. pureStallSteps steps in a row
// without anything new and the loop is stuck.
type stallCheck struct {
	seen  map[string]bool
	fresh bool
	n     int
}

// saw records one call and its result.
func (c *stallCheck) saw(name, args, res string) {
	if c.seen == nil {
		c.seen = map[string]bool{}
	}
	k := name + "\x00" + args + "\x00" + res
	if !c.seen[k] {
		c.seen[k], c.fresh = true, true
	}
}

// endStep closes a step and says whether the loop is stuck.
func (c *stallCheck) endStep() bool {
	if c.fresh {
		c.n = 0
	} else {
		c.n++
	}
	c.fresh = false
	return c.n >= pureStallSteps
}

// stuckLine is what a loop says when stallCheck stops it.
func stuckLine() string {
	return fmt.Sprintf("Stopped: the last %d steps ran nothing new. Say \"continue\" to keep going, or tell me what to try instead.", pureStallSteps)
}

// pureTurnBudget is how long a turn may call tools.
func (a *App) pureTurnBudget() time.Duration {
	if a != nil && a.prefs.Composer.TurnMinutes > 0 {
		return time.Duration(a.prefs.Composer.TurnMinutes) * time.Minute
	}
	return time.Duration(pureTurnMinutes) * time.Minute
}

// pureLastStepLine ends the last result of a turn's last tool step: why tools stop, and what the answer should hold.
func pureLastStepLine(why string) string {
	return "That was this turn's last tool step (" + why + "): no more tool calls run this turn. " +
		"Answer now: what you found or did, and what is left to do, if anything."
}

// pureWrapTries: wrap-up calls after the ceiling. With no tools sent argus-auto still wrote a call as text in 2 of 3
// live runs; seeing pureLimitNotRun for it, the second call answered.
const pureWrapTries = 2

// pureAppNamesHook names the connected apps in tests (nil = the real list).
var pureAppNamesHook func() []string

// pureAppNames is " (Gmail, GitHub)" for the system line: the apps that need an account and are connected.
func pureAppNames() string {
	var names []string
	if pureAppNamesHook != nil {
		names = pureAppNamesHook()
	} else if theApp != nil && theApp.conn != nil {
		names = theApp.conn.ReadyNames()
	}
	if len(names) == 0 {
		return ""
	}
	if len(names) > 12 {
		names = append(names[:12], "more")
	}
	return " (" + strings.Join(names, ", ") + ")"
}

// quietRedirect is a redirection that writes nothing: to /dev/null, $null or nul, or 2>&1, ending at a space,
// a separator or the end of the command.
var quietRedirect = regexp.MustCompile(`(?i)(?:[12]?>\s*(?:/dev/null|\$null|nul)|2>&1)(?:$|[\s;|&)])`)
