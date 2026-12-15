package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

// A second install in the same rootfs waits for the first (and is told it waits) instead of running beside it and
// failing on apt's lock; another rootfs never waits; a waiter whose context ends gives up.
func TestTermPkgTurn(t *testing.T) {
	ctx := context.Background()
	rel, err := termPkgTurn(ctx, "/r1", nil)
	if err != nil {
		t.Fatal(err)
	}
	other, err := termPkgTurn(ctx, "/r2", func() { t.Error("another rootfs waited") })
	if err != nil {
		t.Fatal(err)
	}
	other()
	busy := make(chan bool, 1)
	got := make(chan time.Time, 1)
	go func() {
		r, err := termPkgTurn(ctx, "/r1", func() { busy <- true })
		if err == nil {
			got <- time.Now()
			r()
		}
	}()
	if !<-busy {
		t.Fatal("not told it waits")
	}
	time.Sleep(50 * time.Millisecond)
	freed := time.Now()
	rel()
	rel() // twice is harmless
	if at := <-got; at.Before(freed) {
		t.Fatal("ran before the first released")
	}
	hold, _ := termPkgTurn(ctx, "/r1", nil)
	defer hold()
	cctx, cancel := context.WithTimeout(ctx, 30*time.Millisecond)
	defer cancel()
	if _, err := termPkgTurn(cctx, "/r1", nil); err == nil {
		t.Fatal("waited past its context")
	}
}

func TestTermPkgPrep(t *testing.T) {
	apt := termFindDistroSpec("ubuntu").DesktopSetupCmd
	if p := termPkgPrep(apt); !strings.HasPrefix(p, "dpkg --configure -a") || strings.Count(p, "DPkg::Lock::Timeout=300") != 2 || strings.Contains(p, "rm -f") {
		t.Errorf("apt: %s", p)
	}
	if p := termPkgPrep(termFindDistroSpec("arch").DesktopSetupCmd); !strings.HasPrefix(p, "pidof pacman >/dev/null 2>&1 || rm -f /var/lib/pacman/db.lck; ") {
		t.Errorf("pacman: %s", p)
	}
	if a := termFindDistroSpec("alpine").DesktopSetupCmd; termPkgPrep(a) != a {
		t.Error("apk changed")
	}
}
