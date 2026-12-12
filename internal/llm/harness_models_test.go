package llm

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
)

// perchUnknownModel is what perch 2.4.148 prints for `perch run --model zzz x` (signed out, 12 Dec 2026).
const perchUnknownModel = `Unknown model: zzz. Try a tier (standard, standard 1m, pro, pro 1m), auto, or a named model (deepseek-flash-starter, ernie-5.5-flash-starter, glm-5.3-flash-starter, gemini-4-hydrogen, gemini-4-carbon, gemini-4-argon, claude-opus-5.5, gpt-6.2-sol, gpt-6.1-sol, gpt-6.1-terra, kimi-3.1-pro, hy4, ergo-1.0, deepseek-v4.1-flash-1017, gpt-6-luna, claude-sonnet-5.5, claude-haiku-5.5, kimi-3, grok-4.7, grok-4.6, glm-5.4, glm-5.3, glm-5.3-flash, qwen-3.8, minimax-m3, nemotron-ultra, nemotron-lightning, deepseek-v4, deepseek-v4-flash-0731-262k, qwen-3.7-plus, inkling, beam-1.0, kimi-2.7, glm-5.2, gpt-6-sol, gpt-5.6-sol, gpt-5.6-terra, gpt-5.6-luna).

Perch CLI

Usage:
  perch run "<task>" [--json] [--model standard|standard 1m|pro|pro 1m] [--effort off|low|medium|high|xhigh|max|ultra]
`

// fakePerch answers the way perch run does: an unknown --model lists every model on stderr and exits 1; a
// --json run prints one JSON object with assistantText.
func fakePerch(args []string) {
	var model []string
	for i := 0; i < len(args); i++ {
		if args[i] == "--model" && i+1 < len(args) {
			model = append(model, args[i+1])
			if i+2 < len(args) && args[i+2] == "1m" {
				model = append(model, "1m")
			}
		}
	}
	m := strings.Join(model, " ")
	if m == "argus-list-models" {
		fmt.Fprint(os.Stderr, perchUnknownModel)
		os.Exit(1)
	}
	in, _ := io.ReadAll(os.Stdin)
	has := func(a string) bool {
		for _, x := range args {
			if x == a {
				return true
			}
		}
		return false
	}
	if !has("run") || !has("--json") || !has("--no-local-tools") || !has("-") || len(in) == 0 {
		fmt.Printf(`{"ok":false,"status":"failed","assistantText":"","error":"WRONG FLAGS: %s"}`, strings.Join(args, " "))
		return
	}
	if m == "glm-5.2" {
		fmt.Fprintln(os.Stderr, "[model-walk] host failed")
		fmt.Println(`{"ok":false,"status":"failed","assistantText":"","error":"The model is busy right now."}`)
		os.Exit(1)
	}
	b, _ := json.MarshalIndent(map[string]any{"ok": true, "status": "completed", "assistantText": "model=" + firstNonEmpty(m, "(perch's own)"), "events": []any{}}, "", "  ")
	fmt.Fprintln(os.Stderr, "[model-walk] picked")
	fmt.Println(string(b))
}

// fakeACPLate answers session/new with no models and sends them in a config_option_update right after.
func fakeACPLate() {
	r := bufio.NewScanner(os.Stdin)
	w := json.NewEncoder(os.Stdout)
	model := "none"
	for r.Scan() {
		var m rpcMsg
		if json.Unmarshal(r.Bytes(), &m) != nil {
			continue
		}
		reply := func(res any) { _ = w.Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": res}) }
		switch m.Method {
		case "initialize":
			reply(map[string]any{"protocolVersion": 1})
		case "session/new":
			reply(map[string]any{"sessionId": "s1", "modes": map[string]any{"currentModeId": "default"}})
			_ = w.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": "s1",
				"update": map[string]any{"sessionUpdate": "config_option_update", "configOptions": []any{
					map[string]any{"id": "model", "category": "model", "type": "select", "currentValue": "late-a",
						"options": []any{map[string]any{"value": "late-a"}, map[string]any{"value": "late-b"}}}}}}})
		case "session/set_config_option":
			var p struct {
				Value string `json:"value"`
			}
			_ = json.Unmarshal(m.Params, &p)
			model = "cfg:" + p.Value
			reply(map[string]any{})
		case "session/prompt":
			_ = w.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": "s1",
				"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "model=" + model}}}})
			reply(map[string]any{"stopReason": "end_turn"})
		}
	}
}

// fakeHelpChoices is an ACP agent that offers no models over ACP but names them in --help (commander style).
func fakeHelpChoices(args []string) {
	if len(args) > 0 && args[0] == "--help" {
		fmt.Print("Usage: fake [options]\n\nOptions:\n  --acp                 Start as an ACP server\n  --model <model>       Set the AI model to use (choices: \"claude-sonnet-4.5\",\n                        \"gpt-5\", \"gemini-3-pro\")\n  -h, --help            display help\n")
		return
	}
	fakeACPLate2()
}

// fakeACPLate2 is an ACP agent with no models at all.
func fakeACPLate2() {
	r := bufio.NewScanner(os.Stdin)
	w := json.NewEncoder(os.Stdout)
	for r.Scan() {
		var m rpcMsg
		if json.Unmarshal(r.Bytes(), &m) != nil {
			continue
		}
		switch m.Method {
		case "initialize":
			_ = w.Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{"protocolVersion": 1}})
		case "session/new":
			_ = w.Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{"sessionId": "s1"}})
		}
	}
}

func TestPerchModelsFromItsOwnList(t *testing.T) {
	ids := proseModelList(perchUnknownModel)
	if len(ids) != 42 || ids[0] != "standard" || ids[1] != "standard 1m" || ids[3] != "pro 1m" || ids[4] != "deepseek-flash-starter" || ids[41] != "gpt-5.6-luna" {
		t.Fatalf("want the 4 tiers then the 38 named models in Perch's order, got %d: %q", len(ids), ids)
	}
	for _, id := range ids {
		if id == "auto" || strings.Contains(id, "Try") {
			t.Fatalf("not a model: %q", id)
		}
	}
}

func TestHarnessPerch(t *testing.T) {
	h := helperHarness(t, "fakeperch", KindPerch, "perch", nil, nil)
	h.List = perchListArgs
	ms, err := HarnessModels(context.Background(), h.ID)
	if err != nil || len(ms) != 43 || ms[0].ID != "default" || ms[2].ID != "standard 1m" || ms[5].ID != "deepseek-flash-starter" {
		t.Fatalf("Perch's models: %v %d %+v", err, len(ms), ms)
	}
	p, _ := config.ProviderByID(h.ID)
	for model, want := range map[string]string{"claude-opus-5.5": "model=claude-opus-5.5", "standard 1m": "model=standard 1m", "pro": "model=pro", "default": "model=(perch's own)"} {
		r, err := Chat(context.Background(), p, "", model, []Message{{Role: "user", Content: "hi"}}, nil, nil)
		if err != nil || r.Text != want {
			t.Fatalf("%s: %v %+v", model, err, r)
		}
	}
	if _, err := Chat(context.Background(), p, "", "glm-5.2", []Message{{Role: "user", Content: "hi"}}, nil, nil); err == nil || !strings.Contains(err.Error(), "busy") {
		t.Fatalf("Perch's own error should come through: %v", err)
	}
}

func TestHarnessACPLateConfigOption(t *testing.T) {
	h := helperHarness(t, "fakelate", KindACP, "acplate", nil, nil)
	ms, err := HarnessModels(context.Background(), h.ID)
	if err != nil || len(ms) != 2 || ms[0].ID != "late-a" || ms[1].ID != "late-b" {
		t.Fatalf("models sent in a config_option_update after session/new: %v %+v", err, ms)
	}
	p, _ := config.ProviderByID(h.ID)
	r, err := Chat(context.Background(), p, "", "late-b", []Message{{Role: "user", Content: "hi"}}, nil, nil)
	if err != nil || r.Text != "model=cfg:late-b" {
		t.Fatalf("the late option picks the model: %v %+v", err, r)
	}
}

func TestHarnessModelsFromHelp(t *testing.T) {
	h := helperHarness(t, "fakehelp", KindACP, "helpchoices", nil, nil)
	ms, err := HarnessModels(context.Background(), h.ID)
	if err != nil || len(ms) != 3 || ms[0].ID != "claude-sonnet-4.5" || ms[2].ID != "gemini-3-pro" {
		t.Fatalf("models from --help: %v %+v", err, ms)
	}
}

func TestHelpModelChoicesFormats(t *testing.T) {
	cases := map[string][]string{
		"  --model <model>  Model (choices: \"a-1\", \"b-2\")":                         {"a-1", "b-2"},
		"  -m, --model <MODEL>  Model to use [default: x] [possible values: x-1, y-2]": {"x-1", "y-2"},
		"  --model {small,large}  which model":                                         {"small", "large"},
		"  [--model fast|smart|max]":                                                   {"fast", "smart", "max"},
		"  --model <id>  Model id\n  --verbose":                                        nil,
		"  --mode {ask,plan}  not the model":                                           nil,
	}
	for help, want := range cases {
		got := helpModelChoices(help)
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("%q: got %q want %q", help, got, want)
		}
	}
}

func TestPerchReply(t *testing.T) {
	text, msg, ok := perchReply([]byte("{\n  \"ok\": true,\n  \"status\": \"completed\",\n  \"assistantText\": \"Hi.\"\n}"))
	if !ok || text != "Hi." || msg != "" {
		t.Fatal(text, msg, ok)
	}
	_, msg, ok = perchReply([]byte(`{"ok":false,"status":"failed","assistantText":"","error":"Sign in first."}`))
	if !ok || msg != "Sign in first." {
		t.Fatal(msg, ok)
	}
	if _, _, ok = perchReply([]byte("plain text")); ok {
		t.Fatal("plain text isn't a perch JSON reply")
	}
}

func TestAdoptKnownPerch(t *testing.T) {
	h := Harness{ID: "user-perchm", Name: "PerchM", Kind: KindACP, Path: "/usr/local/bin/perch", Args: []string{"acp"}}
	adoptKnown(&h)
	if h.Kind != KindPerch || len(h.Args) != 0 || len(h.List) == 0 {
		t.Fatalf("perch added as an ACP command should get Perch's own driver: %+v", h)
	}
	o := Harness{ID: "user-oc", Kind: KindACP, Path: "/x/opencode", Args: []string{"acp"}}
	adoptKnown(&o)
	if o.Kind != KindACP || strings.Join(o.List, " ") != "models" {
		t.Fatalf("a known ACP agent keeps ACP and gains its list command: %+v", o)
	}
	c := Harness{ID: "user-c", Kind: KindCmd, Path: "/x/perch", Args: []string{"run", "{model}"}}
	adoptKnown(&c)
	if c.Kind != KindCmd {
		t.Fatalf("the user's own command line stays: %+v", c)
	}
}
