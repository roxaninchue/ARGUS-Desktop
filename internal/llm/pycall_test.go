package llm

import (
	"strings"
	"testing"
)

// Live 0.22.0: "What dir are we in?" got no tools from the gateway, and the model wrote
// find_tools("run shell command pwd") as text; it showed in the reply and nothing ran.
func TestPythonStyleTextCalls(t *testing.T) {
	old := PrimaryArg()
	SetPrimaryArg(func(n string) string {
		return map[string]string{"find_tools": "query", "run_shell": "command"}[n]
	})
	t.Cleanup(func() { SetPrimaryArg(old) })
	known := []string{"run_shell", "find_tools", "file_list"}
	cases := []struct{ in, name, args, rest string }{
		{`find_tools("run shell command pwd")`, "find_tools", `{"query":"run shell command pwd"}`, ""},
		{"Let me check.\nrun_shell('pwd')", "run_shell", `{"command":"pwd"}`, "Let me check."},
		{`run_shell(command="ls -la", timeout=30)`, "run_shell", `{"command":"ls -la","timeout":30}`, ""},
		{"`file_list()`", "file_list", `{}`, ""},
		{`run_shell({"command": "pwd"})`, "run_shell", `{"command":"pwd"}`, ""},
	}
	for _, c := range cases {
		rest, calls := ExtractTextCalls(c.in, known)
		if len(calls) != 1 || calls[0].Function.Name != c.name || calls[0].Function.Arguments != c.args || rest != c.rest {
			t.Errorf("%q: rest=%q calls=%+v", c.in, rest, calls)
		}
		if !LooksLikeToolText(c.in, known) {
			t.Errorf("%q: not seen as tool text", c.in)
		}
	}
	// Prose that mentions a call stays prose; unknown names are not calls.
	for _, s := range []string{"Use print(x) to see it.", `open("file.txt")`, "I ran run_shell earlier (it worked)."} {
		if _, calls := ExtractTextCalls(s, known); len(calls) != 0 {
			t.Errorf("%q became a call", s)
		}
	}
}

func TestTextGuardHoldsPythonStyleCall(t *testing.T) {
	var shown strings.Builder
	g := &TextGuard{Known: []string{"find_tools"}, Out: func(s string) { shown.WriteString(s) }}
	g.Write("Checking.\nfind_tools(\"run shell command pwd\")\nmore")
	if strings.Contains(shown.String(), "find_tools") {
		t.Fatalf("shown: %q", shown.String())
	}
	if !strings.Contains(g.Held(), "find_tools(") {
		t.Fatalf("held: %q", g.Held())
	}
}
