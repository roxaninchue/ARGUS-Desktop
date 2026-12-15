package main

// One package manager run per computer at a time (Dec 2026). A new Ubuntu instance installs its dev tools (Python,
// Go, Git, Node) in the background, and Start desktop ran its own apt-get in the same rootfs a moment later: apt
// refused with "Could not get lock /var/lib/apt/lists/lock. It is held by process … (apt-get)" and the desktop
// failed. pacman (db.lck), dnf and apk have the same lock. Every install Argus runs in a rootfs (dev tools, the
// desktop, its browser) now takes that rootfs's turn first, so the desktop waits for the dev tools to finish
// instead of failing.

import (
	"context"
	"fmt"
	"strings"
	"sync"
)

var termPkgLocks sync.Map // rootfs → chan struct{} (capacity 1: a lock a waiter can give up on)

// termPkgTurn waits for rootfs's package manager to be free, then holds it until release is called. busy is
// called once if another install holds it, so the caller can say what it waits for. It returns ctx's error if
// ctx ends first.
func termPkgTurn(ctx context.Context, rootfs string, busy func()) (release func(), err error) {
	v, _ := termPkgLocks.LoadOrStore(rootfs, make(chan struct{}, 1))
	ch := v.(chan struct{})
	select {
	case ch <- struct{}{}:
	default:
		if busy != nil {
			busy()
		}
		select {
		case ch <- struct{}{}:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	var once sync.Once
	return func() { once.Do(func() { <-ch }) }, nil
}

// termRunPkg runs a package install in rootfs in its turn (termPkgTurn), after finishing what a killed run left
// half done (termPkgPrep).
func termRunPkg(ctx context.Context, rootfs, tmpDir, hostname, command string, busy func(), line func(string)) (string, int, error) {
	release, err := termPkgTurn(ctx, rootfs, busy)
	if err != nil {
		return "", 1, err
	}
	defer release()
	return termRunInRootfsLines(ctx, rootfs, tmpDir, hostname, "/root", termPkgPrep(command), line)
}

// termPkgPrep puts in front of an install what a run killed partway (the app closed, an instance frozen) needs
// first. apt and apk hold their locks with fcntl, which ends with the process, so their lock files are left alone
// (removing one while a run in the user's own terminal holds it would let two runs write at once); dpkg finishes a
// half-configured run. pacman's db.lck is a plain file that outlives a killed run and blocks every later one, so it
// goes when no pacman is running. apt also waits up to five minutes for a lock held by the user's own run.
func termPkgPrep(cmd string) string {
	switch {
	case strings.Contains(cmd, "apt-get"):
		cmd = strings.ReplaceAll(cmd, "apt-get -o APT::Sandbox::User=root", "apt-get -o APT::Sandbox::User=root -o DPkg::Lock::Timeout=300")
		return "dpkg --configure -a >/dev/null 2>&1; " + cmd
	case strings.Contains(cmd, "pacman"):
		return "pidof pacman >/dev/null 2>&1 || rm -f /var/lib/pacman/db.lck; " + cmd
	}
	return cmd
}

// termPkgDownload is termRunPkg shown on the Downloads panel (downloads.go): a row titled title for where, its
// step from the install's own output, and a Stop that ends the install.
func termPkgDownload(ctx context.Context, kind, title, where, rootfs, tmpDir, hostname, command string, busy func()) (string, int, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	row := dlStart(kind, title, where, cancel)
	wait := func() {
		row.Step("Waiting for another install to finish", -1)
		if busy != nil {
			busy()
		}
	}
	out, code, err := termRunPkg(ctx, rootfs, tmpDir, hostname, command, wait, func(l string) {
		if s := dlPkgLine(l); s != "" {
			row.Step(s, -1)
		}
	})
	switch {
	case ctx.Err() != nil:
		row.Finish(errDownloadStopped)
	case err != nil:
		row.Finish(err)
	case code != 0:
		row.Finish(fmt.Errorf("%s", termShortErr(strings.TrimSpace(out))))
	default:
		row.Finish(nil)
	}
	return out, code, err
}
