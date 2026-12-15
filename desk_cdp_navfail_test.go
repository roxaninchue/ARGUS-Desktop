//go:build linux

package main

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"
)

// An address nothing answers on fails at once: open says why without waiting out the 15 s load bar, and a read
// never breaks on a document with no root element.
func TestWebOpenFailsFast(t *testing.T) {
	base := webChrome(t)
	oldE := webEnsure
	webEnsure = func(context.Context, string) (string, error) { return base, nil }
	t.Cleanup(func() { webEnsure = oldE; webForget("navfail") })
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dead := "http://" + l.Addr().String() + "/"
	l.Close() // the port is free now: the connection is refused
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s, err := webSession(ctx, "navfail")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	out, _, err := webDo(ctx, s, "open", map[string]any{"url": dead})
	if el := time.Since(start); el > 3*time.Second {
		t.Errorf("open took %v", el)
	}
	if err != nil || !strings.Contains(out, "Couldn't load") {
		t.Fatalf("open: %v\n%s", err, out)
	}
	if out, _, err = webDo(ctx, s, "read", nil); err != nil {
		t.Fatalf("read after a failed open: %v\n%s", err, out)
	}
	// A document caught with no root element (mid-swap, or a page that removes it) read as
	// "Cannot read properties of null (reading 'scrollHeight')" and the open failed.
	var ok bool
	if err := s.conn.eval(ctx, `(() => { document.removeChild(document.documentElement); return true; })()`, &ok); err != nil || !ok {
		t.Fatalf("remove root: %v", err)
	}
	if out, _, err = webDo(ctx, s, "read", nil); err != nil {
		t.Fatalf("read with no root element: %v\n%s", err, out)
	}
}
