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
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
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

// userAsksSelfStop reports whether the user's message asks for the app itself to be stopped or restarted.
func userAsksSelfStop(msg string, names []string) bool {
	m := strings.ToLower(stripAttached(msg))
	if !selfAskRe.MatchString(m) {
		return false
	}
	for _, n := range names {
		if strings.Contains(m, n) {
			return true
		}
	}
	return strings.Contains(m, "yourself") || strings.Contains(m, "your own process") || strings.Contains(m, "the app")
}

// pureSelfKill is why cmd is not run ("" when it doesn't stop the app). pid is the app's pid; names its process names.
func pureSelfKill(cmd string, pid int, names []string) string {
	c := strings.ToLower(cmd)
	if !strings.Contains(c, "kill") && !strings.Contains(c, "stop-process") && !strings.Contains(c, "spps") {
		return ""
	}
	p := strconv.Itoa(pid)
	hit := ""
	// kill [-9] <pid>, taskkill /pid <pid>, Stop-Process -Id <pid>
	if regexp.MustCompile(`\b(kill|taskkill|stop-process|spps)\b[^;&|\n]*?(^|[\s/=:-])` + p + `\b`).MatchString(c) {
		hit = "its pid " + p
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
			`\bget-process\b[^;&|\n]*?` + q + `[^;&\n]*\|\s*(stop-process|spps)\b`,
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
	return fmt.Sprintf("this command stops %s itself (%s; %s runs as pid %d), which closes the app and ends this chat mid-turn. Nothing was run. The user can quit and reopen %s themselves.", brand.NAME, hit, brand.NAME, pid, brand.NAME)
}

// lastUserLocked is the chat's newest user message, read under a.mu.
func (a *App) lastUserLocked(s *session) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return lastUserText(s.hist)
}
