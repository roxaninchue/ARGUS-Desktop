package main

// extras (Dec 2026, the owner: "grant Argus his Christmas wish … don't jeopardize speed by shoving so many tools
// together, keep things clean, keep the ethics"). Argus's own wishlist was to see the screen, hear audio, use the
// clipboard, send a notification and undo a risky command. All of it is one tool with an action, so the turn sends
// one more schema, not six. The parts that already existed (see_screen, notify) are reused, not copied.
//
// Ethics, kept in code rather than in the prompt:
//   - reading the clipboard asks the user every time outside Full access (it often holds a password);
//   - a picture of the screen goes through see_screen, which blurs password fields and obeys Settings › Screen vision;
//   - restoring a checkpoint always asks, in every mode, and first saves the current state so it can be undone too;
//   - checkpoints are plain git refs in the user's own repo (refs/argus/checkpoints/…), never pushed, never a commit
//     on their branch, and only taken in a repo, before a command that can change things.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	wr "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// pureExtrasOn sends the extras tool in the pure chat.
var pureExtrasOn = true

const pureExtrasName = "extras"

func isPureExtras(name string) bool { return name == pureExtrasName }

func pureExtrasTools() []llm.Tool {
	if !pureExtrasOn {
		return nil
	}
	return []llm.Tool{pureTool(pureExtrasName,
		"Senses and safety nets. action: look (a picture of the user's screen answered by a vision model; whole_screen=true includes "+
			"Argus's own window; for a page you built, open it with browser_open file://… and take browser_screenshot instead), "+
			"clipboard_read (asks the user first, except in Full access), clipboard_write (text), transcribe (an audio or video file at path, to text), "+
			"notify (title, body: only when the user is away and something finished or failed), "+
			"checkpoints (the saved states of the current git repo, one is taken before each command that can change files), "+
			"restore (id: put the repo's files back to that checkpoint; asks the user).",
		map[string]any{
			"action":       str("look, clipboard_read, clipboard_write, transcribe, notify, checkpoints or restore"),
			"question":     str("look: what you want to know"),
			"whole_screen": map[string]any{"type": "boolean", "description": "look: the whole screen, Argus included"},
			"text":         str("clipboard_write: the text"),
			"path":         str("transcribe: the file"),
			"title":        str("notify: short title"),
			"body":         str("notify: one or two sentences"),
			"id":           str("restore: the checkpoint id"),
		}, "action")}
}

func (a *App) pureExtrasRun(ctx context.Context, s *session, c llm.ToolCall) string {
	m := map[string]any{}
	if err := json.Unmarshal([]byte(c.Function.Arguments), &m); err != nil {
		return "Not run: the arguments weren't valid JSON."
	}
	arg := func(k string) string { v, _ := m[k].(string); return strings.TrimSpace(v) }
	env := a.tenv(s)
	switch strings.ToLower(arg("action")) {
	case "look":
		b, _ := json.Marshal(map[string]any{"question": arg("question"), "whole_screen": m["whole_screen"] == true})
		return tools.RunCtx(ctx, &tools.Env{Ctx: ctx}, "see_screen", string(b))
	case "notify":
		b, _ := json.Marshal(map[string]any{"title": arg("title"), "body": arg("body")})
		return tools.RunCtx(ctx, &tools.Env{Ctx: ctx}, "notify", string(b))
	case "clipboard_read":
		if a.ctx == nil {
			return "Not read: the clipboard isn't available here."
		}
		if a.approval() != "autopilot" && !a.pureConfirmCard(ctx, "Let Argus read your clipboard?", "Whatever you copied last goes to the model.", "The clipboard often holds a password or a code.") {
			return "Not read: the user said no."
		}
		t, err := wr.ClipboardGetText(a.ctx)
		if err != nil {
			return "Not read: " + err.Error()
		}
		t = a.secretFiller().ScrubAll(t) // a saved secret's value never reaches the model, copied or not
		if strings.TrimSpace(t) == "" {
			return "The clipboard has no text."
		}
		return "Clipboard:\n" + capOutput(t, pureOutCap)
	case "clipboard_write":
		if a.ctx == nil {
			return "Not copied: the clipboard isn't available here."
		}
		t := arg("text")
		if t == "" {
			return "Not copied: the call had no text."
		}
		if err := wr.ClipboardSetText(a.ctx, t); err != nil {
			return "Not copied: " + err.Error()
		}
		return fmt.Sprintf("Copied %d characters to the clipboard.", len([]rune(t)))
	case "transcribe":
		return a.extrasTranscribe(ctx, env, arg("path"))
	case "checkpoints":
		return checkpointList(shellDir(env))
	case "restore":
		if a.workMode() == "plan" { // a restore overwrites files
			return "Not restored: Plan mode."
		}
		dir, id := shellDir(env), arg("id")
		if id == "" {
			return "Not restored: the call had no id. Get one with action checkpoints."
		}
		sha, when := checkpointFind(dir, id)
		if sha == "" {
			return "Not restored: no checkpoint " + id + " in this repo. " + checkpointList(dir)
		}
		// Always asks, in every mode: it overwrites files.
		if !a.pureConfirmCard(ctx, "Put the files back to "+when+"?", "Tracked files in "+dir+" go back to checkpoint "+id+". The current state is saved first, so this can be undone.", "This overwrites files.") {
			return "Not restored: the user said no."
		}
		now := checkpointTake(dir, "before restore "+id)
		if out, err := gitIn(dir, "checkout", sha, "--", "."); err != nil {
			return "Not restored: " + out
		}
		return "Restored the repo's tracked files to checkpoint " + id + " (" + when + "). New files made since were left alone. The state before this is checkpoint " + now + "."
	}
	return "Not run: action is one of look, clipboard_read, clipboard_write, transcribe, notify, checkpoints, restore."
}

// ---------------- transcribe ----------------

func (a *App) extrasTranscribe(ctx context.Context, env *tools.Env, p string) string {
	if p == "" {
		return "Not transcribed: the call had no path."
	}
	if strings.HasPrefix(p, "~") {
		if h, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(h, strings.TrimPrefix(p, "~"))
		}
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(shellDir(env), p)
	}
	if _, err := os.Stat(p); err != nil {
		return "Not transcribed: no file at " + p + "."
	}
	if !a.STTStatus().Ready {
		return "Not transcribed: speech to text isn't set up. The user can set it up from the mic button in the composer."
	}
	wav := p
	if ff := lookCmd("ffmpeg"); ff != "" {
		f, err := os.CreateTemp("", "argus-hear-*.wav")
		if err != nil {
			return "Not transcribed: " + err.Error()
		}
		f.Close()
		defer os.Remove(f.Name())
		cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		if out, err := quiet(exec.CommandContext(cctx, ff, "-y", "-i", p, "-vn", "-ar", "16000", "-ac", "1", "-c:a", "pcm_s16le", f.Name())).CombinedOutput(); err != nil {
			return "Not transcribed: ffmpeg couldn't read the file: " + sttLastLine(string(out))
		}
		wav = f.Name()
	} else if !strings.EqualFold(filepath.Ext(p), ".wav") {
		return "Not transcribed: only WAV files work without ffmpeg, and ffmpeg isn't installed."
	}
	t := a.transcribeFile(wav)
	if t.Error != "" {
		return "Not transcribed: " + t.Error
	}
	if t.Text == "" {
		return "No speech was heard in " + filepath.Base(p) + "."
	}
	return fmt.Sprintf("Transcript of %s (%.0fs to transcribe):\n%s", filepath.Base(p), t.Secs, capOutput(t.Text, pureOutCap))
}

// ---------------- checkpoints ----------------

const checkpointRef = "refs/argus/checkpoints/"

func shellDir(env *tools.Env) string {
	if env != nil && env.Shell != nil {
		if d := env.Shell.Cwd(); d != "" {
			return d
		}
	}
	if env != nil && env.Root != "" {
		return env.Root
	}
	d, _ := os.Getwd()
	return d
}

func gitIn(dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c := quiet(exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...))
	out, err := c.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// inRepo is true when dir is inside a git work tree.
func inRepo(dir string) bool {
	if dir == "" || lookCmd("git") == "" {
		return false
	}
	out, err := gitIn(dir, "rev-parse", "--is-inside-work-tree")
	return err == nil && out == "true"
}

// checkpointTake saves the work tree's tracked state without touching it (git stash create makes a commit object
// and changes nothing; a clean tree is HEAD itself) and returns its id, or "" outside a repo.
func checkpointTake(dir, why string) string {
	if !inRepo(dir) {
		return ""
	}
	// git stash create writes a commit, which needs an identity; a machine with no user.name/user.email (a fresh
	// Windows install, a CI runner) failed here and no checkpoint was taken. A stand-in is used only then.
	var ident []string
	if n, _ := gitIn(dir, "config", "user.name"); n == "" {
		ident = append(ident, "-c", "user.name=checkpoint")
	}
	if e, _ := gitIn(dir, "config", "user.email"); e == "" {
		ident = append(ident, "-c", "user.email=checkpoint@localhost")
	}
	// core.safecrlf=false: Git for Windows warns "LF will be replaced by CRLF" on stderr, and gitIn's combined output
	// then read the warning as part of the commit id, so update-ref failed and no checkpoint was taken.
	ident = append(ident, "-c", "core.safecrlf=false")
	sha, err := gitIn(dir, append(ident, "stash", "create", "argus: "+why)...)
	if err != nil {
		return ""
	}
	if f := strings.Fields(sha); len(f) > 0 {
		sha = f[len(f)-1] // the id is the last line; anything before it is a warning
	}
	if sha == "" {
		if sha, err = gitIn(dir, "rev-parse", "HEAD"); err != nil || sha == "" {
			return ""
		}
	}
	id := time.Now().Format("0102-150405")
	if _, err := gitIn(dir, "update-ref", "-m", why, checkpointRef+id, sha); err != nil {
		return ""
	}
	checkpointPrune(dir, 30)
	return id
}

// checkpointPrune keeps the newest n checkpoints.
func checkpointPrune(dir string, n int) {
	out, err := gitIn(dir, "for-each-ref", "--format=%(refname)", checkpointRef)
	if err != nil {
		return
	}
	refs := strings.Fields(out)
	sort.Strings(refs)
	for len(refs) > n {
		_, _ = gitIn(dir, "update-ref", "-d", refs[0])
		refs = refs[1:]
	}
}

func checkpointFind(dir, id string) (sha, when string) {
	id = strings.TrimPrefix(id, checkpointRef)
	out, err := gitIn(dir, "rev-parse", "--verify", "-q", checkpointRef+id)
	if err != nil || out == "" {
		return "", ""
	}
	if t, err := time.ParseInLocation("0102-150405", id, time.Local); err == nil {
		when = t.Format("Jan 2 15:04:05")
	} else {
		when = id
	}
	return out, when
}

func checkpointList(dir string) string {
	if !inRepo(dir) {
		return "No checkpoints: " + dir + " isn't a git repo. Checkpoints are taken only inside one."
	}
	out, err := gitIn(dir, "for-each-ref", "--sort=-refname", "--count=15", "--format=%(refname:lstrip=3) %(contents:subject)", checkpointRef)
	if err != nil || out == "" {
		return "No checkpoints yet in " + dir + "."
	}
	return "Checkpoints in " + dir + " (newest first; restore with its id):\n" + out
}

// pureCheckpoint takes a checkpoint before a command that can change things, inside a repo. Cheap: one rev-parse
// outside a repo, and nothing at all for a command that only reads.
func pureCheckpoint(env *tools.Env, cmd string) {
	if !pureExtrasOn || env == nil || env.ExecOverride != nil || readOnlyCmd(cmd) || versionCheck.MatchString(cmd) {
		return
	}
	_ = checkpointTake(shellDir(env), clip(cmd, 80))
}
