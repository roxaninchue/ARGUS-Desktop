package llm

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
)

// The fake agent CLIs below run inside this test binary (the os/exec helper-process pattern),
// so the tests need no real CLI and work on every OS.

func helperHarness(t *testing.T, id, kind, mode string, args []string, models []string) *Harness {
	t.Helper()
	h := Harness{ID: id, Name: "Fake " + mode, Kind: kind, Path: os.Args[0], Args: args, Models: models,
		Env: map[string]string{"ARGUS_HARNESS_HELPER": mode}}
	h.pre = []string{"-test.run=^TestHarnessHelper$", "--"}
	AddHarness(h)
	got, _ := HarnessByID(config.HarnessPrefix + id)
	got.pre = h.pre
	t.Cleanup(func() {
		harnessMu.Lock()
		delete(harnesses, got.ID)
		delete(modelMemo, got.ID)
		harnessMu.Unlock()
	})
	return got
}

func helperArgs() []string {
	for i, a := range os.Args {
		if a == "--" {
			return os.Args[i+1:]
		}
	}
	return nil
}

// TestHarnessHelper is the fake CLI. It does nothing in a normal test run.
func TestHarnessHelper(t *testing.T) {
	mode := os.Getenv("ARGUS_HARNESS_HELPER")
	if mode == "" {
		return
	}
	args := helperArgs()
	switch mode {
	case "claude":
		in, _ := io.ReadAll(os.Stdin)
		has := func(a string) bool {
			for _, x := range args {
				if x == a {
					return true
				}
			}
			return false
		}
		toolsOff := false
		for i, a := range args {
			if a == "--tools" && i+1 < len(args) && args[i+1] == "" {
				toolsOff = true
			}
		}
		var sys []byte
		for i, a := range args {
			if a == "--system-prompt-file" && i+1 < len(args) {
				sys, _ = os.ReadFile(args[i+1])
			}
		}
		reply := "Hello from the fake."
		switch {
		case !has("-p") || !toolsOff || !has("--no-session-persistence"):
			reply = "WRONG FLAGS: " + strings.Join(args, " ")
		case strings.Contains(string(sys), "## run_shell") && !strings.Contains(string(in), "[Result of run_shell]"):
			reply = "Checking.\n<tool_call>{\"name\": \"run_shell\", \"arguments\": {\"cmd\": \"ls\"}}</tool_call>"
		case strings.Contains(string(in), "[Result of run_shell]"):
			reply = "The folder has a.txt."
		}
		b, _ := json.Marshal(map[string]any{"type": "result", "result": reply, "is_error": false, "usage": map[string]int{"input_tokens": 10, "output_tokens": 5}})
		fmt.Println("warning: something on stdout first")
		fmt.Println(string(b))
	case "cmd":
		in, _ := io.ReadAll(os.Stdin)
		fmt.Printf("args=%s; saw-user=%v", strings.Join(args, ","), strings.Contains(string(in), "### User\nhi"))
	case "apiserver":
		apiServer()
	case "acp", "acpcfg", "acpauth":
		fakeACP(mode)
	case "list":
		fmt.Print("Available models:\n  fake/alpha   (fast)\n  fake/beta\n\n")
	case "perch":
		fakePerch(args)
	case "acplate":
		fakeACPLate()
	case "helpchoices":
		fakeHelpChoices(args)
	}
	os.Exit(0)
}

// fakeACP is a small ACP agent. On a prompt it asks permission to write a file and tries to
// read one; it reports what the client answered in its reply.
func fakeACP(mode string) {
	r := bufio.NewScanner(os.Stdin)
	r.Buffer(make([]byte, 1<<20), 16<<20)
	w := json.NewEncoder(os.Stdout)
	nextID := 100
	model := "fake-default"
	ask := func(method string, params any) rpcMsg {
		nextID++
		_ = w.Encode(map[string]any{"jsonrpc": "2.0", "id": nextID, "method": method, "params": params})
		for r.Scan() {
			var m rpcMsg
			if json.Unmarshal(r.Bytes(), &m) == nil && m.Method == "" && strings.Trim(string(m.ID), `"`) == fmt.Sprint(nextID) {
				return m
			}
		}
		return rpcMsg{}
	}
	fmt.Println("fake agent starting (a log line, not JSON)")
	for r.Scan() {
		var m rpcMsg
		if json.Unmarshal(r.Bytes(), &m) != nil {
			continue
		}
		reply := func(res any) { _ = w.Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": res}) }
		switch m.Method {
		case "initialize":
			reply(map[string]any{"protocolVersion": 1, "agentCapabilities": map[string]any{},
				"authMethods": []any{map[string]any{"id": "google", "name": "Sign in with Google"}}})
		case "session/new":
			if mode == "acpauth" {
				_ = w.Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32000, "message": "Authentication required"}})
				continue
			}
			if mode == "acpcfg" {
				reply(map[string]any{"sessionId": "s1", "configOptions": []any{
					map[string]any{"id": "mode", "category": "mode", "type": "select", "currentValue": "default", "options": []any{map[string]any{"value": "default"}}},
					map[string]any{"id": "model", "category": "model", "type": "select", "currentValue": "gem-flash", "options": []any{
						map[string]any{"group": "Gemini", "name": "Gemini", "options": []any{map[string]any{"value": "gem-flash"}, map[string]any{"value": "gem-pro"}}},
						map[string]any{"value": "claude-x", "name": "Claude X"}}}}})
				continue
			}
			reply(map[string]any{"sessionId": "s1", "models": map[string]any{"currentModelId": model,
				"availableModels": []any{map[string]any{"modelId": "fake-default"}, map[string]any{"modelId": "fake-big"}}}})
		case "session/set_config_option":
			var p struct {
				ConfigID string `json:"configId"`
				Value    string `json:"value"`
			}
			_ = json.Unmarshal(m.Params, &p)
			if p.ConfigID == "model" {
				model = "cfg:" + p.Value
			}
			reply(map[string]any{"configOptions": []any{}})
		case "session/set_model":
			var p struct {
				ModelID string `json:"modelId"`
			}
			_ = json.Unmarshal(m.Params, &p)
			model = p.ModelID
			reply(map[string]any{})
		case "session/prompt":
			perm := ask("session/request_permission", map[string]any{"sessionId": "s1", "toolCall": map[string]any{"toolCallId": "t1"},
				"options": []any{map[string]any{"optionId": "ok", "kind": "allow_once", "name": "Allow"}, map[string]any{"optionId": "no", "kind": "reject_once", "name": "Reject"}}})
			read := ask("fs/read_text_file", map[string]any{"sessionId": "s1", "path": "/etc/hostname"})
			var po struct {
				Outcome struct {
					Outcome  string `json:"outcome"`
					OptionID string `json:"optionId"`
				} `json:"outcome"`
			}
			_ = json.Unmarshal(perm.Result, &po)
			var p struct {
				Prompt []struct {
					Text string `json:"text"`
				} `json:"prompt"`
			}
			_ = json.Unmarshal(m.Params, &p)
			text := fmt.Sprintf("model=%s permission=%s read-refused=%v ", model, po.Outcome.OptionID, read.Error != nil)
			if len(p.Prompt) > 0 && strings.Contains(p.Prompt[0].Text, "## file_read") {
				text += `<tool_call>{"name":"file_read","arguments":{"path":"a.txt"}}</tool_call>`
			}
			for _, part := range []string{text[:10], text[10:]} {
				_ = w.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": "s1",
					"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": part}}}})
			}
			reply(map[string]any{"stopReason": "end_turn"})
		}
	}
}

func tool(name string) Tool {
	var t Tool
	t.Type = "function"
	t.Function.Name = name
	t.Function.Description = "Does " + name
	t.Function.Parameters = map[string]any{"type": "object", "properties": map[string]any{}}
	return t
}

func TestHarnessClaudeToolCall(t *testing.T) {
	h := helperHarness(t, "fakeclaude", KindClaude, "claude", nil, []string{"sonnet"})
	p, ok := config.ProviderByID(h.ID)
	if !ok || !config.Keyless(h.ID) {
		t.Fatalf("not registered as a keyless provider: %v", ok)
	}
	msgs := []Message{{Role: "system", Content: "You are Argus."}, {Role: "user", Content: "what's here?"}}
	r, err := Chat(context.Background(), p, "", "sonnet", msgs, []Tool{tool("run_shell")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.ToolCalls) != 1 || r.ToolCalls[0].Function.Name != "run_shell" || !strings.Contains(r.ToolCalls[0].Function.Arguments, "ls") {
		t.Fatalf("want one run_shell call, got %+v (text %q)", r.ToolCalls, r.Text)
	}
	if r.Text != "Checking." || r.Usage == nil || r.Usage.Completion != 5 {
		t.Fatalf("text/usage: %q %+v", r.Text, r.Usage)
	}
	// The result goes back as text, and the next reply is plain.
	msgs = append(msgs, Message{Role: "assistant", Content: r.Text, ToolCalls: r.ToolCalls},
		Message{Role: "tool", Name: "run_shell", ToolCallID: r.ToolCalls[0].ID, Content: "a.txt"})
	r, err = Chat(context.Background(), p, "", "sonnet", msgs, []Tool{tool("run_shell")}, nil)
	if err != nil || len(r.ToolCalls) != 0 || r.Text != "The folder has a.txt." {
		t.Fatalf("second step: %v %+v", err, r)
	}
}

func TestHarnessACP(t *testing.T) {
	h := helperHarness(t, "fakeacp", KindACP, "acp", nil, nil)
	ms, err := HarnessModels(context.Background(), h.ID)
	if err != nil || len(ms) != 2 || ms[1].ID != "fake-big" {
		t.Fatalf("models from the session: %v %+v", err, ms)
	}
	p, _ := config.ProviderByID(h.ID)
	var streamed string
	r, err := Chat(context.Background(), p, "", "fake-big", []Message{{Role: "user", Content: "hi"}}, []Tool{tool("file_read")}, func(s string) { streamed += s })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Text, "model=fake-big") || !strings.Contains(r.Text, "permission=no") || !strings.Contains(r.Text, "read-refused=true") {
		t.Fatalf("the agent should get the model, a refused permission and no file system: %q", r.Text)
	}
	if len(r.ToolCalls) != 1 || r.ToolCalls[0].Function.Name != "file_read" || streamed == "" {
		t.Fatalf("tool call / text: %+v %q", r.ToolCalls, streamed)
	}
}

func TestHarnessCmd(t *testing.T) {
	h := helperHarness(t, "fakecmd", KindCmd, "cmd", []string{"--model", "{model}", "--quiet"}, []string{"small"})
	p, _ := config.ProviderByID(h.ID)
	r, err := Chat(context.Background(), p, "", "small", []Message{{Role: "user", Content: "hi"}}, nil, nil)
	if err != nil || r.Text != "args=--model,small,--quiet; saw-user=true" {
		t.Fatalf("%v %+v", err, r)
	}
	r, err = Chat(context.Background(), p, "", "default", []Message{{Role: "user", Content: "hi"}}, nil, nil)
	if err != nil || r.Text != "args=--quiet; saw-user=true" {
		t.Fatalf("no model drops --model: %v %+v", err, r)
	}
}

func TestHarnessListModels(t *testing.T) {
	h := helperHarness(t, "fakelist", KindCmd, "list", nil, []string{"x"})
	h.List = []string{"models"}
	ms, _ := HarnessModels(context.Background(), h.ID)
	if len(ms) != 2 || ms[0].ID != "fake/alpha" || ms[1].ID != "fake/beta" {
		t.Fatalf("%+v", ms)
	}
}

func TestHarnessFailureSaysWhy(t *testing.T) {
	AddHarness(Harness{ID: "gone", Name: "Gone", Kind: KindCmd, Path: filepath.Join(t.TempDir(), "nope")})
	defer func() { harnessMu.Lock(); delete(harnesses, "cli-gone"); harnessMu.Unlock() }()
	p, _ := config.ProviderByID("cli-gone")
	if _, err := Chat(context.Background(), p, "", "", []Message{{Role: "user", Content: "hi"}}, nil, nil); err == nil || !strings.Contains(err.Error(), "Gone") {
		t.Fatalf("want an error naming the program, got %v", err)
	}
}

func TestRegistrySpecs(t *testing.T) {
	raw := `{"agents":[
	 {"id":"newbot","name":"New Bot","distribution":{"binary":{"linux-x86_64":{"cmd":"./bin/newbot","args":["acp","--uid="]},"windows-x86_64":{"cmd":"./bin\\newbot.exe","args":["acp"]}}}},
	 {"id":"npxonly","name":"Npx","distribution":{"npx":{"package":"x"}}}]}`
	ss := registrySpecs([]byte(raw))
	if len(ss) != 2 || ss[0].id != "newbot" || len(ss[0].bins) != 1 || ss[0].bins[0] != "newbot" || strings.Join(ss[0].args, " ") != "acp" {
		t.Fatalf("%+v", ss)
	}
	if ss[1].npm != "x" || len(ss[1].bins) != 0 {
		t.Fatalf("an npx agent is looked up by its package: %+v", ss[1])
	}
}

func TestDiscoverUserAndUnknownHarness(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ARGUS_HOME", home)
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	for _, n := range []string{"newbot", "mytool", "claude"} {
		p := filepath.Join(bin, n)
		if os.PathSeparator == '\\' {
			p += ".exe"
		}
		_ = os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755)
	}
	_ = os.MkdirAll(filepath.Join(home, "desktop"), 0o755)
	_ = os.WriteFile(registryCachePath(), []byte(`{"agents":[{"id":"newbot","name":"New Bot","distribution":{"binary":{"x":{"cmd":"./newbot","args":["acp"]}}}}]}`), 0o644)
	_ = os.WriteFile(HarnessFile(), []byte(`[{"id":"mine","name":"My tool","path":"mytool","args":["{model}"]}]`), 0o644)
	defer func() {
		harnessMu.Lock()
		for _, id := range []string{"cli-newbot", "cli-mine", "cli-claude"} {
			delete(harnesses, id)
		}
		harnessMu.Unlock()
	}()
	got := map[string]Harness{}
	for _, h := range DiscoverHarnesses() {
		got[h.ID] = h
	}
	if got["cli-claude"].Kind != KindClaude || got["cli-newbot"].Kind != KindACP || got["cli-mine"].Kind != KindCmd {
		t.Fatalf("found: %+v", got)
	}
	if strings.Join(got["cli-newbot"].Args, " ") != "acp" {
		t.Fatalf("registry args: %v", got["cli-newbot"].Args)
	}
	if _, ok := config.ProviderByID("cli-newbot"); !ok {
		t.Fatal("not a provider")
	}
}

func TestHarnessPromptCarriesToolsAndResults(t *testing.T) {
	msgs := []Message{{Role: "system", Content: "SYS"}, {Role: "user", Content: "go"},
		{Role: "assistant", ToolCalls: []ToolCall{{ID: "c1", Function: struct {
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		}{"run_shell", `{"cmd":"ls"}`}}}},
		{Role: "tool", Name: "run_shell", ToolCallID: "c1", Content: "a.txt"}}
	sys, convo := harnessPrompt(msgs, []Tool{tool("run_shell")})
	for _, want := range []string{"SYS", "## run_shell", "<tool_call>", "switched off"} {
		if !strings.Contains(sys, want) {
			t.Errorf("system lacks %q", want)
		}
	}
	for _, want := range []string{"### User\ngo", "run_shell(", "[Result of run_shell]\na.txt", "### Assistant\n"} {
		if !strings.Contains(convo, want) {
			t.Errorf("transcript lacks %q:\n%s", want, convo)
		}
	}
}

func TestHarnessACPConfigOptionModels(t *testing.T) {
	h := helperHarness(t, "fakecfg", KindACP, "acpcfg", nil, nil)
	ms, err := HarnessModels(context.Background(), h.ID)
	if err != nil || len(ms) != 3 || ms[0].ID != "gem-flash" || ms[1].ID != "gem-pro" || ms[2].ID != "claude-x" {
		t.Fatalf("models from the model config option (grouped): %v %+v", err, ms)
	}
	p, _ := config.ProviderByID(h.ID)
	r, err := Chat(context.Background(), p, "", "gem-pro", []Message{{Role: "user", Content: "hi"}}, nil, nil)
	if err != nil || !strings.Contains(r.Text, "model=cfg:gem-pro") {
		t.Fatalf("the model is picked through session/set_config_option: %v %+v", err, r)
	}
}

func TestHarnessACPSignInSaysHow(t *testing.T) {
	h := helperHarness(t, "fakeauth", KindACP, "acpauth", nil, nil)
	_, err := HarnessModels(context.Background(), h.ID)
	if err == nil || !strings.Contains(err.Error(), "isn't signed in") || !strings.Contains(err.Error(), "Sign in with Google") {
		t.Fatalf("an agent that isn't signed in should say so and how, not list a made-up model: %v", err)
	}
}

func TestModelLinesTable(t *testing.T) {
	got := modelLines("provider   model              context\nanthropic  claude-sonnet-5    1M\ngoogle     gemini-4-pro       2M\n")
	if strings.Join(got, ",") != "anthropic/claude-sonnet-5,google/gemini-4-pro" {
		t.Fatalf("%v", got)
	}
}

// An agent nobody listed is found by what it is: an installed npm package built on an ACP
// library, whose program answers the ACP handshake.
func TestScanFindsUnknownACPAgent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake program is a shell script")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ARGUS_HOME", filepath.Join(home, ".argus"))
	bin := filepath.Join(home, ".npm-global", "bin")
	_ = os.MkdirAll(bin, 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin:/bin")
	script := "#!/bin/sh\nARGUS_HARNESS_HELPER=acp exec " + os.Args[0] + " -test.run='^TestHarnessHelper$' -- \"$@\"\n"
	_ = os.WriteFile(filepath.Join(bin, "deepcode"), []byte(script), 0o755)
	_ = os.WriteFile(filepath.Join(bin, "plaintool"), []byte("#!/bin/sh\nexit 1\n"), 0o755)
	pkg := filepath.Join(home, ".npm-global", "lib", "node_modules", "@acme", "deep-code")
	_ = os.MkdirAll(pkg, 0o755)
	_ = os.WriteFile(filepath.Join(pkg, "package.json"), []byte(`{"name":"@acme/deep-code","bin":{"deepcode":"dist/cli.js"},"dependencies":{"@agentclientprotocol/sdk":"^1"}}`), 0o644)
	other := filepath.Join(home, ".npm-global", "lib", "node_modules", "plaintool")
	_ = os.MkdirAll(other, 0o755)
	_ = os.WriteFile(filepath.Join(other, "package.json"), []byte(`{"name":"plaintool","bin":"x.js"}`), 0o644)
	defer func() { harnessMu.Lock(); delete(harnesses, "cli-scan-deepcode"); harnessMu.Unlock() }()
	found := ScanForAgents(context.Background())
	if len(found) != 1 || found[0].Name != "Deep Code" || strings.Join(found[0].Args, " ") != "acp" {
		t.Fatalf("found %+v", found)
	}
	ms, err := HarnessModels(context.Background(), "cli-scan-deepcode")
	if err != nil || len(ms) != 2 {
		t.Fatalf("its models: %v %+v", err, ms)
	}
	// The answer is cached: a second scan starts nothing new and finds it again.
	if again := ScanForAgents(context.Background()); len(again) != 0 {
		t.Fatalf("already registered, so not returned again: %+v", again)
	}
}

func TestRegistryNpxAgentFoundByPackage(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix paths")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ARGUS_HOME", filepath.Join(home, ".argus"))
	bin := filepath.Join(home, ".npm-global", "bin")
	_ = os.MkdirAll(bin, 0o755)
	t.Setenv("PATH", bin)
	_ = os.WriteFile(filepath.Join(bin, "bob"), []byte("#!/bin/sh\n"), 0o755)
	pkg := filepath.Join(home, ".npm-global", "lib", "node_modules", "@ibm", "bob")
	_ = os.MkdirAll(pkg, 0o755)
	_ = os.WriteFile(filepath.Join(pkg, "package.json"), []byte(`{"name":"@ibm/bob","bin":{"bob":"cli.js"}}`), 0o644)
	_ = os.MkdirAll(filepath.Join(home, ".argus", "desktop"), 0o755)
	_ = os.WriteFile(registryCachePath(), []byte(`{"agents":[{"id":"bob","name":"Bob","distribution":{"npx":{"package":"@ibm/bob@2.1.0","args":["acp"]}}}]}`), 0o644)
	defer func() { harnessMu.Lock(); delete(harnesses, "cli-bob"); harnessMu.Unlock() }()
	DiscoverHarnesses()
	h, ok := HarnessByID("cli-bob")
	if !ok || strings.Join(h.Args, " ") != "acp" {
		t.Fatalf("npx registry agent installed globally: %v %+v", ok, h)
	}
}

func TestHarnessDefaultModel(t *testing.T) {
	cases := []struct {
		in   []string
		want string
	}{
		{nil, ""},
		{[]string{"big-pickle"}, "big-pickle"},
		{[]string{"gemini-4-neon-high", "gemini-4-neon-xhigh", "gemini-4-neon-medium", "gemini-4-neon-low"}, "gemini-4-neon-medium"},
		{[]string{"opus", "sonnet"}, "opus"},
	}
	for _, c := range cases {
		if got := harnessDefaultModel(c.in); got != c.want {
			t.Errorf("harnessDefaultModel(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}
