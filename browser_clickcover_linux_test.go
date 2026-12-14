//go:build linux

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
)

// coverSite serves a page whose target button is covered, after load, by mode's cover. A click that reaches the
// backdrop says so on the page (and closes it), as a click-to-close backdrop does.
func coverSite(t *testing.T) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		mode := r.URL.Query().Get("mode")
		fmt.Fprintf(w, `<!doctype html><title>cover</title><body style="margin:0;height:2000px">
<h1 id="h">nothing yet</h1>
<button id="t" style="position:absolute;top:300px;left:300px;width:200px;height:60px" onclick="document.getElementById('h').textContent='target clicked'">Target</button>
<script>
const mode = %q;
setTimeout(() => {
  const o = document.createElement("div");
  o.className = mode === "dialog" ? "modal-root" : "page-overlay";
  o.style.cssText = "position:fixed;inset:0;background:rgba(0,0,0,.4);z-index:99";
  o.addEventListener("mousedown", e => { if (e.target === o) { document.getElementById('h').textContent = 'backdrop clicked'; o.remove(); } });
  if (mode === "dialog") {
    o.innerHTML = '<div role="dialog" aria-modal="true" style="background:#fff;margin:40px;padding:20px;width:300px">Terms changed. <button>I agree</button></div>';
  }
  document.body.appendChild(o);
  if (mode === "brief") setTimeout(() => o.remove(), 700);
}, 900);
</script></body>`, mode)
	})
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

var targetRef = regexp.MustCompile(`\[(\d+)\][^\n]*Target`)

// On the Chromium engine (a real mouse click at the target's point): a cover over the target is waited out, or the
// target is clicked on the element itself, and the backdrop never takes the click.
func TestClickUnderCoverChromiumLive(t *testing.T) {
	a, _ := browserTest(t)
	site := coverSite(t)
	for _, c := range []struct {
		mode string
		want []string
	}{
		{"brief", []string{"covered by an overlay", "retrying; it cleared after"}},
		{"dialog", []string{`covered by a dialog "Terms changed. I agree"`, "retrying", "was clicked on the element itself"}},
	} {
		out := browse(t, a, `{"action":"open","url":"`+site.URL+`/?mode=`+c.mode+`"}`)
		m := targetRef.FindStringSubmatch(out)
		if m == nil {
			t.Fatalf("%s: no Target on the page:\n%s", c.mode, out)
		}
		time.Sleep(1200 * time.Millisecond) // the cover comes up
		out = browse(t, a, `{"action":"click","ref":`+m[1]+`}`)
		for _, w := range c.want {
			if !strings.Contains(out, w) {
				t.Errorf("%s: result lacks %q:\n%s", c.mode, w, out)
			}
		}
		if !strings.Contains(out, "target clicked") || strings.Contains(out, "backdrop clicked") {
			t.Errorf("%s: the click didn't reach the target:\n%s", c.mode, out)
		}
	}
}

// On a real page: an overlay that blocks nothing (pointer-events none) is hidden without a word; one that takes the
// clicks over it is reported.
func TestQuietFreeOverlayChromiumLive(t *testing.T) {
	a, _ := browserTest(t)
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		pe := "none"
		if r.URL.Query().Get("block") != "" {
			pe = "auto"
		}
		fmt.Fprintf(w, `<!doctype html><title>wm</title><body><p>content</p>
<div class="page-overlay" style="position:fixed;inset:0;pointer-events:%s;z-index:9;opacity:.3">Preview copy</div></body>`, pe)
	})
	site := httptest.NewServer(mux)
	defer site.Close()
	if out := browse(t, a, `{"action":"open","url":"`+site.URL+`/"}`); strings.Contains(out, "Hid ") || strings.Contains(out, "overlay") {
		t.Fatalf("a free overlay was reported:\n%s", out)
	}
	if out := browse(t, a, `{"action":"open","url":"`+site.URL+`/?block=1"}`); !strings.Contains(out, "Hid an overlay that had no close button.") {
		t.Fatalf("a blocking overlay wasn't reported:\n%s", out)
	}
}
