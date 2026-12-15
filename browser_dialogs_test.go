//go:build linux

package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDialogNoteWords(t *testing.T) {
	ans := "hello"
	for _, c := range []struct {
		d    cdpDialog
		a    *string
		want string
	}{
		{cdpDialog{Type: "alert", Message: "Saved"}, nil, `alert "Saved"; it was closed`},
		{cdpDialog{Type: "confirm", Message: "Delete?"}, nil, `confirm "Delete?"; it was confirmed`},
		{cdpDialog{Type: "prompt", Message: "Name?", DefaultPrompt: "x"}, &ans, `prompt "Name?" was answered with "hello"`},
		{cdpDialog{Type: "prompt", Message: "Name?", DefaultPrompt: "x"}, nil, `answered with its default "x". To give your own answer, call browser_type`},
		{cdpDialog{Type: "beforeunload"}, nil, "allowed to leave"},
	} {
		if got := dialogNote(c.d, c.a); !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", c.d.Type, got, c.want)
		}
	}
}

// A click that opens alert, confirm or prompt comes back in well under a second with what the dialog said, and
// browser_type on the button that opens a prompt answers it with the text. Before, the click waited on DevTools
// until the 45 s call timeout and the dialog stayed open.
func TestWebDialogsAnswered(t *testing.T) {
	base := webChrome(t)
	oldE := webEnsure
	webEnsure = func(context.Context, string) (string, error) { return base, nil }
	t.Cleanup(func() { webEnsure = oldE; webForget("dialogs") })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<!doctype html><title>Dialogs</title>
<button onclick="alert('Saved'); o.textContent = 'after alert'">Alert</button>
<button onclick="o.textContent = confirm('Sure?') ? 'said yes' : 'said no'">Confirm</button>
<button onclick="o.textContent = 'name ' + prompt('Name?', 'x')">Prompt</button>
<p id="o"></p>`)
	}))
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	s, err := webSession(ctx, "dialogs")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := webDo(ctx, s, "open", map[string]any{"url": srv.URL}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		act  string
		ref  int
		text string
		note string
		page string
	}{
		{"click", 1, "", `alert "Saved"; it was closed`, "after alert"},
		{"click", 2, "", `confirm "Sure?"; it was confirmed`, "said yes"},
		{"click", 3, "", `answered with its default "x"`, "name x"},
		{"type", 3, "Ana", `answered with "Ana"`, "name Ana"},
	} {
		start := time.Now()
		out, _, err := webDo(ctx, s, c.act, map[string]any{"ref": float64(c.ref), "text": c.text})
		if el := time.Since(start); el > 5*time.Second {
			t.Errorf("%s [%d] took %v", c.act, c.ref, el)
		}
		note := s.conn.takeDialogNotes()
		if err != nil || !strings.Contains(note, c.note) || !strings.Contains(out, c.page) {
			t.Errorf("%s [%d]: err %v, note %q\n%s", c.act, c.ref, err, note, out)
		}
	}
}
