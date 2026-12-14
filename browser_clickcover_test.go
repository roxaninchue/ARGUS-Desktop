package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// coverPage answers webClickClear's scripts: the target is covered for the first `covered` checks.
type coverPage struct {
	covered int // checks that still find the cover (-1 = always)
	checks  int
	pops    int // webPopupFindJS calls
}

func (c *coverPage) eval(_ context.Context, js string, out any) error {
	switch {
	case strings.Contains(js, "coverish"):
		c.checks++
		res := clickCover{OK: true, X: 5, Y: 5}
		if c.covered < 0 || c.checks <= c.covered {
			res.Covered, res.Cover = true, `a cookie banner "We use cookies"`
		}
		b, _ := json.Marshal(res)
		return json.Unmarshal(b, out)
	case js == webPopupFindJS:
		c.pops++
		return json.Unmarshal([]byte(`{"url":"https://x.example/","pops":[]}`), out)
	}
	return fmt.Errorf("unexpected script")
}

func noCoverSleep(t *testing.T) {
	noPause(t)
	old := webCoverSleep
	webCoverSleep = func(time.Duration) {}
	t.Cleanup(func() { webCoverSleep = old })
}

func TestClickClearNotCovered(t *testing.T) {
	noCoverSleep(t)
	c := &coverPage{}
	if note, still := webClickClear(context.Background(), c.eval, 3); note != "" || still || c.checks != 1 {
		t.Fatalf("note %q still %v checks %d", note, still, c.checks)
	}
}

func TestClickClearWaitsForTheCover(t *testing.T) {
	noCoverSleep(t)
	c := &coverPage{covered: 2} // there at the first check and the first poll, gone at the second poll
	note, still := webClickClear(context.Background(), c.eval, 3)
	if still || note != `covered by a cookie banner "We use cookies", retrying; it cleared after 0.6s` {
		t.Fatalf("note %q still %v", note, still)
	}
	if c.pops != 0 {
		t.Fatal("the pop-up handling ran though the cover went by itself")
	}
}

func TestClickClearStillCovered(t *testing.T) {
	noCoverSleep(t)
	c := &coverPage{covered: -1}
	note, still := webClickClear(context.Background(), c.eval, 7)
	if !still || c.pops == 0 {
		t.Fatalf("still %v, pop-up handling ran %d times", still, c.pops)
	}
	for _, want := range []string{`covered by a cookie banner "We use cookies", retrying`, "still covered after 2.4s", "[7] was clicked on the element itself"} {
		if !strings.Contains(note, want) {
			t.Fatalf("note lacks %q: %q", want, note)
		}
	}
}

func TestClickClearPageSaysNothing(t *testing.T) {
	noCoverSleep(t)
	ev := func(context.Context, string, any) error { return fmt.Errorf("no page") }
	if note, still := webClickClear(context.Background(), ev, 1); note != "" || still {
		t.Fatalf("note %q still %v", note, still)
	}
}
