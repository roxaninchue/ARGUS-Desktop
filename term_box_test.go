package main

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// An instance's /tmp on the Mac maps to its /tmp in the Linux box; every other path is shared as is.
func TestTermBoxPath(t *testing.T) {
	inst := termInstanceDir("alpine-1")
	for in, want := range map[string]string{
		filepath.Join(inst, "tmp"):                          "/var/argus/tmp/alpine-1",
		filepath.Join(inst, "tmp", "Xvfb_screen0"):          "/var/argus/tmp/alpine-1/Xvfb_screen0",
		filepath.Join(inst, "tmp", ".X11-unix", "X31"):      "/var/argus/tmp/alpine-1/.X11-unix/X31",
		filepath.Join(inst, "rootfs", "root"):               filepath.Join(inst, "rootfs", "root"),
		filepath.Join(inst, "frozen", "last_frame.jpg"):     filepath.Join(inst, "frozen", "last_frame.jpg"),
		filepath.Join(termDesktopRoot(), "linux", "alpine"): filepath.Join(termDesktopRoot(), "linux", "alpine"),
	} {
		if got := termBoxPath(in); got != want {
			t.Errorf("termBoxPath(%q) = %q, want %q", in, got, want)
		}
	}
	if got := termBoxTmpFor(termInstanceTmp("ubuntu-2")); got != "/var/argus/tmp/ubuntu-2" {
		t.Errorf("termBoxTmpFor = %q", got)
	}
}

// The box command makes the instance's /tmp, runs bwrap with the caller's args unchanged, and carries a
// marker that termBoxReap can find in the command's own args.
func TestTermBoxExecArgs(t *testing.T) {
	args := []string{"--bind", "/r", "/", "--bind", "/var/argus/tmp/alpine-1", "/tmp", "/bin/sh", "-c", "echo hi"}
	out := termBoxExecArgs(true, args)
	if out[0] != "exec" || out[1] != "-i" || out[2] != "-t" || out[3] != termBoxName {
		t.Fatalf("prefix %q", out[:4])
	}
	if out[7] != "/var/argus/tmp/alpine-1" {
		t.Fatalf("tmp for mkdir = %q", out[7])
	}
	if !strings.HasSuffix(strings.Join(out, "\x00"), strings.Join(args, "\x00")) {
		t.Fatal("bwrap args changed")
	}
	cmdArgs := append([]string{"docker"}, out...)
	m := ""
	for i, a := range cmdArgs {
		if a == "ARGUS_RUN" {
			m = cmdArgs[i+1]
		}
	}
	if !strings.HasPrefix(m, "argusrun") || len(m) != len("argusrun")+16 {
		t.Fatalf("marker %q", m)
	}
	if termBoxExecArgs(false, args)[2] == "-t" {
		t.Fatal("no tty asked, -t given")
	}
}

// The kill pattern matches the command it is for, and never argus-sig's own command line.
func TestTermBoxPattern(t *testing.T) {
	a, b := termBoxMarker(), termBoxMarker()
	re := regexp.MustCompile(termBoxPattern(a, b))
	if !re.MatchString("bwrap --setenv ARGUS_RUN "+a+" --bind /r /") || !re.MatchString("x "+b) {
		t.Fatal("pattern misses its commands")
	}
	if re.MatchString("/bin/sh /usr/local/bin/argus-sig KILL " + termBoxPattern(a, b)) {
		t.Fatal("pattern matches argus-sig itself")
	}
	if re.MatchString("bwrap --setenv ARGUS_RUN " + termBoxMarker()) {
		t.Fatal("pattern matches another command")
	}
}

// A background job's box script finds its marker as $3 (after vmTmp as $0 and --setenv ARGUS_RUN).
func TestTermBoxJobArgs(t *testing.T) {
	args := []string{"--bind", "/r", "/", "--bind", "/var/argus/tmp/a-1", "/tmp", "/bin/sh", "-c", "serve"}
	out := termBoxJobArgs(args)
	i := 0
	for i < len(out) && out[i] != "-c" {
		i++
	}
	if i+5 >= len(out) || !strings.Contains(out[i+1], `m="$3"`) || out[i+2] != "/var/argus/tmp/a-1" ||
		out[i+3] != "--setenv" || out[i+4] != "ARGUS_RUN" || !strings.HasPrefix(out[i+5], "argusrun") {
		t.Fatalf("job args %q", out)
	}
}
