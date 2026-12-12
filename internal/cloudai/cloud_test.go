package cloudai

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

func user(s string) []llm.Message {
	return []llm.Message{{Role: "system", Content: "sys"}, {Role: "user", Content: s}}
}

func tool(name string) []llm.Tool {
	var t llm.Tool
	t.Type = "function"
	t.Function.Name = name
	t.Function.Parameters = map[string]any{"type": "object"}
	return []llm.Tool{t}
}

// A 1x1 PNG on disk, attached as an image.
func pngFile(t *testing.T) string {
	b, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")
	p := filepath.Join(t.TempDir(), "dot.png")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestTaskClassification(t *testing.T) {
	img := pngFile(t)
	withImg := []llm.Message{{Role: "user", Content: "what is this", Attach: []llm.Attach{{Kind: "image", Path: img, Name: "dot.png"}}}}
	cases := []struct {
		name  string
		msgs  []llm.Message
		tools []llm.Tool
		quick bool
		want  string
	}{
		{"image wins over everything", withImg, tool("x"), true, "vision"},
		{"long beats tools", user(strings.Repeat("a", LongChars+10)), tool("x"), false, "long"},
		{"tools are agent", user("hi"), tool("x"), false, "agent"},
		{"code cue", user("Can you refactor this python script and explain why it is written that way? Thanks for the careful help here."), nil, false, "code"},
		{"code fence", user("```go\nfunc main(){}\n```"), nil, false, "code"},
		{"code beats quick call", user("fix this bug"), nil, true, "code"},
		{"short hello is quick", user("hey there"), nil, false, "quick"},
		{"background call is quick", user(strings.Repeat("Tell me about the history of the city in great detail please. ", 3)), nil, true, "quick"},
		{"long normal question is chat", user(strings.Repeat("Tell me about the history of the city in great detail please. ", 3)), nil, false, "chat"},
		{"short but deep is chat", user("prove that root two is irrational"), nil, false, "chat"},
	}
	for _, c := range cases {
		if got := Task(c.msgs, c.tools, c.quick); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
	// A Private image never leaves the computer, so it is not a vision request.
	priv := []llm.Message{{Role: "user", Content: "hey", Attach: []llm.Attach{{Kind: "image", Path: img, Private: true, Desc: "a dot"}}}}
	if got := Task(priv, nil, false); got == "vision" {
		t.Errorf("private image went to vision")
	}
}

func TestThinkLevel(t *testing.T) {
	if Level("hi", 0) != Quick || Level("", 0) != Quick || Level("", 1) != Normal {
		t.Error("empty/greeting levels")
	}
	if Level("explain this", 0) != Deep || Level("2 + 2", 0) != Deep || Level("a? b? c?", 0) != Deep {
		t.Error("deep cues")
	}
	if Level("hello", 2) != Normal {
		t.Error("attachments are normal")
	}
	if Level(strings.Repeat("word ", 30), 0) != Normal {
		t.Error("long plain text is normal")
	}
}
