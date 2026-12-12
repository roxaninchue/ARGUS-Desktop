package main

import (
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

func TestPastChatReadPages(t *testing.T) {
	var ms []llm.Message
	for i := 0; i < 25; i++ {
		ms = append(ms, llm.Message{Role: "user", Content: "q"}, llm.Message{Role: "tool", Content: "x"})
	}
	p := pastChat{ID: "chat-1", Title: "Rocket", When: "1 Dec 2026 10:00", Msgs: ms}
	out := pastChatRead(p, 0)
	if !strings.Contains(out, "[19] User") || strings.Contains(out, "[20]") || !strings.Contains(out, `from: 20`) {
		t.Fatal(out)
	}
	if out := pastChatRead(p, 20); !strings.Contains(out, "End of chat (25 messages)") {
		t.Fatal(out)
	}
}

func TestPastChatsPrivateRefused(t *testing.T) {
	a := &App{}
	if out := a.pastChatsRun(privatePrefix+"x", map[string]any{"chats": true}); !strings.HasPrefix(out, "Not run") {
		t.Fatal(out)
	}
}
