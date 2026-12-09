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

// gstMedia is what WebKitGTK needs from GStreamer to play the web's video, as found on disk.
//   - AudioSink: autoaudiosink (libgstautodetect.so, gst-plugins-good). Without it WebKit aborts.
//   - Good: the MP4 and WebM demuxers (libgstisomp4.so, libgstmatroska.so, gst-plugins-good).
//   - Bad: the video parsers MSE players such as YouTube need (libgstvideoparsersbad.so, gst-plugins-bad).
//   - Libav: the FFmpeg decoders for H.264 and AAC (libgstlibav.so, gst-libav).
//   - Mixer: interaudiosink (libgstinter.so, bad) and audiomixer (libgstaudiomixer.so, base), which let
//     WebKit's own audio mixer stand in for a missing autoaudiosink, so video can play without sound.
//
// Known is false when no GStreamer plugin folder exists at all (an unusual layout): nothing is then
// reported as missing.
type gstMedia struct {
	Known                              bool
	AudioSink, Good, Bad, Libav, Mixer bool
}

// gstMarkers are the plugin files each part is judged by.
var gstMarkers = map[string][]string{
	"sink":  {"libgstautodetect.so"},
	"good":  {"libgstisomp4.so", "libgstmatroska.so"},
	"bad":   {"libgstvideoparsersbad.so"},
	"libav": {"libgstlibav.so"},
	"mixer": {"libgstinter.so", "libgstaudiomixer.so"},
}

// gstScan looks for the marker plugins in every GStreamer folder.
func gstScan(dirs []string) gstMedia {
	have := map[string]bool{}
	var m gstMedia
	for _, d := range dirs {
		st, err := os.Stat(d)
		if err != nil || !st.IsDir() {
			continue
		}
		m.Known = true
		for _, files := range gstMarkers {
			for _, f := range files {
				if !have[f] {
					if _, err := os.Stat(filepath.Join(d, f)); err == nil {
						have[f] = true
					}
				}
			}
		}
	}
	all := func(k string) bool {
		for _, f := range gstMarkers[k] {
			if !have[f] {
				return false
			}
		}
		return true
	}
	if !m.Known {
		return gstMedia{AudioSink: true, Good: true, Bad: true, Libav: true, Mixer: true}
	}
	m.AudioSink, m.Good, m.Bad, m.Libav, m.Mixer = all("sink"), all("good"), all("bad"), all("libav"), all("mixer")
	return m
}

// complete: everything for web video is there.
func (m gstMedia) complete() bool { return m.AudioSink && m.Good && m.Bad && m.Libav }

var (
	wkMediaOnce sync.Once
	wkMedia     gstMedia
)

// wkMediaScan is checked once per run (before WebKit starts).
func wkMediaScan() gstMedia {
	wkMediaOnce.Do(func() { wkMedia = gstScan(gstPluginDirs()) })
	return wkMedia
}

// gstDistro is the distro family from /etc/os-release: arch, debian, fedora, suse, or "".
func gstDistro(osRelease string) string {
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
		return "arch"
	case has("fedora", "rhel", "centos"):
		return "fedora"
	case has("opensuse", "suse", "opensuse-tumbleweed", "opensuse-leap"):
		return "suse"
	case has("debian", "ubuntu", "linuxmint", "pop"):
		return "debian"
	}
	return ""
}

// gstPkgNames are each part's package per distro family (verified Dec 2026 against
// archlinux.org/packages, packages.debian.org / packages.ubuntu.com and packages.fedoraproject.org).
// Fedora's gstreamer1-plugin-libav is in Fedora itself but built on ffmpeg-free, which has no H.264
// or AAC: those need RPM Fusion's ffmpeg (see gstPackages' note).
var gstPkgNames = map[string]map[string]string{
	"arch":   {"good": "gst-plugins-good", "bad": "gst-plugins-bad", "libav": "gst-libav"},
	"debian": {"good": "gstreamer1.0-plugins-good", "bad": "gstreamer1.0-plugins-bad", "libav": "gstreamer1.0-libav"},
	"fedora": {"good": "gstreamer1-plugins-good", "bad": "gstreamer1-plugins-bad-free", "libav": "gstreamer1-plugin-libav"},
	"suse":   {"good": "gstreamer-plugins-good", "bad": "gstreamer-plugins-bad", "libav": "gstreamer-plugins-libav"},
	"":       {"good": "gst-plugins-good", "bad": "gst-plugins-bad", "libav": "gst-libav"},
}

var gstInstall = map[string]string{
	"arch":   "sudo pacman -S --needed",
	"debian": "sudo apt install",
	"fedora": "sudo dnf install",
	"suse":   "sudo zypper install",
}

// gstPackages is what to install for the parts m lacks on this distro: the package names, the
// install command ("" on a distro Argus doesn't know), and a note worth adding (Fedora's codecs).
// An empty list means nothing is missing.
func gstPackages(osRelease string, m gstMedia) (pkgs []string, cmd, note string) {
	fam := gstDistro(osRelease)
	names := gstPkgNames[fam]
	if !m.AudioSink || !m.Good {
		pkgs = append(pkgs, names["good"])
	}
	if !m.Bad {
		pkgs = append(pkgs, names["bad"])
	}
	if !m.Libav {
		pkgs = append(pkgs, names["libav"])
		if fam == "fedora" {
			note = "H.264 and AAC also need RPM Fusion's ffmpeg (sudo dnf swap ffmpeg-free ffmpeg --allowerasing)."
		}
	}
	if len(pkgs) > 0 && gstInstall[fam] != "" {
		cmd = gstInstall[fam] + " " + strings.Join(pkgs, " ")
	}
	return pkgs, cmd, note
}

// gstGoodPackage is the package that provides autoaudiosink on this distro, and its install command.
func gstGoodPackage(osRelease string) (pkg, cmd string) {
	pkgs, cmd, _ := gstPackages(osRelease, gstMedia{Known: true, Good: true, Bad: true, Libav: true})
	if gstDistro(osRelease) == "" {
		return "GStreamer's good plugins (gst-plugins-good)", ""
	}
	return pkgs[0], cmd
}

// wkMediaHint is the banner the Browser view keeps while web video can't fully work, and the
// command that fixes it ("" when nothing is missing).
func wkMediaHint(osRelease string, m gstMedia, mutedVideo bool) (msg, cmd string) {
	if !m.Known || m.complete() {
		return "", ""
	}
	pkgs, cmd, note := gstPackages(osRelease, m)
	what := strings.Join(pkgs, ", ")
	switch {
	case !m.AudioSink && mutedVideo:
		msg = "Video plays without sound in the built-in browser: GStreamer has no audio output here."
	case !m.AudioSink:
		msg = "Video and sound are off in the built-in browser: GStreamer has no audio output here, which made pages like YouTube crash."
	default:
		msg = "Some videos won't play in the built-in browser: GStreamer is missing codecs."
	}
	msg += " Install " + what
	if cmd == "" {
		msg += " with your package manager"
	}
	msg += ", then restart Argus."
	if note != "" {
		msg += " " + note
	}
	return msg, cmd
}

// wkMutedVideoPlan decides whether video may play without sound when autoaudiosink is missing, instead
// of turning media off. WebKit's own audio mixer (WEBKIT_GST_ENABLE_AUDIO_MIXER=1) gives each player an
// interaudiosink, so WebKit's RELEASE_ASSERT(audioSink) in createAudioSink is never reached; the mixer's
// own output has no sink and stays silent. It needs GStreamer's inter (bad) and audiomixer (base)
// plugins. Off when the user set ARGUS_WK_MUTED_VIDEO=0, and after a page crashed the browser while
// it was on (the safe-graphics mark then says muted-video), so a computer where it fails falls back to
// media off on the next start.
func wkMutedVideoPlan(m gstMedia, optOut, safeMark string) bool {
	if !m.Known || m.AudioSink || !m.Mixer {
		return false
	}
	if strings.TrimSpace(optOut) == "0" {
		return false
	}
	return !strings.Contains(safeMark, "muted-video")
}
