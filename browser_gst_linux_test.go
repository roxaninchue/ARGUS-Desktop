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

func TestGstScan(t *testing.T) {
	if m := gstScan([]string{filepath.Join(t.TempDir(), "none")}); m.Known || !m.complete() {
		t.Fatalf("no GStreamer folder must report nothing missing: %+v", m)
	}
	d := t.TempDir()
	m := gstScan([]string{d})
	if !m.Known || m.AudioSink || m.Good || m.Bad || m.Libav || m.Mixer {
		t.Fatalf("empty folder: %+v", m)
	}
	for _, f := range []string{"libgstautodetect.so", "libgstisomp4.so", "libgstmatroska.so", "libgstinter.so", "libgstaudiomixer.so"} {
		_ = os.WriteFile(filepath.Join(d, f), nil, 0o644)
	}
	m = gstScan([]string{d})
	if !m.AudioSink || !m.Good || !m.Mixer || m.Bad || m.Libav || m.complete() {
		t.Fatalf("good+mixer only: %+v", m)
	}
	other := t.TempDir()
	_ = os.WriteFile(filepath.Join(other, "libgstvideoparsersbad.so"), nil, 0o644)
	_ = os.WriteFile(filepath.Join(other, "libgstlibav.so"), nil, 0o644)
	if m = gstScan([]string{d, other}); !m.complete() {
		t.Fatalf("parts spread over two folders count: %+v", m)
	}
}

func TestGstPackages(t *testing.T) {
	none := gstMedia{Known: true}
	for rel, want := range map[string]string{
		"ID=arch\n":                           "sudo pacman -S --needed gst-plugins-good gst-plugins-bad gst-libav",
		"ID=cachyos\nID_LIKE=arch\n":          "sudo pacman -S --needed gst-plugins-good gst-plugins-bad gst-libav",
		"ID=ubuntu\nID_LIKE=debian\n":         "sudo apt install gstreamer1.0-plugins-good gstreamer1.0-plugins-bad gstreamer1.0-libav",
		"ID=pop\nID_LIKE=\"ubuntu debian\"\n": "sudo apt install gstreamer1.0-plugins-good gstreamer1.0-plugins-bad gstreamer1.0-libav",
		"ID=fedora\n":                         "sudo dnf install gstreamer1-plugins-good gstreamer1-plugins-bad-free gstreamer1-plugin-libav",
	} {
		if _, cmd, _ := gstPackages(rel, none); cmd != want {
			t.Fatalf("%q: got %q want %q", rel, cmd, want)
		}
	}
	if _, _, note := gstPackages("ID=fedora\n", none); !strings.Contains(note, "RPM Fusion") {
		t.Fatalf("fedora libav needs the RPM Fusion note, got %q", note)
	}
	onlyLibav := gstMedia{Known: true, AudioSink: true, Good: true, Bad: true}
	if p, cmd, _ := gstPackages("ID=arch\n", onlyLibav); len(p) != 1 || cmd != "sudo pacman -S --needed gst-libav" {
		t.Fatalf("only libav missing: %v %q", p, cmd)
	}
	if p, cmd, _ := gstPackages("ID=nixos\n", none); cmd != "" || len(p) != 3 {
		t.Fatalf("unknown distro: %v %q", p, cmd)
	}
}

func TestWkMediaHint(t *testing.T) {
	full := gstMedia{Known: true, AudioSink: true, Good: true, Bad: true, Libav: true}
	if m, c := wkMediaHint("ID=arch\n", full, false); m != "" || c != "" {
		t.Fatalf("complete GStreamer needs no banner: %q %q", m, c)
	}
	noSink := full
	noSink.AudioSink = false
	if m, c := wkMediaHint("ID=arch\n", noSink, true); !strings.Contains(m, "without sound") || c != "sudo pacman -S --needed gst-plugins-good" {
		t.Fatalf("muted: %q %q", m, c)
	}
	if m, _ := wkMediaHint("ID=arch\n", noSink, false); !strings.Contains(m, "Video and sound are off") {
		t.Fatalf("media off: %q", m)
	}
	codecs := full
	codecs.Libav, codecs.Bad = false, false
	if m, c := wkMediaHint("ID=ubuntu\nID_LIKE=debian\n", codecs, false); !strings.Contains(m, "missing codecs") || !strings.Contains(c, "gstreamer1.0-plugins-bad gstreamer1.0-libav") {
		t.Fatalf("codecs: %q %q", m, c)
	}
}

func TestWkMutedVideoPlan(t *testing.T) {
	noSink := gstMedia{Known: true, Good: false, Mixer: true}
	if !wkMutedVideoPlan(noSink, "", "") {
		t.Fatal("no sink + mixer plugins: muted video")
	}
	if wkMutedVideoPlan(gstMedia{Known: true, AudioSink: true, Mixer: true}, "", "") {
		t.Fatal("a working sink needs no muted mode")
	}
	if wkMutedVideoPlan(gstMedia{Known: true}, "", "") {
		t.Fatal("without inter/audiomixer the mixer can't stand in")
	}
	if wkMutedVideoPlan(noSink, "0", "") {
		t.Fatal("ARGUS_WK_MUTED_VIDEO=0 opts out")
	}
	if wkMutedVideoPlan(noSink, "", "2026-12-09T10:00:00Z\naudio-sink=missing (muted-video)\n") {
		t.Fatal("a crash while muted video was on falls back to media off")
	}
}
