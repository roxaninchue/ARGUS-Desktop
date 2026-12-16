package main

import (
	"context"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// A tool turn's reply cut by the output limit (or a stream that broke) never stands: it leaves the screen, the model
// is sent back with the continue note, and the finished reply is what the chat keeps. At most maxContinue times; after
// that the cut reply is offered Continue.
func TestRunPureContinuesACutReply(t *testing.T) {
	for _, tc := range []struct {
		name    string
		replies []*llm.Result
		calls   int
		keep    string
		cut     bool
	}{
		{"finishes", []*llm.Result{
			{Text: "The bridge listens on 127.0.0.1:8765 and", Finish: "length"},
			{Text: "The bridge listens on 127.0.0.1:8765 and forwards each command to the extension.", Finish: "stop"},
		}, 2, "The bridge listens on 127.0.0.1:8765 and forwards each command to the extension.", false},
		{"stream broke", []*llm.Result{
			{Text: "The bridge listens on", Cut: true},
			{Text: "The bridge listens on port 8765.", Finish: "stop"},
		}, 2, "The bridge listens on port 8765.", false},
		{"gives up", []*llm.Result{
			{Text: "One and", Finish: "length"},
			{Text: "Two and", Finish: "length"},
			{Text: "Three and", Finish: "length"},
			{Text: "never asked", Finish: "stop"},
		}, 1 + maxContinue, "Three and", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pureChat = true
			t.Cleanup(func() { pureChat = false })
			a := testApp(t)
			a.pv = &preview{}
			a.prefs.Folder = t.TempDir()
			a.newEnv()
			pureToolsHook = func() []llm.Tool { return pureWriteSet() }
			t.Cleanup(func() { pureToolsHook = nil })
			oldC, oldT := completeTurn, eventTap
			tp := &tap{}
			n := 0
			var notes []string
			completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
				if len(tl) == 0 {
					t.Fatal("no tools offered: this is the tool turn's path")
				}
				if last := msgs[len(msgs)-1]; n > 0 && last.Role == "user" {
					notes = append(notes, last.Content)
				}
				r := tc.replies[min(n, len(tc.replies)-1)]
				n++
				o.OnText(r.Text)
				return r, nil
			}
			eventTap = tp.on
			t.Cleanup(func() { completeTurn, eventTap = oldC, oldT })
			s := a.screen()
			s.id = privatePrefix + "cont-" + tc.name
			s.hist = append(s.hist, llm.Message{Role: "user", Content: "How does the bridge in this folder work? Look at the code if you need to."})
			a.run(context.Background(), s)
			if n != tc.calls {
				t.Fatalf("requests %d, want %d; evs %v", n, tc.calls, tp.evs)
			}
			if len(notes) != tc.calls-1 {
				t.Fatalf("continue notes %d, want %d", len(notes), tc.calls-1)
			}
			for _, nt := range notes {
				if nt != pureContinueNote {
					t.Fatalf("sent back with %q", nt)
				}
			}
			if tp.has("retract") == "" {
				t.Fatalf("the cut reply stayed on screen: %v", tp.evs)
			}
			d := tp.has("done")
			if d == "" || tp.has("error") != "" || strings.Contains(d, `"cut":true`) != tc.cut {
				t.Fatalf("done %q (cut wanted %v)", d, tc.cut)
			}
			if last := s.hist[len(s.hist)-1]; last.Role != "assistant" || last.Content != tc.keep {
				t.Fatalf("kept %+v", last)
			}
		})
	}
}
