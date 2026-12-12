package main

import (
	"os"
	"testing"
)

func TestTermPickNewest(t *testing.T) {
	listing := `<a href="ubuntu-base-24.04.3-base-arm64.tar.gz">x</a> <a href="ubuntu-base-24.04.5-base-arm64.tar.gz">x</a> <a href="ubuntu-base-24.04.4-base-arm64.tar.gz">x</a> <a href="ubuntu-base-24.04.5-base-amd64.tar.gz">x</a>`
	got := termPickNewest("ubuntu-base-24.04.2-base-arm64.tar.gz", listing, "https://x/")
	if got != "https://x/ubuntu-base-24.04.5-base-arm64.tar.gz" {
		t.Fatalf("got %q", got)
	}
	if termPickNewest("alpine-minirootfs-3.21.3-aarch64.tar.gz", listing, "https://x/") != "" {
		t.Fatal("no match should be empty")
	}
}

// A tree with read-only directories (Arch's root is 0555) still goes away.
func TestTermRemoveAllReadOnly(t *testing.T) {
	d := t.TempDir() + "/rootfs"
	if err := os.MkdirAll(d+"/root.x86_64/dev", 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.Symlink("usr/bin", d+"/root.x86_64/sbin")
	_ = os.Chmod(d+"/root.x86_64/dev", 0o555)
	_ = os.Chmod(d+"/root.x86_64", 0o555)
	if err := termRemoveAll(d); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(d); !os.IsNotExist(err) {
		t.Fatalf("still there: %v", err)
	}
}
