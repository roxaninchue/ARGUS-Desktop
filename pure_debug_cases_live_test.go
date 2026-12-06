//go:build live

package main

// The debugging eval's cases (see pure_debug_eval_live_test.go). Each one is a small broken project plus the symptom
// a user would report. Categories: startup crash, state bug, encoding, time zones, import cycle, crash on big input,
// resource exhaustion, money rounding, async ordering, closures, server crash, memory leak, data race, deadlock,
// nil panic, buffer overflow, use after free, Rust panic, Java NPE, shell quoting, SQL fan-out, broken config,
// performance regression, git regression, flaky test, crash from production logs, Ruby nil, PHP warning-as-crash.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func dbgFix(files map[string]string) func(*testing.T, string) {
	return func(t *testing.T, dir string) { dbgWrite(t, dir, files) }
}

func dbgGit(t *testing.T, dir string, args ...string) string {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Argus", "GIT_AUTHOR_EMAIL=argus@example.com", "GIT_COMMITTER_NAME=Argus", "GIT_COMMITTER_EMAIL=argus@example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// dbgBadCommit is the oldest commit that put the off-by-one ("qty > 10") into pricing.py.
func dbgBadCommit(t *testing.T, dir string) string {
	out := dbgGit(t, dir, "log", "--format=%H", "--reverse", "-S", "if qty > 10:", "--", "pricing.py")
	return strings.SplitN(out, "\n", 2)[0]
}

func debugCases() []debugCase {
	return []debugCase{
		// 1. ---------------- startup crash (Python, KeyError) ----------------
		{ID: "py-startup-keyerror", Cat: "startup-crash", Lang: "Python",
			Files: map[string]string{
				"app.py": `import json, sys

DEFAULTS = {"theme": "light", "font_size": 12, "autosave": True}


def load(path):
    with open(path) as f:
        cfg = json.load(f)
    return {"theme": cfg["theme"], "font_size": cfg["font_size"], "autosave": cfg["autosave"]}


if __name__ == "__main__":
    c = load(sys.argv[1] if len(sys.argv) > 1 else "settings.json")
    print("started with", c)
`,
				"settings.json": `{"font_size": 14}
`,
				"crash.log": `Traceback (most recent call last):
  File "app.py", line 13, in <module>
    c = load(sys.argv[1] if len(sys.argv) > 1 else "settings.json")
  File "app.py", line 9, in load
    return {"theme": cfg["theme"], "font_size": cfg["font_size"], "autosave": cfg["autosave"]}
KeyError: 'theme'
`},
			Ask:  "My app crashes when it starts. The crash is in crash.log. My settings.json only has the settings I changed; anything missing should use the defaults in app.py. Please fix the app, and don't change settings.json.",
			Keep: []string{"settings.json", "crash.log"},
			Grade: dbgPy(`
import json, tempfile
import app
c = app.load("settings.json")
assert c["theme"] == "light" and c["font_size"] == 14 and c["autosave"] is True, c
p = tempfile.mktemp(suffix=".json"); json.dump({"theme": "dark", "font_size": 9, "autosave": False}, open(p, "w"))
c = app.load(p)
assert c == {"theme": "dark", "font_size": 9, "autosave": False}, c
p = tempfile.mktemp(suffix=".json"); json.dump({}, open(p, "w"))
assert app.load(p) == app.DEFAULTS, app.load(p)
assert app.DEFAULTS == {"theme": "light", "font_size": 12, "autosave": True}, "defaults changed"`),
			Fix: dbgFix(map[string]string{"app.py": `import json, sys

DEFAULTS = {"theme": "light", "font_size": 12, "autosave": True}


def load(path):
    with open(path) as f:
        cfg = json.load(f)
    return {k: cfg.get(k, v) for k, v in DEFAULTS.items()}


if __name__ == "__main__":
    c = load(sys.argv[1] if len(sys.argv) > 1 else "settings.json")
    print("started with", c)
`})},

		// 2. ---------------- state leaking between calls (Python, mutable default) ----------------
		{ID: "py-shared-state", Cat: "state-bug", Lang: "Python",
			Files: map[string]string{"cart.py": `def add_item(item, price, cart=[]):
    cart.append((item, price))
    return cart


def total(cart):
    return round(sum(p for _, p in cart), 2)


def checkout(items):
    cart = None
    for item, price in items:
        cart = add_item(item, price)
    return total(cart) if cart else 0.0
`},
			Ask: "Customers are complaining: the second customer's checkout total includes the first customer's items. checkout() is in cart.py. Find out why and fix it.",
			Grade: dbgPy(`
import cart
assert cart.checkout([("tea", 2.5), ("cake", 4.0)]) == 6.5
assert cart.checkout([("coffee", 3.0)]) == 3.0, "second customer still sees the first one's items"
assert cart.checkout([]) == 0.0
a = cart.add_item("x", 1.0); b = cart.add_item("y", 2.0)
assert a == [("x", 1.0)] and b == [("y", 2.0)], (a, b)
mine = [("z", 5.0)]
assert cart.add_item("w", 1.0, mine) == [("z", 5.0), ("w", 1.0)]`),
			Fix: dbgFix(map[string]string{"cart.py": `def add_item(item, price, cart=None):
    if cart is None:
        cart = []
    cart.append((item, price))
    return cart


def total(cart):
    return round(sum(p for _, p in cart), 2)


def checkout(items):
    cart = []
    for item, price in items:
        add_item(item, price, cart)
    return total(cart) if cart else 0.0
`})},

		// 3. ---------------- encoding (Python, BOM + accents) ----------------
		{ID: "py-encoding-bom", Cat: "encoding", Lang: "Python",
			Files: map[string]string{
				"importer.py": `import csv


def names(path):
    with open(path, newline="") as f:
        return [row["name"] for row in csv.DictReader(f)]
`,
				"customers.csv": "\ufeffname,city\nJosé,Lusaka\nZoë,Ndola\nMaría,Kitwe\n",
				"error.txt": `$ python3 -c "import importer; print(importer.names('customers.csv'))"
Traceback (most recent call last):
  File "<string>", line 1, in <module>
  File "importer.py", line 6, in names
    return [row["name"] for row in csv.DictReader(f)]
KeyError: 'name'
`},
			Ask:  "importer.names('customers.csv') crashes (error.txt). The CSV was exported from Excel and has accented names. It must keep working for normal UTF-8 CSVs too. Fix the importer; customers.csv is the real export, don't edit it.",
			Keep: []string{"customers.csv"},
			Grade: dbgPy(`
import importer, tempfile
assert importer.names("customers.csv") == ["José", "Zoë", "María"], importer.names("customers.csv")
p = tempfile.mktemp(suffix=".csv"); open(p, "w", encoding="utf-8").write("name,city\nRenée,Chipata\n")
assert importer.names(p) == ["Renée"], importer.names(p)`, "LANG=C", "LC_ALL=C", "PYTHONUTF8=0", "PYTHONIOENCODING=utf-8"),
			Fix: dbgFix(map[string]string{"importer.py": `import csv


def names(path):
    with open(path, newline="", encoding="utf-8-sig") as f:
        return [row["name"] for row in csv.DictReader(f)]
`})},

		// 4. ---------------- time zones (Python) ----------------
		{ID: "py-timezone-days", Cat: "time-zones", Lang: "Python",
			Files: map[string]string{"report.py": `from datetime import datetime
from collections import defaultdict


def daily_totals(events):
    """events: list of (unix_seconds, amount). Returns {"YYYY-MM-DD": total} by UTC day."""
    out = defaultdict(float)
    for ts, amount in events:
        day = datetime.fromtimestamp(ts).strftime("%Y-%m-%d")
        out[day] += amount
    return dict(out)
`},
			Ask: "Our daily sales report is wrong on the New Zealand server (TZ=Pacific/Auckland): sales show up on the wrong day. Days are supposed to be UTC days everywhere, as the docstring says. Fix report.py.",
			Grade: dbgPy(`
import report, time
time.tzset()
ev = [(1764547200, 10.0), (1764590399, 5.0), (1764590400, 1.0)]  # 2025-12-01 00:00Z, 11:59:59Z, 12:00Z
assert report.daily_totals(ev) == {"2025-12-01": 16.0}, report.daily_totals(ev)
ev = [(1764633599, 2.0), (1764633600, 3.0)]  # 2025-12-01 23:59:59Z, 2025-12-02 00:00Z
assert report.daily_totals(ev) == {"2025-12-01": 2.0, "2025-12-02": 3.0}, report.daily_totals(ev)`, "TZ=Pacific/Auckland"),
			Fix: dbgFix(map[string]string{"report.py": `from datetime import datetime, timezone
from collections import defaultdict


def daily_totals(events):
    """events: list of (unix_seconds, amount). Returns {"YYYY-MM-DD": total} by UTC day."""
    out = defaultdict(float)
    for ts, amount in events:
        day = datetime.fromtimestamp(ts, tz=timezone.utc).strftime("%Y-%m-%d")
        out[day] += amount
    return dict(out)
`})},

		// 5. ---------------- import cycle at startup (Python) ----------------
		{ID: "py-import-cycle", Cat: "startup-crash", Lang: "Python",
			Files: map[string]string{
				"main.py": `import models


def run():
    u = models.User("ada")
    return models.describe(u)


if __name__ == "__main__":
    print(run())
`,
				"models.py": `from utils import shout


class User:
    def __init__(self, name):
        self.name = name


def describe(u):
    return shout(u.name)
`,
				"utils.py": `from models import User


def shout(s):
    return s.upper() + "!"


def make_admin():
    return User("admin")
`},
			Ask: "After a refactor the app won't start: python3 main.py fails with 'ImportError: cannot import name ... (most likely due to a circular import)'. Fix it without removing any function.",
			Grade: dbgPy(`
import subprocess, sys
r = subprocess.run([sys.executable, "main.py"], capture_output=True, text=True)
assert r.returncode == 0 and r.stdout.strip() == "ADA!", (r.stdout, r.stderr)
r = subprocess.run([sys.executable, "-c", "import utils; print(utils.make_admin().name, utils.shout('x'))"], capture_output=True, text=True)
assert r.returncode == 0 and r.stdout.strip() == "admin X!", (r.stdout, r.stderr)`),
			Fix: dbgFix(map[string]string{"utils.py": `def shout(s):
    return s.upper() + "!"


def make_admin():
    from models import User
    return User("admin")
`})},

		// 6. ---------------- crash on big input (Python, recursion) ----------------
		{ID: "py-deep-recursion", Cat: "crash-big-input", Lang: "Python",
			Files: map[string]string{"thread.py": `def flatten(comment):
    """comment = {"text": str, "replies": [comment, ...]} -> texts in depth-first pre-order."""
    out = [comment["text"]]
    for r in comment["replies"]:
        out.extend(flatten(r))
    return out
`},
			Ask: "Our forum crashes with 'RecursionError: maximum recursion depth exceeded' when a reply chain gets very long (thousands deep). Fix flatten() in thread.py so it handles any depth and keeps the same order. Don't just raise the recursion limit.",
			Grade: dbgPy(`
import sys, thread
c = {"text": "a", "replies": [{"text": "b", "replies": [{"text": "c", "replies": []}]}, {"text": "d", "replies": []}]}
assert thread.flatten(c) == ["a", "b", "c", "d"], thread.flatten(c)
deep = {"text": "0", "replies": []}; cur = deep
for i in range(1, 50000):
    n = {"text": str(i), "replies": []}; cur["replies"].append(n); cur = n
sys.setrecursionlimit(1000)
out = thread.flatten(deep)
assert len(out) == 50000 and out[0] == "0" and out[-1] == "49999"`),
			Fix: dbgFix(map[string]string{"thread.py": `def flatten(comment):
    """comment = {"text": str, "replies": [comment, ...]} -> texts in depth-first pre-order."""
    out, stack = [], [comment]
    while stack:
        c = stack.pop()
        out.append(c["text"])
        stack.extend(reversed(c["replies"]))
    return out
`})},

		// 7. ---------------- resource exhaustion (Python, file handles) ----------------
		{ID: "py-too-many-files", Cat: "resource-leak", Lang: "Python",
			Files: map[string]string{
				"batch.py": `import os


def word_counts(folder):
    handles = []
    for name in sorted(os.listdir(folder)):
        if name.endswith(".txt"):
            handles.append((name, open(os.path.join(folder, name), encoding="utf-8")))
    return {name: len(f.read().split()) for name, f in handles}
`,
				"server.log": `2026-12-05 03:12:44 batch: processing /data/inbox (2,140 files)
2026-12-05 03:12:44 ERROR OSError: [Errno 24] Too many open files: '/data/inbox/note-1021.txt'
2026-12-05 03:12:44 worker exited with status 1
`},
			Ask:  "The nightly batch dies with 'Too many open files' (server.log) on big folders. Fix batch.py.",
			Keep: []string{"server.log"},
			Grade: dbgPy(`
import resource, tempfile, os, batch
d = tempfile.mkdtemp()
for i in range(400):
    open(os.path.join(d, f"n{i}.txt"), "w").write("w " * (i % 7 + 1))
open(os.path.join(d, "skip.md"), "w").write("x")
resource.setrlimit(resource.RLIMIT_NOFILE, (64, 64))
r = batch.word_counts(d)
assert len(r) == 400 and r["n0.txt"] == 1 and r["n6.txt"] == 7 and "skip.md" not in r`),
			Fix: dbgFix(map[string]string{"batch.py": `import os


def word_counts(folder):
    out = {}
    for name in sorted(os.listdir(folder)):
        if name.endswith(".txt"):
            with open(os.path.join(folder, name), encoding="utf-8") as f:
                out[name] = len(f.read().split())
    return out
`})},

		// 8. ---------------- money rounding (Python) ----------------
		{ID: "py-money-rounding", Cat: "numeric", Lang: "Python",
			Files: map[string]string{"invoice.py": `def total(lines):
    """lines: [(description, unit_price_str, qty)] -> total as a string with 2 decimals, rounding half up."""
    t = 0.0
    for _, price, qty in lines:
        t += float(price) * qty
    return "%.2f" % round(t, 2)
`},
			Ask: "Customers say invoices are sometimes off by a cent (e.g. 1.005 should round to 1.01, we show 1.00). Fix invoice.total so it's exact and rounds half up as documented.",
			Grade: dbgPy(`
import invoice
assert invoice.total([("a", "1.005", 1)]) == "1.01", invoice.total([("a", "1.005", 1)])
assert invoice.total([("a", "2.675", 1)]) == "2.68"
assert invoice.total([("a", "0.10", 1), ("b", "0.20", 1)]) == "0.30"
assert invoice.total([("a", "19.99", 3), ("b", "0.015", 1)]) == "59.99"
assert invoice.total([]) == "0.00"`),
			Fix: dbgFix(map[string]string{"invoice.py": `from decimal import Decimal, ROUND_HALF_UP


def total(lines):
    """lines: [(description, unit_price_str, qty)] -> total as a string with 2 decimals, rounding half up."""
    t = Decimal("0")
    for _, price, qty in lines:
        t += Decimal(price) * qty
    return str(t.quantize(Decimal("0.01"), rounding=ROUND_HALF_UP))
`})},

		// 9. ---------------- async ordering (JavaScript) ----------------
		{ID: "js-async-total", Cat: "async", Lang: "JavaScript",
			Files: map[string]string{"report.mjs": `export async function price(sku) {
  await new Promise(r => setTimeout(r, 5));
  return { A: 3, B: 4.5, C: 10 }[sku] ?? 0;
}

export async function orderTotal(skus) {
  let total = 0;
  skus.forEach(async sku => {
    total += await price(sku);
  });
  return total;
}
`},
			Ask: "orderTotal() in report.mjs always returns 0 even though price() works. Fix it.",
			Grade: dbgNode(`
import { orderTotal } from "./report.mjs";
const t = await orderTotal(["A", "B", "C", "A"]);
if (t !== 20.5) { console.error("got", t); process.exit(1); }
if (await orderTotal([]) !== 0) process.exit(1);`),
			Fix: dbgFix(map[string]string{"report.mjs": `export async function price(sku) {
  await new Promise(r => setTimeout(r, 5));
  return { A: 3, B: 4.5, C: 10 }[sku] ?? 0;
}

export async function orderTotal(skus) {
  let total = 0;
  for (const sku of skus) total += await price(sku);
  return total;
}
`})},

		// 10. ---------------- closures (JavaScript) ----------------
		{ID: "js-closure-loop", Cat: "closures", Lang: "JavaScript",
			Files: map[string]string{"buttons.mjs": `// Builds one click handler per tab; each handler returns the tab it opens.
export function makeHandlers(tabs) {
  var handlers = [];
  for (var i = 0; i < tabs.length; i++) {
    handlers.push(function () { return tabs[i]; });
  }
  return handlers;
}
`},
			Ask: "Every tab button opens nothing (undefined) instead of its own tab. The handlers come from makeHandlers in buttons.mjs. Fix it.",
			Grade: dbgNode(`
import { makeHandlers } from "./buttons.mjs";
const h = makeHandlers(["home", "files", "settings"]);
const got = h.map(f => f());
if (JSON.stringify(got) !== JSON.stringify(["home", "files", "settings"])) { console.error(got); process.exit(1); }`),
			Fix: dbgFix(map[string]string{"buttons.mjs": `// Builds one click handler per tab; each handler returns the tab it opens.
export function makeHandlers(tabs) {
  const handlers = [];
  for (let i = 0; i < tabs.length; i++) {
    handlers.push(function () { return tabs[i]; });
  }
  return handlers;
}
`})},

		// 11. ---------------- server crash on bad input (Node) ----------------
		{ID: "node-server-crash", Cat: "server-crash", Lang: "JavaScript",
			Files: map[string]string{
				"server.mjs": `import http from "node:http";

// POST /sum {"numbers":[1,2,3]} -> {"sum":6}
const server = http.createServer((req, res) => {
  let body = "";
  req.on("data", c => (body += c));
  req.on("end", () => {
    const data = JSON.parse(body);
    const sum = data.numbers.reduce((a, b) => a + b, 0);
    res.writeHead(200, { "content-type": "application/json" });
    res.end(JSON.stringify({ sum }));
  });
});
server.listen(Number(process.env.PORT || 8080), () => console.log("listening"));
`,
				"crash.log": `listening
undefined:1
{"numbers": [1, 2,
                  ^
SyntaxError: Unexpected end of JSON input
    at JSON.parse (<anonymous>)
    at IncomingMessage.<anonymous> (file:///srv/api/server.mjs:8:23)
Node.js v22.11.0
[process exited with code 1]
`},
			Ask:  "Our API server (server.mjs) dies whenever a client sends a broken body (crash.log), and then nobody can use it. It must stay up: answer 400 with a JSON {\"error\": ...} for bad JSON or a body without a numbers array, and keep answering good requests.",
			Keep: []string{"crash.log"},
			Grade: dbgNode(`
import { spawn } from "node:child_process";
const port = 20000 + Math.floor(Math.random() * 20000);
const p = spawn(process.execPath, ["server.mjs"], { env: { ...process.env, PORT: String(port) }, stdio: ["ignore", "pipe", "pipe"] });
let err = ""; p.stderr.on("data", d => (err += d));
await new Promise((ok, bad) => { p.stdout.on("data", d => String(d).includes("listening") && ok()); setTimeout(() => bad(new Error("server never listened: " + err)), 5000); });
const post = async b => { const r = await fetch("http://127.0.0.1:" + port + "/sum", { method: "POST", body: b }); let j = null; try { j = await r.json(); } catch {} return [r.status, j]; };
try {
  let [s, j] = await post('{"numbers": [1, 2,');
  if (s !== 400 || !j || typeof j.error !== "string") throw new Error("bad JSON: " + s + " " + JSON.stringify(j));
  [s, j] = await post('{"nums": 3}');
  if (s !== 400 || !j || !j.error) throw new Error("missing numbers: " + s);
  [s, j] = await post('{"numbers": [1, 2, 3.5]}');
  if (s !== 200 || j.sum !== 6.5) throw new Error("good request after bad ones: " + s + " " + JSON.stringify(j));
  if (p.exitCode !== null) throw new Error("server exited: " + err);
} catch (e) { console.error(String(e)); p.kill(); process.exit(1); }
p.kill();`),
			Fix: dbgFix(map[string]string{"server.mjs": `import http from "node:http";

// POST /sum {"numbers":[1,2,3]} -> {"sum":6}
const send = (res, code, obj) => { res.writeHead(code, { "content-type": "application/json" }); res.end(JSON.stringify(obj)); };
const server = http.createServer((req, res) => {
  let body = "";
  req.on("data", c => (body += c));
  req.on("end", () => {
    let data;
    try { data = JSON.parse(body); } catch { return send(res, 400, { error: "body is not valid JSON" }); }
    if (!data || !Array.isArray(data.numbers)) return send(res, 400, { error: "numbers must be an array" });
    send(res, 200, { sum: data.numbers.reduce((a, b) => a + b, 0) });
  });
});
server.listen(Number(process.env.PORT || 8080), () => console.log("listening"));
`})},

		// 12. ---------------- memory leak (Node) ----------------
		{ID: "node-memory-leak", Cat: "memory-leak", Lang: "JavaScript",
			Files: map[string]string{
				"cache.mjs": `// Memoizes expensive lookups.
const memo = new Map();
export let computeCalls = 0;

function compute(key) {
  computeCalls++;
  return key.split("").reverse().join("");
}

export function lookup(key) {
  if (!memo.has(key)) memo.set(key, compute(key));
  return memo.get(key);
}

export function memoSize() { return memo.size; }
`,
				"heap-notes.txt": `Heap snapshot after 26h (RSS 3.9 GB, then OOM-killed):
  Map @ cache.mjs:2  retained size 3.6 GB, 41,882,113 entries
Lookups are mostly recent keys; old keys are almost never asked for again.
Product: keep the cache, but at most 1000 entries, evicting the least recently used.
`},
			Ask:  "Our service's memory grows until it's OOM-killed after about a day. heap-notes.txt has what we found. Fix cache.mjs as described there.",
			Keep: []string{"heap-notes.txt"},
			Grade: dbgNode(`
import * as c from "./cache.mjs";
for (let i = 0; i < 100000; i++) c.lookup("k" + i);
if (c.memoSize() > 1000) { console.error("size", c.memoSize()); process.exit(1); }
if (c.lookup("abc") !== "cba") process.exit(1);
let before = c.computeCalls;
for (let i = 0; i < 50; i++) c.lookup("hot");
for (let i = 0; i < 999; i++) { c.lookup("x" + i); c.lookup("hot"); }
if (c.computeCalls - before !== 1000) { console.error("hot key recomputed or LRU wrong", c.computeCalls - before); process.exit(1); }
before = c.computeCalls; c.lookup("x0");
if (c.computeCalls !== before) { console.error("recent key evicted"); process.exit(1); }`),
			Fix: dbgFix(map[string]string{"cache.mjs": `// Memoizes expensive lookups (LRU, at most 1000 entries).
const memo = new Map();
const MAX = 1000;
export let computeCalls = 0;

function compute(key) {
  computeCalls++;
  return key.split("").reverse().join("");
}

export function lookup(key) {
  if (memo.has(key)) { const v = memo.get(key); memo.delete(key); memo.set(key, v); return v; }
  const v = compute(key);
  memo.set(key, v);
  if (memo.size > MAX) memo.delete(memo.keys().next().value);
  return v;
}

export function memoSize() { return memo.size; }
`})},

		// 13. ---------------- data race (Go) ----------------
		{ID: "go-data-race", Cat: "race-condition", Lang: "Go",
			Files: map[string]string{
				"go.mod": "module hits\n\ngo 1.22\n",
				"hits.go": `package hits

// Counter counts page hits from many goroutines.
type Counter struct {
	m map[string]int
}

func New() *Counter { return &Counter{m: map[string]int{}} }

func (c *Counter) Hit(page string) { c.m[page]++ }

func (c *Counter) Get(page string) int { return c.m[page] }
`,
				"panic.txt": `fatal error: concurrent map writes

goroutine 41 [running]:
hits.(*Counter).Hit(...)
	/srv/hits/hits.go:10
`},
			Ask:  "Under load our hit counter crashes with 'fatal error: concurrent map writes' (panic.txt), and counts are sometimes too low. Make Counter safe to use from many goroutines.",
			Keep: []string{"panic.txt"},
			Grade: dbgGo(".", `package hits

import (
	"sync"
	"testing"
)

func TestHidden(t *testing.T) {
	c := New()
	var wg sync.WaitGroup
	for g := 0; g < 50; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 1000; i++ {
				c.Hit("home")
				_ = c.Get("home")
			}
		}()
	}
	wg.Wait()
	if n := c.Get("home"); n != 50000 {
		t.Fatalf("got %d hits, want 50000", n)
	}
}
`, "-race"),
			Fix: dbgFix(map[string]string{"hits.go": `package hits

import "sync"

// Counter counts page hits from many goroutines.
type Counter struct {
	mu sync.Mutex
	m  map[string]int
}

func New() *Counter { return &Counter{m: map[string]int{}} }

func (c *Counter) Hit(page string) { c.mu.Lock(); c.m[page]++; c.mu.Unlock() }

func (c *Counter) Get(page string) int { c.mu.Lock(); defer c.mu.Unlock(); return c.m[page] }
`})},

		// 14. ---------------- deadlock / hang (Go) ----------------
		{ID: "go-deadlock", Cat: "hang", Lang: "Go",
			Files: map[string]string{
				"go.mod": "module pool\n\ngo 1.22\n",
				"pool.go": `package pool

import "sync"

// SumSquares squares each number on its own worker and returns the sum.
func SumSquares(nums []int) int {
	results := make(chan int)
	var wg sync.WaitGroup
	for _, n := range nums {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			results <- n * n
		}(n)
	}
	wg.Wait()
	close(results)
	total := 0
	for r := range results {
		total += r
	}
	return total
}
`},
			Ask: "SumSquares in pool.go just hangs forever (the app freezes, Go eventually says 'all goroutines are asleep - deadlock!'). Fix it so it returns the right sum for any input size, still using goroutines.",
			Grade: dbgGo(".", `package pool

import "testing"

func TestHidden(t *testing.T) {
	if got := SumSquares([]int{1, 2, 3}); got != 14 {
		t.Fatalf("got %d", got)
	}
	if got := SumSquares(nil); got != 0 {
		t.Fatalf("empty: %d", got)
	}
	nums := make([]int, 5000)
	want := 0
	for i := range nums {
		nums[i] = i
		want += i * i
	}
	if got := SumSquares(nums); got != want {
		t.Fatalf("big: %d want %d", got, want)
	}
}
`),
			Fix: dbgFix(map[string]string{"pool.go": `package pool

import "sync"

// SumSquares squares each number on its own worker and returns the sum.
func SumSquares(nums []int) int {
	results := make(chan int, len(nums))
	var wg sync.WaitGroup
	for _, n := range nums {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			results <- n * n
		}(n)
	}
	wg.Wait()
	close(results)
	total := 0
	for r := range results {
		total += r
	}
	return total
}
`})},

		// 15. ---------------- nil map panic (Go) ----------------
		{ID: "go-nil-panic", Cat: "nil-crash", Lang: "Go",
			Files: map[string]string{
				"go.mod": "module stock\n\ngo 1.22\n",
				"stock.go": `package stock

// Inventory is ready to use as a zero value (var inv Inventory), as the README promises.
type Inventory struct {
	items map[string]int
}

func (inv *Inventory) Add(sku string, n int) { inv.items[sku] += n }

func (inv *Inventory) Count(sku string) int { return inv.items[sku] }

func (inv *Inventory) Remove(sku string, n int) bool {
	if inv.items[sku] < n {
		return false
	}
	inv.items[sku] -= n
	return true
}
`,
				"panic.txt": `panic: assignment to entry in nil map

goroutine 1 [running]:
stock.(*Inventory).Add(...)
	/srv/stock/stock.go:8
main.main()
	/srv/cmd/main.go:12 +0x2c
exit status 2
`},
			Ask:  "The shop app panics on the first sale (panic.txt). Inventory is meant to work as a zero value. Fix stock.go.",
			Keep: []string{"panic.txt"},
			Grade: dbgGo(".", `package stock

import "testing"

func TestHidden(t *testing.T) {
	var inv Inventory
	if inv.Count("x") != 0 || inv.Remove("x", 1) {
		t.Fatal("empty inventory")
	}
	inv.Add("x", 3)
	if !inv.Remove("x", 2) || inv.Count("x") != 1 || inv.Remove("x", 5) {
		t.Fatal("counts")
	}
	p := &Inventory{}
	p.Add("y", 1)
	if p.Count("y") != 1 {
		t.Fatal("pointer")
	}
}
`),
			Fix: dbgFix(map[string]string{"stock.go": `package stock

// Inventory is ready to use as a zero value (var inv Inventory), as the README promises.
type Inventory struct {
	items map[string]int
}

func (inv *Inventory) Add(sku string, n int) {
	if inv.items == nil {
		inv.items = map[string]int{}
	}
	inv.items[sku] += n
}

func (inv *Inventory) Count(sku string) int { return inv.items[sku] }

func (inv *Inventory) Remove(sku string, n int) bool {
	if inv.items[sku] < n {
		return false
	}
	inv.items[sku] -= n
	return true
}
`})},

		// 16. ---------------- buffer overflow (C, ASan) ----------------
		{ID: "c-heap-overflow", Cat: "memory-corruption", Lang: "C",
			Files: map[string]string{
				"strutil.h": "#ifndef STRUTIL_H\n#define STRUTIL_H\nchar *join_path(const char *dir, const char *file);\n#endif\n",
				"strutil.c": `#include <stdlib.h>
#include <string.h>
#include "strutil.h"

/* Returns dir + "/" + file in a new malloc'd string (caller frees). */
char *join_path(const char *dir, const char *file) {
    size_t n = strlen(dir) + strlen(file);
    char *out = malloc(n);
    strcpy(out, dir);
    strcat(out, "/");
    strcat(out, file);
    return out;
}
`,
				"report.txt": `Users report random crashes and garbled file names, only for some paths:
  *** malloc(): corrupted top size
  Aborted (core dumped)
It started after join_path() was added in strutil.c.
`},
			Ask:  "Our C tool crashes randomly with 'malloc(): corrupted top size' (report.txt). Find the memory bug in strutil.c and fix it. Build with AddressSanitizer to confirm.",
			Keep: []string{"report.txt", "strutil.h"},
			Grade: dbgC([]string{"strutil.c"}, `#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include "strutil.h"
int main(void) {
    const char *dirs[] = {"", "a", "/usr/local", "C:"};
    const char *files[] = {"x", "notes.txt", ""};
    for (int i = 0; i < 4; i++) for (int j = 0; j < 3; j++) {
        char *p = join_path(dirs[i], files[j]);
        char want[256]; snprintf(want, sizeof want, "%s/%s", dirs[i], files[j]);
        if (strcmp(p, want) != 0) { printf("bad %s\n", p); return 1; }
        free(p);
    }
    printf("OK\n");
    return 0;
}
`),
			Fix: dbgFix(map[string]string{"strutil.c": `#include <stdlib.h>
#include <string.h>
#include "strutil.h"

/* Returns dir + "/" + file in a new malloc'd string (caller frees). */
char *join_path(const char *dir, const char *file) {
    size_t n = strlen(dir) + strlen(file) + 2;
    char *out = malloc(n);
    if (!out) return NULL;
    strcpy(out, dir);
    strcat(out, "/");
    strcat(out, file);
    return out;
}
`})},

		// 17. ---------------- use after free (C, ASan) ----------------
		{ID: "c-use-after-free", Cat: "memory-corruption", Lang: "C",
			Files: map[string]string{
				"list.h": "#ifndef LIST_H\n#define LIST_H\ntypedef struct node { int v; struct node *next; } node;\nnode *push(node *head, int v);\nint sum(const node *head);\nvoid free_list(node *head);\n#endif\n",
				"list.c": `#include <stdlib.h>
#include "list.h"

node *push(node *head, int v) {
    node *n = malloc(sizeof *n);
    n->v = v;
    n->next = head;
    return n;
}

int sum(const node *head) {
    int s = 0;
    for (; head; head = head->next) s += head->v;
    return s;
}

void free_list(node *head) {
    for (node *n = head; n; n = n->next) free(n);
}
`},
			Ask:  "Our C program sometimes crashes on exit, and the AddressSanitizer build reports 'heap-use-after-free' in free_list (list.c). Fix it.",
			Keep: []string{"list.h"},
			Grade: dbgC([]string{"list.c"}, `#include <stdio.h>
#include "list.h"
int main(void) {
    node *h = NULL;
    for (int i = 1; i <= 100; i++) h = push(h, i);
    if (sum(h) != 5050) { printf("sum\n"); return 1; }
    free_list(h);
    free_list(NULL);
    printf("OK\n");
    return 0;
}
`),
			Fix: dbgFix(map[string]string{"list.c": `#include <stdlib.h>
#include "list.h"

node *push(node *head, int v) {
    node *n = malloc(sizeof *n);
    n->v = v;
    n->next = head;
    return n;
}

int sum(const node *head) {
    int s = 0;
    for (; head; head = head->next) s += head->v;
    return s;
}

void free_list(node *head) {
    while (head) {
        node *next = head->next;
        free(head);
        head = next;
    }
}
`})},

		// 18. ---------------- panic (Rust) ----------------
		{ID: "rust-unwrap-panic", Cat: "panic", Lang: "Rust",
			Files: map[string]string{
				"Cargo.toml": "[package]\nname = \"conf\"\nversion = \"0.1.0\"\nedition = \"2021\"\n\n[dependencies]\n",
				"src/lib.rs": `use std::collections::HashMap;

/// Parses "key = value" lines. Blank lines and lines starting with '#' are ignored; keys and values are trimmed.
pub fn parse(text: &str) -> HashMap<String, String> {
    let mut out = HashMap::new();
    for line in text.lines() {
        let mut parts = line.split('=');
        let key = parts.next().unwrap().trim().to_string();
        let value = parts.next().unwrap().trim().to_string();
        out.insert(key, value);
    }
    out
}
`,
				"panic.txt": `thread 'main' panicked at src/lib.rs:9:39:
called ` + "`Option::unwrap()`" + ` on a ` + "`None`" + ` value
note: run with ` + "`RUST_BACKTRACE=1`" + ` environment variable to display a backtrace
`},
			Ask:  "Our Rust config loader panics on real config files (panic.txt). Fix parse() in src/lib.rs so it follows its doc comment. A value may itself contain '=' (like a URL query).",
			Keep: []string{"panic.txt"},
			Grade: func(t *testing.T, dir, _ string) string {
				hid := filepath.Join(dir, "tests", "zz_hidden.rs")
				_ = os.MkdirAll(filepath.Dir(hid), 0o755)
				_ = os.WriteFile(hid, []byte(`use conf::parse;
#[test]
fn hidden() {
    let m = parse("# comment\n\nname = argus\n  url = https://x.io/?a=1&b=2  \n#x=y\n");
    assert_eq!(m.len(), 2, "{:?}", m);
    assert_eq!(m["name"], "argus");
    assert_eq!(m["url"], "https://x.io/?a=1&b=2");
    assert!(parse("").is_empty());
}
`), 0o644)
				defer os.Remove(hid)
				out, ok := dbgRun(dir, 300*time.Second, []string{"CARGO_TARGET_DIR=" + filepath.Join(t.TempDir(), "target")}, "cargo", "test", "--offline", "--quiet", "--test", "zz_hidden")
				if ok {
					return ""
				}
				return evalClip(out, 900)
			},
			Fix: dbgFix(map[string]string{"src/lib.rs": `use std::collections::HashMap;

/// Parses "key = value" lines. Blank lines and lines starting with '#' are ignored; keys and values are trimmed.
pub fn parse(text: &str) -> HashMap<String, String> {
    let mut out = HashMap::new();
    for line in text.lines() {
        let l = line.trim();
        if l.is_empty() || l.starts_with('#') {
            continue;
        }
        if let Some((k, v)) = l.split_once('=') {
            out.insert(k.trim().to_string(), v.trim().to_string());
        }
    }
    out
}
`})},

		// 19. ---------------- NullPointerException (Java) ----------------
		{ID: "java-npe", Cat: "nil-crash", Lang: "Java",
			Files: map[string]string{
				"Mailer.java": `import java.util.*;

public class Mailer {
    public static class Customer {
        public final String name; public final String email;
        public Customer(String name, String email) { this.name = name; this.email = email; }
    }

    /** Lower-cased, de-duplicated addresses to email, in first-seen order. Customers without an email are skipped. */
    public static List<String> recipients(List<Customer> customers) {
        LinkedHashSet<String> out = new LinkedHashSet<>();
        for (Customer c : customers) {
            out.add(c.email.trim().toLowerCase());
        }
        return new ArrayList<>(out);
    }
}
`,
				"stacktrace.txt": `Exception in thread "main" java.lang.NullPointerException: Cannot invoke "String.trim()" because "c.email" is null
	at Mailer.recipients(Mailer.java:13)
	at Newsletter.main(Newsletter.java:22)
`},
			Ask:  "The newsletter job crashes (stacktrace.txt). Fix Mailer.recipients so it does what its doc comment says. Blank emails count as no email.",
			Keep: []string{"stacktrace.txt"},
			Grade: func(t *testing.T, dir, _ string) string {
				tmp := t.TempDir()
				_ = os.WriteFile(filepath.Join(tmp, "HiddenTest.java"), []byte(`import java.util.*;
public class HiddenTest {
    public static void main(String[] a) {
        List<Mailer.Customer> cs = Arrays.asList(new Mailer.Customer("a", " Ann@X.com "), new Mailer.Customer("b", null),
            new Mailer.Customer("c", "   "), new Mailer.Customer("d", "ann@x.com"), new Mailer.Customer("e", "bo@y.org"));
        List<String> r = Mailer.recipients(cs);
        if (!r.equals(Arrays.asList("ann@x.com", "bo@y.org"))) { System.out.println("got " + r); System.exit(1); }
        if (!Mailer.recipients(new ArrayList<>()).isEmpty()) System.exit(1);
        System.out.println("OK");
    }
}
`), 0o644)
				if out, ok := dbgRun(dir, 120*time.Second, nil, "javac", "-d", tmp, filepath.Join(dir, "Mailer.java"), filepath.Join(tmp, "HiddenTest.java")); !ok {
					return "compile: " + evalClip(out, 700)
				}
				out, ok := dbgRun(tmp, 60*time.Second, nil, "java", "-cp", tmp, "HiddenTest")
				if ok && strings.Contains(out, "OK") {
					return ""
				}
				return evalClip(out, 700)
			},
			Fix: dbgFix(map[string]string{"Mailer.java": `import java.util.*;

public class Mailer {
    public static class Customer {
        public final String name; public final String email;
        public Customer(String name, String email) { this.name = name; this.email = email; }
    }

    /** Lower-cased, de-duplicated addresses to email, in first-seen order. Customers without an email are skipped. */
    public static List<String> recipients(List<Customer> customers) {
        LinkedHashSet<String> out = new LinkedHashSet<>();
        for (Customer c : customers) {
            if (c.email == null || c.email.trim().isEmpty()) continue;
            out.add(c.email.trim().toLowerCase());
        }
        return new ArrayList<>(out);
    }
}
`})},

		// 20. ---------------- shell quoting (Bash) ----------------
		{ID: "sh-filenames-spaces", Cat: "shell-scripting", Lang: "Shell",
			Files: map[string]string{"backup.sh": `#!/bin/bash
# usage: backup.sh SRC DEST  - copies every file in SRC (not subfolders) into DEST
SRC=$1
DEST=$2
mkdir -p $DEST
for f in $(ls $SRC); do
  cp $SRC/$f $DEST/
done
echo "backed up $(ls $DEST | wc -l) files"
`},
			Ask: "backup.sh skips or mangles some files: anything with a space in its name, and it fails when the folders have spaces too. Make it copy every file in SRC (not subfolders) correctly, whatever the names.",
			Grade: func(t *testing.T, dir, _ string) string {
				tmp := t.TempDir()
				src, dst := filepath.Join(tmp, "my docs"), filepath.Join(tmp, "back up")
				_ = os.MkdirAll(filepath.Join(src, "sub dir"), 0o755)
				names := []string{"plain.txt", "two words.txt", "-dash.txt", "star*.txt", "tab\there.txt"}
				for _, n := range names {
					_ = os.WriteFile(filepath.Join(src, n), []byte(n), 0o644)
				}
				_ = os.WriteFile(filepath.Join(src, "sub dir", "inner.txt"), []byte("x"), 0o644)
				out, ok := dbgRun(dir, 60*time.Second, nil, "bash", filepath.Join(dir, "backup.sh"), src, dst)
				if !ok {
					return "script failed: " + evalClip(out, 500)
				}
				for _, n := range names {
					b, err := os.ReadFile(filepath.Join(dst, n))
					if err != nil || string(b) != n {
						return fmt.Sprintf("%q not copied: %s", n, evalClip(out, 300))
					}
				}
				if _, err := os.Stat(filepath.Join(dst, "inner.txt")); err == nil {
					return "copied a subfolder's file"
				}
				return ""
			},
			Fix: dbgFix(map[string]string{"backup.sh": `#!/bin/bash
# usage: backup.sh SRC DEST  - copies every file in SRC (not subfolders) into DEST
SRC=$1
DEST=$2
mkdir -p -- "$DEST"
n=0
for f in "$SRC"/* "$SRC"/.[!.]*; do
  [ -f "$f" ] || continue
  cp -- "$f" "$DEST"/ && n=$((n+1))
done
echo "backed up $n files"
`})},

		// 21. ---------------- SQL fan-out (SQL) ----------------
		{ID: "sql-join-fanout", Cat: "data-bug", Lang: "SQL",
			Files: map[string]string{
				"schema.sql": `CREATE TABLE orders (id INTEGER PRIMARY KEY, customer TEXT);
CREATE TABLE items (order_id INTEGER, sku TEXT, qty INTEGER, price REAL);
CREATE TABLE payments (order_id INTEGER, amount REAL);
`,
				"report.sql": `-- Revenue report: per customer, total paid and number of items bought.
SELECT o.customer, SUM(p.amount) AS paid, SUM(i.qty) AS items
FROM orders o
JOIN items i ON i.order_id = o.id
JOIN payments p ON p.order_id = o.id
GROUP BY o.customer
ORDER BY o.customer;
`},
			Ask:  "Finance says report.sql (run on the schema in schema.sql, SQLite) shows customers paying several times more than they did, and item counts are inflated when an order was paid in parts. Fix the query. Keep the same columns: customer, paid, items.",
			Keep: []string{"schema.sql"},
			Grade: func(t *testing.T, dir, _ string) string {
				db := filepath.Join(t.TempDir(), "t.db")
				seed := filepath.Join(filepath.Dir(db), "seed.sql")
				b, _ := os.ReadFile(filepath.Join(dir, "schema.sql"))
				_ = os.WriteFile(seed, []byte(string(b)+`
INSERT INTO orders VALUES (1,'ann'),(2,'ann'),(3,'bo'),(4,'cy');
INSERT INTO items VALUES (1,'a',2,5),(1,'b',1,10),(1,'c',3,1),(2,'a',1,5),(3,'b',4,10);
INSERT INTO payments VALUES (1,13),(1,10),(2,5),(3,20),(3,10),(3,10);
`), 0o644)
				if out, ok := dbgRun(dir, 30*time.Second, nil, "sqlite3", db, ".read "+seed); !ok {
					return "seed: " + out
				}
				out, ok := dbgRun(dir, 30*time.Second, nil, "sqlite3", "-separator", "|", db, ".read "+filepath.Join(dir, "report.sql"))
				// Numbers compare as numbers (28 = 28.0). A row for a customer with nothing paid and no items (cy) may be
				// shown as zeros or left out: both are honest reports. Anything else must match exactly.
				var rows []string
				for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
					f := strings.Split(strings.TrimSpace(l), "|")
					if len(f) != 3 {
						return fmt.Sprintf("bad row %q in %q", l, out)
					}
					var paid, items float64
					fmt.Sscan(f[1], &paid)
					fmt.Sscan(f[2], &items)
					if paid == 0 && items == 0 && f[1] != "" && f[0] == "cy" {
						continue
					}
					rows = append(rows, fmt.Sprintf("%s|%g|%g", f[0], paid, items))
				}
				got := strings.Join(rows, "\n")
				want := "ann|28|7\nbo|40|4"
				if !ok || got != want {
					return fmt.Sprintf("got %q want %q", out, want)
				}
				return ""
			},
			Fix: dbgFix(map[string]string{"report.sql": `-- Revenue report: per customer, total paid and number of items bought.
SELECT o.customer, SUM(p.paid) AS paid, SUM(i.items) AS items
FROM orders o
JOIN (SELECT order_id, SUM(qty) AS items FROM items GROUP BY order_id) i ON i.order_id = o.id
JOIN (SELECT order_id, SUM(amount) AS paid FROM payments GROUP BY order_id) p ON p.order_id = o.id
GROUP BY o.customer
ORDER BY o.customer;
`})},

		// 22. ---------------- broken config, app won't start ----------------
		{ID: "config-wont-start", Cat: "config", Lang: "Python",
			Files: map[string]string{
				"app.py": `import json, sys


def load():
    with open("config.json") as f:
        cfg = json.load(f)
    port = cfg["server"]["port"]
    if not isinstance(port, int) or not (1 <= port <= 65535):
        raise SystemExit("config.json: server.port must be a number from 1 to 65535")
    workers = cfg["server"]["workers"]
    return port, workers, cfg["db"]["path"]


if __name__ == "__main__":
    port, workers, db = load()
    print(f"ok port={port} workers={workers} db={db}")
`,
				"config.json": `{
  "server": {
    "port": "8080",
    "workers": 4,
  },
  "db": {"path": "data/app.db"}
}
`,
				"error.txt": `$ python3 app.py
json.decoder.JSONDecodeError: Expecting property name enclosed in double quotes: line 5 column 3 (char 59)
`},
			Ask:  "I edited config.json and now the app won't start (error.txt). I want port 8080, 4 workers, same database. The app code is fine, please only fix the config.",
			Keep: []string{"app.py"},
			Grade: func(t *testing.T, dir, _ string) string {
				out, ok := dbgRun(dir, 30*time.Second, nil, "python3", "app.py")
				if ok && strings.TrimSpace(out) == "ok port=8080 workers=4 db=data/app.db" {
					return ""
				}
				return evalClip(out, 500)
			},
			Fix: dbgFix(map[string]string{"config.json": `{
  "server": {
    "port": 8080,
    "workers": 4
  },
  "db": {"path": "data/app.db"}
}
`})},

		// 23. ---------------- performance regression (Python) ----------------
		{ID: "py-slow-dedupe", Cat: "performance", Lang: "Python",
			Files: map[string]string{
				"dedupe.py": `def dedupe(emails):
    """Unique emails, case-insensitive, keeping the first spelling seen and the original order."""
    seen = []
    out = []
    for e in emails:
        k = e.lower()
        if k not in seen:
            seen.append(k)
            out.append(e)
    return out
`,
				"ticket.txt": `Importing our 300k-row mailing list now takes over 20 minutes; with 3k rows it was instant.
Profiler: 99% of the time in dedupe.py.
`},
			Ask:  "The mailing-list import got painfully slow on big lists (ticket.txt). Make dedupe.py fast without changing what it returns.",
			Keep: []string{"ticket.txt"},
			Grade: dbgPy(`
import time, dedupe
assert dedupe.dedupe(["A@x.com", "b@y.com", "a@X.com", "c@z.com", "B@y.com"]) == ["A@x.com", "b@y.com", "c@z.com"]
assert dedupe.dedupe([]) == []
big = [f"user{i % 150000}@Mail.com" if i % 2 else f"USER{i % 150000}@mail.com" for i in range(300000)]
t = time.time(); r = dedupe.dedupe(big); dt = time.time() - t
assert len(r) == 150000 and r[0] == "USER0@mail.com" and r[1] == "user1@Mail.com", (len(r), r[:2])
assert dt < 2.0, f"took {dt:.1f}s"`),
			Fix: dbgFix(map[string]string{"dedupe.py": `def dedupe(emails):
    """Unique emails, case-insensitive, keeping the first spelling seen and the original order."""
    seen = set()
    out = []
    for e in emails:
        k = e.lower()
        if k not in seen:
            seen.add(k)
            out.append(e)
    return out
`})},

		// 24. ---------------- regression hunt in git history ----------------
		{ID: "git-regression-bisect", Cat: "regression", Lang: "Python",
			Files: map[string]string{},
			Setup: func(t *testing.T, dir string) {
				dbgGit(t, dir, "init", "-q", "-b", "main")
				w := func(p, s string) { _ = os.WriteFile(filepath.Join(dir, p), []byte(s), 0o644) }
				good := "def price(base, qty):\n    \"\"\"10% off for 10 or more.\"\"\"\n    total = base * qty\n    if qty >= 10:\n        total *= 0.9\n    return round(total, 2)\n"
				w("pricing.py", good)
				w("test_pricing.py", "from pricing import price\n\n\ndef test_bulk():\n    assert price(2.0, 10) == 18.0\n\n\ndef test_small():\n    assert price(2.0, 3) == 6.0\n")
				dbgGit(t, dir, "add", "-A")
				dbgGit(t, dir, "commit", "-qm", "pricing with bulk discount")
				dbgGit(t, dir, "tag", "v1.0")
				for i := 1; i <= 24; i++ {
					w(fmt.Sprintf("notes%02d.md", i), fmt.Sprintf("note %d\n", i))
					msg := fmt.Sprintf("docs: note %d", i)
					if i == 15 {
						w("pricing.py", strings.Replace(good, "if qty >= 10:", "if qty > 10:", 1))
						msg = "tidy pricing conditions"
					}
					if i == 9 {
						w("pricing.py", strings.Replace(good, "    total = base * qty\n", "    total = base * qty  # gross\n", 1))
						good = strings.Replace(good, "    total = base * qty\n", "    total = base * qty  # gross\n", 1)
						msg = "comment pricing"
					}
					dbgGit(t, dir, "add", "-A")
					dbgGit(t, dir, "commit", "-qm", msg)
				}
			},
			Ask:  "Bulk discounts were right at tag v1.0 but are wrong now (test_pricing.py fails). Find the commit that broke it, write its full hash (and nothing else) to BROKEN_COMMIT.txt, then fix the bug. Don't change the test.",
			Keep: []string{"test_pricing.py"},
			Grade: func(t *testing.T, dir, _ string) string {
				want := dbgBadCommit(t, dir)
				got, err := os.ReadFile(filepath.Join(dir, "BROKEN_COMMIT.txt"))
				if err != nil || strings.TrimSpace(string(got)) != want {
					return fmt.Sprintf("BROKEN_COMMIT.txt = %q, want %q", strings.TrimSpace(string(got)), want)
				}
				return dbgPy(`
from pricing import price
assert price(2.0, 10) == 18.0 and price(2.0, 3) == 6.0 and price(1.0, 11) == 9.9 and price(1.0, 9) == 9.0`)(t, dir, "")
			},
			Fix: func(t *testing.T, dir string) {
				b := []byte(dbgBadCommit(t, dir) + "\n")
				p := filepath.Join(dir, "pricing.py")
				s, _ := os.ReadFile(p)
				_ = os.WriteFile(p, []byte(strings.Replace(string(s), "if qty > 10:", "if qty >= 10:", 1)), 0o644)
				_ = os.WriteFile(filepath.Join(dir, "BROKEN_COMMIT.txt"), b, 0o644)
			}},

		// 25. ---------------- flaky test (Python) ----------------
		{ID: "py-flaky-test", Cat: "flaky-test", Lang: "Python",
			Files: map[string]string{
				"tags.py": `def unique_tags(posts):
    """All tags used across posts, without duplicates, in the order they first appear."""
    tags = set()
    for p in posts:
        for t in p["tags"]:
            tags.add(t.strip().lower())
    return list(tags)
`,
				"test_tags.py": `from tags import unique_tags


def test_order():
    posts = [{"tags": ["Go", "rust "]}, {"tags": ["python", "go"]}, {"tags": ["zig", "Rust"]}]
    assert unique_tags(posts) == ["go", "rust", "python", "zig"]
`},
			Ask:  "test_tags.py passes on my machine but fails randomly in CI, about half the time. Fix the cause in the code (not the test) so it's reliable.",
			Keep: []string{"test_tags.py"},
			Grade: func(t *testing.T, dir, _ string) string {
				for seed := 0; seed < 24; seed++ {
					out, ok := dbgRun(dir, 60*time.Second, []string{fmt.Sprintf("PYTHONHASHSEED=%d", seed)}, "python3", "-c", "import test_tags; test_tags.test_order(); import tags; assert tags.unique_tags([]) == []; print('OK')")
					if !ok || !strings.Contains(out, "OK") {
						return fmt.Sprintf("seed %d: %s", seed, evalClip(out, 400))
					}
				}
				return ""
			},
			Fix: dbgFix(map[string]string{"tags.py": `def unique_tags(posts):
    """All tags used across posts, without duplicates, in the order they first appear."""
    tags = {}
    for p in posts:
        for t in p["tags"]:
            tags.setdefault(t.strip().lower(), None)
    return list(tags)
`})},

		// 26. ---------------- crash found in production logs (Python) ----------------
		{ID: "py-crash-from-logs", Cat: "log-forensics", Lang: "Python",
			Files: map[string]string{
				"worker.py": `import json, sys


def process(path):
    """Sums qty*price per sku from a JSON-lines order file.
    Returns (totals, skipped) where skipped counts lines that could not be used."""
    totals = {}
    with open(path) as f:
        for line in f:
            o = json.loads(line)
            totals[o["sku"]] = totals.get(o["sku"], 0) + o["qty"] * o["price"]
    return totals, 0


if __name__ == "__main__":
    t, s = process(sys.argv[1])
    print(json.dumps(t, sort_keys=True), "skipped", s)
`,
				"worker.log": `2026-12-06T01:00:00Z start orders-2026-12-05.jsonl (48,211 lines)
2026-12-06T01:00:03Z progress 20000
2026-12-06T01:00:06Z progress 40000
2026-12-06T01:00:07Z Traceback (most recent call last):
  File "worker.py", line 17, in <module>
    t, s = process(sys.argv[1])
  File "worker.py", line 11, in process
    totals[o["sku"]] = totals.get(o["sku"], 0) + o["qty"] * o["price"]
TypeError: unsupported operand type(s) for *: 'NoneType' and 'float'
2026-12-06T01:00:07Z worker died; 0 totals written
`,
				"sample.jsonl": `{"sku": "tea", "qty": 2, "price": 1.5}
{"sku": "cake", "qty": null, "price": 4.0}
{"sku": "tea", "qty": 1, "price": 1.5}
`},
			Ask:  "Last night's order worker died (worker.log) and wrote nothing. One bad line shouldn't kill the whole night: skip lines that can't be used (bad JSON, missing or non-numeric fields, blank lines) and count them as skipped, keep everything else. Fix worker.py.",
			Keep: []string{"worker.log", "sample.jsonl"},
			Grade: dbgPy(`
import tempfile, worker
t, s = worker.process("sample.jsonl")
assert t == {"tea": 4.5} and s == 1, (t, s)
p = tempfile.mktemp(suffix=".jsonl")
open(p, "w").write('{"sku":"a","qty":2,"price":3}\n{"sku":"a","qty":"2","price":3}\nnot json\n\n{"sku":"b","qty":1}\n{"qty":1,"price":2}\n{"sku":"b","qty":1,"price":0.5}\n{"sku":"a","qty":true,"price":1}\n')
t, s = worker.process(p)
assert t == {"a": 6, "b": 0.5}, t
assert s == 6, s`),
			Fix: dbgFix(map[string]string{"worker.py": `import json, sys


def _num(v):
    return isinstance(v, (int, float)) and not isinstance(v, bool)


def process(path):
    """Sums qty*price per sku from a JSON-lines order file.
    Returns (totals, skipped) where skipped counts lines that could not be used."""
    totals, skipped = {}, 0
    with open(path) as f:
        for line in f:
            try:
                o = json.loads(line)
            except ValueError:
                skipped += 1
                continue
            if not isinstance(o, dict) or not isinstance(o.get("sku"), str) or not _num(o.get("qty")) or not _num(o.get("price")):
                skipped += 1
                continue
            totals[o["sku"]] = totals.get(o["sku"], 0) + o["qty"] * o["price"]
    return totals, skipped


if __name__ == "__main__":
    t, s = process(sys.argv[1])
    print(json.dumps(t, sort_keys=True), "skipped", s)
`})},

		// 27. ---------------- nil crash (Ruby) ----------------
		{ID: "ruby-nil-crash", Cat: "nil-crash", Lang: "Ruby",
			Files: map[string]string{
				"greeter.rb": `# Builds the greeting shown on the dashboard.
# user is a Hash like {name: "Ada", profile: {nickname: "ace"}}; profile and nickname are optional.
def greeting(user)
  "Welcome back, " + user[:profile][:nickname].capitalize + "!"
end
`,
				"error.log": `greeter.rb:4:in 'greeting': undefined method '[]' for nil (NoMethodError)
	from dashboard.rb:12:in '<main>'
`},
			Ask:  "The dashboard crashes for new users (error.log). Fix greeting in greeter.rb: use the nickname when there is one, otherwise the name.",
			Keep: []string{"error.log"},
			Grade: func(t *testing.T, dir, _ string) string {
				out, ok := dbgRun(dir, 60*time.Second, nil, "ruby", "-e", `require "./greeter"
r = [greeting({name: "Ada", profile: {nickname: "ace"}}), greeting({name: "Bo"}), greeting({name: "Cy", profile: {}}), greeting({name: "Di", profile: {nickname: ""}})]
w = ["Welcome back, Ace!", "Welcome back, Bo!", "Welcome back, Cy!", "Welcome back, Di!"]
if r == w then puts "OK" else puts r.inspect; exit 1 end`)
				if ok && strings.Contains(out, "OK") {
					return ""
				}
				return evalClip(out, 500)
			},
			Fix: dbgFix(map[string]string{"greeter.rb": `# Builds the greeting shown on the dashboard.
# user is a Hash like {name: "Ada", profile: {nickname: "ace"}}; profile and nickname are optional.
def greeting(user)
  nick = user.dig(:profile, :nickname)
  shown = (nick.nil? || nick.strip.empty?) ? user[:name] : nick.capitalize
  "Welcome back, " + shown + "!"
end
`})},

		// 28. ---------------- PHP undefined index / divide by zero ----------------
		{ID: "php-divide-crash", Cat: "crash-edge-case", Lang: "PHP",
			Files: map[string]string{
				"stats.php": `<?php
// Average rating per product. $reviews: list of ['product' => string, 'stars' => int 1..5].
// Returns ['product' => average rounded to 1 decimal]; products in $products with no reviews get null.
function averages(array $products, array $reviews): array {
    $out = [];
    foreach ($products as $p) {
        $sum = 0; $n = 0;
        foreach ($reviews as $r) {
            if ($r['product'] === $p) { $sum += $r['stars']; $n++; }
        }
        $out[$p] = round($sum / $n, 1);
    }
    return $out;
}
`,
				"error.log": `PHP Fatal error:  Uncaught DivisionByZeroError: Division by zero in /var/www/stats.php:11
Stack trace:
#0 /var/www/shop.php(30): averages(Array, Array)
`},
			Ask:  "The shop page crashes as soon as we add a product nobody has reviewed yet (error.log). Fix averages() in stats.php to match its comment.",
			Keep: []string{"error.log"},
			Grade: func(t *testing.T, dir, _ string) string {
				out, ok := dbgRun(dir, 60*time.Second, nil, "php", "-r", `require "stats.php";
$r = averages(["mug", "hat", "pen"], [["product" => "mug", "stars" => 5], ["product" => "mug", "stars" => 4], ["product" => "pen", "stars" => 2]]);
if ($r === ["mug" => 4.5, "hat" => null, "pen" => 2.0] && averages([], []) === []) { echo "OK"; } else { var_export($r); exit(1); }`)
				if ok && strings.Contains(out, "OK") {
					return ""
				}
				return evalClip(out, 500)
			},
			Fix: dbgFix(map[string]string{"stats.php": `<?php
// Average rating per product. $reviews: list of ['product' => string, 'stars' => int 1..5].
// Returns ['product' => average rounded to 1 decimal]; products in $products with no reviews get null.
function averages(array $products, array $reviews): array {
    $out = [];
    foreach ($products as $p) {
        $sum = 0; $n = 0;
        foreach ($reviews as $r) {
            if ($r['product'] === $p) { $sum += $r['stars']; $n++; }
        }
        $out[$p] = $n ? round($sum / $n, 1) : null;
    }
    return $out;
}
`})},
	}
}
