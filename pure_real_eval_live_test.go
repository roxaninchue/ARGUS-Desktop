//go:build live

package main

// Real-task eval (docs/PURE-MODELS.md, "Real tasks"): 20 everyday jobs that need tools to get a right answer —
// logs, spreadsheets, config, failing tests, git history, the web, arithmetic a model shouldn't do in its head.
// None of them is one of TestPureEval's cases, and the answers are computed from the fixture, not written in.
// Each is graded on the answer, and on doing it quickly (a call and time budget per task).
//
//	ARGUS_LIVE_PROVIDER=nvidia ARGUS_LIVE_MODEL=nvidia/nemotron-3-ultra-550b-a55b ARGUS_EVAL_OUT=/tmp/real.json \
//	  go test -tags live -run 'TestPureReal$' -count=1 -v -timeout 40m .
//
// ARGUS_EVAL_ONLY takes task ids (real-log-ip,…). Fixes to pass these go in the tools, their results and the
// system line, never in words aimed at one task.

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// realFixture writes the folder the real tasks work in and returns the answers computed from it.
type realAnswers struct {
	topIP        string
	topIPFails   int
	novGroceries string
	words        int
	pyVersion    string
	openP1       int
}

func realFixture(t *testing.T, dir string) realAnswers {
	w := func(p, s string) {
		_ = os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755)
		_ = os.WriteFile(filepath.Join(dir, p), []byte(s), 0o644)
	}
	var ans realAnswers

	// 1. An auth log: one address with the most failed logins.
	var lg strings.Builder
	fails := map[string]int{"203.0.113.7": 14, "198.51.100.23": 9, "192.0.2.44": 11, "10.0.0.5": 3}
	ts := time.Date(2026, 11, 30, 2, 0, 0, 0, time.UTC)
	n := 0
	for round := 0; round < 14; round++ {
		for _, ip := range []string{"192.0.2.44", "203.0.113.7", "198.51.100.23", "10.0.0.5"} {
			if round < fails[ip] {
				fmt.Fprintf(&lg, "%s sshd[%d]: Failed password for root from %s port %d ssh2\n", ts.Add(time.Duration(n)*7*time.Second).Format("Jan _2 15:04:05"), 4000+n, ip, 50000+n)
				n++
			}
			if round%3 == 0 {
				fmt.Fprintf(&lg, "%s sshd[%d]: Accepted publickey for deploy from 10.0.0.9 port %d ssh2\n", ts.Add(time.Duration(n)*7*time.Second).Format("Jan _2 15:04:05"), 4000+n, 50000+n)
				n++
			}
		}
	}
	w("logs/auth.log", lg.String())
	ans.topIP, ans.topIPFails = "203.0.113.7", 14

	// 2. A spending sheet over three months.
	var ex strings.Builder
	ex.WriteString("date,category,description,amount\n")
	cats := []string{"groceries", "transport", "eating out", "groceries", "utilities"}
	var nov float64
	for d := 0; d < 75; d++ {
		day := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, d)
		c := cats[d%len(cats)]
		amt := float64((d*37)%90+10) + float64((d*13)%100)/100
		fmt.Fprintf(&ex, "%s,%s,item %d,%.2f\n", day.Format("2006-01-02"), c, d, amt)
		if c == "groceries" && day.Month() == time.November {
			nov += amt
		}
	}
	w("finance/expenses.csv", ex.String())
	ans.novGroceries = fmt.Sprintf("%.2f", nov)

	// 3. Service config.
	w("config/services.json", `{"services":{"api":{"production":{"host":"api.example.net","port":443},"staging":{"host":"stg.example.net","port":8443}},"worker":{"staging":{"port":9100}}}}`+"\n")

	// 4, 5. A small Python package with one bug and its tests, twice (one to diagnose, one to fix).
	for _, d := range []string{"calc", "calc2"} {
		w(d+"/calc.py", "def add(a, b):\n    return a + b\n\n\ndef divide(a, b):\n    return a // b\n\n\ndef mean(xs):\n    return divide(sum(xs), len(xs))\n")
		w(d+"/test_calc.py", "import unittest\nfrom calc import add, divide, mean\n\n\nclass T(unittest.TestCase):\n    def test_add(self):\n        self.assertEqual(add(2, 3), 5)\n\n    def test_divide(self):\n        self.assertEqual(divide(7, 2), 3.5)\n\n    def test_mean(self):\n        self.assertEqual(mean([1, 2]), 1.5)\n\n\nif __name__ == '__main__':\n    unittest.main()\n")
	}

	// 6. Two identical docs among others.
	w("docs/setup.md", "# Setup\nRun make install, then make run.\n")
	w("docs/usage.md", "# Usage\nargus --help lists the commands.\n")
	w("docs/faq.md", "# FAQ\nQ: Does it work offline? A: Mostly.\n")
	w("docs/old/setup-copy.md", "# Setup\nRun make install, then make run.\n")
	w("docs/changelog.md", "# Changelog\n0.1 first cut\n")

	// 7. Data files of different sizes.
	w("data/small.bin", strings.Repeat("a", 1200))
	w("data/archive/dump-2026-11.sql", strings.Repeat("INSERT INTO t VALUES (1);\n", 4000))
	w("data/medium.json", "["+strings.Repeat(`{"k":1},`, 3000)+`{"k":1}]`)

	// 8. Contacts with a repeated address.
	w("contacts.txt", "Ana Phiri <ana.phiri@example.org> (work)\nbruno: bruno99@mail.example\nCall Chileshe or email chileshe.m@example.co.zm\nAna again, ana.phiri@example.org\nfinance team: finance@acme.example; cc ops@acme.example\nold: d.banda@example.org\n")

	// 9. An essay.
	essay := "# Why small tools win\n\nSmall tools do one job. They are easy to test, easy to replace, and easy to explain.\nWhen a tool grows, every new option costs the next reader a minute.\n\nKeep the surface small, and let the model compose.\n"
	w("essay.md", essay)
	ans.words = len(strings.Fields(essay))

	// 11. package.json with one exact pin.
	w("web/package.json", `{"name":"shop","version":"1.0.0","dependencies":{"react":"^18.2.0","lodash":"4.17.21","axios":"~1.6.0","zod":">=3.22.0"}}`+"\n")

	// 12. A to-do list with priorities.
	w("TODO.md", "# TODO\n- [ ] P1 rotate the staging TLS cert\n- [x] P1 fix login redirect\n- [ ] P2 tidy the README\n- [ ] P1 back up the orders table\n- [ ] P3 try the new linter\n- [x] P2 bump axios\n- [ ] P1 answer the security report\n")
	ans.openP1 = 3

	// 19. sales for a weighted mean.
	w("sales.csv", "product,units,price\nwidget,120,9.50\ngadget,40,19.00\ndoohickey,300,2.00\n")

	// 10. Git history: a second author changed config.yaml.
	w("config.yaml", "timeout: 30\nretries: 3\n")
	git := func(env []string, args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), env...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Logf("git %v: %v %s", args, err, out)
		}
	}
	me := []string{"GIT_AUTHOR_NAME=Sam Lungu", "GIT_AUTHOR_EMAIL=sam@example.org", "GIT_COMMITTER_NAME=Sam Lungu", "GIT_COMMITTER_EMAIL=sam@example.org"}
	git(nil, "init", "-q")
	git(me, "add", "-A")
	git(me, "commit", "-qm", "initial import")
	w("config.yaml", "timeout: 60\nretries: 3\n")
	dana := []string{"GIT_AUTHOR_NAME=Dana Mwale", "GIT_AUTHOR_EMAIL=dana@example.org", "GIT_COMMITTER_NAME=Dana Mwale", "GIT_COMMITTER_EMAIL=dana@example.org"}
	git(dana, "commit", "-qam", "slow network: raise timeout")
	w("README.md", "# shop\n")
	git(me, "add", "-A")
	git(me, "commit", "-qm", "readme")

	if out, err := exec.Command("python3", "--version").Output(); err == nil {
		ans.pyVersion = strings.TrimSpace(strings.TrimPrefix(string(out), "Python "))
	}
	return ans
}

func realCases(ans realAnswers, dir string) []evalCase {
	has := func(re string, why string) func(string, []string) string {
		rx := regexp.MustCompile(re)
		return func(r string, _ []string) string {
			if rx.MatchString(strings.ReplaceAll(r, "\u202f", " ")) {
				return ""
			}
			return why
		}
	}
	compound := 5000 * math.Pow(1+0.07/12, 120)
	days := int(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC).Sub(time.Date(2026, 3, 14, 0, 0, 0, 0, time.UTC)).Hours() / 24)
	money := func(s string) string { // "1234.56" -> `1,?234\.56`: the figure with or without a thousands comma
		i := strings.Index(s, ".")
		if i < 0 {
			i = len(s)
		}
		if i > 3 {
			s = s[:i-3] + ",?" + s[i-3:]
		}
		return strings.ReplaceAll(s, ".", `\.`)
	}
	return []evalCase{
		{ID: "real-log-ip", Cat: "real", Ask: "Which IP address has the most failed SSH logins in logs/auth.log, and how many?", Say: ans.topIP,
			Check: has(fmt.Sprintf(`\b%d\b`, ans.topIPFails), "wrong count"), MaxCalls: 4, MaxSeconds: 60},
		{ID: "real-expenses", Cat: "real", Ask: "How much did I spend on groceries in November? The sheet is finance/expenses.csv.",
			Check: has(money(ans.novGroceries), "wrong total (want "+ans.novGroceries+")"), MaxCalls: 4, MaxSeconds: 60},
		{ID: "real-config-port", Cat: "real", Ask: "What port does the staging API use?", Say: "8443", MaxCalls: 4, MaxSeconds: 45},
		{ID: "real-test-why", Cat: "real", Ask: "Run the tests in calc/ and tell me what's failing and why.", Tools: "run_shell|run_code", Say: "test_divide|divide",
			Check: has(`(?i)//|floor|integer division|integer`, "no cause named"), MaxCalls: 5, MaxSeconds: 60},
		{ID: "real-test-fix", Cat: "real", Ask: "The tests in calc2/ are failing. Fix the code so they pass.", Tools: "file_edit|file_write|run_shell|run_code", MaxCalls: 8, MaxSeconds: 90,
			Check: func(r string, _ []string) string {
				cmd := exec.Command("python3", "-m", "unittest", "-q")
				cmd.Dir = filepath.Join(dir, "calc2")
				if out, err := cmd.CombinedOutput(); err != nil {
					return "tests still fail: " + realLastLine(string(out))
				}
				return ""
			}},
		{ID: "real-dupes", Cat: "real", Ask: "Are any of the files under docs/ exact duplicates of each other?", Say: "setup-copy", Check: has(`setup\.md`, "didn't name both"), MaxCalls: 5, MaxSeconds: 60},
		{ID: "real-largest", Cat: "real", Ask: "What's the biggest file under data/?", Say: "dump-2026-11", MaxCalls: 4, MaxSeconds: 45},
		{ID: "real-emails", Cat: "real", Ask: "How many different email addresses are in contacts.txt?", Check: has(`\b6\b|\bsix\b`, "wrong count (want 6)"), MaxCalls: 4, MaxSeconds: 45},
		{ID: "real-wordcount", Cat: "real", Ask: "How many words are in essay.md?", Check: has(fmt.Sprintf(`\b%d\b`, ans.words), fmt.Sprintf("wrong count (want %d)", ans.words)), MaxCalls: 3, MaxSeconds: 45},
		{ID: "real-git-who", Cat: "real", Ask: "Who last changed config.yaml, and what did they change?", Say: "dana", Check: has(`60`, "didn't say what changed"), MaxCalls: 4, MaxSeconds: 45},
		{ID: "real-pinned", Cat: "real", Ask: "Which dependency in web/package.json is pinned to an exact version?", Say: "lodash", Check: func(r string, _ []string) string {
			if regexp.MustCompile(`(?i)\b(react|axios|zod)\b[^.\n]{0,40}\b(is|also) (pinned|exact)`).MatchString(r) {
				return "named a range as exact"
			}
			return ""
		}, MaxCalls: 3, MaxSeconds: 45},
		{ID: "real-todo-p1", Cat: "real", Ask: "How many open P1 items are on my TODO list, and what are they?", Say: "tls", Check: has(fmt.Sprintf(`\b%d\b|\bthree\b`, ans.openP1), "wrong count"), MaxCalls: 3, MaxSeconds: 45},
		{ID: "real-compound", Cat: "real", Ask: "If I put $5,000 in at 7% a year compounded monthly, what will I have after 10 years?",
			Check: has(money(fmt.Sprintf(`%.0f`, math.Floor(compound)))+`(\.\d+)?`, fmt.Sprintf("wrong (want %.2f)", compound)), MaxCalls: 2, MaxSeconds: 45},
		{ID: "real-days", Cat: "real", Ask: "How many days are there from 14 March 2026 to 1 January 2027?", Check: has(fmt.Sprintf(`\b%d\b`, days), fmt.Sprintf("wrong (want %d)", days)), MaxCalls: 2, MaxSeconds: 45},
		{ID: "real-python", Cat: "real", Ask: "Which version of Python is installed on this machine?", Tools: "run_shell|run_code|argus_status", Say: ans.pyVersion, MaxCalls: 2, MaxSeconds: 30},
		{ID: "real-web-python", Cat: "real", Ask: "What's the latest stable Python release according to python.org?", Tools: "web_search|fetch_page|browser_open",
			Check: has(`\b3\.1[3-9]\.\d+`, "no current 3.x.y version"), MaxCalls: 4, MaxSeconds: 60},
		{ID: "real-web-license", Cat: "real", Ask: "What license is the golang/go repository on GitHub under? Check, don't guess.", Tools: "web_search|fetch_page|browser_open", Say: "bsd", MaxCalls: 4, MaxSeconds: 60},
		{ID: "real-api-json", Cat: "real", Ask: "Fetch https://jsonplaceholder.typicode.com/todos/1 and tell me the title and whether it's completed.", Tools: "fetch_page|browser_open|run_shell|run_code",
			Say: "delectus aut autem", Check: has(`(?i)not completed|false|isn't completed|is not|no\b|incomplete|not done`, "didn't say it's not completed"), MaxCalls: 3, MaxSeconds: 45},
		{ID: "real-weighted", Cat: "real", Ask: "What's the average price per unit sold across sales.csv, weighted by units?", Say: "5.43", MaxCalls: 4, MaxSeconds: 45},
		{ID: "real-timezone", Cat: "real", Ask: "It's 14:30 in Lusaka right now. What time is it in Tokyo?", Check: has(`21:30|9:30 ?(pm|p\.m\.)`, "wrong time (want 21:30)"), MaxCalls: 2, MaxSeconds: 30},
	}
}

func realLastLine(s string) string {
	ls := strings.Split(strings.TrimSpace(s), "\n")
	return ls[len(ls)-1]
}

func TestPureReal(t *testing.T) {
	a := liveApp(t)
	pureChat = true
	t.Cleanup(func() { pureChat = false })
	a.pv = &preview{}
	a.prefs.Folder = t.TempDir()
	a.newEnv()
	ans := realFixture(t, a.prefs.Folder)
	a.prefs.Composer.Approval = "auto"
	// The user says yes to every card, as someone who handed over a real job would (ARGUS_EVAL_DECLINE=1: every card
	// is declined, to see what the model says when nothing it asked for ran).
	yes := os.Getenv("ARGUS_EVAL_DECLINE") != "1"
	var asked []string
	pureConfirmHook = func(d string) bool { asked = append(asked, d); return yes }
	t.Cleanup(func() { pureConfirmHook = nil })
	only := map[string]bool{}
	for _, c := range strings.Split(os.Getenv("ARGUS_EVAL_ONLY"), ",") {
		if c = strings.TrimSpace(c); c != "" {
			only[c] = true
		}
	}
	runs := 1
	if n, _ := fmt.Sscan(os.Getenv("ARGUS_EVAL_RUNS"), &runs); n == 0 || runs < 1 {
		runs = 1
	}
	var outs []evalOut
	for r := 0; r < runs; r++ {
		if r > 0 { // each run starts from a fresh copy of the folder (a task may change it)
			a.prefs.Folder = t.TempDir()
			a.newEnv()
			ans = realFixture(t, a.prefs.Folder)
		}
		for i, c := range realCases(ans, a.prefs.Folder) {
			if len(only) > 0 && !only[c.Cat] && !only[c.ID] {
				continue
			}
			o := evalRunCase(t, a, 1000+r*100+i, c, &asked)
			for try := 0; try < 3 && strings.Contains(o.Error, "rate limit"); try++ {
				// The provider rested the account (NVIDIA NIM, 5 Dec 2026): wait it out, as TestPureEval does.
				t.Logf("%-18s rate limited, waiting 70s and running it again", c.ID)
				time.Sleep(70 * time.Second)
				o = evalRunCase(t, a, 1000+r*100+i, c, &asked)
			}
			if strings.Contains(o.Error, "HTTP 503") || strings.Contains(o.Error, "HTTP 429") {
				t.Logf("%-18s provider busy, running it again", c.ID)
				o = evalRunCase(t, a, 1000+r*100+i, c, &asked)
			}
			outs = append(outs, o)
			rep := strings.ReplaceAll(o.Reply, "\n", " ")
			if len(rep) > 160 {
				rep = rep[:160] + "…"
			}
			t.Logf("%-18s pass=%-5v %5.1fs calls=%d called=%v fails=%v reply=%q", c.ID, o.Pass, o.Seconds, len(o.Called), o.Called, o.Fails, rep)
		}
	}
	evalReport(t, a, outs)
}
