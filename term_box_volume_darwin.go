package main

// macOS volumes are case-insensitive by default, and Linux needs case-sensitive files (a rootfs can hold
// both "Pod" and "pod"; on a default Mac disk one silently replaces the other). So on a Mac the Linux
// files (~/.argus/desktop/linuxfs: distros and instances) are on a case-sensitive APFS volume: a sparse
// bundle beside the folder that only takes the space it uses, attached at the folder. A folder that is
// already case-sensitive, or that already holds files, is left as it is.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/hidecmd"
)

var termMacVolumeOnce sync.Once

func termPrepareLinuxFS(dir string) {
	termMacVolumeOnce.Do(func() { termMacVolume(dir) })
}

func termMacVolume(dir string) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	if termCaseSensitive(dir) {
		return // our volume is already attached, or the disk is case-sensitive
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		if e.Name() != ".DS_Store" {
			return // files already there: never hide them under a volume
		}
	}
	bundle := filepath.Clean(dir) + ".sparsebundle"
	if _, err := os.Stat(bundle); err != nil {
		if !termHdiutil(2*time.Minute, "create", "-quiet", "-type", "SPARSEBUNDLE", "-fs", "Case-sensitive APFS",
			"-size", "256g", "-volname", "Argus Linux", bundle) {
			return
		}
	}
	if termHdiutil(time.Minute, "attach", "-quiet", "-nobrowse", "-noautoopen", "-mountpoint", dir, bundle) && !termCaseSensitive(dir) {
		_ = termHdiutil(30*time.Second, "detach", "-quiet", dir) // not what we expected: back to the plain folder
	}
}

func termHdiutil(timeout time.Duration, args ...string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return hidecmd.Hide(exec.CommandContext(ctx, "/usr/bin/hdiutil", args...)).Run() == nil
}

// termCaseSensitive: a file named in lower case can't be found by its upper-case name.
func termCaseSensitive(dir string) bool {
	p := filepath.Join(dir, ".argus-case-probe")
	if err := os.WriteFile(p, nil, 0o600); err != nil {
		return false
	}
	defer os.Remove(p)
	_, err := os.Stat(filepath.Join(dir, ".ARGUS-CASE-PROBE"))
	return err != nil
}
