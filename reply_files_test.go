package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

var replyLine = regexp.MustCompile(`^\[([^\]]+)\]\((/argus/file/[0-9a-f]{16}/[^\s)]+)\)$`)

// hostEnv is a tools env on this computer with its shell in dir; ask answers a key-file card.
func hostEnv(t *testing.T, dir string, ask func(title, detail string) bool) *tools.Env {
	t.Helper()
	return &tools.Env{Root: dir, Shell: tools.NewShell("bash", "/bin/bash", dir), Confirm: ask}
}

func TestReplyAttachHostFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "Q3 report [final].pdf")
	if err := os.WriteFile(p, []byte("%PDF-1.4 test"), 0o644); err != nil {
		t.Fatal(err)
	}
	env := hostEnv(t, dir, nil)
	line, err := replyAttach(env, "Q3 report [final].pdf") // relative to the shell's folder
	if err != nil {
		t.Fatal(err)
	}
	m := replyLine.FindStringSubmatch(line)
	if m == nil || m[1] != "Q3 report (final).pdf · 13 B" {
		t.Fatalf("line %q", line)
	}
	f, ok := replyFileOf(m[2])
	if !ok || f.Path != p || f.Size != 13 || f.Name != "Q3 report [final].pdf" {
		t.Fatalf("registered %+v %v", f, ok)
	}
	// The asset route serves it as a download, never a page; anything else is not found.
	h := replyFileHandler(http.NotFoundHandler())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", m[2], nil))
	body, _ := io.ReadAll(rec.Body)
	if rec.Code != 200 || string(body) != "%PDF-1.4 test" || rec.Header().Get("Content-Type") != "application/pdf" ||
		!strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment") || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("serve: %d %q %v", rec.Code, body, rec.Header())
	}
	for _, bad := range []string{"/argus/file/0000000000000000/x.pdf", "/argus/file/../../etc/passwd", "/argus/file/" + strings.Repeat("a", 16) + "/../x", "/argus/file/"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "http://wails.localhost"+bad, nil))
		if rec.Code != 404 {
			t.Errorf("%s: %d", bad, rec.Code)
		}
	}
	// An image is shown as a picture (imgshow.go).
	img := filepath.Join(dir, "chart.png")
	_ = os.WriteFile(img, []byte("\x89PNG\r\n\x1a\n"), 0o644)
	if line, err := replyAttach(env, img); err != nil || !strings.HasPrefix(line, "![chart](/argus/img/") {
		t.Fatalf("image: %q %v", line, err)
	}
	// Opening a card opens the registered file, nothing else.
	var opened string
	replyOpenHook = func(p string) error { opened = p; return nil }
	defer func() { replyOpenHook = nil }()
	a := &App{}
	if why := a.OpenReplyFile(m[2]); why != "" || opened != p {
		t.Fatalf("open: %q %q", why, opened)
	}
	if why := a.OpenReplyFile("/argus/file/ffffffffffffffff/x"); why == "" {
		t.Fatal("an unknown card opened")
	}
}

func TestReplyAttachRefusals(t *testing.T) {
	dir := t.TempDir()
	env := hostEnv(t, dir, func(string, string) bool { return false })
	_ = os.Mkdir(filepath.Join(dir, "folder"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "empty.txt"), nil, 0o644)
	big, _ := os.Create(filepath.Join(dir, "big.zip"))
	_ = big.Truncate(maxReplyFile + 1) // sparse: no disk used
	big.Close()
	_ = os.MkdirAll(filepath.Join(dir, ".ssh"), 0o700)
	_ = os.WriteFile(filepath.Join(dir, ".ssh", "id_ed25519"), []byte("-----BEGIN OPENSSH PRIVATE KEY-----"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, ".env"), []byte("TOKEN=x"), 0o600)
	for p, want := range map[string]string{
		"folder":          "it is a folder",
		"empty.txt":       "it is empty",
		"big.zip":         "over the 40.0 MB limit",
		"missing.csv":     "there is no such file",
		".ssh/id_ed25519": "keys or passwords and the user didn't approve",
		".env":            "keys or passwords and the user didn't approve",
		"":                "no path",
	} {
		if _, err := replyAttach(env, p); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", p, err, want)
		}
	}
	// A yes on the key-file card attaches it, like file_read.
	var asked string
	env = hostEnv(t, dir, func(title, detail string) bool { asked = title + " " + detail; return true })
	if line, err := replyAttach(env, filepath.Join(dir, ".env")); err != nil || !replyLine.MatchString(line) || !strings.Contains(asked, "Attach a key or password file?") {
		t.Fatalf("approved key file: %q %v %q", line, err, asked)
	}
}

// The selected Linux instance: its paths are its own (rootfs on this computer, /tmp in its tmp folder), and no path
// or link leads out of it.
func TestReplyAttachInstance(t *testing.T) {
	inst := t.TempDir()
	rf, tmp := filepath.Join(inst, "rootfs"), filepath.Join(inst, "tmp")
	for _, d := range []string{filepath.Join(rf, "root", "out"), filepath.Join(rf, "etc"), tmp} {
		_ = os.MkdirAll(d, 0o755)
	}
	_ = os.WriteFile(filepath.Join(rf, "root", "out", "data.csv"), []byte("a,b\n1,2\n"), 0o644)
	_ = os.WriteFile(filepath.Join(rf, "etc", "hostname"), []byte("box\n"), 0o644)
	_ = os.WriteFile(filepath.Join(tmp, "render.mp4"), []byte("fakevideo"), 0o644)
	secret := filepath.Join(t.TempDir(), "host-secret.txt")
	_ = os.WriteFile(secret, []byte("host only"), 0o644)
	_ = os.Symlink(secret, filepath.Join(tmp, "leak.txt"))
	_ = os.Symlink("/etc/hostname", filepath.Join(rf, "root", "link.txt")) // inside the instance: its own /etc
	env := hostEnv(t, t.TempDir(), nil)
	env.Workspace = func() (string, string) { return rf, "/root" }

	line, err := replyAttach(env, "out/data.csv")
	m := replyLine.FindStringSubmatch(line)
	if err != nil || m == nil || m[1] != "data.csv · 8 B" {
		t.Fatalf("rootfs file: %q %v", line, err)
	}
	if f, _ := replyFileOf(m[2]); f.Path != filepath.Join(rf, "root", "out", "data.csv") {
		t.Fatalf("served from %q", f.Path)
	}
	line, err = replyAttach(env, "~/link.txt")
	if m = replyLine.FindStringSubmatch(line); err != nil || m == nil {
		t.Fatalf("link inside: %q %v", line, err)
	}
	if f, _ := replyFileOf(m[2]); f.Path != filepath.Join(rf, "etc", "hostname") {
		t.Fatalf("an instance link followed on the host: %q", f.Path)
	}
	// /tmp is fetched from the instance's tmp folder into a copy.
	line, err = replyAttach(env, "/tmp/render.mp4")
	if m = replyLine.FindStringSubmatch(line); err != nil || m == nil || m[1] != "render.mp4 · 9 B" {
		t.Fatalf("instance /tmp: %q %v", line, err)
	}
	f, _ := replyFileOf(m[2])
	if b, _ := os.ReadFile(f.Path); string(b) != "fakevideo" || strings.HasPrefix(f.Path, tmp) {
		t.Fatalf("copy %q %q", f.Path, b)
	}
	if _, err := replyAttach(env, "/tmp/leak.txt"); err == nil || !strings.Contains(err.Error(), "leads out of the instance") {
		t.Fatalf("a /tmp link to the host was followed: %v", err)
	}
	if _, err := replyAttach(env, "/tmp/../../../../"+strings.TrimPrefix(secret, "/")); err == nil {
		t.Fatal("dot-dots reached the host")
	}
	if _, err := replyAttach(env, "/root/missing.pdf"); err == nil || !strings.Contains(err.Error(), "no such file") {
		t.Fatalf("missing: %v", err)
	}
}

// attach_file is sent, strict, gives no instructions, routes through pureRun and says what it did.
func TestAttachFileTool(t *testing.T) {
	var found bool
	for _, tl := range pureSet() {
		if tl.Function.Name == pureAttachName {
			found = true
			checkToolSchema(t, tl)
			b, _ := json.Marshal(tl)
			d := strings.ToLower(string(b))
			for _, x := range []string{"never", "must", "always", "should", "use this", "when to", "don't", "prefer"} {
				if strings.Contains(d, x) {
					t.Errorf("attach_file gives an instruction (%q)", x)
				}
			}
		}
	}
	if !found {
		t.Fatal("attach_file isn't sent")
	}
	pureAttachOn = false
	for _, tl := range pureSet() {
		if tl.Function.Name == pureAttachName {
			t.Error("off still sends it")
		}
	}
	pureAttachOn = true
	line := pureToolsLine(pureTerm{Shell: "bash", OS: "Linux"}, pureShellName, pureAttachName)
	if !strings.Contains(line, "attach_file, which puts files from the computer this chat works on") {
		t.Fatalf("tools line: %s", line)
	}

	a, s := pureWebApp(t, "ask")
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "a.csv"), []byte("x\n"), 0o644)
	s.env = hostEnv(t, dir, func(string, string) bool { return false })
	out := a.pureRun(context.Background(), s, webCall("1", pureAttachName, map[string]any{"paths": []any{filepath.Join(dir, "a.csv"), filepath.Join(dir, "nope.pdf")}}))
	lines := strings.Split(out, "\n")
	if !strings.HasPrefix(out, "Attached 1 file. Put these lines on their own in the reply") || len(lines) != 3 || !replyLine.MatchString(lines[1]) ||
		lines[2] != "Not attached: "+filepath.Join(dir, "nope.pdf")+": there is no such file." {
		t.Fatalf("out %q", out)
	}
	if out := a.pureRun(context.Background(), s, webCall("2", pureAttachName, map[string]any{})); !strings.HasPrefix(out, "Not run: the call had no path.") || !pureNotRun(out) {
		t.Fatalf("no path: %q", out)
	}
	if out := a.pureRun(context.Background(), s, webCall("3", pureAttachName, map[string]any{"path": "nope.pdf"})); !pureNotRun(out) {
		t.Fatalf("nothing attached reads as not run: %q", out)
	}
}

// md.js draws the line as a file card; the CSS gives it the chip look.
func TestReplyFileCardFrontend(t *testing.T) {
	js, _ := os.ReadFile("frontend/dist/md.js")
	app, _ := os.ReadFile("frontend/dist/app.js")
	css, _ := os.ReadFile("frontend/dist/chat.css")
	if !strings.Contains(string(js), `class="achip k-file rfile"`) || !strings.Contains(string(app), "OpenReplyFile") || cssEffective(string(css), ".md a.rfile", "cursor") != "pointer" {
		t.Fatal("the reply's file card isn't wired")
	}
}
