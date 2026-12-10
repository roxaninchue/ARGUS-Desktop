package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// selfSourceApp is pureStage5App working in a folder that is Argus Desktop's own source, with ~/.argus in a temp dir
// and the CLI and terminal faked.
func selfSourceApp(t *testing.T) (*App, *session, *[][]string) {
	t.Helper()
	a, s, _ := pureStage5App(t, "autopilot")
	t.Setenv("ARGUS_HOME", filepath.Join(t.TempDir(), ".argus"))
	if err := os.WriteFile(filepath.Join(a.prefs.Folder, "go.mod"), []byte("module "+selfModule+"\n\ngo 1.26\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var opened [][]string
	oldCLI, oldTerm, oldDel := cliHook, termHook, handoffDeliverHook
	cliHook = func() (string, error) { return "/usr/local/bin/argus", nil }
	termHook = func(dir string, argv []string) error {
		opened = append(opened, append([]string{dir}, argv...))
		return nil
	}
	t.Cleanup(func() { cliHook, termHook, handoffDeliverHook = oldCLI, oldTerm, oldDel })
	return a, s, &opened
}

func TestHandoffToolOnlyInOwnSource(t *testing.T) {
	a, s, _ := pureStage5App(t, "autopilot")
	sent := []llm.Tool{pureShellTool()}
	if toolSent(a.withHandoffTool(s, sent), pureToCLIName) {
		t.Error("hand_to_cli sent in a folder that isn't Argus Desktop's source")
	}
	a, s, _ = selfSourceApp(t)
	if !toolSent(a.withHandoffTool(s, sent), pureToCLIName) {
		t.Error("hand_to_cli not sent in Argus Desktop's source")
	}
	if toolSent(a.withHandoffTool(s, []llm.Tool{pureToCLITool()}[:0]), pureToCLIName) {
		t.Error("hand_to_cli sent without a shell")
	}
	d := pureToCLITool().Function.Description
	for _, w := range []string{"should", " try", "must", "never", "don't"} {
		if strings.Contains(strings.ToLower(d), w) {
			t.Errorf("the description says %q: %s", w, d)
		}
	}
}

func TestHandoffWritesFileOpensCLIAndDeliversOnce(t *testing.T) {
	a, s, opened := selfSourceApp(t)
	handoffPoll = 10 * 1e6
	a.mu.Lock()
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "the chat list crashes on a long title, fix it and restart yourself"})
	a.mu.Unlock()
	res := a.pureRun(withDeclines(t.Context()), s, fileCall("h", pureToCLIName, `{"task":"Fix the chat list crash on long titles, rebuild, restart Argus Desktop"}`))
	if !strings.HasPrefix(res, "Handed off:") {
		t.Fatalf("result: %s", res)
	}
	if len(*opened) != 1 || (*opened)[0][1] != "/usr/local/bin/argus" || (*opened)[0][2] != "handoff" {
		t.Fatalf("terminal: %v", *opened)
	}
	file := (*opened)[0][3]
	var h cliHandoff
	b, err := os.ReadFile(file)
	if err != nil || json.Unmarshal(b, &h) != nil {
		t.Fatalf("handoff file: %v %s", err, b)
	}
	if h.Conv != s.id || h.Folder != a.prefs.Folder || !h.Restart || h.Desktop.Pid != os.Getpid() || !strings.Contains(h.Context, "long title") {
		t.Errorf("handoff: %+v", h)
	}
	got := make(chan string, 4)
	handoffDeliverHook = func(conv, text string) { got <- conv + "|" + text }
	r, _ := json.Marshal(cliHandoffResult{ID: h.ID, OK: true, Summary: "Truncated titles in chats.js; go test passes.", Relaunched: true})
	if err := os.WriteFile(h.Result, r, 0o600); err != nil {
		t.Fatal(err)
	}
	a.deliverHandoffs() // racing the watcher: one of them delivers it
	a.deliverHandoffs()
	first := <-got
	if !strings.HasPrefix(first, s.id+"|") || !strings.Contains(first, "Truncated titles") || !strings.Contains(first, "started Argus Desktop again") {
		t.Errorf("delivered: %s", first)
	}
	select {
	case second := <-got:
		t.Errorf("delivered twice: %s", second)
	default:
	}
}

func TestHandoffWithoutCLI(t *testing.T) {
	a, s, opened := selfSourceApp(t)
	cliHook = func() (string, error) { return "", os.ErrNotExist }
	res := a.pureRun(withDeclines(t.Context()), s, fileCall("h", pureToCLIName, `{"task":"x"}`))
	if !strings.Contains(res, "isn't installed") || len(*opened) != 0 {
		t.Errorf("%s %v", res, *opened)
	}
}

func TestTerminalCommands(t *testing.T) {
	argv := []string{"/usr/local/bin/argus", "handoff", "/home/f/.argus/handoff/x y.json"}
	mac := terminalCommands("darwin", "/src/argus desktop", argv, "")
	if len(mac) != 1 || mac[0][0] != "osascript" || !strings.Contains(mac[0][2], `cd '/src/argus desktop' && /usr/local/bin/argus handoff '/home/f/.argus/handoff/x y.json'`) {
		t.Errorf("darwin: %q", mac)
	}
	win := terminalCommands("windows", `C:\src`, argv, "")
	if strings.Join(win[0][:6], " ") != `cmd /c start Argus CLI /D C:\src` && !strings.HasPrefix(strings.Join(win[0], " "), "cmd /c start") {
		t.Errorf("windows: %q", win)
	}
	lin := terminalCommands("linux", "/src", argv, "foot")
	if strings.Join(lin[0], " ") != "foot -e "+strings.Join(argv, " ") || lin[1][0] != "x-terminal-emulator" {
		t.Errorf("linux: %q", lin[:2])
	}
}

func TestRelaunchArgv(t *testing.T) {
	if got := relaunchArgv("darwin", "/Applications/Argus.app/Contents/MacOS/argus-desktop"); strings.Join(got, " ") != "open -n /Applications/Argus.app" {
		t.Errorf("darwin: %v", got)
	}
	if got := relaunchArgv("linux", "/opt/argus/argus-desktop"); strings.Join(got, " ") != "/opt/argus/argus-desktop" {
		t.Errorf("linux: %v", got)
	}
}
