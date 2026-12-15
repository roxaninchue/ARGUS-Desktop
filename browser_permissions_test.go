package main

import (
	"path/filepath"
	"testing"
	"time"
)

func newTestPerms(t *testing.T) (*permStore, *int) {
	t.Helper()
	n := 0
	old := browserPermChanged
	browserPermChanged = func() { n++ }
	t.Cleanup(func() { browserPermChanged = old })
	return &permStore{path: filepath.Join(t.TempDir(), "perms.json")}, &n
}

func waitAnswer(t *testing.T, ch chan bool) (bool, bool) {
	t.Helper()
	select {
	case v := <-ch:
		return v, true
	case <-time.After(300 * time.Millisecond):
		return false, false
	}
}

func TestPermOrigin(t *testing.T) {
	for in, want := range map[string]string{
		"https://Acme.com/chat?x=1":    "https://acme.com",
		"https://acme.com:443/":        "https://acme.com",
		"http://localhost:5173/a":      "http://localhost:5173",
		"about:blank":                  "",
		"file:///home/kofi/index.html": "",
		"":                             "",
	} {
		if got := permOrigin(in); got != want {
			t.Errorf("permOrigin(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPermAskThenAllowIsRemembered(t *testing.T) {
	s, redraws := newTestPerms(t)
	ch := make(chan bool, 4)
	s.request("1", "https://acme.com/chat", []string{permMic}, func(a bool) { ch <- a })
	if _, done := waitAnswer(t, ch); done {
		t.Fatal("an unanswered site was decided without asking")
	}
	w := s.waiting("1")
	if len(w) != 1 || w[0].Origin != "https://acme.com" || *redraws != 1 {
		t.Fatalf("waiting = %+v, redraws %d", w, *redraws)
	}
	// The page retries while the bar is up: one bar, both promises settle.
	s.request("1", "https://acme.com/chat", []string{permMic}, func(a bool) { ch <- a })
	if len(s.waiting("1")) != 1 {
		t.Fatal("a retry added a second bar")
	}
	if !s.answer(w[0].ID, true, true) {
		t.Fatal("answer found nothing")
	}
	for i := 0; i < 2; i++ {
		if a, ok := waitAnswer(t, ch); !ok || !a {
			t.Fatalf("request %d: allowed=%v answered=%v", i, a, ok)
		}
	}
	// Remembered across a restart: the next request is granted without a bar.
	s2 := &permStore{path: s.path}
	s2.request("2", "https://acme.com/other", []string{permMic}, func(a bool) { ch <- a })
	if a, ok := waitAnswer(t, ch); !ok || !a {
		t.Fatal("a saved Allow didn't carry over")
	}
	if !s2.mediaAllowed("https://acme.com/x") || s2.mediaAllowed("https://evil.example/") {
		t.Fatal("device labels follow the site's media answer")
	}
	// Camera was never answered: still asks.
	s2.request("2", "https://acme.com/", []string{permMic, permCam}, func(a bool) { ch <- a })
	if _, done := waitAnswer(t, ch); done || len(s2.waiting("2")) != 1 {
		t.Fatal("mic+camera should ask while camera has no answer")
	}
}

func TestPermBlockWinsAndCanBeReset(t *testing.T) {
	s, _ := newTestPerms(t)
	ch := make(chan bool, 2)
	s.set("https://meet.example/room", permCam, permBlock)
	s.set("https://meet.example", permMic, permAllow)
	s.request("1", "https://meet.example/room", []string{permMic, permCam}, func(a bool) { ch <- a })
	if a, ok := waitAnswer(t, ch); !ok || a {
		t.Fatal("a blocked camera must deny mic+camera at once")
	}
	list := s.set("https://meet.example", "", permAsk)
	if len(list) != 0 {
		t.Fatalf("reset left %+v", list)
	}
	s.request("1", "https://meet.example/room", []string{permMic}, func(a bool) { ch <- a })
	if _, done := waitAnswer(t, ch); done {
		t.Fatal("after reset the site should be asked again")
	}
}

func TestPermPruneDeniesStaleRequests(t *testing.T) {
	s, _ := newTestPerms(t)
	ch := make(chan bool, 3)
	s.request("1", "https://a.example/", []string{permMic}, func(a bool) { ch <- a })
	s.request("2", "https://b.example/", []string{permGeo}, func(a bool) { ch <- a })
	s.request("3", "https://c.example/", []string{permNotify}, func(a bool) { ch <- a })
	// Tab 1 moved to another site, tab 2 closed, tab 3 is still there.
	s.prune(map[string]string{"1": "https://other.example/", "3": "https://c.example/page"}, time.Now())
	for i := 0; i < 2; i++ {
		if a, ok := waitAnswer(t, ch); !ok || a {
			t.Fatal("a request whose page went away must be denied")
		}
	}
	if len(s.waiting("3")) != 1 {
		t.Fatal("a live request was dropped")
	}
	s.prune(map[string]string{"3": "https://c.example/"}, time.Now().Add(permAskTimeout+time.Second))
	if a, ok := waitAnswer(t, ch); !ok || a {
		t.Fatal("an unanswered request must time out denied")
	}
}

func TestPermNonWebPagesAreDenied(t *testing.T) {
	s, _ := newTestPerms(t)
	ch := make(chan bool, 1)
	s.request("1", "file:///tmp/x.html", []string{permMic}, func(a bool) { ch <- a })
	if a, ok := waitAnswer(t, ch); !ok || a {
		t.Fatal("a page with no web origin can't be granted anything")
	}
}
