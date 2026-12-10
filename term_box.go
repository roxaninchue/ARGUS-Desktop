package main

// The Linux box (term_box.go): a bot's own computer on macOS.
//
// On Linux an instance is a rootfs run under bubblewrap on this computer. macOS has no Linux kernel, so
// there the same bwrap command runs inside one small, long-lived Linux container ("argus-linux") from
// whatever container runtime the Mac already has: OrbStack, Docker Desktop or colima (all answer to
// `docker`), or Podman. Nothing else changes: the rootfs, the frozen state and the configs Argus writes
// stay in ~/.argus/desktop on the Mac, bind-mounted into the box at the same path, so every path in the
// rest of the code means the same file on both sides.
//
// What stays inside the box: each instance's /tmp (/var/argus/tmp/<instance>). Xvfb's framebuffer,
// the X socket and the launcher FIFO need a real Linux filesystem; through a shared folder the Mac would
// see stale frames. Frames come out through one persistent reader per desktop that only sends a frame
// when its checksum changed, so a still screen costs a checksum, not 3.7 MB.
//
// Battery: the box is started the first time a computer is needed and stopped by the watchdog once no
// instance is running or idle and nothing ran in it for termBoxIdleStop. Desktops are never prewarmed on
// macOS. An instance going idle pauses its processes inside the box (SIGSTOP), as on Linux.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/hidecmd"
)

const (
	termBoxName     = "argus-linux"
	termBoxLabel    = "org.argus.box"
	termBoxVersion  = "1" // bump to recreate boxes made by an older Argus
	termBoxImage    = "docker.io/library/alpine:3.20"
	termBoxTmpRoot  = "/var/argus/tmp"
	termBoxStamp    = "/usr/local/share/argus-box-ready-" + termBoxVersion
	termBoxIdleStop = 10 * time.Minute
)

// termBoxSigScript signals a process tree inside the box: every process whose command line matches the
// pattern, and all their descendants. Killing bwrap alone would leave the shell's children running.
const termBoxSigScript = `#!/bin/sh
sig="$1"; pat="$2"
[ -n "$pat" ] || exit 0
roots=$(pgrep -f -- "$pat" | grep -vx "$$")
[ -n "$roots" ] || exit 0
all="$roots"; cur="$roots"
while [ -n "$cur" ]; do
  nxt=""
  for p in $cur; do for c in $(pgrep -P "$p"); do nxt="$nxt $c"; done; done
  all="$all $nxt"; cur="$nxt"
done
[ "$sig" = KILL ] && kill -s CONT $all 2>/dev/null
kill -s "$sig" $all 2>/dev/null
exit 0
`

// termBoxFBScript answers "<path> <last-md5>" lines: S<md5> when unchanged, D<md5><12-digit size><bytes>
// when changed, E<32 zeros> when the file can't be read.
const termBoxFBScript = `while IFS=' ' read -r p last; do
  s=$(md5sum "$p" 2>/dev/null | cut -c1-32)
  if [ -z "$s" ]; then printf 'E%032d' 0
  elif [ "$s" = "$last" ]; then printf 'S%s' "$s"
  else n=$(wc -c < "$p"); printf 'D%s%012d' "$s" "$n"; head -c "$n" "$p"; fi
done`

var termBox struct {
	rtMu     sync.Mutex
	rt       string     // path of the docker or podman CLI
	rtAt     time.Time  // when rt was looked up
	ensureMu sync.Mutex // one start at a time
	mu       sync.Mutex // the fields below
	ready    bool
	readyAt  time.Time // last time the box was seen running
	lastUse  time.Time
	stopping bool
	owner    string // uid:gid bwrap runs as in the box (the owner of the shared files as the box sees them)
	session  bool   // this run of Argus has checked the box (owner, leftovers)
}

// termBoxOn: this computer runs instances in the Linux box rather than with bwrap directly.
func termBoxOn() bool { return runtime.GOOS == "darwin" && termBoxRuntime() != "" }

// termBoxRuntime is the container CLI to use, or "". Apps opened from Finder get a minimal PATH, so the
// usual install folders are searched as well.
func termBoxRuntime() string {
	if runtime.GOOS != "darwin" {
		return ""
	}
	termBox.rtMu.Lock()
	defer termBox.rtMu.Unlock()
	if termBox.rt != "" || (!termBox.rtAt.IsZero() && time.Since(termBox.rtAt) < 30*time.Second) {
		return termBox.rt
	}
	termBox.rtAt = time.Now()
	termBox.rt = termBoxFindRuntime()
	return termBox.rt
}

func termBoxFindRuntime() string {
	if c := termBoxCandidates(); len(c) > 0 {
		return c[0]
	}
	return ""
}

// termBoxCandidates lists the container CLIs on this Mac, docker first (OrbStack, colima, Docker Desktop).
func termBoxCandidates() []string {
	var out []string
	home, _ := os.UserHomeDir()
	dirs := []string{"/usr/local/bin", "/opt/homebrew/bin", "/opt/local/bin",
		filepath.Join(home, ".orbstack", "bin"), filepath.Join(home, ".rd", "bin"),
		"/Applications/Docker.app/Contents/Resources/bin", "/opt/podman/bin"}
	for _, name := range []string{"docker", "podman"} {
		if p, err := exec.LookPath(name); err == nil {
			out = append(out, p)
			continue
		}
		for _, d := range dirs {
			p := filepath.Join(d, name)
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
				out = append(out, p)
				break
			}
		}
	}
	return out
}

// termBoxEnv gives the CLI a PATH that finds its helpers (docker-credential-*, colima's lima) even when
// Argus was opened from Finder.
func termBoxEnv() []string {
	env := os.Environ()
	extra := "/usr/local/bin:/opt/homebrew/bin:/opt/podman/bin"
	if rt := termBoxRuntime(); rt != "" {
		extra = filepath.Dir(rt) + ":" + extra
	}
	for i, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			env[i] = "PATH=" + extra + ":" + strings.TrimPrefix(kv, "PATH=")
			return env
		}
	}
	return append(env, "PATH="+extra+":/usr/bin:/bin:/usr/sbin:/sbin")
}

func termBoxCLI(ctx context.Context, args ...string) *exec.Cmd {
	var cmd *exec.Cmd
	if ctx != nil {
		cmd = hidecmd.Hide(exec.CommandContext(ctx, termBoxRuntime(), args...))
	} else {
		cmd = hidecmd.Hide(exec.Command(termBoxRuntime(), args...))
	}
	cmd.Env = termBoxEnv()
	return cmd
}

// termBoxRun runs a short CLI command and returns its combined output.
func termBoxRun(ctx context.Context, timeout time.Duration, args ...string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out, err := termBoxCLI(cctx, args...).CombinedOutput()
	if cctx.Err() == context.DeadlineExceeded {
		return string(out), fmt.Errorf("%s %s timed out", filepath.Base(termBoxRuntime()), args[0])
	}
	return string(out), err
}

// termBoxShell runs sh -c script inside the box with args as $0, $1...
func termBoxShell(ctx context.Context, timeout time.Duration, script string, args ...string) (string, error) {
	return termBoxRun(ctx, timeout, append([]string{"exec", "-i", termBoxName, "sh", "-c", script}, args...)...)
}

// termBoxNotRunningHint says what to open when the runtime is installed but not answering.
func termBoxNotRunningHint() string {
	rt := termBoxRuntime()
	switch {
	case strings.Contains(rt, "orbstack"):
		return "Open OrbStack"
	case strings.Contains(rt, "Docker.app"):
		return "Open Docker Desktop"
	case strings.HasSuffix(rt, "podman"):
		return "Start Podman (podman machine start)"
	}
	return "Start OrbStack, Docker Desktop or colima (colima start)"
}

// termBoxNoRuntimeMsg is shown on a Mac with no container runtime at all.
const termBoxNoRuntimeMsg = "A bot's own computer on macOS runs in a small Linux box. Install OrbStack (lightest), colima, Docker Desktop or Podman, open it, then try again."

// termBoxEnsure starts the box (creating it the first time) and returns when bwrap is ready inside it.
func termBoxEnsure(ctx context.Context) error {
	if termBoxRuntime() == "" {
		return errors.New(termBoxNoRuntimeMsg)
	}
	termBox.ensureMu.Lock()
	defer termBox.ensureMu.Unlock()
	termBox.mu.Lock()
	termBox.lastUse = time.Now()
	fresh := termBox.ready && time.Since(termBox.readyAt) < time.Minute
	termBox.mu.Unlock()
	if fresh {
		return nil
	}
	if err := termBoxPickRuntime(ctx); err != nil {
		termBox.mu.Lock()
		termBox.ready = false
		termBox.mu.Unlock()
		return err
	}
	state, ierr := termBoxRun(ctx, 15*time.Second, "inspect", "-f", "{{.State.Running}} {{index .Config.Labels \""+termBoxLabel+"\"}}", termBoxName)
	state = strings.TrimSpace(state)
	started := false
	switch {
	case ierr == nil && state == "true "+termBoxVersion:
	case ierr == nil && state == "false "+termBoxVersion:
		if out, err := termBoxRun(ctx, 90*time.Second, "start", termBoxName); err != nil {
			return fmt.Errorf("couldn't start the Linux box: %s", termBoxFirstLine(out, err))
		}
		started = true
	case ierr == nil || strings.Contains(strings.ToLower(state), "no such"):
		// Missing, or made by an older Argus: (re)create it. Instances live on the Mac, so nothing is lost.
		_, _ = termBoxRun(ctx, 30*time.Second, "rm", "-f", termBoxName)
		root := termDesktopRoot()
		if err := os.MkdirAll(root, 0o755); err != nil {
			return err
		}
		args := []string{"run", "-d", "--name", termBoxName,
			"--label", termBoxLabel + "=" + termBoxVersion,
			"--privileged", "--init", "--network", "host",
			"-v", root + ":" + root,
			termBoxImage, "tail", "-f", "/dev/null"}
		if out, err := termBoxRun(ctx, 5*time.Minute, args...); err != nil {
			return fmt.Errorf("couldn't create the Linux box: %s", termBoxFirstLine(out, err))
		}
		started = true
	default:
		// The runtime answered but inspect failed for another reason: never remove a box we can't see.
		return fmt.Errorf("couldn't check the Linux box: %s", termBoxFirstLine(state, ierr))
	}
	if _, err := termBoxShell(ctx, 15*time.Second, "test -f "+termBoxStamp); err != nil {
		setup := "set -e; apk add --no-cache bubblewrap >/dev/null; mkdir -p " + termBoxTmpRoot + "; chmod 1777 " + termBoxTmpRoot +
			"; cat > /usr/local/bin/argus-sig; chmod 755 /usr/local/bin/argus-sig; mkdir -p /usr/local/share; touch " + termBoxStamp
		cctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		cmd := termBoxCLI(cctx, "exec", "-i", termBoxName, "sh", "-c", setup)
		cmd.Stdin = strings.NewReader(termBoxSigScript)
		out, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			return fmt.Errorf("couldn't set up the Linux box (it needs the internet the first time): %s", termBoxFirstLine(string(out), err))
		}
	}
	termBox.mu.Lock()
	firstThisRun := !termBox.session
	termBox.mu.Unlock()
	if started || firstThisRun {
		// Who owns the shared instance files as the box sees them: bwrap runs as that user, so root in an
		// instance is the files' owner, exactly as on Linux. Non-root needs unprivileged user namespaces,
		// which some VMs (Ubuntu 24.04 under colima) restrict; the box is privileged, so it lifts that in
		// its own VM.
		owner, err := termBoxShell(ctx, 15*time.Second, `stat -c %u:%g "$0"`, termLinuxFS())
		owner = strings.TrimSpace(owner)
		if err != nil || !termBoxOwnerOK(owner) {
			return fmt.Errorf("the Linux box can't see %s (share your home folder with the container runtime): %s", termLinuxFS(), termBoxFirstLine(owner, err))
		}
		// The Linux files must be the Mac's, not an empty folder: some runtimes don't share every folder,
		// or a mounted volume inside one.
		token := termBoxMarker()
		probe := filepath.Join(termLinuxFS(), ".argus-box-probe")
		if err := os.WriteFile(probe, []byte(token), 0o644); err != nil {
			return err
		}
		seen, _ := termBoxShell(ctx, 15*time.Second, `cat "$0" 2>/dev/null`, probe)
		_ = os.Remove(probe)
		if strings.TrimSpace(seen) != token {
			return fmt.Errorf("the Linux box can't see %s. Share your home folder with %s (its file-sharing settings), then try again", termLinuxFS(), filepath.Base(termBoxRuntime()))
		}
		if owner != "0:0" {
			_, _ = termBoxShell(ctx, 15*time.Second, "sysctl -w kernel.apparmor_restrict_unprivileged_userns=0 >/dev/null 2>&1; "+
				"[ \"$(cat /proc/sys/user/max_user_namespaces 2>/dev/null)\" = 0 ] && sysctl -w user.max_user_namespaces=15000 >/dev/null 2>&1; "+
				"[ -e /proc/sys/kernel/unprivileged_userns_clone ] && sysctl -w kernel.unprivileged_userns_clone=1 >/dev/null 2>&1; true")
		}
		if firstThisRun && !started {
			// Left over from an earlier run of Argus (on Linux they die with it): nothing here owns them now.
			_, _ = termBoxRun(ctx, 15*time.Second, "exec", termBoxName, "/usr/local/bin/argus-sig", "KILL", "^bwrap ")
		}
		// Every instance's /tmp starts empty, as after a reboot: no stale X locks or sockets.
		_, _ = termBoxShell(ctx, 15*time.Second, "rm -rf "+termBoxTmpRoot+"/* "+termBoxTmpRoot+"/.[!.]* 2>/dev/null; true")
		termBox.mu.Lock()
		termBox.owner, termBox.session = owner, true
		termBox.mu.Unlock()
	}
	termBox.mu.Lock()
	termBox.ready, termBox.readyAt, termBox.stopping = true, time.Now(), false
	termBox.mu.Unlock()
	return nil
}

// termBoxOwnerOK: "uid:gid", both numbers.
func termBoxOwnerOK(s string) bool {
	u, g, ok := strings.Cut(s, ":")
	if !ok {
		return false
	}
	if _, err := strconv.Atoi(u); err != nil {
		return false
	}
	_, err := strconv.Atoi(g)
	return err == nil
}

// termBoxPickRuntime keeps the runtime that answers: with both Docker and Podman installed, whichever is
// running is used.
func termBoxPickRuntime(ctx context.Context) error {
	cur := termBoxRuntime()
	out, err := termBoxRun(ctx, 20*time.Second, "info")
	if err == nil {
		return nil
	}
	for _, alt := range termBoxCandidates() {
		if alt == cur {
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		c := hidecmd.Hide(exec.CommandContext(cctx, alt, "info"))
		c.Env = termBoxEnv()
		aerr := c.Run()
		cancel()
		if aerr == nil {
			termBox.rtMu.Lock()
			termBox.rt, termBox.rtAt = alt, time.Now()
			termBox.rtMu.Unlock()
			return nil
		}
	}
	return fmt.Errorf("the container runtime isn't running. %s, then try again (%s)", termBoxNotRunningHint(), termBoxFirstLine(out, err))
}

func termBoxFirstLine(out string, err error) string {
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	if err != nil {
		return err.Error()
	}
	return "unknown error"
}

// termBoxTmpFor maps an instance's tmp folder on the Mac (…/instances/<id>/tmp) to its /tmp in the box.
func termBoxTmpFor(hostTmp string) string {
	return termBoxTmpRoot + "/" + filepath.Base(filepath.Dir(filepath.Clean(hostTmp)))
}

// termBoxPath maps a path inside an instance's tmp folder on the Mac to the same file in the box; other
// paths are shared and stay as they are.
func termBoxPath(p string) string {
	p = filepath.Clean(p)
	root := filepath.Clean(termInstancesRoot()) + string(filepath.Separator)
	if !strings.HasPrefix(p, root) {
		return p
	}
	parts := strings.SplitN(strings.TrimPrefix(p, root), string(filepath.Separator), 3)
	if len(parts) < 2 || parts[1] != "tmp" {
		return p
	}
	out := termBoxTmpRoot + "/" + parts[0]
	if len(parts) == 3 {
		out += "/" + filepath.ToSlash(parts[2])
	}
	return out
}

func termBoxMarker() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "argusrun" + hex.EncodeToString(b[:])
}

// termSandboxCommand is the command that runs bwrap with args: bwrap itself on Linux, bwrap inside the
// box on macOS. tty asks the box for a terminal (an interactive tab on a PTY). ctx may be nil.
func termSandboxCommand(ctx context.Context, tty bool, args ...string) *exec.Cmd {
	if !termBoxOn() {
		if ctx != nil {
			return hidecmd.Hide(exec.CommandContext(ctx, "bwrap", args...))
		}
		return hidecmd.Hide(exec.Command("bwrap", args...))
	}
	ectx := ctx
	if ectx == nil {
		ectx = context.Background()
	}
	termBoxTouch()
	if err := termBoxEnsure(ectx); err != nil {
		// Keep every call site the same: the command fails and says why.
		return hidecmd.Hide(exec.Command("/bin/sh", "-c", `printf '%s\n' "$0" >&2; exit 1`, err.Error()))
	}
	return termBoxCLI(ctx, termBoxExecArgs(tty, args)...)
}

// termBoxExecArgs: `<rt> exec -i [-t] argus-linux sh -c 'mkdir /tmp of the instance; exec bwrap …'`.
// A marker in bwrap's environment lets termBoxReap find the process tree later: stopping the CLI on the
// Mac doesn't stop what it started in the box.
func termBoxExecArgs(tty bool, args []string) []string {
	vmTmp := termBoxTmpRoot
	for i := 0; i+2 < len(args); i++ {
		if args[i] == "--bind" && args[i+2] == "/tmp" {
			vmTmp = args[i+1]
			break
		}
	}
	marker := termBoxMarker()
	out := []string{"exec", "-i"}
	if tty {
		out = append(out, "-t")
	}
	if u := termBoxUser(); u != "" {
		out = append(out, "-u", u)
	}
	out = append(out, termBoxName, "sh", "-c", `mkdir -p "$0" 2>/dev/null; chmod 1777 "$0" 2>/dev/null; exec bwrap "$@"`, vmTmp,
		"--setenv", "ARGUS_RUN", marker)
	return append(out, args...)
}

// termBoxUser is the -u for commands that run bwrap: the files' owner, or "" for root.
func termBoxUser() string {
	termBox.mu.Lock()
	defer termBox.mu.Unlock()
	if termBox.owner == "" || termBox.owner == "0:0" {
		return ""
	}
	return termBox.owner
}

// termBoxJobArgs is the box command for a background job (a bot's server) that a shell on the Mac runs
// and later stops by killing its process group. That can't reach into the box, so the job watches its
// stdin there: when the Mac side goes, stdin closes and the job's process tree is killed. jobShell runs
// the CLI with a stdin that stays open until the job ends (see termInstanceJobCmd).
func termBoxJobArgs(args []string) []string {
	out := termBoxExecArgs(false, args)
	for i, a := range out {
		if strings.HasPrefix(a, "mkdir -p") && i > 0 && out[i-1] == "-c" {
			out[i] = `mkdir -p "$0" 2>/dev/null; chmod 1777 "$0" 2>/dev/null; m="$3"; ` +
				`bwrap "$@" </dev/null & p=$!; ` +
				`(cat >/dev/null; /usr/local/bin/argus-sig KILL "[a]${m#a}") & w=$!; ` +
				`wait "$p"; rc=$?; kill "$w" 2>/dev/null; exit "$rc"`
			break
		}
	}
	return out
}

// termBoxReap kills, inside the box, the process tree a box command started. A no-op for anything else.
func termBoxReap(cmd *exec.Cmd) {
	if cmd == nil || !termBoxOn() {
		return
	}
	marker := termBoxMarkerOf(cmd)
	if marker == "" {
		return
	}
	go func() {
		_, _ = termBoxRun(context.Background(), 10*time.Second, "exec", termBoxName, "/usr/local/bin/argus-sig", "KILL", termBoxPattern(marker))
	}()
}

// termBoxPattern turns markers into a pgrep -f pattern that can't match argus-sig's own command line
// ("[a]rgusrun…" matches "argusrun…" but not itself).
func termBoxPattern(marks ...string) string {
	q := make([]string, 0, len(marks))
	for _, m := range marks {
		if len(m) > 1 {
			q = append(q, "["+m[:1]+"]"+m[1:])
		}
	}
	return strings.Join(q, "|")
}

// termBoxMarkerOf is the marker termBoxExecArgs put in a box command's bwrap environment, or "".
func termBoxMarkerOf(cmd *exec.Cmd) string {
	if cmd == nil {
		return ""
	}
	for i, a := range cmd.Args {
		if a == "ARGUS_RUN" && i > 0 && i+1 < len(cmd.Args) && cmd.Args[i-1] == "--setenv" {
			return cmd.Args[i+1]
		}
	}
	return ""
}

// termBoxSignalDesktop pauses (STOP) or resumes (CONT) a desktop's processes inside the box, which is
// what SIGSTOP on the Mac-side CLI processes can't do. Asynchronous: called with the manager locked.
func termBoxSignalDesktop(dp *termDesktopProc, sig string) {
	if dp == nil || !termBoxOn() {
		return
	}
	var marks []string
	for _, c := range []*exec.Cmd{dp.xvfbCmd, dp.wmCmd, dp.inputCmd} {
		if m := termBoxMarkerOf(c); m != "" {
			marks = append(marks, m)
		}
	}
	if len(marks) == 0 {
		return
	}
	pat := termBoxPattern(marks...)
	go func() {
		_, _ = termBoxRun(context.Background(), 10*time.Second, "exec", termBoxName, "/usr/local/bin/argus-sig", sig, pat)
	}()
}

// ---------- /tmp of an instance: on the Mac, it lives in the box ----------

func termTmpStat(p string) error {
	if !termBoxOn() {
		_, err := os.Stat(p)
		return err
	}
	if _, err := termBoxShell(context.Background(), 10*time.Second, `test -e "$0"`, termBoxPath(p)); err != nil {
		return os.ErrNotExist
	}
	return nil
}

func termTmpRemove(p string) {
	if !termBoxOn() {
		_ = os.Remove(p)
		return
	}
	_, _ = termBoxShell(context.Background(), 10*time.Second, `rm -f "$0"`, termBoxPath(p))
}

func termTmpRemoveAll(p string) {
	if !termBoxOn() {
		_ = os.RemoveAll(p)
		return
	}
	_, _ = termBoxShell(context.Background(), 10*time.Second, `rm -rf "$0"`, termBoxPath(p))
}

func termTmpReadFile(p string) ([]byte, error) {
	if !termBoxOn() {
		return os.ReadFile(p)
	}
	cctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var out bytes.Buffer
	cmd := termBoxCLI(cctx, "exec", termBoxName, "cat", termBoxPath(p))
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// termTmpPrep makes an instance's /tmp (world-writable, sticky) and clears what a desktop left behind.
func termTmpPrep(dir string, stale ...string) {
	if !termBoxOn() {
		_ = os.MkdirAll(dir, 0o777)
		_ = os.Chmod(dir, 0o1777)
		for _, s := range stale {
			_ = os.RemoveAll(filepath.Join(dir, s))
		}
		return
	}
	_ = termBoxEnsure(context.Background()) // the box may have been stopped while nothing ran
	own := termBoxUser()
	if own == "" {
		own = "0:0"
	}
	script := `mkdir -p "$0" && chown "$1" "$0" && chmod 1777 "$0" && cd "$0" && shift && for s in "$@"; do rm -rf -- "$s"; done`
	_, _ = termBoxShell(context.Background(), 15*time.Second, script, append([]string{termBoxPath(dir), own}, stale...)...)
}

// termTmpWriteFIFO writes one line to the launcher FIFO inside the box.
func termTmpWriteFIFO(p, line string) error {
	_, err := termBoxShell(context.Background(), 5*time.Second, `[ -p "$0" ] && printf '%s\n' "$1" > "$0"`, termBoxPath(p), line)
	return err
}

// ---------- Frames from the box ----------

// termBoxFB is one desktop's persistent framebuffer reader in the box.
type termBoxFB struct {
	mu   sync.Mutex
	cmd  *exec.Cmd
	in   io.WriteCloser
	out  *bufio.Reader
	sum  string
	last []byte
}

func (f *termBoxFB) close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closeLocked()
}

func (f *termBoxFB) closeLocked() {
	if f.in != nil {
		_ = f.in.Close()
	}
	if f.cmd != nil && f.cmd.Process != nil {
		_ = f.cmd.Process.Kill()
		_ = f.cmd.Wait()
	}
	f.cmd, f.in, f.out, f.sum = nil, nil, nil, ""
}

func (f *termBoxFB) start() error {
	cmd := termBoxCLI(nil, "exec", "-i", termBoxName, "sh", "-c", termBoxFBScript)
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	f.cmd, f.in, f.out = cmd, in, bufio.NewReaderSize(out, 1<<20)
	return nil
}

// read returns the framebuffer file at p (a path on the Mac), reusing the last copy when it is unchanged.
func (f *termBoxFB) read(p string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for attempt := 0; attempt < 2; attempt++ {
		if f.cmd == nil {
			if err := f.start(); err != nil {
				return nil, err
			}
		}
		raw, err := f.ask(termBoxPath(p))
		if err == nil {
			return raw, nil
		}
		f.closeLocked()
		if attempt == 1 {
			return nil, err
		}
	}
	return nil, errors.New("no frame")
}

func (f *termBoxFB) ask(vmPath string) ([]byte, error) {
	last := f.sum
	if last == "" || len(f.last) == 0 {
		last = "-"
	}
	if _, err := io.WriteString(f.in, vmPath+" "+last+"\n"); err != nil {
		return nil, err
	}
	head := make([]byte, 33)
	if _, err := io.ReadFull(f.out, head); err != nil {
		return nil, err
	}
	switch head[0] {
	case 'S':
		return f.last, nil
	case 'E':
		return nil, os.ErrNotExist
	case 'D':
	default:
		return nil, fmt.Errorf("bad frame reply %q", head[0])
	}
	sz := make([]byte, 12)
	if _, err := io.ReadFull(f.out, sz); err != nil {
		return nil, err
	}
	n, err := strconv.Atoi(string(sz))
	if err != nil || n < 0 || n > 256<<20 {
		return nil, fmt.Errorf("bad frame size %q", sz)
	}
	if cap(f.last) < n {
		f.last = make([]byte, n)
	}
	buf := f.last[:n]
	if _, err := io.ReadFull(f.out, buf); err != nil {
		return nil, err
	}
	f.last, f.sum = buf, string(head[1:])
	return buf, nil
}

// ---------- Battery: stop the box when nothing uses it ----------

// termBoxIdleTick stops the box once no instance is running or idle (paused processes live in it) and
// nothing ran in it for termBoxIdleStop. The next computer a bot needs starts it again.
func (a *App) termBoxIdleTick() {
	if !termBoxOn() {
		return
	}
	termBox.mu.Lock()
	idle := termBox.ready && !termBox.stopping && time.Since(termBox.lastUse) >= termBoxIdleStop
	termBox.mu.Unlock()
	if !idle {
		return
	}
	// What runs is what counts, not the saved states (they outlive a restart): desktops and tabs this run
	// started, then any bwrap left in the box (an idle instance's paused desktop, a bot's server).
	mgr := getTermMgr()
	mgr.mu.Lock()
	busy := len(mgr.desktops) > 0
	for _, ts := range mgr.tabs {
		if ts == nil {
			continue
		}
		ts.mu.Lock()
		if ts.tab.InstanceID != "" && ts.tab.Alive {
			busy = true
		}
		ts.mu.Unlock()
	}
	mgr.mu.Unlock()
	if busy {
		return
	}
	// A background job (a bot's server) may still run with no tab open.
	if out, err := termBoxShell(context.Background(), 10*time.Second, "pgrep bwrap || true"); err != nil || strings.TrimSpace(out) != "" {
		return
	}
	termBox.ensureMu.Lock()
	defer termBox.ensureMu.Unlock()
	termBox.mu.Lock()
	if time.Since(termBox.lastUse) < termBoxIdleStop { // used while we checked
		termBox.mu.Unlock()
		return
	}
	termBox.ready, termBox.stopping = false, true
	termBox.mu.Unlock()
	_, _ = termBoxRun(context.Background(), 30*time.Second, "stop", "-t", "3", termBoxName)
	termBox.mu.Lock()
	termBox.stopping = false
	termBox.mu.Unlock()
}

// termBoxTouch records that the box was used, which keeps it running.
func termBoxTouch() {
	termBox.mu.Lock()
	termBox.lastUse = time.Now()
	termBox.mu.Unlock()
}

// termBoxBootReader is the desktop whose reader a boot-time frame read uses: the desktop itself on macOS
// (so the frame comes through its persistent reader), nil elsewhere (a plain file read, as before).
func termBoxBootReader(dp *termDesktopProc) *termDesktopProc {
	if termBoxOn() {
		return dp
	}
	return nil
}

// termBoxTabBusy: an instance's terminal tab has a command running (the shell has children in the box).
// On the Mac the tab's foreground process is the container CLI, so the PTY can't tell.
func termBoxTabBusy(cmd *exec.Cmd) bool {
	m := termBoxMarkerOf(cmd)
	if m == "" {
		return false
	}
	script := `for r in $(pgrep -f -- "$0"); do for sh in $(pgrep -P "$r"); do pgrep -P "$sh" >/dev/null && echo busy; done; done; true`
	out, err := termBoxShell(context.Background(), 10*time.Second, script, termBoxPattern(m))
	return err != nil || strings.Contains(out, "busy") // unsure counts as busy: never freeze a running build
}

// termBoxShutdown, when Argus quits: end everything in the box and stop it (on Linux, --die-with-parent
// does this). Bounded so quitting never hangs.
func termBoxShutdown() {
	if !termBoxOn() {
		return
	}
	termBox.mu.Lock()
	ready := termBox.ready
	termBox.mu.Unlock()
	if !ready {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	_, _ = termBoxRun(ctx, 3*time.Second, "exec", termBoxName, "/usr/local/bin/argus-sig", "KILL", "^bwrap ")
	_, _ = termBoxRun(ctx, 5*time.Second, "stop", "-t", "1", termBoxName)
}

// ---------- Reaching a port inside the box ----------

// termBoxDial connects to addr (127.0.0.1:port) inside the box through the container CLI: Chromium's
// DevTools port in an instance is on the box's localhost, which Docker Desktop and Podman don't forward
// to the Mac. The returned conn is one end of a net.Pipe, so deadlines work as usual.
func termBoxDial(ctx context.Context, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if host == "localhost" {
		host = "127.0.0.1"
	}
	if _, err := strconv.Atoi(port); err != nil {
		return nil, fmt.Errorf("bad port %q", port)
	}
	if err := termBoxEnsure(ctx); err != nil {
		return nil, err
	}
	cmd := termBoxCLI(nil, "exec", "-i", termBoxName, "nc", host, port)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	mine, theirs := net.Pipe()
	var once sync.Once
	end := func() {
		once.Do(func() {
			_ = theirs.Close()
			_ = stdin.Close()
			_ = cmd.Process.Kill()
			go func() { _ = cmd.Wait() }()
		})
	}
	go func() { _, _ = io.Copy(stdin, theirs); end() }()
	go func() { _, _ = io.Copy(theirs, stdout); end() }()
	return mine, nil
}

// deskDialContext dials like net.Dialer, except that on the Mac a loopback address means the box's.
func deskDialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	if termBoxOn() {
		if host, _, err := net.SplitHostPort(addr); err == nil && (host == "127.0.0.1" || host == "localhost" || host == "::1") {
			return termBoxDial(ctx, addr)
		}
	}
	var d net.Dialer
	return d.DialContext(ctx, network, addr)
}
