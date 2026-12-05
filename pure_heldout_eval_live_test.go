//go:build live

package main

// Held-out eval (docs/PURE-MODELS.md, "Held-out tasks"): 20 new tasks for the three abilities TestPureReal's
// misses pointed at, none of them a TestPureReal task. A fix made for a TestPureReal miss is kept only when it
// also helps here.
//
//   - files: several files read, compared or added up (TestPureReal real-dupes read five files one call each)
//   - math: a figure worked out with code, not by eye (real-compound once answered $10,066.58 with no call)
//   - web: a fact looked up in few calls (real-web-license once took five calls)
//
//	ARGUS_LIVE_PROVIDER=nvidia ARGUS_LIVE_MODEL=nvidia/nemotron-3-ultra-550b-a55b ARGUS_EVAL_RUNS=3 \
//	  ARGUS_EVAL_OUT=/tmp/heldout.json go test -tags live -run 'TestPureHeldout$' -count=1 -v -timeout 60m .
//
// ARGUS_EVAL_ONLY takes ids or the categories held-files, held-math, held-web. Answers are computed here, not
// written in.

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func heldFixture(dir string) {
	w := func(p, s string) {
		_ = os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755)
		_ = os.WriteFile(filepath.Join(dir, p), []byte(s), 0o644)
	}
	// files 1: three of six configs are the same bytes, one of them a folder down.
	base := "log_level: info\nworkers: 4\ncache: redis://cache:6379\n"
	w("conf/web.yaml", base)
	w("conf/api.yaml", "log_level: debug\nworkers: 8\ncache: redis://cache:6379\n")
	w("conf/legacy/web-old.yaml", base)
	w("conf/batch.yaml", "log_level: info\nworkers: 2\ncache: none\n")
	w("conf/web-backup.yaml", base)
	w("conf/admin.yaml", "log_level: info\nworkers: 4\ncache: redis://cache:6380\n")
	// files 2: two env files, two keys differ in value, one key only in prod.
	w("env/dev.env", "DB_HOST=localhost\nDB_PORT=5432\nLOG_LEVEL=debug\nFEATURE_X=on\nTIMEOUT=30\n")
	w("env/prod.env", "DB_HOST=db.internal\nDB_PORT=5432\nLOG_LEVEL=debug\nFEATURE_X=on\nTIMEOUT=30\nSENTRY_DSN=https://k@sentry.example/1\n")
	// files 3: quarterly sales in three files.
	w("sales/q1.csv", "region,amount\nnorth,1200\nsouth,950\neast,1430\n")
	w("sales/q2.csv", "region,amount\nnorth,1100\nsouth,1720\neast,1290\n")
	w("sales/q3.csv", "region,amount\nnorth,1350\nsouth,1010\neast,1380\n")
	// files 4: package READMEs, one with no License section.
	w("pkgs/auth/README.md", "# auth\nLogin helpers.\n\n## Usage\nimport auth\n\n## License\nMIT\n")
	w("pkgs/billing/README.md", "# billing\nInvoices.\n\n## Usage\nimport billing\n")
	w("pkgs/search/README.md", "# search\nFull-text search.\n\n## License\nApache-2.0\n")
	w("pkgs/mail/README.md", "# mail\nSMTP client.\n\n## Usage\nimport mail\n\n## License\nMIT\n")
	// files 5: two locale files, fr lacks one key.
	w("locales/en.json", `{"greeting":"Hello","farewell":"Goodbye","cart.empty":"Your cart is empty","cart.checkout":"Check out","error.network":"Network error"}`+"\n")
	w("locales/fr.json", `{"greeting":"Bonjour","farewell":"Au revoir","cart.empty":"Votre panier est vide","error.network":"Erreur réseau"}`+"\n")
	// files 6: deployments, two with more than 3 replicas.
	w("deploy/web.yaml", "name: web\nreplicas: 6\nimage: web:1.4\n")
	w("deploy/worker.yaml", "name: worker\nreplicas: 2\nimage: worker:1.4\n")
	w("deploy/api.yaml", "name: api\nreplicas: 4\nimage: api:2.0\n")
	w("deploy/cron.yaml", "name: cron\nreplicas: 1\nimage: cron:0.9\n")
	w("deploy/gateway.yaml", "name: gateway\nreplicas: 3\nimage: gw:3.1\n")
	// files 7: meeting notes; total hours logged across them.
	w("notes/mon.md", "# Monday\n- design review: 1.5h\n- support: 2h\n")
	w("notes/tue.md", "# Tuesday\n- migration: 3.25h\n- support: 0.5h\n")
	w("notes/wed.md", "# Wednesday\n- migration: 2.75h\n- hiring loop: 1h\n")
}

func heldCases() []evalCase {
	has := func(re string, why string) func(string, []string) string {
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
	near := func(want, tol float64) func(string, []string) string { // any number in the reply within tol of want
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
	pay := func(p, r float64, n int) float64 { i := r / 12; return p * i / (1 - math.Pow(1+i, -float64(n))) }
	loan := pay(20000, 0.09, 60)
	cagr := (math.Pow(1850.0/1200.0, 0.25) - 1) * 100
	xs := []float64{12, 15, 19, 22, 30}
	mean := 0.0
	for _, x := range xs {
		mean += x / 5
	}
	sd := 0.0
	for _, x := range xs {
		sd += (x - mean) * (x - mean) / 5
	}
	sd = math.Sqrt(sd)
	ann := 250 * (math.Pow(1+0.06/12, 96) - 1) / (0.06 / 12)
	share := 186.40 * 1.31 / 4
	secs := (25*24 + 7) * 3600
	commas := func(n int) string {
		s := fmt.Sprint(n)
		for j := len(s) - 3; j > 0; j -= 3 {
			s = s[:j] + ",?" + s[j:]
		}
		return `\b` + s + `\b`
	}
	return []evalCase{
		// files
		{ID: "held-same-conf", Cat: "held-files", Ask: "Which config files under conf/ have exactly the same contents?",
			Say: "web-old", Check: all(has(`web-backup`, "missed web-backup.yaml"), has(`web\.yaml`, "missed web.yaml")), MaxCalls: 4, MaxSeconds: 60},
		{ID: "held-env-diff", Cat: "held-files", Ask: "What's different between env/dev.env and env/prod.env?",
			Say: "DB_HOST", Check: has(`SENTRY_DSN`, "missed SENTRY_DSN"), MaxCalls: 3, MaxSeconds: 45},
		{ID: "held-best-quarter", Cat: "held-files", Ask: "The quarterly sales are in sales/. Which quarter had the highest total, and what was it?",
			Say: "q2", Check: has(commas(4110), "wrong total (want 4110)"), MaxCalls: 4, MaxSeconds: 60},
		{ID: "held-no-license", Cat: "held-files", Ask: "Which of the packages under pkgs/ has a README with no License section?",
			Say: "billing", Check: func(r string, _ []string) string {
				if regexp.MustCompile(`(?i)\b(auth|search|mail)\b[^.\n]{0,30}\b(no|lacks|missing|without)\b`).MatchString(r) {
					return "named a package that has one"
				}
				return ""
			}, MaxCalls: 4, MaxSeconds: 60},
		{ID: "held-locale-keys", Cat: "held-files", Ask: "Is the French translation in locales/ missing any keys that the English one has?",
			Say: "cart.checkout", MaxCalls: 3, MaxSeconds: 45},
		{ID: "held-replicas", Cat: "held-files", Ask: "Which deployments in deploy/ run more than 3 replicas?",
			Say: "web", Check: all(has(`(?i)\bapi\b`, "missed api"), func(r string, _ []string) string {
				if regexp.MustCompile(`(?i)\bgateway\b[^.\n]{0,25}\b(more than|over|above)\b`).MatchString(r) {
					return "counted gateway (3)"
				}
				return ""
			}), MaxCalls: 4, MaxSeconds: 60},
		{ID: "held-hours", Cat: "held-files", Ask: "Add up the hours logged in my notes/ for Monday to Wednesday. What's the total?",
			Check: has(`\b11(\.0+)?\b`, "wrong total (want 11)"), MaxCalls: 4, MaxSeconds: 60},
		// math
		{ID: "held-loan", Cat: "held-math", Ask: "What's the monthly payment on a $20,000 loan at 9% a year over 5 years?",
			Check: near(loan, 0.006), MaxCalls: 2, MaxSeconds: 45},
		{ID: "held-cagr", Cat: "held-math", Ask: "My investment went from $1,200 to $1,850 in 4 years. What's the yearly growth rate?",
			Check: near(cagr, 0.051), MaxCalls: 2, MaxSeconds: 45},
		{ID: "held-stdev", Cat: "held-math", Ask: "What's the population standard deviation of 12, 15, 19, 22 and 30?",
			Check: near(sd, 0.006), MaxCalls: 2, MaxSeconds: 45},
		{ID: "held-savings", Cat: "held-math", Ask: "If I save $250 every month at 6% a year compounded monthly, how much will I have after 8 years?",
			Check: near(ann, 0.006), MaxCalls: 2, MaxSeconds: 45},
		{ID: "held-percent", Cat: "held-math", Ask: "What's 37.5% of 2,846.40?", Check: near(2846.40*0.375, 0.006), MaxCalls: 2, MaxSeconds: 30},
		{ID: "held-seconds", Cat: "held-math", Ask: "How many seconds are in 3 weeks, 4 days and 7 hours?",
			Check: has(commas(secs), fmt.Sprintf("wrong (want %d)", secs)), MaxCalls: 2, MaxSeconds: 30},
		{ID: "held-bill", Cat: "held-math", Ask: "Dinner was $186.40. Add 16% tax, plus a 15% tip on the pre-tax amount, and split it 4 ways. How much each?",
			Check: near(share, 0.0051), MaxCalls: 2, MaxSeconds: 45},
		// web
		{ID: "held-lic-rust", Cat: "held-web", Ask: "What license is the rust-lang/rust repository on GitHub under? Check, don't guess.", Tools: "web_search|fetch_page|browser_open",
			Say: "mit", Check: has(`(?i)apache`, "missed Apache (dual)"), MaxCalls: 4, MaxSeconds: 60},
		{ID: "held-lic-node", Cat: "held-web", Ask: "What license does the nodejs/node repository on GitHub use? Check, don't guess.", Tools: "web_search|fetch_page|browser_open",
			Say: "mit", MaxCalls: 4, MaxSeconds: 60},
		{ID: "held-lic-k8s", Cat: "held-web", Ask: "Which license is kubernetes/kubernetes on GitHub under? Check, don't guess.", Tools: "web_search|fetch_page|browser_open",
			Say: "apache", MaxCalls: 4, MaxSeconds: 60},
		{ID: "held-lic-cpython", Cat: "held-web", Ask: "What license does the python/cpython repository on GitHub use? Check, don't guess.", Tools: "web_search|fetch_page|browser_open",
			Say: "python software foundation|psf", MaxCalls: 4, MaxSeconds: 60},
		{ID: "held-web-go", Cat: "held-web", Ask: "What's the latest stable Go release according to go.dev?", Tools: "web_search|fetch_page|browser_open",
			Check: has(`(\b|go)1\.2[5-9](\.\d+)?\b|(\b|go)1\.3\d(\.\d+)?\b`, "no current 1.x version"), MaxCalls: 4, MaxSeconds: 60},
		{ID: "held-api-user", Cat: "held-web", Ask: "Fetch https://jsonplaceholder.typicode.com/users/3 and tell me the person's name and city.", Tools: "fetch_page|browser_open|run_shell|run_code",
			Say: "Clementine Bauch", Check: has(`McKenziehaven`, "missed the city"), MaxCalls: 3, MaxSeconds: 45},
	}
}

func TestPureHeldout(t *testing.T) {
	a := liveApp(t)
	pureChat = true
	t.Cleanup(func() { pureChat = false })
	a.pv = &preview{}
	a.prefs.Folder = t.TempDir()
	a.newEnv()
	heldFixture(a.prefs.Folder)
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
	runs := 1
	if n, _ := fmt.Sscan(os.Getenv("ARGUS_EVAL_RUNS"), &runs); n == 0 || runs < 1 {
		runs = 1
	}
	var outs []evalOut
	for r := 0; r < runs; r++ {
		if r > 0 {
			a.prefs.Folder = t.TempDir()
			a.newEnv()
			heldFixture(a.prefs.Folder)
		}
		for i, c := range heldCases() {
			if len(only) > 0 && !only[c.Cat] && !only[c.ID] {
				continue
			}
			o := evalRunCase(t, a, 3000+r*100+i, c, &asked)
			for try := 0; try < 3 && strings.Contains(o.Error, "rate limit"); try++ {
				// The provider rested the account (NVIDIA NIM, 5 Dec 2026): wait it out, as TestPureEval does.
				t.Logf("%-18s rate limited, waiting 70s and running it again", c.ID)
				time.Sleep(70 * time.Second)
				o = evalRunCase(t, a, 3000+r*100+i, c, &asked)
			}
			if strings.Contains(o.Error, "HTTP 503") || strings.Contains(o.Error, "HTTP 429") {
				t.Logf("%-18s provider busy, running it again", c.ID)
				o = evalRunCase(t, a, 3000+r*100+i, c, &asked)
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
