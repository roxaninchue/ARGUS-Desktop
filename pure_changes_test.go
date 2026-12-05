package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

func chgByName(res FMChangesResult, name string) *FMChangeFile {
	for i := range res.Files {
		if filepath.Base(res.Files[i].Path) == name {
			return &res.Files[i]
		}
	}
	return nil
}

// The owner, 0.35.0 candidate: in a folder that isn't a git repository, file_write then file_edit on hello.py left
// Changes at "Clean". FMChanges now lists the files this chat wrote, diffed against what they held before.
func TestChatWritesShowInChangesOutsideGit(t *testing.T) {
	a, s, _ := pureWriteApp(t, "autopilot")
	dir := a.prefs.Folder
	if res := a.FMChanges(dir); res.IsRepo || len(res.Files) != 0 {
		t.Fatalf("before any write: %+v", res)
	}
	_ = os.WriteFile(filepath.Join(dir, "old.txt"), []byte("a\nb\nc\n"), 0o644)
	ctx := withDeclines(context.Background())
	if r := a.pureRun(ctx, s, fileCall("w1", "file_write", `{"path":"hello.py","content":"print('hi')\n"}`)); !strings.HasPrefix(r, "Wrote 1 line to hello.py") {
		t.Fatalf("write: %q", r)
	}
	if r := a.pureRun(ctx, s, fileCall("e1", "file_edit", `{"path":"hello.py","old_text":"print('hi')\n","new_text":"print('hello')\nprint('bye')\n"}`)); !strings.HasPrefix(r, "Edited hello.py") {
		t.Fatalf("edit: %q", r)
	}
	if r := a.pureRun(ctx, s, fileCall("e2", "file_edit", `{"path":"old.txt","old_text":"b\n","new_text":"B\n"}`)); !strings.HasPrefix(r, "Edited old.txt") {
		t.Fatalf("edit old: %q", r)
	}
	res := a.FMChanges(dir)
	if res.IsRepo || len(res.Files) != 2 || res.ChatFiles != 2 {
		t.Fatalf("changes: %+v", res)
	}
	h := chgByName(res, "hello.py")
	if h == nil || h.Status != "A" || h.Rel != "hello.py" || h.Added != 2 || h.Removed != 0 {
		t.Fatalf("hello.py (created in this chat, diffed against nothing): %+v", h)
	}
	o := chgByName(res, "old.txt")
	if o == nil || o.Status != "M" || o.Added != 1 || o.Removed != 1 {
		t.Fatalf("old.txt (edited, diffed against before the chat's first write): %+v", o)
	}
	kinds := ""
	for _, l := range o.Lines {
		kinds += l.Kind[:1]
	}
	if !strings.Contains(kinds, "d") || !strings.Contains(kinds, "a") || !strings.HasPrefix(kinds, "h") {
		t.Fatalf("old.txt diff lines: %+v", o.Lines)
	}
	if res.TotalAdded != 3 || res.TotalRemoved != 1 {
		t.Fatalf("totals: +%d -%d", res.TotalAdded, res.TotalRemoved)
	}
	// Put back by hand: no longer a change.
	_ = os.WriteFile(filepath.Join(dir, "old.txt"), []byte("a\nb\nc\n"), 0o644)
	if res := a.FMChanges(dir); len(res.Files) != 1 || chgByName(res, "hello.py") == nil {
		t.Fatalf("after putting old.txt back: %+v", res)
	}
	// Another folder that holds none of this chat's files reads clean.
	if res := a.FMChanges(t.TempDir()); len(res.Files) != 0 {
		t.Fatalf("unrelated folder: %+v", res)
	}
	// A new chat starts with no changes of its own.
	a.mu.Lock()
	a.cur = &session{}
	a.mu.Unlock()
	if res := a.FMChanges(dir); len(res.Files) != 0 {
		t.Fatalf("new chat: %+v", res)
	}
}

// Writes sent under another agent's name (write_file, str_replace_editor) are file_write / file_edit and count too;
// a declined write and a write that wasn't made don't.
func TestChatWritesAliasesAndDeclines(t *testing.T) {
	a, s, _ := pureWriteApp(t, "ask")
	pureWriteHook = func(p, d string) bool { return !strings.Contains(p, "no.txt") }
	n := 0
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		switch n {
		case 1:
			return &llm.Result{ToolCalls: []llm.ToolCall{fileCall("w1", "write_file", `{"file_path":"a.md","contents":"one\n"}`)}, Finish: "tool_calls"}, nil
		case 2:
			return &llm.Result{ToolCalls: []llm.ToolCall{fileCall("e1", "str_replace_editor", `{"command":"str_replace","path":"a.md","old_str":"one","new_str":"two"}`)}, Finish: "tool_calls"}, nil
		case 3:
			return &llm.Result{ToolCalls: []llm.ToolCall{fileCall("w2", "write_file", `{"file_path":"no.txt","contents":"x\n"}`)}, Finish: "tool_calls"}, nil
		}
		o.OnText("Done.")
		return &llm.Result{Text: "Done.", Finish: "stop"}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "write a.md"})
	a.run(context.Background(), s)
	if got := readF(t, filepath.Join(a.prefs.Folder, "a.md")); got != "two\n" {
		t.Fatalf("a.md: %q", got)
	}
	res := a.FMChanges(a.prefs.Folder)
	if len(res.Files) != 1 || res.Files[0].Rel != "a.md" || res.Files[0].Status != "A" {
		t.Fatalf("changes: %+v", res)
	}
}

// In a git repository git status still answers: the chat's files show once, from git, and read clean once committed.
func TestChatWritesInGitRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	a, s, _ := pureWriteApp(t, "autopilot")
	dir := a.prefs.Folder
	git := func(args ...string) {
		c := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-q")
	_ = os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("k\n"), 0o644)
	git("add", ".")
	git("commit", "-q", "-m", "init")
	ctx := withDeclines(context.Background())
	if r := a.pureRun(ctx, s, fileCall("w1", "file_write", `{"path":"hello.py","content":"print(1)\n"}`)); !strings.HasPrefix(r, "Wrote") {
		t.Fatalf("write: %q", r)
	}
	if r := a.pureRun(ctx, s, fileCall("e1", "file_edit", `{"path":"keep.txt","old_text":"k\n","new_text":"K\n"}`)); !strings.HasPrefix(r, "Edited") {
		t.Fatalf("edit: %q", r)
	}
	res := a.FMChanges(dir)
	if !res.IsRepo || len(res.Files) != 2 || res.ChatFiles != 0 {
		t.Fatalf("repo changes: %+v", res)
	}
	if h := chgByName(res, "hello.py"); h == nil || h.Status != "?" {
		t.Fatalf("hello.py from git: %+v", h)
	}
	if k := chgByName(res, "keep.txt"); k == nil || k.Status != "M" {
		t.Fatalf("keep.txt from git: %+v", k)
	}
	git("add", ".")
	git("commit", "-q", "-m", "two")
	if res := a.FMChanges(dir); len(res.Files) != 0 {
		t.Fatalf("committed: git says clean, so Changes is clean: %+v", res)
	}
}
