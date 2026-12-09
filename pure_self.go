package main

// Unreleased (the owner, 9 Dec 2026: "it doesn't seem to be aware it is Argus-desktop and suggests killing its own
// process like it's stating the weather"). Two parts:
//   - pureSelfLine: the system line says, as facts, that the app is a process on this computer (its pid and program),
//     that stopping it ends the chat mid-turn, and, when the working folder is the app's own source, that too.
//   - pureSelfKill: a run_shell command that would stop the app itself (kill <its pid>, pkill/killall/taskkill/
//     Stop-Process on its name, pgrep … | xargs kill) is not run unless the user's newest message asks for Argus to be
//     stopped, restarted or quit. Killing it cuts the turn off with nothing reported back.

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/hidecmd"
)

const selfModule = "github.com/lacksonkapapahue/argus-desktop"

// selfNames are the process names that mean this app: its program's name (without .exe) and the brand.
func selfNames() []string {
	names := []string{strings.ToLower(brand.NAME)}
	if exe, err := os.Executable(); err == nil {
		b := strings.ToLower(strings.TrimSuffix(filepath.Base(exe), filepath.Ext(exe)))
		if b != "" && b != names[0] && !strings.Contains(b, names[0]) {
			names = append(names, b)
		}
	}
	return names
}

// isSelfSource reports whether dir is (inside) this app's own source tree: a go.mod above it names selfModule.
func isSelfSource(dir string) bool {
	for d, i := dir, 0; d != "" && i < 8; d, i = filepath.Dir(d), i+1 {
		f, err := os.Open(filepath.Join(d, "go.mod"))
		if err == nil {
			sc := bufio.NewScanner(f)
			first := ""
			if sc.Scan() {
				first = sc.Text()
			}
			f.Close()
			return strings.TrimSpace(strings.TrimPrefix(first, "module")) == selfModule
		}
		if filepath.Dir(d) == d {
			break
		}
	}
	return false
}

// pureSelfLine is the fact sentence about the app's own process ("" when the turn sends no shell).
func pureSelfLine(dir string, shell bool) string {
	if !shell {
		return ""
	}
	prog := "this program"
	if exe, err := os.Executable(); err == nil {
		prog = filepath.Base(exe)
	}
	l := fmt.Sprintf(" %s is itself a process on this computer: %s, pid %d (parent pid %d). Stopping or killing that process, or the dev server that launched it, closes the app and ends this chat mid-turn with nothing reported back; a rebuild of the app shows up after the user restarts it.",
		brand.NAME, prog, os.Getpid(), os.Getppid())
	if dir != "" && isSelfSource(dir) {
		l += " The working folder is " + brand.NAME + " Desktop's own source code: the app running this chat is built from it."
	}
	return l
}

var selfAskRe = regexp.MustCompile(`(?i)\b(kill|restart|relaunch|reopen|quit|close|exit|stop|shut ?down|reload)\b`)

// selfTargetRe is what in a message names Argus Desktop itself. Unreleased (review, 9 Dec 2026): a bare "argus" or
// "the app" was enough, so "stop the argus-agent container", "restart argus-cli's dev server" or "fix the close
// button in the app" unlocked a kill. "argus" now counts only on its own (not argus-cli, argus agent, …).
var selfTargetRe = regexp.MustCompile(`(?i)\b(yourself|your own process|your process|this app|argus[ -]?desktop|blaze[ -]?desktop|argus)\b`)

// selfSiblingRe catches "argus" followed by a sibling product, which selfTargetRe's optional tail lets through.
var selfSiblingRe = regexp.MustCompile(`(?i)\bargus(?:\s+|-)(?:cli|agent|mobile|site|connect|drive|vault|film|launcher|media|gateway|cloud|web|server)\b`)

// userAsksSelfStop reports whether the user's message asks for Argus Desktop itself to be stopped or restarted.
func userAsksSelfStop(msg string, names []string) bool {
	m := stripAttached(msg)
	if !selfAskRe.MatchString(m) {
		return false
	}
	lm := strings.ToLower(m)
	for _, n := range names {
		if n != strings.ToLower(brand.NAME) && strings.Contains(lm, n) { // the program's own name (argus-desktop.exe)
			return true
		}
	}
	for _, loc := range selfTargetRe.FindAllStringIndex(m, -1) {
		hit := m[loc[0]:]
		if selfSiblingRe.MatchString(hit) && selfSiblingRe.FindStringIndex(hit)[0] == 0 {
			continue // argus-cli, argus agent, …: another program
		}
		return true
	}
	return false
}

var (
	selfKillWord = regexp.MustCompile(`(?i)kill|stop-process|\bspps\b|\bfuser\b|\bquit\b`)
	// kill 0 / kill -9 -1 / kill -- -1: the shell's whole process group or every process of the user, Argus included.
	selfKillAllRe = regexp.MustCompile(`(?i)\bkill\b(\s+-(\w+|-))*\s+(0|-1)\b`)
	// lsof -ti :34115 | xargs kill, fuser -k 34115/tcp, npx kill-port 34115: whatever holds a port.
	selfPortRe = regexp.MustCompile(`(?i)(\blsof\b[^;&\n]*?:(\d{2,5})\b[^;&\n]*\|\s*(xargs\s+)?(-\S+\s+)*kill\b|\bfuser\b[^;&|\n]*?-\w*k\w*[^;&|\n]*?\b(\d{2,5})(/tcp|/udp)?\b|\bkill-port\b\s+(\d{2,5})|\bkill\b[^;&|\n]*\$\(\s*lsof\b[^)]*?:(\d{2,5})\b)`)
)

// pureSelfKill is why cmd is not run ("" when it doesn't stop the app). pids are the app's pid and the pid of the
// process that launched it when that is worth guarding (wails dev); names its process names; ports what they listen on.
func pureSelfKill(cmd string, pids []int, names []string, ports []int) string {
	c := strings.ToLower(cmd)
	if !selfKillWord.MatchString(c) {
		return ""
	}
	pid := pids[0]
	hit := ""
	// kill [-9] <pid>, taskkill /pid <pid>, Stop-Process -Id <pid>, os.kill(<pid>, …), process.kill(<pid>)
	for i, p := range pids {
		if p <= 1 {
			continue
		}
		ps := strconv.Itoa(p)
		if regexp.MustCompile(`\b(kill|taskkill|stop-process|spps)\b[^;&|\n]*?(^|[\s/=:(,-])` + ps + `\b`).MatchString(c) {
			hit = "its pid " + ps
			if i > 0 {
				hit = "pid " + ps + ", the process that launched it"
			}
			break
		}
	}
	if hit == "" && selfKillAllRe.MatchString(c) {
		hit = "every process in its group"
	}
	if hit == "" {
		for _, m := range selfPortRe.FindAllStringSubmatch(c, -1) {
			for _, g := range []string{m[2], m[5], m[7], m[8]} {
				if n, err := strconv.Atoi(g); err == nil {
					for _, p := range ports {
						if p == n {
							hit = "port " + g + ", which it listens on"
						}
					}
				}
			}
		}
	}
	all := append(append([]string{}, names...), "wails")
	for _, n := range all {
		if hit != "" {
			break
		}
		q := regexp.QuoteMeta(n)
		for _, re := range []string{
			`\b(pkill|killall)\b[^;&|\n]*?\S*` + q,
			`\btaskkill\b[^;&|\n]*?/im\s+"?\S*` + q,
			`\b(stop-process|spps)\b[^;&|\n]*?-(name|processname)\s+"?\S*` + q,
			`\b(pgrep|pidof|ps)\b[^;&|\n]*?` + q + `[^;&\n]*\|\s*(xargs\s+)?(-\S+\s+)*kill\b`,
			`\bkill\b[^;&|\n]*?\$\(\s*(pgrep|pidof)\b[^)]*` + q,
			`\bkill\b[^;&|\n]*?\$\(\s*cat\b[^)]*` + q + `[^)]*\.pid`,
			`\bget-process\b[^;&|\n]*?` + q + `[^;&\n]*\|\s*(stop-process|spps)\b`,
			`\bquit\s+app(lication)?\s+\\?["']?` + q,
			`\btell\s+app(lication)?\s+\\?["']?` + q + `[^\n]*\bto\s+quit\b`,
		} {
			if regexp.MustCompile(re).MatchString(c) {
				hit = "processes named " + strconv.Quote(n)
				break
			}
		}
	}
	if hit == "" {
		return ""
	}
	return fmt.Sprintf("this command stops %s itself (%s; %s runs as pid %d), which closes the app and ends this chat mid-turn. Nothing was run. The user can quit and reopen %s themselves; in %s Desktop's own source, %s hands the work to %s CLI in its own terminal, which outlives the app.", brand.NAME, hit, brand.NAME, pid, brand.NAME, brand.NAME, pureToCLIName, brand.NAME)
}

// selfPids is this app's pid, then its parent's when that parent is a dev launcher worth guarding (wails dev, go run):
// killing it ends the app too. A parent of 1 (or a desktop shell, launchd, explorer) is left out.
func selfPids() []int {
	pids := []int{os.Getpid()}
	if pp := os.Getppid(); pp > 1 && devParent(pp) {
		pids = append(pids, pp)
	}
	return pids
}

// selfKillHeld is why a command (run_shell's, or run_code's source) is not run because it stops this app, or "".
// Only the turn's own opening message unlocks it, never a message that joined the turn mid-run.
func (a *App) selfKillHeld(s *session, cmd string) string {
	names := selfNames()
	var ports []int
	if selfPortRe.MatchString(strings.ToLower(cmd)) {
		ports = selfPorts() // only a port kill pays for the lookup
	}
	why := pureSelfKill(cmd, selfPids(), names, ports)
	if why == "" || userAsksSelfStop(a.turnAsk(s), names) {
		return ""
	}
	return why
}

// turnAsk is the message that started s's current turn: the newest user message before any that joined it mid-run.
func (a *App) turnAsk(s *session) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	skip := s.steer.joined
	for i := len(s.hist) - 1; i >= 0; i-- {
		if s.hist[i].Role != "user" {
			continue
		}
		if skip > 0 {
			skip--
			continue
		}
		return s.hist[i].Content
	}
	return ""
}

var (
	devParentOnce sync.Once
	devParentIs   bool
)

// devParent reports whether pid (this app's parent) is a dev launcher whose death takes the app with it.
func devParent(pid int) bool {
	devParentOnce.Do(func() { devParentIs = isDevLauncher(procName(pid)) })
	return devParentIs
}

func isDevLauncher(name string) bool {
	n := strings.ToLower(strings.TrimSuffix(filepath.Base(strings.TrimSpace(name)), ".exe"))
	for _, d := range []string{"wails", "go", "node", "npm", "air", "make", "task"} {
		if n == d || strings.HasPrefix(n, d+"-") || strings.HasPrefix(n, d+"3") {
			return true
		}
	}
	return false
}

// procName is pid's program name, "" when it can't be read.
func procName(pid int) string {
	p := strconv.Itoa(pid)
	if runtime.GOOS == "windows" {
		out, err := hidecmd.Hide(exec.Command("tasklist", "/FI", "PID eq "+p, "/FO", "CSV", "/NH")).Output()
		if err != nil {
			return ""
		}
		f := strings.SplitN(string(out), ",", 2)[0]
		return strings.Trim(strings.TrimSpace(f), `"`)
	}
	if b, err := os.ReadFile("/proc/" + p + "/comm"); err == nil {
		return strings.TrimSpace(string(b))
	}
	out, err := hidecmd.Hide(exec.Command("ps", "-o", "comm=", "-p", p)).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

var listenRe = regexp.MustCompile(`:(\d{2,5})\s*$`)

// selfPorts is the TCP ports this app (or its dev launcher) listens on, best effort.
func selfPorts() []int {
	pids := selfPids()
	var out []byte
	if runtime.GOOS == "windows" {
		out, _ = hidecmd.Hide(exec.Command("netstat", "-ano", "-p", "TCP")).Output()
	} else {
		ps := make([]string, len(pids))
		for i, p := range pids {
			ps[i] = strconv.Itoa(p)
		}
		out, _ = hidecmd.Hide(exec.Command("lsof", "-nP", "-a", "-p", strings.Join(ps, ","), "-iTCP", "-sTCP:LISTEN", "-Fn")).Output()
	}
	return parsePorts(string(out), pids, runtime.GOOS == "windows")
}

// parsePorts reads listening ports from lsof -Fn output (n lines) or, on Windows, netstat -ano rows owned by pids.
func parsePorts(out string, pids []int, netstat bool) []int {
	var ports []int
	seen := map[int]bool{}
	add := func(s string) {
		if n, err := strconv.Atoi(s); err == nil && !seen[n] {
			seen[n] = true
			ports = append(ports, n)
		}
	}
	for _, ln := range strings.Split(out, "\n") {
		ln = strings.TrimSpace(ln)
		if netstat {
			f := strings.Fields(ln)
			if len(f) < 5 || !strings.EqualFold(f[3], "LISTENING") {
				continue
			}
			for _, p := range pids {
				if f[4] == strconv.Itoa(p) {
					if m := listenRe.FindStringSubmatch(f[1]); m != nil {
						add(m[1])
					}
				}
			}
			continue
		}
		if strings.HasPrefix(ln, "n") {
			if m := listenRe.FindStringSubmatch(ln); m != nil {
				add(m[1])
			}
		}
	}
	return ports
}
