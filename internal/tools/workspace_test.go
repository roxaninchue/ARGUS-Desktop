package tools

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestFileToolsFollowTheInstance: with an instance selected, the file tools read and write inside its
// root, relative paths start at its shell's folder, results show instance paths, writes need no
// question, and a symlink to an absolute path stays inside the instance.
func TestFileToolsFollowTheInstance(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("instances are Linux only")
	}
	root := t.TempDir()
	host := t.TempDir() // stands in for the real / that must stay untouched
	for _, d := range []string{"root/proj", "etc", "bin"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(root, "etc/os-release"), []byte("ID=alpine\n"), 0o644)
	os.WriteFile(filepath.Join(root, "bin/busybox"), []byte("inside"), 0o644)
	os.Symlink("/bin/busybox", filepath.Join(root, "bin/sh"))
	os.Symlink(filepath.Join(host, "secret"), filepath.Join(root, "root/escape"))
	os.WriteFile(filepath.Join(host, "secret"), []byte("host"), 0o644)

	asked := 0
	e := &Env{Root: t.TempDir(), Shell: NewShell("sh", "/bin/sh", t.TempDir()), Jobs: &Jobs{},
		Confirm:   func(string, string) bool { asked++; return false },
		Workspace: func() (string, string) { return root, "/root/proj" }}

	if out := Run(e, "file_read", `{"path":"/etc/os-release"}`); !strings.Contains(out, "ID=alpine") {
		t.Fatalf("read /etc/os-release in the instance: %s", out)
	}
	out := Run(e, "file_write", `{"path":"notes.md","content":"hi"}`)
	if asked != 0 || !strings.Contains(out, "Wrote /root/proj/notes.md") || strings.Contains(out, root) {
		t.Fatalf("write should land in /root/proj without asking and show the instance path: asked=%d %s", asked, out)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "root/proj/notes.md")); string(b) != "hi" {
		t.Fatalf("file not in the instance: %q", b)
	}
	if out := Run(e, "file_edit", `{"path":"~/proj/notes.md","old_text":"hi","new_text":"hello"}`); asked != 0 || !strings.Contains(out, "Edited /root/proj/notes.md") {
		t.Fatalf("edit via ~: asked=%d %s", asked, out)
	}
	if out := Run(e, "file_read", `{"path":"/bin/sh"}`); !strings.Contains(out, "inside") {
		t.Fatalf("absolute symlink must resolve inside the instance: %s", out)
	}
	if got := wsExpand(root, "/root/proj", "/root/escape"); !strings.HasPrefix(got, root) {
		t.Fatalf("symlink to a host path escaped: %s", got)
	}
	if got := wsExpand(root, "/root/proj", "../../../../etc/os-release"); got != filepath.Join(root, "etc/os-release") {
		t.Fatalf(".. climbed above the instance: %s", got)
	}
	if got := wsExpand(root, "/root/proj", filepath.Join(root, "etc/os-release")); got != filepath.Join(root, "etc/os-release") {
		t.Fatalf("a host-form path inside the instance should stay put: %s", got)
	}
	// Back on this computer: paths are host paths again.
	e.Workspace = func() (string, string) { return "", "" }
	if got := expand(e, "/etc"); got != "/etc" {
		t.Fatalf("host mode: %s", got)
	}
}
