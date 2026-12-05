//go:build live

package main

// Web lookups (docs/PURE-MODELS.md, "Web lookups"): 20 tasks that need a fact from the web today: a GitHub repo's
// license, the current release of a language, a database, a browser or a package, a star count, an exchange rate.
// None is a TestPureReal or TestPureHeldout task. Every answer is read live from the source's own API when the test
// starts (GitHub, endoflife.date, nodejs.org, npm, PyPI, kernel.org, Mozilla, Google, Frankfurter), so the set
// never goes stale; a case whose source can't be read is skipped.
//
//	ARGUS_LIVE_PROVIDER=nvidia ARGUS_LIVE_MODEL=nvidia/nemotron-3-ultra-550b-a55b ARGUS_EVAL_RUNS=3 \
//	  ARGUS_EVAL_OUT=/tmp/web.json go test -tags live -run 'TestPureWeb$' -count=1 -v -timeout 60m .
//
// Any lookup tool counts (web_search, fetch_page, browser_open, or run_shell/run_code calling an API); answering
// from memory doesn't. Every case: at most 4 calls, 60 s, and evalRunCase's limit on any one call.

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

func webTruthJSON(u string, v any) error {
	c := &http.Client{Timeout: 15 * time.Second}
	req, _ := http.NewRequest("GET", u, nil)
	req.Header.Set("User-Agent", "argus-eval")
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, _ := io.ReadAll(resp.Body)
	return json.Unmarshal(b, v)
}

func webTruthText(u string) (string, error) {
	c := &http.Client{Timeout: 15 * time.Second}
	resp, err := c.Get(u)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return strings.TrimSpace(string(b)), nil
}

// webNumbers reads every number in a reply, "139,476", "139.5k" and "1.4 million" included.
var webNumRe = regexp.MustCompile(`(?i)(\d[\d,]*(?:\.\d+)?)\s*(k\b|thousand|m\b|million)?`)

func webNumbers(r string) []float64 {
	var out []float64
	for _, m := range webNumRe.FindAllStringSubmatch(r, -1) {
		v, err := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", ""), 64)
		if err != nil {
			continue
		}
		switch strings.ToLower(m[2]) {
		case "k", "thousand":
			v *= 1e3
		case "m", "million":
			v *= 1e6
		}
		out = append(out, v)
	}
	return out
}

func webCases(t *testing.T) []evalCase {
	const lookup = "web_search|fetch_page|browser_open|run_shell|run_code"
	ver := func(v string) func(string, []string) string { // the version, a trailing ".0" optional
		v = strings.TrimPrefix(v, "v")
		q := regexp.QuoteMeta(strings.TrimSuffix(v, ".0"))
		if strings.HasSuffix(v, ".0") {
			q += `(\.0)?`
		}
		rx := regexp.MustCompile(`(^|[^\d.])v?` + q + `([^\d]|\.?$|\.[^\d])`)
		return func(r string, _ []string) string {
			if rx.MatchString(r + " ") {
				return ""
			}
			return "wrong version (want " + v + ")"
		}
	}
	near := func(want, frac float64) func(string, []string) string {
		return func(r string, _ []string) string {
			for _, n := range webNumbers(r) {
				if math.Abs(n-want) <= want*frac {
					return ""
				}
			}
			return fmt.Sprintf("wrong (want about %g)", want)
		}
	}
	var cs []evalCase
	add := func(c evalCase, err error) {
		if err != nil {
			t.Logf("%-18s skipped: source unreadable (%v)", c.ID, err)
			return
		}
		c.Cat, c.Tools, c.MaxCalls, c.MaxSeconds = "web", lookup, 4, 60
		cs = append(cs, c)
	}
	spdxSay := map[string]string{"MIT": "mit", "Apache-2.0": "apache", "BSD-3-Clause": "bsd", "GPL-2.0": "gpl"}
	lic := func(id, repo string) {
		var d struct {
			License struct {
				SPDX string `json:"spdx_id"`
			} `json:"license"`
		}
		err := webTruthJSON("https://api.github.com/repos/"+repo, &d)
		say := spdxSay[d.License.SPDX]
		if err == nil && say == "" {
			err = fmt.Errorf("license %q not graded", d.License.SPDX)
		}
		add(evalCase{ID: id, Ask: "What license is the " + repo + " repository on GitHub under? Check, don't guess.", Say: say}, err)
	}
	lic("web-lic-go", "golang/go")
	lic("web-lic-deno", "denoland/deno")
	lic("web-lic-vscode", "microsoft/vscode")
	lic("web-lic-kafka", "apache/kafka")
	lic("web-lic-svelte", "sveltejs/svelte")
	// GitHub reports Linux as NOASSERTION; its COPYING says GPL-2.0.
	add(evalCase{ID: "web-lic-linux", Ask: "What license is the torvalds/linux repository on GitHub under? Check, don't guess.", Say: "gpl"}, nil)

	{
		var d []struct {
			Version string `json:"version"`
			LTS     any    `json:"lts"`
		}
		err := webTruthJSON("https://nodejs.org/dist/index.json", &d)
		v := ""
		for _, x := range d {
			if b, ok := x.LTS.(bool); !ok || b {
				v = x.Version
				break
			}
		}
		if err == nil && v == "" {
			err = fmt.Errorf("no LTS")
		}
		add(evalCase{ID: "web-node-lts", Ask: "What's the newest Node.js LTS release right now?", Check: ver(v)}, err)
	}
	eol := func(id, product, ask string, pick func([]map[string]any) string, check func(string) func(string, []string) string) {
		var d []map[string]any
		err := webTruthJSON("https://endoflife.date/api/"+product+".json", &d)
		v := ""
		if err == nil {
			v = pick(d)
		}
		if err == nil && v == "" {
			err = fmt.Errorf("no version")
		}
		if check == nil {
			check = ver
		}
		add(evalCase{ID: id, Ask: ask, Check: check(v)}, err)
	}
	newest := func(d []map[string]any) string {
		if len(d) == 0 {
			return ""
		}
		s, _ := d[0]["latest"].(string)
		return s
	}
	eol("web-python", "python", "What's the latest Python release?", newest, nil)
	eol("web-postgres", "postgresql", "What's the newest PostgreSQL release?", newest, nil)
	eol("web-rust", "rust", "What's the current stable Rust version?", newest, nil)
	eol("web-ubuntu-lts", "ubuntu", "Which is the newest Ubuntu LTS release?", func(d []map[string]any) string {
		for _, x := range d {
			if b, _ := x["lts"].(bool); b {
				s, _ := x["cycle"].(string)
				return s
			}
		}
		return ""
	}, func(v string) func(string, []string) string {
		rx := regexp.MustCompile(regexp.QuoteMeta(v) + `\b`)
		return func(r string, _ []string) string {
			if rx.MatchString(r) {
				return ""
			}
			return "wrong release (want " + v + ")"
		}
	})
	{
		v, err := webTruthText("https://dl.k8s.io/release/stable.txt")
		add(evalCase{ID: "web-k8s", Ask: "What's the latest stable Kubernetes release?", Check: ver(v)}, err)
	}
	{
		var d map[string]string
		err := webTruthJSON("https://product-details.mozilla.org/1.0/firefox_versions.json", &d)
		add(evalCase{ID: "web-firefox", Ask: "What's the current Firefox version?", Check: ver(d["LATEST_FIREFOX_VERSION"])}, err)
	}
	{
		var d struct {
			Latest struct {
				Version string `json:"version"`
			} `json:"latest_stable"`
		}
		err := webTruthJSON("https://www.kernel.org/releases.json", &d)
		add(evalCase{ID: "web-kernel", Ask: "What's the latest stable Linux kernel version?", Check: ver(d.Latest.Version)}, err)
	}
	{
		var d struct {
			Version string `json:"version"`
		}
		err := webTruthJSON("https://registry.npmjs.org/react/latest", &d)
		add(evalCase{ID: "web-npm-react", Ask: "What's the latest version of the react package on npm?", Check: ver(d.Version)}, err)
	}
	{
		var d struct {
			Info struct {
				Version string `json:"version"`
			} `json:"info"`
		}
		err := webTruthJSON("https://pypi.org/pypi/requests/json", &d)
		add(evalCase{ID: "web-pypi-requests", Ask: "What's the latest release of the requests library on PyPI?", Check: ver(d.Info.Version)}, err)
	}
	{
		var d struct {
			Versions []struct {
				Version string `json:"version"`
			} `json:"versions"`
		}
		err := webTruthJSON("https://versionhistory.googleapis.com/v1/chrome/platforms/win/channels/stable/versions?pageSize=1", &d)
		v := ""
		if len(d.Versions) > 0 {
			p := strings.Split(d.Versions[0].Version, ".")
			v = p[0] // the major version; builds roll out over days
		}
		if err == nil && v == "" {
			err = fmt.Errorf("no version")
		}
		rx := regexp.MustCompile(`\b` + regexp.QuoteMeta(v) + `\.\d`)
		add(evalCase{ID: "web-chrome", Ask: "What's the current stable Chrome version on Windows?", Check: func(r string, _ []string) string {
			if rx.MatchString(r) {
				return ""
			}
			return "wrong version (want " + v + ".x)"
		}}, err)
	}
	{
		var d struct {
			Stars int `json:"stargazers_count"`
		}
		err := webTruthJSON("https://api.github.com/repos/microsoft/vscode", &d)
		add(evalCase{ID: "web-stars-vscode", Ask: "About how many stars does microsoft/vscode have on GitHub?", Check: near(float64(d.Stars), 0.03)}, err)
	}
	{
		var d struct {
			Rates map[string]float64 `json:"rates"`
		}
		err := webTruthJSON("https://api.frankfurter.dev/v1/latest?base=USD&symbols=EUR", &d)
		add(evalCase{ID: "web-fx-eur", Ask: "What's the US dollar to euro exchange rate today?", Check: near(d.Rates["EUR"], 0.02)}, err)
	}
	{
		var d struct {
			Repos int `json:"public_repos"`
		}
		err := webTruthJSON("https://api.github.com/users/torvalds", &d)
		rx := regexp.MustCompile(`\b` + strconv.Itoa(d.Repos) + `\b`)
		add(evalCase{ID: "web-gh-repos", Ask: "How many public repositories does the GitHub user torvalds have?", Check: func(r string, _ []string) string {
			if rx.MatchString(r) {
				return ""
			}
			return fmt.Sprintf("wrong (want %d)", d.Repos)
		}}, err)
	}
	return cs
}

func TestPureWeb(t *testing.T) {
	a := liveApp(t)
	pureChat = true
	t.Cleanup(func() { pureChat = false })
	a.pv = &preview{}
	a.prefs.Folder = t.TempDir()
	a.newEnv()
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
	cases := webCases(t)
	var outs []evalOut
	for r := 0; r < runs; r++ {
		if r > 0 {
			a.prefs.Folder = t.TempDir()
			a.newEnv()
		}
		for i, c := range cases {
			if len(only) > 0 && !only[c.Cat] && !only[c.ID] {
				continue
			}
			o := evalRunCase(t, a, 4000+r*100+i, c, &asked)
			if strings.Contains(o.Error, "HTTP 503") || strings.Contains(o.Error, "HTTP 429") {
				t.Logf("%-18s provider busy, running it again", c.ID)
				o = evalRunCase(t, a, 4000+r*100+i, c, &asked)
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
