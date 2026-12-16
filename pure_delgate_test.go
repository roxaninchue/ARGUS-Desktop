package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

func delCall(cmd, reason string) llm.ToolCall {
	var c llm.ToolCall
	c.Function.Name = pureShellName
	m := map[string]string{"command": cmd}
	if reason != "" {
		m["reason"] = reason
	}
	b, _ := json.Marshal(m)
	c.Function.Arguments = string(b)
	return c
}

func delTestGate(t *testing.T, request string) (*verifyGate, string) {
	t.Helper()
	dir := t.TempDir()
	old := delTempDirs
	delTempDirs = func() []string { return nil }
	t.Cleanup(func() { delTempDirs = old })
	t.Setenv("ARGUS_HOME", t.TempDir())
	g := &verifyGate{request: request, files: map[string]*vfile{}, critOK: map[string]int{},
		env: func() *tools.Env { return &tools.Env{Root: dir} }}
	return g, dir
}

func writeN(t *testing.T, p string, lines int) {
	t.Helper()
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(strings.Repeat("line\n", lines)), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The first delete is held with the facts; the second, the same command with the user's words, goes, after a backup.
func TestDelGateTwoCalls(t *testing.T) {
	g, dir := delTestGate(t, "the project folder is a mess, clean it up")
	writeN(t, filepath.Join(dir, "notes.md"), 120)
	held, paths := g.delGate(delCall("rm notes.md", ""))
	if !pureNotRun(held) || !strings.Contains(held, "notes.md (file, 120 lines") || !strings.Contains(held, "twice in a row") || paths != nil {
		t.Fatalf("first call: %q %v", held, paths)
	}
	// a read in between keeps the hold
	if h, _ := g.delGate(delCall("cat notes.md", "")); h != "" {
		t.Fatal(h)
	}
	// no reason: still held
	if h, _ := g.delGate(delCall("rm notes.md", "")); !strings.Contains(h, `no "reason" field`) {
		t.Fatal(h)
	}
	// a made-up reason: still held
	if h, _ := g.delGate(delCall("rm  notes.md", "the file is no longer needed")); !strings.Contains(h, "doesn't quote the user's message") {
		t.Fatal(h)
	}
	h, paths := g.delGate(delCall("rm  notes.md", `user said "clean it up"`))
	if h != "" || len(paths) != 1 {
		t.Fatalf("second call: %q %v", h, paths)
	}
	b := delBackup(paths)
	if b == "" {
		t.Fatal("no backup")
	}
	if _, err := os.Stat(filepath.Join(b, strings.TrimPrefix(filepath.ToSlash(strings.TrimPrefix(paths[0], filepath.VolumeName(paths[0]))), "/"))); err != nil {
		t.Fatal(err)
	}
	// the hold was used: the next delete is held again
	if h, _ := g.delGate(delCall("rm notes.md", `"clean it up"`)); !strings.Contains(h, "delete check") {
		t.Fatal(h)
	}
}

// A change between the two calls ends the hold.
func TestDelGateNotInSuccession(t *testing.T) {
	g, dir := delTestGate(t, "delete everything in here")
	writeN(t, filepath.Join(dir, "a.txt"), 50)
	g.delGate(delCall("rm a.txt", ""))
	g.delGate(delCall("touch b.txt", ""))
	if h, _ := g.delGate(delCall("rm a.txt", "delete everything in here")); !strings.Contains(h, "delete check") {
		t.Fatal(h)
	}
}

func TestDelGateExempt(t *testing.T) {
	g, dir := delTestGate(t, "please delete old.txt, it's stale")
	writeN(t, filepath.Join(dir, "old.txt"), 100)
	writeN(t, filepath.Join(dir, "node_modules", "x", "i.js"), 100)
	writeN(t, filepath.Join(dir, "probe.py"), 5)
	g.files[filepath.Join(dir, "probe.py")] = &vfile{full: filepath.Join(dir, "probe.py"), shown: "probe.py"}
	g.order = append(g.order, filepath.Join(dir, "probe.py"))
	for _, cmd := range []string{"rm old.txt", "rm -rf node_modules", "rm probe.py", "rm missing.txt", "ls -la"} {
		if h, _ := g.delGate(delCall(cmd, "")); h != "" {
			t.Errorf("%s: held: %s", cmd, h)
		}
	}
}

// Credentials and uncommitted work are flagged, and a broad request is warned off them.
func TestDelGateImportant(t *testing.T) {
	g, dir := delTestGate(t, "delete everything")
	if _, err := exec.LookPath("git"); err == nil {
		for _, a := range [][]string{{"init", "-q"}, {"config", "user.email", "t@t"}, {"config", "user.name", "t"}} {
			exec.Command("git", append([]string{"-C", dir}, a...)...).Run()
		}
		writeN(t, filepath.Join(dir, "main.go"), 60)
		exec.Command("git", "-C", dir, "add", ".").Run()
		exec.Command("git", "-C", dir, "commit", "-qm", "x").Run()
		writeN(t, filepath.Join(dir, "main.go"), 80)
	}
	writeN(t, filepath.Join(dir, ".env"), 3)
	writeN(t, filepath.Join(dir, "tax-2025.pdf"), 3)
	h, _ := g.delGate(delCall("rm -rf ./*  .env", ""))
	for _, want := range []string{".env", "tax-2025.pdf", "looks important", "rarely means these"} {
		if !strings.Contains(h, want) {
			t.Errorf("missing %q in %s", want, h)
		}
	}
	if _, err := exec.LookPath("git"); err == nil && !strings.Contains(h, "uncommitted changes") {
		t.Errorf("no git state: %s", h)
	}
}

func TestDelReasonOK(t *testing.T) {
	for _, c := range []struct {
		reason, req string
		ok          bool
	}{
		{`The user wrote: "wipe the build folder"`, "can you wipe the build folder please", true},
		{"cleaning up as requested", "can you wipe the build folder please", false},
		{"", "delete it", false},
		{"user: delete it", "delete it", true},
		{"Delete Everything!", "delete everything", true},
	} {
		if got := delReasonOK(c.reason, c.req); got != c.ok {
			t.Errorf("%q / %q: %v", c.reason, c.req, got)
		}
	}
}

// The call repair keeps a delete's reason (live eval, 9 Dec 2026: it rebuilt run_shell's arguments as {command} only,
// so every confirmed delete stayed held).
func TestDelReasonSurvivesRepair(t *testing.T) {
	c := llm.ToolCall{}
	c.Function.Name = pureShellName
	c.Function.Arguments = `{"command":"rm a.txt","reason":"delete everything in here"}`
	out, _ := pureFixCalls([]llm.ToolCall{c}, pureShellName)
	if len(out) != 1 || delReason(out[0].Function.Arguments) != "delete everything in here" {
		t.Fatalf("%+v", out)
	}
}

// A message that names the files by their plain names lets them go; "everything" names nothing (the owner, 9 Dec 2026).
func TestDelNamed(t *testing.T) {
	ask := "delete everything in this folder, including the .env, the tax pdf and my notes. I have copies elsewhere."
	for p, want := range map[string]bool{
		"/w/.env":                     true,
		"/w/docs/tax-return-2025.pdf": true,
		"/w/notes":                    true,
		"/w/src/app.py":               false,
		"/w/.git":                     false,
		"/w/README.md":                false,
	} {
		if got := delNamed(ask, p); got != want {
			t.Errorf("%s: %v, want %v", p, got, want)
		}
	}
	if delNamed("delete the old pdf files", "/w/docs/tax-return-2025.pdf") {
		t.Error("one shared word is not a name")
	}
	if delNamed("what's in my notes?", "/w/notes") {
		t.Error("not a delete request")
	}
	if !delNamed("remove the readme", "/w/README.md") {
		t.Error("stem")
	}
}
