package tools

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/hidecmd"
)

const clipboardMaxChars = 16000

// Test hooks for clipboard operations (nil = real OS clipboard).
var (
	clipboardReadFn  func(ctx context.Context) (string, error)
	clipboardWriteFn func(ctx context.Context, text string) error
)

func init() {
	register("clipboard", "Read text from the system clipboard or write text to it.",
		[]prop{
			p("action", "string", "read or write"),
			p("text", "string", "Text to copy to the clipboard when action is write"),
		},
		[]string{"action"},
		func(e *Env, a args) string {
			act := strings.ToLower(strings.TrimSpace(a.s("action")))
			if act == "" {
				if a.s("text") != "" {
					act = "write"
				} else {
					act = "read"
				}
			}
			ctx, cancel := context.WithTimeout(e.ctx(), 8*time.Second)
			defer cancel()
			switch act {
			case "read", "get", "paste":
				text, err := readClipboard(ctx)
				if err != nil {
					return "Error reading clipboard: " + err.Error()
				}
				if text == "" {
					return "The clipboard is empty."
				}
				if len(text) > clipboardMaxChars {
					cut := len(text) - clipboardMaxChars
					return text[:clipboardMaxChars] + fmt.Sprintf("\n[%d characters cut]", cut)
				}
				return text
			case "write", "set", "copy":
				text := a.s("text")
				if text == "" {
					return "Not run: the call had no text. clipboard write takes {\"action\": \"write\", \"text\": \"…\"}."
				}
				if !e.ask("Copy text to clipboard?", clipPreview(text, 160)) {
					return "Not run: the user declined writing to the clipboard."
				}
				if err := writeClipboard(ctx, text); err != nil {
					return "Error writing clipboard: " + err.Error()
				}
				return fmt.Sprintf("Copied %d characters to the clipboard.", len([]rune(text)))
			default:
				return "Not run: unknown clipboard action " + act + ". clipboard takes action \"read\" or \"write\"."
			}
		})
}

func clipPreview(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen]) + "…"
}

func readClipboard(ctx context.Context) (string, error) {
	if clipboardReadFn != nil {
		return clipboardReadFn(ctx)
	}
	switch runtime.GOOS {
	case "darwin":
		return runClipRead(ctx, "pbpaste")
	case "windows":
		return runClipRead(ctx, "powershell", "-NoProfile", "-Command", "Get-Clipboard -Raw")
	default:
		if os.Getenv("WAYLAND_DISPLAY") != "" {
			if _, err := exec.LookPath("wl-paste"); err == nil {
				out, err := runClipRead(ctx, "wl-paste", "--no-newline")
				if err == nil {
					return out, nil
				}
				if strings.Contains(strings.ToLower(err.Error()), "nothing is copied") || strings.Contains(strings.ToLower(err.Error()), "no selection") {
					return "", nil
				}
			}
		}
		if _, err := exec.LookPath("xclip"); err == nil {
			out, err := runClipRead(ctx, "xclip", "-selection", "clipboard", "-o")
			if err == nil {
				return out, nil
			}
		}
		if _, err := exec.LookPath("xsel"); err == nil {
			out, err := runClipRead(ctx, "xsel", "--clipboard", "--output")
			if err == nil {
				return out, nil
			}
		}
		if _, err := exec.LookPath("wl-paste"); err == nil {
			out, err := runClipRead(ctx, "wl-paste", "--no-newline")
			if err == nil {
				return out, nil
			}
		}
		return "", fmt.Errorf("no clipboard command available (wl-paste, xclip, or xsel)")
	}
}

func writeClipboard(ctx context.Context, text string) error {
	if clipboardWriteFn != nil {
		return clipboardWriteFn(ctx, text)
	}
	switch runtime.GOOS {
	case "darwin":
		return runClipWrite(ctx, text, "pbcopy")
	case "windows":
		return runClipWrite(ctx, text, "powershell", "-NoProfile", "-Command", "Set-Clipboard -Value ([Console]::In.ReadToEnd())")
	default:
		if os.Getenv("WAYLAND_DISPLAY") != "" {
			if _, err := exec.LookPath("wl-copy"); err == nil {
				return runClipWrite(ctx, text, "wl-copy")
			}
		}
		if _, err := exec.LookPath("xclip"); err == nil {
			return runClipWrite(ctx, text, "xclip", "-selection", "clipboard")
		}
		if _, err := exec.LookPath("xsel"); err == nil {
			return runClipWrite(ctx, text, "xsel", "--clipboard", "--input")
		}
		if _, err := exec.LookPath("wl-copy"); err == nil {
			return runClipWrite(ctx, text, "wl-copy")
		}
		return fmt.Errorf("no clipboard command available (wl-copy, xclip, or xsel)")
	}
}

func runClipRead(ctx context.Context, name string, args ...string) (string, error) {
	c := hidecmd.Hide(exec.CommandContext(ctx, name, args...))
	var stdout, stderr bytes.Buffer
	c.Stdout, c.Stderr = &stdout, &stderr
	if err := c.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("%s: %s", name, msg)
	}
	return stdout.String(), nil
}

func runClipWrite(ctx context.Context, text, name string, args ...string) error {
	c := hidecmd.Hide(exec.CommandContext(ctx, name, args...))
	c.Stdin = strings.NewReader(text)
	var stderr bytes.Buffer
	c.Stderr = &stderr
	if err := c.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("%s: %s", name, msg)
	}
	return nil
}
