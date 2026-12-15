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

func TestScrollSettleDone(t *testing.T) {
	for _, c := range []struct {
		el      time.Duration
		changed bool
		quiet   time.Duration
		want    bool
	}{
		{100 * time.Millisecond, false, 100 * time.Millisecond, false}, // nothing yet: keep waiting
		{scrollLazyCap, false, scrollLazyCap, true},                     // nothing came: no more rows
		{500 * time.Millisecond, true, 50 * time.Millisecond, false},    // rows arriving
		{600 * time.Millisecond, true, settleQuiet, true},               // rows in and quiet
	} {
		if got := scrollSettleDone(c.el, c.changed, c.quiet); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

// A scroll to the end of an infinite list comes back with the rows it loads there (here after 400 ms), so one
// scroll and one read show them. Before, the scroll returned after 200 ms and the read held only the first page.
func TestWebScrollWaitsForLazyRows(t *testing.T) {
	base := webChrome(t)
	oldE := webEnsure
	webEnsure = func(context.Context, string) (string, error) { return base, nil }
	t.Cleanup(func() { webEnsure = oldE; webForget("lazy") })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<!doctype html><title>Feed</title><style>li{height:60px}</style><ul id=l></ul><script>
let n = 0; const add = () => { for (let i = 0; i < 20 && n < 60; i++) { n++; const li = document.createElement('li'); li.textContent = 'Item ' + n; l.append(li) } };
add(); addEventListener('scroll', () => { if (innerHeight + scrollY >= document.body.scrollHeight - 50) setTimeout(add, 400) });
</script>`)
	}))
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s, err := webSession(ctx, "lazy")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := webDo(ctx, s, "open", map[string]any{"url": srv.URL}); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if _, _, err := webDo(ctx, s, "scroll", map[string]any{"direction": "bottom"}); err != nil {
		t.Fatal(err)
	}
	if el := time.Since(start); el > 1500*time.Millisecond {
		t.Errorf("scroll took %v", el)
	}
	var rows int
	if err := s.conn.eval(ctx, `document.querySelectorAll('li').length`, &rows); err != nil || rows < 40 {
		t.Fatalf("after one scroll: %d rows (%v)", rows, err)
	}
	// Mid-page, away from the end: still the short pause.
	_ = s.conn.eval(ctx, `window.scrollTo(0, 0)`, nil)
	start = time.Now()
	out, _, err := webDo(ctx, s, "scroll", map[string]any{"direction": "down"})
	if el := time.Since(start); err != nil || el > 700*time.Millisecond || !strings.Contains(out, "Scrolled down") {
		t.Errorf("mid-page scroll: %v %v\n%.200s", el, err, out)
	}
}
