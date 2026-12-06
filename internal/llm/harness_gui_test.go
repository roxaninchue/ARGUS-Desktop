package llm

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// A copy of this test binary stamped with the AppImage magic stands in for a downloaded AppImage. Run with
// --appimage-extract it unpacks a small tree the way the real runtime does; it never opens anything.
func init() {
	spec := os.Getenv("ARGUS_FAKE_APPIMAGE")
	if spec == "" || len(os.Args) < 2 || os.Args[1] != "--appimage-extract" {
		return
	}
	root := "squashfs-root"
	_ = os.MkdirAll(filepath.Join(root, "resources", "bin"), 0o755)
	term := "false"
	if strings.Contains(spec, "terminal") {
		term = "true"
	}
	_ = os.WriteFile(filepath.Join(root, "fakeapp.desktop"), []byte("[Desktop Entry]\nName=Fake App\nExec=fakeapp\nTerminal="+term+"\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "fakeapp"), []byte("not a chat program"), 0o755)
	_ = os.WriteFile(filepath.Join(root, "chrome-sandbox"), []byte("#!/bin/sh\nexit 1\n"), 0o755)
	if strings.Contains(spec, "cli") {
		script := "#!/bin/sh\nARGUS_HARNESS_HELPER=acp exec " + os.Getenv("ARGUS_FAKE_HELPER") + " -test.run='^TestHarnessHelper$' -- \"$@\"\n"
		_ = os.WriteFile(filepath.Join(root, "resources", "bin", "deepai-cli"), []byte(script), 0o755)
	}
	os.Exit(0)
}

func fakeAppImage(t *testing.T, spec string) (home, path string) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("the fake AppImage is a Linux ELF")
	}
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("ARGUS_HOME", filepath.Join(home, ".argus"))
	t.Setenv("ARGUS_FAKE_APPIMAGE", spec)
	t.Setenv("ARGUS_FAKE_HELPER", os.Args[0])
	t.Setenv("PATH", "/usr/bin:/bin")
	b, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	copy(b[8:11], "AI\x02")
	path = filepath.Join(home, "Applications", "DeepAI-Code.AppImage")
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, b, 0o755); err != nil {
		t.Fatal(err)
	}
	return home, path
}

// A windowed AppImage that ships a command-line agent is added through that tool, without starting the app.
func TestDesktopAppUsesItsBundledTool(t *testing.T) {
	_, path := fakeAppImage(t, "cli")
	app := readDesktopApp(context.Background(), path)
	if !app.GUI || app.Kind != "AppImage" || app.Unsure {
		t.Fatalf("should read as a windowed AppImage: %+v", app)
	}
	c, err := CheckProgram(context.Background(), "DeepAI Code", strings.TrimPrefix(path, "/"), "auto", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Harness.Kind != KindACP || filepath.Base(c.Harness.Path) != "deepai-cli" || strings.Join(c.Harness.Args, " ") != "acp" {
		t.Fatalf("should use the bundled tool over ACP: %+v", c.Harness)
	}
	if !strings.Contains(c.Note, "desktop app") || !strings.Contains(c.Note, "deepai-cli") {
		t.Fatalf("the note should say why: %q", c.Note)
	}
}

// With no tool and no server, the error names what would work instead of a probe opening the window.
func TestDesktopAppWithNoWayInSaysWhatWorks(t *testing.T) {
	_, path := fakeAppImage(t, "plain")
	_, err := CheckProgram(context.Background(), "", path, "auto", nil, nil)
	var pe *ProgramError
	if !errors.As(err, &pe) {
		t.Fatalf("want a ProgramError, got %v", err)
	}
	if strings.Contains(pe.Msg, "may be this app") {
		t.Skip("another local model server is running on this machine")
	}
	if !strings.Contains(pe.Msg, "window") || !strings.Contains(pe.Hint, "local API") || !strings.Contains(pe.Hint, "Providers") {
		t.Fatalf("%+v", pe)
	}
}

// An app whose own process serves a local model API gets that address to add under Custom.
func TestDesktopAppPointsToItsLocalAPI(t *testing.T) {
	_, path := fakeAppImage(t, "plain")
	cmd := exec.Command(os.Args[0], "-test.run=^TestHarnessHelper$")
	cmd.Env = append(os.Environ(), "ARGUS_HARNESS_HELPER=apiserver", "APPIMAGE="+path)
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	line, _ := bufio.NewReader(out).ReadString('\n')
	port := strings.TrimSpace(line)
	if port == "" {
		t.Fatal("helper server didn't start")
	}
	_, err := CheckProgram(context.Background(), "DeepAI", path, "auto", nil, nil)
	var pe *ProgramError
	if !errors.As(err, &pe) {
		t.Fatalf("want a ProgramError, got %v", err)
	}
	want := "http://127.0.0.1:" + port + "/v1"
	if !strings.Contains(pe.Msg, want) || !strings.Contains(pe.Hint, "Custom") {
		t.Fatalf("should point at %s: %+v", want, pe)
	}
}

// An AppImage that says it runs in a terminal is probed like any program; an explicit ACP choice skips the read.
func TestTerminalAppImageIsAProgram(t *testing.T) {
	_, path := fakeAppImage(t, "terminal")
	if readDesktopApp(context.Background(), path).GUI {
		t.Fatal("Terminal=true should read as a command-line program")
	}
	if linksToolkit([]string{"libc.so.6", "libm.so.6"}) || !linksToolkit([]string{"libc.so.6", "libgtk-3.so.0"}) {
		t.Fatal("toolkit check")
	}
	if w := nameWords("DeepAI-Code-1.4.2-x86_64.AppImage"); len(w) == 0 || w[0] != "deepaicode" {
		t.Fatalf("name words: %v", w)
	}
}

// apiServer is the helper's "apiserver" mode: an app's local model API on a free loopback port.
func apiServer() {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		os.Exit(1)
	}
	fmt.Println(l.Addr().(*net.TCPAddr).Port)
	_ = os.Stdout.Sync()
	srv := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"deepai-1"}]}`)
	})}
	_ = srv.Serve(l)
}
