package tools

// 0.26.3 (the owner, 2026-11-30, the Downloads tidy on 0.26.1): the big fix held (plan first, real
// Trash, undo), and what was left was friction and wording:
//
//   - four junk files became four "Delete?" cards, each saying "Deleting can't be undone from
//     inside Argus", though they went to the Trash and undo brought them back;
//   - the plan's counts didn't add up (35 on the card, 33 in the text, 34 real);
//   - three files of random bytes were called "OpenPGP keys", and `untitled` was junk while
//     files just like it were kept;
//   - ordinary Downloads moves asked "outside this project?" because the chat was still in
//     the bake sale design's folder;
//   - undo left an empty Documents/ behind.
//
// This file holds the helpers for those fixes and file_plan, which turns a plan into exact
// counts that add up to the inventory.

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// ---------------- random-looking bytes ----------------

// looksRandom: no format, no text, bytes spread evenly (encrypted, compressed without a
// header, or garbage). `file` often names such data a "PGP key" or "data"; it is neither.
func looksRandom(b []byte) bool {
	if len(b) < 64 {
		return false
	}
	var n [256]int
	for _, c := range b {
		n[c]++
	}
	h := 0.0
	for _, k := range n {
		if k > 0 {
			p := float64(k) / float64(len(b))
			h -= p * math.Log2(p)
		}
	}
	// 512 random bytes measure about 7.6 bits a byte; text and most binary formats stay well under 6.5.
	limit := 7.0
	if len(b) < 256 {
		limit = math.Log2(float64(len(b))) - 0.9
	}
	return h >= limit
}

// ---------------- the last inventory ----------------

var lastInv struct {
	sync.Mutex
	at    time.Time
	check map[string]string // absolute path → its check, worded as the inventory said it
	dir   map[string]string // absolute path → the inventoried folder
	files map[string][]string
}

func rememberInventory(inv *Inv) {
	lastInv.Lock()
	defer lastInv.Unlock()
	if lastInv.check == nil || time.Since(lastInv.at) > time.Hour {
		lastInv.check, lastInv.dir, lastInv.files = map[string]string{}, map[string]string{}, map[string][]string{}
	}
	lastInv.at = time.Now()
	abs, _ := filepath.Abs(inv.Dir)
	var all []string
	for _, f := range inv.Files {
		p := filepath.Join(abs, filepath.FromSlash(f.Rel))
		lastInv.check[p] = checkGroup(f.Verdict)
		lastInv.dir[p] = abs
		all = append(all, p)
	}
	lastInv.files[abs] = all
}

// checkGroup is the part of a verdict that decides: "unreadable (named .pdf but …)" and
// "unreadable (named .docx but …)" are one group, "unreadable".
//
// "unreadable" (a name that promises a format the bytes don't have) and "unidentified" (no
// extension, no format) are one group: either way nothing in the file can be opened, and
// the name alone is no reason to keep one and bin another (the owner: `untitled` was junk while
// three files just like it were kept).
func checkGroup(v string) string {
	head := v
	if i := strings.Index(v, " ("); i > 0 {
		head = v[:i]
	}
	if head == "unreadable" || head == "unidentified" {
		return "no recognisable content"
	}
	return head
}

type suspectGroup struct {
	check string
	files []string
}

func (inv *Inv) suspectGroups() []suspectGroup {
	by := map[string][]string{}
	var order []string
	for _, f := range inv.Files {
		if strings.HasPrefix(f.Verdict, "ok") {
			continue
		}
		g := checkGroup(f.Verdict)
		if _, ok := by[g]; !ok {
			order = append(order, g)
		}
		by[g] = append(by[g], f.Rel)
	}
	out := make([]suspectGroup, 0, len(order))
	for _, g := range order {
		out = append(out, suspectGroup{g, by[g]})
	}
	return out
}

// sameCheckLeft: a removal that would split an inventory group says so, naming the files
// it would leave behind. "" = fine (no inventory, no flagged files, or whole groups).
func sameCheckLeft(paths []string) string {
	lastInv.Lock()
	defer lastInv.Unlock()
	if lastInv.check == nil || time.Since(lastInv.at) > time.Hour {
		return ""
	}
	going := map[string]bool{}
	for _, p := range paths {
		a, _ := filepath.Abs(p)
		going[a] = true
	}
	var notes []string
	seen := map[string]bool{}
	for p := range going {
		g, ok := lastInv.check[p]
		if !ok || strings.HasPrefix(g, "ok") || seen[g] {
			continue
		}
		seen[g] = true
		var left []string
		for _, q := range lastInv.files[lastInv.dir[p]] {
			if lastInv.check[q] == g && !going[q] {
				if _, err := os.Lstat(q); err == nil {
					left = append(left, filepath.Base(q))
				}
			}
		}
		if len(left) > 0 {
			sort.Strings(left)
			notes = append(notes, fmt.Sprintf("%s has the check %q, like %s, which you're keeping", filepath.Base(p), g, strings.Join(firstN(left, 6), ", ")))
		}
	}
	if len(notes) == 0 {
		return ""
	}
	sort.Strings(notes)
	return "Not done, and the user wasn't asked: " + strings.Join(notes, "; ") + ". Files with the same check get the same decision: remove the whole group or keep it, or pass differs with the real reason they differ (something the user said, or a fact from the inventory)."
}

// ---------------- one Trash question ----------------

func trashTitle(n int) string {
	if n == 1 {
		return "Move to the Trash?"
	}
	return fmt.Sprintf("Move %d items to the Trash?", n)
}

var trashAsked struct {
	sync.Mutex
	at map[string]time.Time
}

func trashKey(e *Env) string {
	if e != nil && e.Conv != nil {
		return e.Conv()
	}
	return ""
}

func noteTrashAsked(e *Env) {
	trashAsked.Lock()
	defer trashAsked.Unlock()
	if trashAsked.at == nil {
		trashAsked.at = map[string]time.Time{}
	}
	trashAsked.at[trashKey(e)] = time.Now()
}

// recentlyAskedTrash: this chat asked to remove something in the last few minutes (the same
// job, one file at a time).
func recentlyAskedTrash(e *Env) bool {
	trashAsked.Lock()
	defer trashAsked.Unlock()
	k := trashKey(e)
	if k == "" {
		return false // no chat to tie it to (a bare Env): ask every time
	}
	t, ok := trashAsked.at[k]
	return ok && time.Since(t) < 3*time.Minute
}

// MergeDeletes turns several file_delete calls in one reply into one file_trash call, so the
// user gets one question. It returns the index of the merged call and its arguments, and
// -1 when there is nothing to merge (fewer than two file_delete calls).
func MergeDeletes(names, rawArgs []string) (int, string) {
	first := -1
	var paths []string
	for i, n := range names {
		if n != "file_delete" {
			continue
		}
		var a map[string]any
		if err := json.Unmarshal([]byte(rawArgs[i]), &a); err != nil {
			return -1, ""
		}
		p, _ := a["path"].(string)
		if strings.TrimSpace(p) == "" {
			return -1, ""
		}
		if first < 0 {
			first = i
		}
		paths = append(paths, p)
	}
	if len(paths) < 2 {
		return -1, ""
	}
	out, _ := json.Marshal(map[string]any{"paths": paths})
	return first, string(out)
}

// MergedNote is the result the other merged file_delete calls get.
const MergedNote = "Merged into the one Trash question with the other files in this reply; see that file_trash result."

// ---------------- moves inside one folder ----------------

// withinOneFolder: every move goes from a folder into that same folder or one under it
// (sorting Downloads into Downloads/Images). Such a batch isn't "outside this project".
func withinOneFolder(moves []Move) bool {
	if len(moves) == 0 {
		return false
	}
	root := ""
	for _, m := range moves {
		d := filepath.Dir(filepath.Clean(m.From))
		if root == "" || inside(d, root) {
			root = d
		} else if !inside(root, d) {
			return false
		}
	}
	h, _ := os.UserHomeDir()
	if root == h || root == "/" || filepath.Dir(root) == root || catastrophicPath(root) {
		return false
	}
	for _, m := range moves {
		if !inside(root, filepath.Clean(m.To)) {
			return false
		}
	}
	return true
}

// ---------------- undo leaves no empty folders ----------------

// missingDirs lists d and the parents of d that don't exist yet, outermost first.
func missingDirs(d string) []string {
	var out []string
	for p := filepath.Clean(d); ; p = filepath.Dir(p) {
		if _, err := os.Lstat(p); err == nil {
			break
		}
		out = append([]string{p}, out...)
		if filepath.Dir(p) == p {
			break
		}
	}
	return out
}

// removeEmptyMade removes the folders a move batch created, deepest first, when undo left
// them empty. Batches from before 0.26.3 didn't record them: their destination folders go,
// and so does each empty parent up to the folder the files came from.
func removeEmptyMade(b *batch) {
	if len(b.Made) > 0 {
		ds := append([]string(nil), b.Made...)
		sort.Slice(ds, func(i, j int) bool { return len(ds[i]) > len(ds[j]) })
		for _, d := range ds {
			_ = os.Remove(d) // only succeeds when empty
		}
		return
	}
	for _, m := range b.Done {
		src := filepath.Dir(m.From)
		for d := filepath.Dir(m.To); inside(src, d) && d != src; d = filepath.Dir(d) {
			if os.Remove(d) != nil {
				break
			}
		}
	}
}

// ---------------- file_plan ----------------

func init() {
	register("file_plan", "Before asking the user to approve a tidy-up: check the plan against the inventory and get its exact numbers. Give where each file goes and what goes to the Trash; files you don't mention stay where they are. It returns the plan with counts that add up to the folder's file count (quote them as they are) and flags files that are missing, listed twice, or split from others with the same check. Read-only: nothing moves.",
		[]prop{p("path", "string", "The folder being tidied"), p("moves", "array<object>", "[{\"from\": \"photo.jpg\", \"to\": \"Images/\"}, …]"), p("trash", "array", "Files to send to the Trash")},
		[]string{"path"}, func(e *Env, a args) string {
			dir := expand(e, a.s("path"))
			if st, err := os.Stat(dir); err != nil || !st.IsDir() {
				return "Error: not a folder: " + dir
			}
			var moves []Move
			if a["moves"] != nil {
				ms, err := moveList(a["moves"])
				if err != nil {
					return "Error: " + err.Error()
				}
				moves = ms
			}
			var trash []string
			if l, ok := a["trash"].([]any); ok {
				for _, x := range l {
					if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
						trash = append(trash, s)
					}
				}
			}
			inv, err := Inventory(dir, false, 5000)
			if err != nil {
				return "Error: " + err.Error()
			}
			return PlanReport(dir, inv, moves, trash, func(s string) string { return expand(e, s) })
		})
}

// PlanReport is file_plan's answer: per destination, the count and the names; the Trash; what
// stays; the sum; and anything that doesn't fit the inventory.
func PlanReport(dir string, inv *Inv, moves []Move, trash []string, abs func(string) string) string {
	dir, _ = filepath.Abs(dir)
	resolve := func(s string) string {
		if !filepath.IsAbs(s) && !strings.HasPrefix(s, "~") {
			s = filepath.Join(dir, s)
		}
		r, _ := filepath.Abs(abs(s))
		return r
	}
	known := map[string]bool{}
	for _, f := range inv.Files {
		known[filepath.Join(dir, filepath.FromSlash(f.Rel))] = true
	}
	used := map[string]string{}
	var problems []string
	dest := map[string][]string{}
	var destOrder []string
	take := func(p, where string) bool {
		if !known[p] {
			problems = append(problems, filepath.Base(p)+" isn't in the folder's inventory")
			return false
		}
		if prev, ok := used[p]; ok {
			problems = append(problems, filepath.Base(p)+" is planned twice ("+prev+" and "+where+")")
			return false
		}
		used[p] = where
		return true
	}
	for _, m := range moves {
		from := resolve(m.From)
		to := m.To
		var d string
		if strings.HasSuffix(to, "/") || strings.HasSuffix(to, string(filepath.Separator)) {
			d = resolve(to)
		} else if st, err := os.Stat(resolve(to)); err == nil && st.IsDir() {
			d = resolve(to)
		} else {
			d = filepath.Dir(resolve(to))
		}
		label := d
		if r, err := filepath.Rel(dir, d); err == nil && !strings.HasPrefix(r, "..") {
			label = filepath.ToSlash(r)
		}
		if label == "." {
			label = "(renamed in place)"
		}
		if !take(from, label) {
			continue
		}
		if _, ok := dest[label]; !ok {
			destOrder = append(destOrder, label)
		}
		dest[label] = append(dest[label], filepath.Base(from))
	}
	var trashed []string
	for _, t := range trash {
		p := resolve(t)
		if take(p, "Trash") {
			trashed = append(trashed, filepath.Base(p))
		}
	}
	var stay []string
	for _, f := range inv.Files {
		if _, ok := used[filepath.Join(dir, filepath.FromSlash(f.Rel))]; !ok {
			stay = append(stay, f.Rel)
		}
	}
	moved := 0
	for _, l := range dest {
		moved += len(l)
	}
	sort.Strings(destOrder)
	var b strings.Builder
	fmt.Fprintf(&b, "PLAN for %s: %d files.\n", dir, len(inv.Files))
	for _, d := range destOrder {
		fmt.Fprintf(&b, "• %s (%d): %s\n", d, len(dest[d]), strings.Join(dest[d], ", "))
	}
	if len(trashed) > 0 {
		fmt.Fprintf(&b, "• To the Trash (%d): %s\n", len(trashed), strings.Join(trashed, ", "))
	}
	if len(stay) > 0 {
		fmt.Fprintf(&b, "• Stay where they are (%d): %s\n", len(stay), strings.Join(stay, ", "))
	}
	fmt.Fprintf(&b, "TOTAL: %d = %d moved + %d to the Trash + %d staying.\n", len(inv.Files), moved, len(trashed), len(stay))
	if len(trashed) > 0 {
		var tp []string
		for _, t := range trash {
			tp = append(tp, resolve(t))
		}
		if odd := sameCheckLeft(tp); odd != "" {
			problems = append(problems, strings.TrimPrefix(odd, "Not done, and the user wasn't asked: "))
		}
	}
	if len(problems) > 0 {
		b.WriteString("FIX BEFORE ASKING: " + strings.Join(problems, "; ") + "\n")
	} else {
		b.WriteString("Use these numbers as they are when you ask the user; keep the question short (per folder: the count and a few names). After their yes: one file_move with these moves and one file_trash with these files.\n")
	}
	return strings.TrimRight(b.String(), "\n")
}
