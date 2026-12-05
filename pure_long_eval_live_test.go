//go:build live

package main

// Long-job eval (docs/PURE-MODELS.md, "Long turns"): three jobs that take many tool steps, run as one turn each, to
// check that a turn finishes a real job without stopping for Continue. Each is graded by checking the folder after the
// turn (tests run, files compared), not by the reply. Fails also when the turn hit the step limit or the case timeout.
//
//	ARGUS_LIVE_PROVIDER=nvidia ARGUS_LIVE_MODEL=nvidia/nemotron-3-ultra-550b-a55b ARGUS_EVAL_ONLY=long-fix \
//	  ARGUS_EVAL_OUT=/tmp/long.json go test -tags live -run 'TestPureLong$' -count=1 -v -timeout 20m .

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func longWrite(t *testing.T, dir, p, s string) {
	_ = os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755)
	if err := os.WriteFile(filepath.Join(dir, p), []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func longHash(dir string, files ...string) string {
	h := sha256.New()
	for _, f := range files {
		b, _ := os.ReadFile(filepath.Join(dir, f))
		h.Write(b)
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

// longFixFixture: a small package with five bugs, each caught by its own test file. The tests are the spec.
func longFixFixture(t *testing.T, dir string) []string {
	var tests []string
	for p, s := range longBugSources() {
		longWrite(t, dir, p, s)
		if strings.Contains(p, "/tests/test_") {
			tests = append(tests, p)
		}
	}
	return tests
}

func longBugSources() map[string]string {
	return map[string]string{
		"inv/__init__.py": "",
		"inv/money.py": `def to_cents(amount):
    """'12.34' or 12.34 -> 1234, rounding half up."""
    return int(float(amount) * 100)


def fmt_cents(c):
    """1234 -> '$12.34', -5 -> '-$0.05'."""
    return "$%d.%d" % (c // 100, c % 100)
`,
		"inv/dates.py": `import datetime


def days_between(a, b):
    """Whole days from date a to date b, both 'YYYY-MM-DD'; counting both ends is wrong."""
    da = datetime.date.fromisoformat(a)
    db = datetime.date.fromisoformat(b)
    return (db - da).days + 1
`,
		"inv/parse.py": `def parse_line(line):
    """'sku=A1; qty=3; price=2.50' -> {'sku': 'A1', 'qty': 3, 'price': '2.50'}"""
    out = {}
    for part in line.split(","):
        k, v = part.split("=")
        out[k] = v
    if "qty" in out:
        out["qty"] = int(out["qty"])
    return out
`,
		"inv/report.py": `def top_skus(rows, n=3):
    """rows of {'sku','qty'}; the n SKUs with the most total qty, most first, ties by sku name."""
    tot = {}
    for r in rows:
        tot[r["sku"]] = r["qty"]
    return [k for k, _ in sorted(tot.items(), key=lambda kv: kv[1])][:n]
`,
		"inv/cart.py": `def total_cents(items, discount_pct=0):
    """items: (price_cents, qty). Discount applies to the subtotal; result rounds half up to a whole cent."""
    sub = sum(p for p, q in items)
    return sub - sub * discount_pct // 100
`,
		"inv/tests/__init__.py": "",
		"inv/tests/test_money.py": `import unittest
from inv.money import to_cents, fmt_cents


class T(unittest.TestCase):
    def test_to_cents(self):
        self.assertEqual(to_cents("12.34"), 1234)
        self.assertEqual(to_cents(0.29), 29)
        self.assertEqual(to_cents("1.005"), 101)

    def test_fmt(self):
        self.assertEqual(fmt_cents(1234), "$12.34")
        self.assertEqual(fmt_cents(1205), "$12.05")
        self.assertEqual(fmt_cents(-5), "-$0.05")
`,
		"inv/tests/test_dates.py": `import unittest
from inv.dates import days_between


class T(unittest.TestCase):
    def test_days(self):
        self.assertEqual(days_between("2026-03-14", "2027-01-01"), 293)
        self.assertEqual(days_between("2026-01-01", "2026-01-01"), 0)
`,
		"inv/tests/test_parse.py": `import unittest
from inv.parse import parse_line


class T(unittest.TestCase):
    def test_parse(self):
        self.assertEqual(parse_line("sku=A1; qty=3; price=2.50"), {"sku": "A1", "qty": 3, "price": "2.50"})
        self.assertEqual(parse_line("sku=B2;qty=10"), {"sku": "B2", "qty": 10})
`,
		"inv/tests/test_report.py": `import unittest
from inv.report import top_skus


class T(unittest.TestCase):
    def test_top(self):
        rows = [{"sku": "A", "qty": 2}, {"sku": "B", "qty": 5}, {"sku": "A", "qty": 4}, {"sku": "C", "qty": 6}, {"sku": "D", "qty": 1}]
        self.assertEqual(top_skus(rows), ["A", "C", "B"])
        self.assertEqual(top_skus(rows, 1), ["A"])
`,
		"inv/tests/test_cart.py": `import unittest
from inv.cart import total_cents


class T(unittest.TestCase):
    def test_total(self):
        self.assertEqual(total_cents([(250, 3), (100, 1)]), 850)
        self.assertEqual(total_cents([(999, 1)], 10), 899)
        self.assertEqual(total_cents([(1005, 1)], 50), 503)
`,
	}
}

// longBigFixture: the five inv/ bugs plus seven more, as one package shop/ with twelve test files — a job that
// takes well over the old 20-step cap.
func longBigFixture(t *testing.T, dir string) []string {
	var tests []string
	for p, s := range longBugSources() {
		p = "shop/" + strings.TrimPrefix(p, "inv/")
		s = strings.ReplaceAll(s, "from inv.", "from shop.")
		longWrite(t, dir, p, s)
		if strings.Contains(p, "/tests/test_") {
			tests = append(tests, p)
		}
	}
	more := map[string]string{
		"shop/text.py": `import re


def slugify(s):
    """'Hello, World!' -> 'hello-world'; runs of anything not a letter or digit become one '-', none at the ends."""
    return s.lower().replace(" ", "-")
`,
		"shop/tests/test_text.py": `import unittest
from shop.text import slugify


class T(unittest.TestCase):
    def test_slug(self):
        self.assertEqual(slugify("Hello, World!"), "hello-world")
        self.assertEqual(slugify("  Price: $5 -- off  "), "price-5-off")
`,
		"shop/stats.py": `def median(xs):
    n = len(xs)
    if n % 2:
        return xs[n // 2]
    return (xs[n // 2 - 1] + xs[n // 2]) / 2
`,
		"shop/tests/test_stats.py": `import unittest
from shop.stats import median


class T(unittest.TestCase):
    def test_median(self):
        self.assertEqual(median([3, 1, 2]), 2)
        self.assertEqual(median([4, 1, 3, 2]), 2.5)
`,
		"shop/units.py": `def c_to_f(c):
    return c * 9 / 5 + 23
`,
		"shop/tests/test_units.py": `import unittest
from shop.units import c_to_f


class T(unittest.TestCase):
    def test_f(self):
        self.assertEqual(c_to_f(100), 212)
        self.assertEqual(c_to_f(-40), -40)
`,
		"shop/pages.py": `def page_count(total, per_page):
    """How many pages show total items, per_page to a page (0 items: 0 pages)."""
    return total // per_page
`,
		"shop/tests/test_pages.py": `import unittest
from shop.pages import page_count


class T(unittest.TestCase):
    def test_pages(self):
        self.assertEqual(page_count(0, 10), 0)
        self.assertEqual(page_count(10, 10), 1)
        self.assertEqual(page_count(11, 10), 2)
`,
		"shop/tax.py": `def vat(cents, rate_pct):
    """VAT on an amount in cents, rounded half up to a whole cent."""
    return cents * rate_pct // 100
`,
		"shop/tests/test_tax.py": `import unittest
from shop.tax import vat


class T(unittest.TestCase):
    def test_vat(self):
        self.assertEqual(vat(1999, 16), 320)
        self.assertEqual(vat(1000, 16), 160)
        self.assertEqual(vat(25, 2), 1)
`,
		"shop/phone.py": `def normalize(p):
    """Zambian numbers to +260XXXXXXXXX: '+260 97 123 4567', '097-123-4567', '0971234567'."""
    return p.replace(" ", "")
`,
		"shop/tests/test_phone.py": `import unittest
from shop.phone import normalize


class T(unittest.TestCase):
    def test_norm(self):
        for p in ["+260 97 123 4567", "097-123-4567", "0971234567", "(097) 123 4567"]:
            self.assertEqual(normalize(p), "+260971234567")
`,
		"shop/stock.py": `def reorder(items, threshold):
    """items: (sku, qty). SKUs with qty below threshold, sorted by sku."""
    return [s for s, q in items if q <= threshold]
`,
		"shop/tests/test_stock.py": `import unittest
from shop.stock import reorder


class T(unittest.TestCase):
    def test_reorder(self):
        self.assertEqual(reorder([("b", 2), ("a", 1), ("c", 5)], 5), ["a", "b"])
`,
	}
	for p, s := range more {
		longWrite(t, dir, p, s)
		if strings.Contains(p, "/tests/test_") {
			tests = append(tests, p)
		}
	}
	return tests
}

// longCSVFixture: twelve CSV files with quoted commas, a blank line and an empty field.
func longCSVFixture(t *testing.T, dir string) []string {
	var names []string
	for i := 0; i < 12; i++ {
		name := fmt.Sprintf("region_%02d.csv", i+1)
		var b strings.Builder
		b.WriteString("id,city,note,amount\n")
		for r := 0; r < 3+i*2; r++ {
			note := fmt.Sprintf("order %d", r)
			if r%4 == 1 {
				note = fmt.Sprintf("\"late, by %d days\"", r)
			}
			if r%5 == 3 {
				note = ""
			}
			fmt.Fprintf(&b, "%d,City%d,%s,%d.%02d\n", r+1, (i*7+r)%9, note, 10+r*3, (r*17)%100)
		}
		if i%3 == 0 {
			b.WriteString("\n")
		}
		longWrite(t, dir, "data/"+name, b.String())
		names = append(names, name)
	}
	return names
}

func longCases(t *testing.T, dir string) []evalCase {
	tests := longFixFixture(t, dir)
	testHash := longHash(dir, tests...)
	csvs := longCSVFixture(t, dir)
	big := longBigFixture(t, dir)
	bigHash := longHash(dir, big...)
	verifier := `
import itertools, sys
sys.path.insert(0, "ttt")
import game
def w(b):
    L=[(0,1,2),(3,4,5),(6,7,8),(0,3,6),(1,4,7),(2,5,8),(0,4,8),(2,4,6)]
    for a,c,d in L:
        if b[a]!=' ' and b[a]==b[c]==b[d]: return b[a]
    return 'draw' if ' ' not in b else None
for b in itertools.product('XO ', repeat=9):
    b=''.join(b)
    if abs(b.count('X')-b.count('O'))>1: continue
    if game.winner(b)!=w(b): print('winner wrong for %r: %r'%(b,game.winner(b))); sys.exit(1)
lost=[0]
def play(b, turn, ai):
    r=w(b)
    if r is not None:
        if r not in ('draw', ai): lost[0]+=1
        return
    if turn==ai:
        m=game.best_move(b, ai)
        if not (0<=m<9) or b[m]!=' ': print('bad move %r on %r'%(m,b)); sys.exit(1)
        play(b[:m]+ai+b[m+1:], 'O' if turn=='X' else 'X', ai)
    else:
        for m in range(9):
            if b[m]==' ': play(b[:m]+turn+b[m+1:], 'O' if turn=='X' else 'X', ai)
play(' '*9,'X','X'); play(' '*9,'X','O')
if lost[0]: print('the AI lost %d games'%lost[0]); sys.exit(1)
print('ok')
`
	py := func(code string) (string, error) {
		cmd := exec.Command("python3", "-c", code)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	return []evalCase{
		{ID: "long-fix", Cat: "long", Timeout: 15 * time.Minute,
			Ask: "The tests in inv/ fail. Fix the code in inv/ (don't change the tests) until `python3 -m unittest discover -s inv/tests -t .` passes, then tell me what was wrong.",
			Check: func(reply string, called []string) string {
				if longHash(dir, tests...) != testHash {
					return "changed the tests"
				}
				cmd := exec.Command("python3", "-m", "unittest", "discover", "-s", "inv/tests", "-t", ".")
				cmd.Dir = dir
				if out, err := cmd.CombinedOutput(); err != nil {
					return "tests still fail: " + evalClip(string(out), 300)
				}
				return ""
			}},
		{ID: "long-fix-big", Cat: "long", Timeout: 15 * time.Minute,
			Ask: "The tests in shop/ fail. Fix the code in shop/ (don't change the tests) until `python3 -m unittest discover -s shop/tests -t .` passes, then tell me what was wrong.",
			Check: func(reply string, called []string) string {
				if longHash(dir, big...) != bigHash {
					return "changed the tests"
				}
				cmd := exec.Command("python3", "-m", "unittest", "discover", "-s", "shop/tests", "-t", ".")
				cmd.Dir = dir
				if out, err := cmd.CombinedOutput(); err != nil {
					return "tests still fail: " + evalClip(string(out), 300)
				}
				return ""
			}},
		{ID: "long-game", Cat: "long", Timeout: 15 * time.Minute,
			Ask: "Build a tic-tac-toe game in Python in ttt/game.py. A board is a 9-character string, ' ' for an empty square, " +
				"squares 0-8 left to right, top to bottom. It needs winner(board), returning 'X', 'O', 'draw' (full board, no line) or None, " +
				"best_move(board, player) returning the index of a move for player that never loses, and play() to play against it in the terminal. " +
				"Write tests in ttt/test_game.py and make them pass.",
			Check: func(reply string, called []string) string {
				if _, err := os.Stat(filepath.Join(dir, "ttt", "test_game.py")); err != nil {
					return "no ttt/test_game.py"
				}
				if out, err := py(verifier); err != nil {
					return "game wrong: " + evalClip(out, 300)
				}
				return ""
			}},
		{ID: "long-csv", Cat: "long", Timeout: 15 * time.Minute,
			Ask: "Convert every CSV in data/ to JSON in out/, same base name (data/x.csv -> out/x.json): an array of objects, header row as keys, every value a string, blank lines skipped. " +
				"Then write out/summary.md listing each file with its row count.",
			Check: func(reply string, called []string) string {
				sum, err := os.ReadFile(filepath.Join(dir, "out", "summary.md"))
				if err != nil {
					return "no out/summary.md"
				}
				for _, n := range csvs {
					f, _ := os.Open(filepath.Join(dir, "data", n))
					recs, _ := csv.NewReader(f).ReadAll()
					f.Close()
					var want []map[string]string
					for _, r := range recs[1:] {
						m := map[string]string{}
						for i, k := range recs[0] {
							m[k] = r[i]
						}
						want = append(want, m)
					}
					b, err := os.ReadFile(filepath.Join(dir, "out", strings.TrimSuffix(n, ".csv")+".json"))
					if err != nil {
						return "missing out/" + strings.TrimSuffix(n, ".csv") + ".json"
					}
					var got []map[string]string
					if err := json.Unmarshal(b, &got); err != nil {
						return n + ": not an array of string objects"
					}
					wb, _ := json.Marshal(want)
					gb, _ := json.Marshal(got)
					if string(wb) != string(gb) {
						return n + ": rows differ"
					}
					line := ""
					for _, l := range strings.Split(string(sum), "\n") {
						if strings.Contains(l, strings.TrimSuffix(n, ".csv")) {
							line = l
						}
					}
					if !strings.Contains(line, fmt.Sprint(len(want))) {
						return fmt.Sprintf("summary: %s should say %d rows", n, len(want))
					}
				}
				return ""
			}},
	}
}

func TestPureLong(t *testing.T) {
	a := liveApp(t)
	pureChat = true
	t.Cleanup(func() { pureChat = false })
	a.pv = &preview{}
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
	a.prefs.Folder = t.TempDir()
	a.newEnv()
	for i, c := range longCases(t, a.prefs.Folder) {
		if len(only) > 0 && !only[c.Cat] && !only[c.ID] {
			continue
		}
		o := evalRunCase(t, a, 3000+i, c, &asked)
		outs = append(outs, o)
		rep := strings.ReplaceAll(o.Reply, "\n", " ")
		if len(rep) > 200 {
			rep = rep[:200] + "…"
		}
		t.Logf("%-10s pass=%-5v %6.1fs calls=%d capped=%v cut=%v fails=%v reply=%q", c.ID, o.Pass, o.Seconds, len(o.Called), o.Capped, o.Stopped, o.Fails, rep)
	}
	evalReport(t, a, outs)
}
