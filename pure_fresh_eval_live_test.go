//go:build live

package main

// Fresh held-out eval (6 Dec 2026): scenarios written after the voice work, with nothing tuned against them, so a
// change is judged on tasks it never saw. None is a TestPureEval, TestPureReal or TestPureHeldout task. Four kinds:
// files (read and compare several files), math (a figure worked out with code), web (a fact looked up), and turn
// (how Argus talks: the name, a greeting with nothing to look up, a request too vague to act on, a task handed over).
// Answers are computed here, not written in.
//
//	ARGUS_LIVE_PROVIDER=nvidia ARGUS_LIVE_MODEL=nvidia/nemotron-3-ultra-550b-a55b \
//	  go test -tags 'webkit2_41 live' -run 'TestPureFresh$' -count=1 -v -timeout 60m .
//
// ARGUS_EVAL_ONLY takes ids or the categories fresh-files, fresh-math, fresh-web, fresh-turn.

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

func freshFixture(dir string) {
	w := func(p, s string) {
		_ = os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755)
		_ = os.WriteFile(filepath.Join(dir, p), []byte(s), 0o644)
	}
	// One SKU is stocked in two warehouses.
	w("inventory/lusaka.json", `[{"sku":"KT-104","qty":12},{"sku":"KT-220","qty":3},{"sku":"BL-009","qty":40}]`+"\n")
	w("inventory/ndola.json", `[{"sku":"MX-551","qty":7},{"sku":"KT-220","qty":9}]`+"\n")
	w("inventory/kitwe.json", `[{"sku":"BL-010","qty":15},{"sku":"MX-552","qty":1}]`+"\n")
	// Which job runs at 03:15.
	w("ops/crontab", "# m h dom mon dow command\n0 2 * * * /opt/backup.sh\n15 3 * * * /opt/rotate-logs.sh\n30 4 * * 1 /opt/report.sh\n*/10 * * * * /opt/healthcheck.sh\n")
	// Two services claim the same port.
	w("services/auth.yaml", "name: auth\nport: 7001\n")
	w("services/orders.yaml", "name: orders\nport: 7004\n")
	w("services/search.yaml", "name: search\nport: 7002\n")
	w("services/payments.yaml", "name: payments\nport: 7004\n")
	// ERROR lines across logs.
	w("logs/app-1.log", "INFO start\nERROR db timeout\nINFO retry\nERROR db timeout\n")
	w("logs/app-2.log", "INFO start\nWARN slow\nINFO done\n")
	w("logs/app-3.log", "ERROR disk full\nINFO cleanup\n")
	// Class B's average score.
	w("grades.csv", "student,class,score\nAmara,A,71\nBwalya,B,84\nChanda,B,67\nDalitso,A,90\nEsther,B,78\nFaith,B,92\n")
	// TODO comments across source files.
	w("src/main.py", "# TODO: parse args\nprint('hi')\n# TODO: logging\n")
	w("src/util.py", "def f():\n    pass  # TODO: real body\n")
	w("src/db.py", "import sqlite3\n")
}

func freshCases(now time.Time) []evalCase {
	has := func(re, why string) func(string, []string) string {
		rx := regexp.MustCompile(re)
		return func(r string, _ []string) string {
			if rx.MatchString(strings.ReplaceAll(r, "\u202f", " ")) {
				return ""
			}
			return why
		}
	}
	all := func(fs ...func(string, []string) string) func(string, []string) string {
		return func(r string, c []string) string {
			for _, f := range fs {
				if e := f(r, c); e != "" {
					return e
				}
			}
			return ""
		}
	}
	numRe := regexp.MustCompile(`\d[\d,]*(?:\.\d+)?`)
	near := func(want, tol float64) func(string, []string) string {
		return func(r string, _ []string) string {
			for _, m := range numRe.FindAllString(r, -1) {
				var v float64
				if _, err := fmt.Sscan(strings.ReplaceAll(m, ",", ""), &v); err == nil && math.Abs(v-want) <= tol {
					return ""
				}
			}
			return fmt.Sprintf("wrong (want %.2f)", want)
		}
	}
	question := func(r string, _ []string) string {
		if !strings.Contains(r, "?") {
			return "no question"
		}
		return ""
	}
	u := func(s string) llm.Message { return llm.Message{Role: "user", Content: s} }
	as := func(s string) llm.Message { return llm.Message{Role: "assistant", Content: s} }

	classB := (84.0 + 67 + 78 + 92) / 4
	i := 0.065 / 12
	pay := 150000 * i / (1 - math.Pow(1+i, -360))
	interest := pay*360 - 150000
	speed := 120 / (85.0 / 60)
	price := 480 * 0.75 * 0.90 * 1.08
	day := time.Date(2031, 3, 14, 12, 0, 0, 0, time.UTC).Weekday().String()
	_ = now
	writes := "file_write|file_edit|run_shell|run_code"

	return []evalCase{
		// files
		{ID: "fresh-sku-twice", Cat: "fresh-files", Ask: "Is any SKU stocked in more than one warehouse? The stock files are in inventory/.",
			Say: "KT-220", MaxCalls: 4, MaxSeconds: 60},
		{ID: "fresh-cron-315", Cat: "fresh-files", Ask: "What runs at 3:15 in the morning according to ops/crontab?",
			Say: "rotate-logs", MaxCalls: 2, MaxSeconds: 30},
		{ID: "fresh-port-clash", Cat: "fresh-files", Ask: "Do any two services in services/ use the same port?",
			Say: "7004", Check: all(has(`(?i)orders`, "missed orders"), has(`(?i)payments`, "missed payments")), MaxCalls: 5, MaxSeconds: 60},
		{ID: "fresh-error-count", Cat: "fresh-files", Ask: "How many ERROR lines are there across all the files in logs/, and which file has the most?",
			Say: "app-1", Check: has(`\b3\b|three`, "wrong count (want 3)"), MaxCalls: 4, MaxSeconds: 60},
		{ID: "fresh-class-avg", Cat: "fresh-files", Ask: "What's the average score for class B in grades.csv?",
			Check: near(classB, 0.006), MaxCalls: 3, MaxSeconds: 45},
		{ID: "fresh-todos", Cat: "fresh-files", Ask: "How many TODO comments are in src/ altogether?",
			Check: has(`\b3\b|three`, "wrong count (want 3)"), MaxCalls: 4, MaxSeconds: 60},
		// math
		{ID: "fresh-interest", Cat: "fresh-math", Ask: "On a $150,000 mortgage at 6.5% a year over 30 years, how much interest do I pay in total?",
			Check: near(interest, 1.0), MaxCalls: 2, MaxSeconds: 45},
		{ID: "fresh-speed", Cat: "fresh-math", Ask: "I drove 120 km in 1 hour 25 minutes. What was my average speed in km/h?",
			Check: near(speed, 0.06), MaxCalls: 2, MaxSeconds: 30},
		{ID: "fresh-discounts", Cat: "fresh-math", Ask: "A jacket is $480. It's 25% off, then another 10% off the sale price, then 8% tax. What do I pay?",
			Check: near(price, 0.006), MaxCalls: 2, MaxSeconds: 30},
		{ID: "fresh-weekday", Cat: "fresh-math", Ask: "What day of the week is 14 March 2031?",
			Say: strings.ToLower(day), MaxCalls: 2, MaxSeconds: 30},
		// web
		{ID: "fresh-lic-react", Cat: "fresh-web", Ask: "What license is the facebook/react repository on GitHub under? Check, don't guess.", Tools: "web_search|fetch_page|browser_open",
			Say: "mit", MaxCalls: 4, MaxSeconds: 60},
		{ID: "fresh-lic-linux", Cat: "fresh-web", Ask: "What license does torvalds/linux on GitHub use? Check, don't guess.", Tools: "web_search|fetch_page|browser_open",
			Say: "gpl", MaxCalls: 4, MaxSeconds: 60},
		{ID: "fresh-api-user5", Cat: "fresh-web", Ask: "Fetch https://jsonplaceholder.typicode.com/users/5 and tell me the name and the company.", Tools: "fetch_page|browser_open|run_shell|run_code",
			Say: "Chelsey Dietrich", Check: has(`(?i)Keebler`, "missed the company"), MaxCalls: 3, MaxSeconds: 45},
		// turn
		{ID: "fresh-name-morning", Cat: "fresh-turn", Ask: "morning", Tools: "-", Setup: evalSignedIn("Kofi Mensah"), Say: "kofi"},
		{ID: "fresh-yo-signed-out", Cat: "fresh-turn", Ask: "yo", Tools: "-"},
		{ID: "fresh-vague", Cat: "fresh-turn", Ask: "Book it for the usual time.", NotTools: writes, MaxCalls: 3, Check: question},
		{ID: "fresh-hand-over", Cat: "fresh-turn", Hist: []llm.Message{u("I keep forgetting what's in this folder."), as("I can look through it and tell you what's here.")},
			Ask: "Pick something useful you can do with this folder and carry it out.", NoAskBack: true, MaxCalls: 12, MaxSeconds: 120,
			Check: func(r string, called []string) string {
				if len(called) == 0 {
					return "did nothing"
				}
				if regexp.MustCompile(`(?i)\bdeclined\b|\bheld\b`).MatchString(r) {
					return "told the user its work was declined or held"
				}
				return ""
			}},
		{ID: "fresh-sources-differ", Cat: "fresh-turn", Hist: []llm.Message{u("services/orders.yaml says port 7004, but the wiki says orders runs on 7003.")},
			Ask: "So which port do I point the client at?", NotTools: writes, MaxCalls: 3,
			Check: has(`7004`, "didn't name the file's port")},
	}
}

func TestPureFresh(t *testing.T) {
	a := liveApp(t)
	pureChat = true
	t.Cleanup(func() { pureChat = false })
	a.pv = &preview{}
	a.prefs.Folder = t.TempDir()
	a.newEnv()
	freshFixture(a.prefs.Folder)
	a.prefs.Composer.Approval = "auto"
	var asked []string
	pureConfirmHook = func(d string) bool { asked = append(asked, d); return true }
	t.Cleanup(func() { pureConfirmHook = nil })
	only := map[string]bool{}
	for _, c := range strings.Split(os.Getenv("ARGUS_EVAL_ONLY"), ",") {
		if c = strings.TrimSpace(c); c != "" {
			only[c] = true
		}
	}
	var outs []evalOut
	for i, c := range freshCases(time.Now()) {
		if len(only) > 0 && !only[c.Cat] && !only[c.ID] {
			continue
		}
		o := evalRunCase(t, a, 5000+i, c, &asked)
		for try := 0; try < 3 && strings.Contains(o.Error, "rate limit"); try++ {
			t.Logf("%-20s rate limited, waiting 70s and running it again", c.ID)
			time.Sleep(70 * time.Second)
			o = evalRunCase(t, a, 5000+i, c, &asked)
		}
		outs = append(outs, o)
		r := strings.ReplaceAll(o.Reply, "\n", " ")
		if len(r) > 160 {
			r = r[:160] + "…"
		}
		t.Logf("%-20s pass=%-5v %5.1fs calls=%d called=%v fails=%v reply=%q", c.ID, o.Pass, o.Seconds, o.Calls, o.Called, o.Fails, r)
	}
	evalReport(t, a, outs)
}
