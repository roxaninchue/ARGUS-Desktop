//go:build linux

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGstAudioSinkMissing(t *testing.T) {
	root := t.TempDir()
	plug := filepath.Join(root, "gstreamer-1.0")
	if gstAudioSinkMissing([]string{plug}) {
		t.Fatal("no GStreamer folder at all must not count as missing")
	}
	_ = os.MkdirAll(plug, 0o755)
	if !gstAudioSinkMissing([]string{filepath.Join(root, "nope"), plug}) {
		t.Fatal("GStreamer without libgstautodetect.so must count as missing")
	}
	other := filepath.Join(root, "user")
	_ = os.MkdirAll(other, 0o755)
	_ = os.WriteFile(filepath.Join(other, "libgstautodetect.so"), nil, 0o644)
	if gstAudioSinkMissing([]string{plug, other}) {
		t.Fatal("autodetect in any plugin folder is enough")
	}
}

func TestGstGoodPackage(t *testing.T) {
	for rel, want := range map[string]string{
		"ID=arch\n":                      "pacman -S --needed gst-plugins-good",
		"ID=endeavouros\nID_LIKE=arch\n": "gst-plugins-good",
		"ID=ubuntu\nID_LIKE=debian\n":    "gstreamer1.0-plugins-good",
		"ID=fedora\n":                    "gstreamer1-plugins-good",
		"ID=\"opensuse-tumbleweed\"\nID_LIKE=\"opensuse suse\"\n": "zypper",
	} {
		p, c := gstGoodPackage(rel)
		if !strings.Contains(p+" "+c, want) {
			t.Fatalf("%q: got %q %q, want %q", rel, p, c, want)
		}
	}
	if p, c := gstGoodPackage("ID=nixos\n"); c != "" || !strings.Contains(p, "gst-plugins-good") {
		t.Fatalf("unknown distro: %q %q", p, c)
	}
}
