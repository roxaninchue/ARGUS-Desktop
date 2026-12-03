package tools

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestClipboardReadAndWrite(t *testing.T) {
	oldR, oldW := clipboardReadFn, clipboardWriteFn
	t.Cleanup(func() { clipboardReadFn, clipboardWriteFn = oldR, oldW })

	buf := "hello from clipboard"
	clipboardReadFn = func(ctx context.Context) (string, error) { return buf, nil }
	clipboardWriteFn = func(ctx context.Context, text string) error { buf = text; return nil }

	asked := 0
	env := &Env{
		Yolo:    false,
		Confirm: func(title, detail string) bool { asked++; return true },
	}

	// Read runs without asking.
	if got := Run(env, "clipboard", `{"action":"read"}`); got != "hello from clipboard" || asked != 0 {
		t.Fatalf("read: %q asked=%d", got, asked)
	}

	// Write asks when Yolo is false, and updates buffer on yes.
	if got := Run(env, "clipboard", `{"action":"write","text":"new clip"}`); !strings.Contains(got, "Copied 8 characters") || asked != 1 || buf != "new clip" {
		t.Fatalf("write yes: %q asked=%d buf=%q", got, asked, buf)
	}

	// Declined write leaves buffer untouched.
	env.Confirm = func(title, detail string) bool { asked++; return false }
	if got := Run(env, "clipboard", `{"action":"write","text":"nope"}`); !strings.HasPrefix(got, "Not run: the user declined") || buf != "new clip" {
		t.Fatalf("write no: %q buf=%q", got, buf)
	}

	// Yolo writes without asking.
	env.Yolo = true
	asked = 0
	if got := Run(env, "clipboard", `{"action":"write","text":"auto clip"}`); !strings.Contains(got, "Copied 9 characters") || asked != 0 || buf != "auto clip" {
		t.Fatalf("write yolo: %q asked=%d buf=%q", got, asked, buf)
	}

	// Empty clipboard returns a plain fact.
	buf = ""
	if got := Run(env, "clipboard", `{"action":"read"}`); got != "The clipboard is empty." {
		t.Fatalf("empty: %q", got)
	}

	// Very long clipboard is capped cleanly.
	buf = strings.Repeat("a", clipboardMaxChars+500)
	if got := Run(env, "clipboard", `{"action":"read"}`); !strings.Contains(got, "[500 characters cut]") {
		t.Fatalf("cap: len=%d tail=%q", len(got), got[len(got)-40:])
	}

	// Error propagation.
	clipboardReadFn = func(ctx context.Context) (string, error) { return "", errors.New("no display") }
	if got := Run(env, "clipboard", `{"action":"read"}`); !strings.Contains(got, "no display") {
		t.Fatalf("err: %q", got)
	}
}
