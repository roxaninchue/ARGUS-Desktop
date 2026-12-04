//go:build linux

package main

// 0.33.1: WebKitGTK plays sound through GStreamer. With no audio sink it can create (no
// autoaudiosink, which ships in gst-plugins-good), WebKit hits RELEASE_ASSERT(audioSink) in
// MediaPlayerPrivateGStreamer::createAudioSink() and its web process aborts: any page that starts
// audio or video (YouTube) goes black, then "keeps crashing". It is not a graphics fault, so
// turning acceleration off never helped. Argus now checks for the sink before the browser starts.

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// gstPluginDirs is where GStreamer 1.0 looks for plugins: the env overrides first, then the usual
// system folders on Arch, Fedora, Debian/Ubuntu (multiarch) and /usr/local, then the user's own.
func gstPluginDirs() []string {
	var dirs []string
	for _, k := range []string{"GST_PLUGIN_SYSTEM_PATH_1_0", "GST_PLUGIN_SYSTEM_PATH", "GST_PLUGIN_PATH_1_0", "GST_PLUGIN_PATH"} {
		for _, d := range filepath.SplitList(os.Getenv(k)) {
			if d != "" {
				dirs = append(dirs, d)
			}
		}
	}
	dirs = append(dirs,
		"/usr/lib/gstreamer-1.0", "/usr/lib64/gstreamer-1.0",
		"/usr/lib/x86_64-linux-gnu/gstreamer-1.0", "/usr/lib/aarch64-linux-gnu/gstreamer-1.0",
		"/usr/lib/arm-linux-gnueabihf/gstreamer-1.0", "/usr/lib/i386-linux-gnu/gstreamer-1.0",
		"/usr/local/lib/gstreamer-1.0", "/usr/local/lib64/gstreamer-1.0",
	)
	if h, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(h, ".local", "share", "gstreamer-1.0", "plugins"))
	}
	return dirs
}

// gstAudioSinkMissing: GStreamer is installed (some plugin folder exists) but none of its folders
// has the autodetect plugin that provides autoaudiosink. No GStreamer folder at all is "unknown"
// (an unusual layout), never reported as missing.
func gstAudioSinkMissing(dirs []string) bool {
	found := false
	for _, d := range dirs {
		st, err := os.Stat(d)
		if err != nil || !st.IsDir() {
			continue
		}
		found = true
		if _, err := os.Stat(filepath.Join(d, "libgstautodetect.so")); err == nil {
			return false
		}
	}
	return found
}

var (
	wkAudioOnce    sync.Once
	wkAudioMissing bool
)

// wkNoAudioSink is checked once per run (before WebKit starts; ARGUS_ASSUME_AUDIO_SINK=1 skips it).
func wkNoAudioSink() bool {
	wkAudioOnce.Do(func() {
		if os.Getenv("ARGUS_ASSUME_AUDIO_SINK") == "1" {
			return
		}
		wkAudioMissing = gstAudioSinkMissing(gstPluginDirs())
	})
	return wkAudioMissing
}

// gstGoodPackage is the package that provides autoaudiosink on this distro, and its install command.
func gstGoodPackage(osRelease string) (pkg, cmd string) {
	id := ""
	for _, ln := range strings.Split(osRelease, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(ln), "=")
		if ok && (k == "ID" || k == "ID_LIKE") {
			id += " " + strings.ToLower(strings.Trim(v, `"'`))
		}
	}
	has := func(s ...string) bool {
		for _, x := range s {
			if strings.Contains(" "+id+" ", " "+x+" ") {
				return true
			}
		}
		return false
	}
	switch {
	case has("arch", "manjaro", "endeavouros", "cachyos"):
		return "gst-plugins-good", "sudo pacman -S --needed gst-plugins-good"
	case has("fedora", "rhel", "centos"):
		return "gstreamer1-plugins-good", "sudo dnf install gstreamer1-plugins-good"
	case has("opensuse", "suse", "opensuse-tumbleweed", "opensuse-leap"):
		return "gstreamer-plugins-good", "sudo zypper install gstreamer-plugins-good"
	case has("debian", "ubuntu", "linuxmint", "pop"):
		return "gstreamer1.0-plugins-good", "sudo apt install gstreamer1.0-plugins-good"
	}
	return "GStreamer's good plugins (gst-plugins-good)", ""
}

// wkNoAudioNotice is what the Browser view says once when sound and video are off for this reason.
func wkNoAudioNotice() string {
	b, _ := os.ReadFile("/etc/os-release")
	pkg, cmd := gstGoodPackage(string(b))
	m := "Video and sound are off in the built-in browser: GStreamer has no audio output here, which made pages like YouTube crash. Install " + pkg
	if cmd != "" {
		m += " (" + cmd + ")"
	}
	return m + " and restart Argus to turn them back on."
}
