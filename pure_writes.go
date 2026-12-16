package main

// 0.34.0 candidate, Stage 3 (docs/PURE-MODELS.md): writing files comes back to the pure chat. Two tools beside the
// Stage 2 readers: file_write (create or replace a file) and file_edit (replace one exact match). They run the same
// handlers the old agent loop used (internal/tools/files.go), with short schemas of their own and results that are
// facts. What asks first:
//
//	Ask, Auto:    every write asks, with the change as a unified diff on the card (the owner: Auto's list is read-only;
//	              anything that writes asks). No "Always allow" on a file card.
//	Full access:  writes run without a card.
//	Plan mode:    nothing is written ("Not written: Plan mode.").
//
// A no holds for the rest of the turn, as for commands (turnDeclines, 0.32.2).

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/studio"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// pureWritesOn switches Stage 3 on. Off, a pure turn sends the 0.32.x set (run_shell and the three readers).
var pureWritesOn = true

const (
	pureWriteName = "file_write"
	pureEditName  = "file_edit"

	pureDiffCap = 400 // diff lines the approval card shows
)

// pureWriteNames are the Stage 3 tools in the order they are sent.
var pureWriteNames = []string{pureWriteName, pureEditName}

func isPureWrite(name string) bool { return name == pureWriteName || name == pureEditName }

// pureWriteTools are the two schemas. Descriptions say what each does and returns, and (5 Dec 2026) one clause on
// when, in the fewest words: a file or a change the user asked for. Real-task eval, Nemotron 3
// Ultra: asked "tell me what's failing" it fixed calc.py unasked (1 of 3 runs); asked "Python or Go? You pick" it
// wrote a file (voice-pick).
func pureWriteTools() []llm.Tool {
	return []llm.Tool{
		pureTool(pureWriteName, "Create or replace a text file the user asked for (folders are created). Returns the lines written.",
			map[string]any{"path": str("File path, relative to the working folder or absolute (~ allowed)"), "content": str("The whole file")}, "path", "content"),
		pureTool(pureEditName, "Replace one exact match of old_text in a file with new_text: a change the user asked for. Writes nothing unless old_text matches once.",
			map[string]any{"path": str("File path"), "old_text": str("Exact text now in the file"), "new_text": str("Text to put in its place")}, "path", "old_text", "new_text"),
	}
}

// ---------------- names and arguments ----------------

// pureWriteAliases are the names other agents use for the two tools (normalised: lower case, letters and digits).
// str_replace_editor is one tool with a "command" argument; pureWriteResolve looks at it.
var pureWriteAliases = map[string]string{
	"writefile": pureWriteName, "filewrite": pureWriteName, "createfile": pureWriteName, "write": pureWriteName,
	"writetofile": pureWriteName, "savefile": pureWriteName, "newfile": pureWriteName, "overwritefile": pureWriteName,
	"editfile": pureEditName, "fileedit": pureEditName, "strreplace": pureEditName, "strreplaceeditor": pureEditName,
	"replaceinfile": pureEditName, "applyedit": pureEditName, "searchreplace": pureEditName, "searchandreplace": pureEditName,
	"edit": pureEditName, "replace": pureEditName, "strreplacebasededittool": pureEditName,
}

var (
	contentKeys = []string{"content", "contents", "text", "file_text", "fileText", "body", "data", "code", "new_content"}
	oldKeys     = []string{"old_text", "old_str", "old_string", "oldText", "oldStr", "oldString", "search", "find", "original", "old"}
	newKeys     = []string{"new_text", "new_str", "new_string", "newText", "newStr", "newString", "replace", "replacement", "updated", "new"}
)

// rawStr is a string field as it is, white space kept (file content), with whether it was there at all.
func rawStr(m map[string]any, keys []string) (string, bool) {
	for _, k := range keys {
		if v, ok := m[k].(string); ok {
			return v, true
		}
	}
	return "", false
}

// pureWriteResolve picks the tool an str_replace_editor-style call means from its "command" argument: create is a
// write, str_replace an edit, view a read. Any other name keeps what the alias map gave.
func pureWriteResolve(tool, alias, raw string) string {
	if alias != "strreplaceeditor" && alias != "strreplacebasededittool" {
		return tool
	}
	m := map[string]any{}
	_ = json.Unmarshal([]byte(raw), &m)
	switch c, _ := m["command"].(string); strings.ToLower(c) {
	case "create":
		return pureWriteName
	case "view":
		return pureReadName
	}
	return pureEditName
}

// pureWriteArgsFor rewrites the arguments a model sent into {"path","content"} or {"path","old_text","new_text"}.
// Missing fields stay missing, so the run can say which one it was.
func pureWriteArgsFor(tool, raw string) string {
	m := map[string]any{}
	if json.Unmarshal([]byte(strings.TrimSpace(raw)), &m) != nil {
		if p, ok := llm.ParseArgs(raw); ok {
			m = p
		}
	}
	out := map[string]any{}
	if p := firstStr(m, pathKeys); p != "" {
		out["path"] = p
	}
	switch tool {
	case pureWriteName:
		if c, ok := rawStr(m, contentKeys); ok {
			out["content"] = c
		}
	case pureEditName:
		if o, ok := rawStr(m, oldKeys); ok {
			out["old_text"] = o
		}
		if n, ok := rawStr(m, newKeys); ok {
			out["new_text"] = n
		}
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// ---------------- was a file asked for ----------------

// fileWords are words that ask for something on disk, or for work that changes files.
var fileWords = regexp.MustCompile(`(?i)\b(files?|save|saved|saving|folders?|director(y|ies)|dir|disk|create|creating|project|repo|` +
	`repository|scripts?|fix|edit|change|update|add|build|set ?up|scaffold|generate|make|implement|refactor|convert|` +
	`export|download|store|keep|put|write (it|this|that|them) (to|in|into)|log|notes?|app|module|package|` +
	// QA 2026-12-10 (G12): code changes with no file word were held as "didn't ask for a file".
	`rename|bump|translate|replace|remove|rewrite|migrate|upgrade|patch|clean ?up|reformat|(unit |integration |e2e )?tests? for)\b`)

// filePath is a path or a file name with an extension in the user's words (src/x.go, notes.md, ~/a).
var filePath = regexp.MustCompile(`(?i)(^|\s|["'(]|\x60)(~|\.{1,2})?[\w.-]*[/\\][\w./\\-]*|\b[\w-]+\.[a-z][a-z0-9]{0,4}\b`)

// goAhead is the user handing over a whole task to carry out ("you make the plan and perform it", "go ahead and do
// it"): work that may need files without naming one. 5 Dec 2026 (eval voice-you-plan, Nemotron 3 Ultra, 2 of 2 runs):
// asked to "perform" a task, every write was held as unasked and the model told the user it had been declined.
var goAhead = regexp.MustCompile(`(?i)\b(perform|execute|carry (it |this |that )?out|do (it|this|that|the task)|go ahead|get (it|this) done|run with it)\b`)

// noFile is the user saying the answer belongs in the chat.
var noFile = regexp.MustCompile(`(?i)\b(just|only) (show |give |paste )?(me )?the code\b|\bin (the )?chat\b|\b(don'?t|do not|no need to) (save|write|create)\b|\bno files?\b`)

// fileAsked is whether the user asked for a file, or for work that writes files, in their last message; or said yes
// to an offer to save one. 5 Dec 2026 (eval voice-pick, code-fizzbuzz): asked "Python or Go? You pick" or
// "Write fizzbuzz in Go, just the code", the model wrote a new file, and the user got an approval card for a file they
// never wanted. Live check (fa 1): it listed the eval folder, read a file there and replaced it, so the rule covers
// replacing and editing too. A file is written only when the request, or one of the user's two messages before it,
// is about files, or the user said yes to an offer to save one.
func fileAsked(h []llm.Message) bool {
	h = userWordsOnly(h)
	u := strings.TrimSpace(lastUserText(h))
	if u == "" {
		return true // no user words to go by (a scheduled or agent run): don't hold the job back
	}
	if noFile.MatchString(u) {
		return false
	}
	if fileWords.MatchString(u) || filePath.MatchString(u) || goAhead.MatchString(u) {
		return true
	}
	// The conversation was already about files: one of the two user messages before this one asked for them.
	users := 0
	for i := len(h) - 1; i >= 0 && users < 3; i-- {
		if h[i].Role != "user" {
			continue
		}
		users++
		if users > 1 && !noFile.MatchString(h[i].Content) && (fileWords.MatchString(h[i].Content) || filePath.MatchString(h[i].Content)) {
			return true
		}
	}
	// A short reply to an offer: the assistant message before the last user message offered to save or write a file.
	if len(strings.Fields(u)) <= 6 {
		seenUser := false
		for i := len(h) - 1; i >= 0; i-- {
			m := h[i]
			if m.Role == "user" {
				if seenUser {
					break
				}
				seenUser = true
				continue
			}
			if seenUser && m.Role == "assistant" && strings.TrimSpace(m.Content) != "" {
				c := m.Content
				return fileWords.MatchString(c) && regexp.MustCompile(`(?i)\b(save|write|create)\b`).MatchString(c) || filePath.MatchString(c)
			}
		}
	}
	return false
}

// injectedUser is a "user" message the app put in the history itself, not words the user typed: the verify gate,
// the answer review and the hand-figure check (gateMarker), the "finish the task" note after a cut-off reply, an
// Autopilot auto-reply, a tool picture. 11 Dec 2026 (the owner, a Go ratelimit build in Full access): after
// go.mod was written the reply broke off, pureContinueNote went in as the last user message, and fileAsked read
// "Finish the task…" as the request: ratelimit.go was held as "the user didn't ask for a file".
func injectedUser(c string) bool {
	c = strings.TrimSpace(c)
	return c == pureContinueNote || strings.HasPrefix(c, gateMarker) || strings.HasPrefix(c, autoPrefix) ||
		strings.HasPrefix(c, "[Tool picture, not a message from the user]")
}

// userWordsOnly is the history without injectedUser messages (and their assistant replies stay, which is harmless:
// fileAsked only reads the user's words and, for a short yes, the assistant line before it).
func userWordsOnly(h []llm.Message) []llm.Message {
	n := 0
	for _, m := range h {
		if m.Role == "user" && injectedUser(m.Content) {
			n++
		}
	}
	if n == 0 {
		return h
	}
	out := make([]llm.Message, 0, len(h)-n)
	for _, m := range h {
		if m.Role == "user" && injectedUser(m.Content) {
			continue
		}
		out = append(out, m)
	}
	return out
}

// ---------------- running a call ----------------

// pureWriteHook answers a write's approval card in tests, with the path shown and the diff (nil = pureConfirmHook,
// then the card).
var pureWriteHook func(path, diff string) bool

// pureWriteRun answers one write call: what was written, or why nothing was. Every answer is a fact.
func (a *App) pureWriteRun(ctx context.Context, s *session, c llm.ToolCall) string {
	if d := pureDocFor(c.Function.Name, c.Function.Arguments); d != "" {
		c.Function.Name = d // text written into a .pdf, .docx or .xlsx would break it: the document tool writes it (pure_docs.go)
		return a.pureDocRun(ctx, s, c)
	}
	name := c.Function.Name
	m := map[string]any{}
	_ = json.Unmarshal([]byte(c.Function.Arguments), &m)
	p, _ := m["path"].(string)
	if strings.TrimSpace(p) == "" {
		if name == pureWriteName {
			return "Not run: the call had no path. " + pureWriteName + " takes {\"path\": \"…\", \"content\": \"…\"}."
		}
		return "Not run: the call had no path. " + pureEditName + " takes {\"path\": \"…\", \"old_text\": \"…\", \"new_text\": \"…\"}."
	}
	content, hasContent := m["content"].(string)
	oldText, hasOld := m["old_text"].(string)
	newText, hasNew := m["new_text"].(string)
	switch {
	case name == pureWriteName && !hasContent:
		return "Not run: the call had no content. " + pureWriteName + " takes {\"path\": \"…\", \"content\": \"…\"}."
	case name == pureEditName && (!hasOld || oldText == ""):
		return "Not run: the call had no old_text. " + pureEditName + " takes {\"path\": \"…\", \"old_text\": \"…\", \"new_text\": \"…\"}."
	case name == pureEditName && !hasNew:
		return "Not run: the call had no new_text. " + pureEditName + " takes {\"path\": \"…\", \"old_text\": \"…\", \"new_text\": \"…\"}."
	}
	env := *a.tenv(s)
	full, ok := env.LocalPath(p)
	if !ok {
		return "Not written: no working folder."
	}
	shown := pureShown(&env, full)
	if a.workMode() == "plan" {
		return "Not written: Plan mode."
	}
	st, statErr := os.Stat(full)
	if statErr == nil && st.IsDir() {
		return "Not written: " + shown + " is a folder."
	}
	var before []byte
	exists := statErr == nil
	if exists {
		b, err := os.ReadFile(full)
		if err != nil {
			return "Not written: " + err.Error() + "."
		}
		before = b
	}
	if a.approval() != "autopilot" && !fileAsked(s.hist) {
		// Full access (11 Dec 2026, the owner): writes run without a card there, so nothing is held as unasked; a
		// build turn ("ratelimit/ratelimit.go") was stopped mid-way with no other way to finish it.
		// The rest of the turn holds anything that would write or ask, without a card (live check: after three held
		// writes the model ran "go mod init" to set the file up through the shell).
		if d := turnDeclines(ctx); d != nil && d.declined == "" {
			d.declined, d.what, d.unasked = shown, "a file", true
		}
		return "Not written: the user didn't ask for a file, so nothing was saved and no card was shown. " +
			"Give the content in your answer; offer to save it if it would help."
	}
	var after, title string
	switch name {
	case pureWriteName:
		after = content
		title = "Create this file?"
		if exists {
			title = "Replace this file?"
		}
	case pureEditName:
		if !exists {
			return "Not written: " + shown + " doesn't exist."
		}
		cur := string(before)
		old := oldText
		n := strings.Count(cur, old)
		if n == 0 && strings.Contains(cur, "\r\n") { // the handler forgives CRLF vs LF the same way
			if crlf := strings.ReplaceAll(old, "\n", "\r\n"); strings.Contains(cur, crlf) {
				old = crlf
				n = strings.Count(cur, old)
			}
		}
		if n == 0 {
			// Live debug eval (6 Dec 2026, js-closure-loop): file_read's gutter ("    3  ") sits right against the
			// file's own indent, and the model copied two spaces too many three times running. When old_text matches
			// exactly one place once leading whitespace is set aside, edit that place, shifting new_text's indent by the
			// same amount.
			if o2, n2, ok := pureIndentMatch(cur, old, newText); ok {
				old, oldText, newText, n = o2, o2, n2, 1
			} else if hint := pureNearLine(cur, old); hint != "" {
				return "Not written: old_text not found in " + shown + ". " + hint
			}
		}
		switch {
		case n == 0:
			return "Not written: old_text not found in " + shown + "."
		case n > 1:
			return fmt.Sprintf("Not written: old_text matches %d places in %s.", n, shown)
		}
		after = strings.Replace(cur, old, newText, 1)
		title = "Edit this file?"
	}
	if exists && string(before) == after {
		return "Not written: " + shown + " already has this content."
	}
	diff := pureDiff(filepath.ToSlash(shown), string(before), after, exists)
	if a.approval() != "autopilot" {
		d := turnDeclines(ctx)
		if d != nil && d.declined != "" {
			return d.heldLine("Not written:")
		}
		if !a.pureWriteConfirm(ctx, title, shown, diff) {
			if ctx.Err() != nil {
				return "Not run: the turn was stopped."
			}
			if d != nil {
				d.declined, d.what = shown, "a file change"
			}
			return "Not written: the user declined this change."
		}
	}
	env.Yolo = true // asked above (or Full access); the handler's own outside-the-folder card would ask twice
	var args map[string]any
	if name == pureWriteName {
		args = map[string]any{"path": p, "content": content}
	} else {
		args = map[string]any{"path": p, "old_text": oldText, "new_text": newText}
	}
	b, _ := json.Marshal(args)
	out := tools.RunCtx(ctx, &env, name, string(b))
	if !strings.HasPrefix(out, "Wrote ") && !strings.HasPrefix(out, "Edited ") {
		return out // the handler's error, as it came
	}
	s.noteWrite(full, string(before), exists) // 0.35.0: Changes lists it (pure_changes.go)
	if name == pureWriteName {
		res := fmt.Sprintf("Wrote %d line%s to %s", lineCount(after), plural(lineCount(after)), shown)
		if exists {
			res += fmt.Sprintf(" (it had %d)", lineCount(string(before)))
		} else {
			res += " (new file)"
		}
		return res + "."
	}
	return fmt.Sprintf("Edited %s: %d line%s replaced with %d.", shown, lineCount(oldText), plural(lineCount(oldText)), lineCount(newText))
}

// pureShown is the path as the card and the result name it: relative to the shell's folder when it is inside it,
// else as the tools show it (~ for the home folder).
func pureShown(e *tools.Env, full string) string {
	if e.Shell != nil {
		if r, err := filepath.Rel(e.Shell.Cwd(), full); err == nil && r != "." && !strings.HasPrefix(r, "..") {
			return filepath.ToSlash(r) // the same "out/report.pdf" on every OS, not "out\\report.pdf" on Windows
		}
	}
	s := e.Shown(full)
	if home, err := os.UserHomeDir(); err == nil && home != "" && home != "/" && strings.HasPrefix(s, home+string(os.PathSeparator)) {
		s = "~" + s[len(home):]
	}
	return s
}

// lineCount is the number of lines in s: 0 for "", and a final newline doesn't start a new line.
func lineCount(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(strings.TrimSuffix(s, "\n"), "\n") + 1
}

// pureDiff is the change as a unified diff for the card: a new file's lines all as +, an existing file's change as
// one hunk with 3 lines of context (internal/studio.Diff). Past pureDiffCap lines it says how many more there are.
func pureDiff(path, before, after string, exists bool) string {
	var d string
	if !exists {
		lines := strings.Split(strings.TrimSuffix(after, "\n"), "\n")
		if after == "" {
			lines = nil
		}
		var w strings.Builder
		fmt.Fprintf(&w, "--- /dev/null\n+++ b/%s\n@@ -0,0 +1,%d @@\n", path, len(lines))
		for _, l := range lines {
			w.WriteString("+" + l + "\n")
		}
		d = w.String()
	} else {
		d = studio.Diff(path, before, after)
	}
	ls := strings.Split(strings.TrimSuffix(d, "\n"), "\n")
	if len(ls) > pureDiffCap {
		d = strings.Join(ls[:pureDiffCap], "\n") + fmt.Sprintf("\n… %d more lines", len(ls)-pureDiffCap)
	}
	return strings.TrimSuffix(d, "\n")
}

// pureWriteConfirm shows a file card with its diff and waits for the user, or for Stop. A file card offers no
// "Always allow".
func (a *App) pureWriteConfirm(ctx context.Context, title, shown, diff string) bool {
	if pureWriteHook != nil {
		return pureWriteHook(shown, diff)
	}
	return a.pureChoiceWith(ctx, title, shown, "", "", map[string]any{"diff": diff, "kind": "file"}) > 0
}

// pureIndentMatch finds the one place in cur whose lines equal old's once leading whitespace is ignored, and returns
// that exact text with new re-indented by the same shift. ok is false unless the match is unique and the shift is the
// same on every non-blank line.
func pureIndentMatch(cur, old, newText string) (string, string, bool) {
	if strings.TrimSpace(old) == "" {
		return "", "", false
	}
	nl := "\n"
	if strings.Contains(cur, "\r\n") {
		nl = "\r\n"
	}
	cl := strings.Split(cur, nl)
	ol := strings.Split(strings.ReplaceAll(old, "\r\n", "\n"), "\n")
	for len(ol) > 1 && strings.TrimSpace(ol[len(ol)-1]) == "" {
		ol = ol[:len(ol)-1]
	}
	at := -1
	for i := 0; i+len(ol) <= len(cl); i++ {
		same := true
		for j, l := range ol {
			if strings.TrimLeft(strings.TrimRight(cl[i+j], "\r"), " \t") != strings.TrimLeft(l, " \t") {
				same = false
				break
			}
		}
		if same {
			if at >= 0 {
				return "", "", false
			}
			at = i
		}
	}
	if at < 0 {
		return "", "", false
	}
	lead := func(s string) string { return s[:len(s)-len(strings.TrimLeft(s, " \t"))] }
	var have, want string
	set := false
	for j, l := range ol {
		if strings.TrimSpace(l) == "" {
			continue
		}
		h, w := lead(l), lead(cl[at+j])
		switch {
		case !set:
			have, want, set = h, w, true
		case strings.HasPrefix(h, have) && strings.HasPrefix(w, want) && h[len(have):] == w[len(want):]:
		default:
			return "", "", false
		}
	}
	real := strings.Join(cl[at:at+len(ol)], nl)
	if len(ol) > 0 && strings.HasSuffix(old, "\n") && at+len(ol) < len(cl) {
		real += nl
	}
	nn := strings.Split(newText, "\n")
	for i, l := range nn {
		if strings.TrimSpace(l) == "" {
			continue
		}
		if !strings.HasPrefix(l, have) {
			return "", "", false
		}
		nn[i] = want + l[len(have):]
	}
	return real, strings.Join(nn, "\n"), true
}

// pureNearLine names the file line that matches old_text's first line apart from whitespace, so a retry can copy it.
func pureNearLine(cur, old string) string {
	first := ""
	for _, l := range strings.Split(old, "\n") {
		if strings.TrimSpace(l) != "" {
			first = strings.TrimSpace(l)
			break
		}
	}
	if first == "" {
		return ""
	}
	for i, l := range strings.Split(cur, "\n") {
		if strings.TrimSpace(l) == first {
			return fmt.Sprintf("Line %d has that text with different spacing: %q (file_read's line numbers are not part of the line).", i+1, strings.TrimRight(l, "\r"))
		}
	}
	return ""
}
