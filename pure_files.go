package main

// 0.32.0 Stage 2: reading files comes back to the pure chat (docs/PURE-MODELS.md, "Stage 2"). Three read-only tools
// beside run_shell: file_read, file_list, file_search. They run the same handlers the old agent loop used
// (internal/tools/files.go), with short schemas of their own (every schema is sent on every call, so every word costs
// time to first token). The Stage 1 rules hold: the system line names what is sent, a call and its result stay
// together, a turn with no call is one model call, and what asks first comes from the approval switch:
//
//	Every mode (Ask, Auto, Full access, Plan): file tools run without asking. They only read (the owner, 2026-12-02:
//	"Reads are fine"). Commands still ask as in 0.31.0.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// pureFilesOn switches Stage 2 on. Off, a pure turn sends run_shell alone (0.31.0).
var pureFilesOn = true

const (
	pureReadName   = "file_read"
	pureListName   = "file_list"
	pureSearchName = "file_search"

	pureReadLines = 200   // lines file_read returns when the call names no limit
	pureFileCap   = 12000 // characters of a file tool's result the model gets back (the start is kept)
)

// pureFileNames are the Stage 2 tools in the order they are sent.
var pureFileNames = []string{pureReadName, pureListName, pureSearchName}

func isPureFile(name string) bool {
	return name == pureReadName || name == pureListName || name == pureSearchName
}

func pureTool(name, desc string, props map[string]any, required ...string) llm.Tool {
	var t llm.Tool
	t.Type = "function"
	t.Function.Name = name
	t.Function.Description = desc
	if required == nil {
		required = []string{}
	}
	t.Function.Parameters = map[string]any{"type": "object", "properties": props, "required": required}
	return t
}

func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
func num(desc string) map[string]any { return map[string]any{"type": "integer", "description": desc} }

// pureFileTools are the three schemas. Descriptions say what each returns, nothing about when to use it.
func pureFileTools() []llm.Tool {
	return []llm.Tool{
		pureTool(pureReadName, "Read a text file, or several in one call. Returns their lines with line numbers, "+strconv.Itoa(pureReadLines)+" at a time.",
			map[string]any{"path": str("File path, relative to the working folder or absolute (~ allowed)"),
				"paths":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Several files to read at once, in place of path"},
				"offset": num("First line, from 1"), "limit": num("How many lines")}),
		pureTool(pureListName, "List a folder as a tree with file sizes.",
			map[string]any{"path": str("Folder (default: the working folder)"), "depth": num("Levels, default 2")}),
		pureTool(pureSearchName, "Search the text of the files under a folder. Returns file:line: text for each matching line.",
			map[string]any{"pattern": str("Regular expression or plain text, case-insensitive"), "path": str("Folder (default: the working folder)"), "glob": str("File name filter, e.g. *.go"),
				"wait": num("Seconds to wait for a first match")}, "pattern"),
	}
}

// ---------------- names and arguments ----------------

// pureFileAliases are the names other agents use for the same three tools (normalised: lower case, letters and
// digits). "glob" and "find" look for file names, so they reach file_list with a name filter.
var pureFileAliases = map[string]string{
	"readfile": pureReadName, "fileread": pureReadName, "cat": pureReadName, "view": pureReadName, "viewfile": pureReadName,
	"openfile": pureReadName, "read": pureReadName, "readtextfile": pureReadName, "getfile": pureReadName, "showfile": pureReadName,
	"getfilecontents": pureReadName, "readfilecontent": pureReadName, "readfilecontents": pureReadName,
	"ls": pureListName, "listfiles": pureListName, "listdir": pureListName, "listdirectory": pureListName, "filelist": pureListName,
	"listfolder": pureListName, "dir": pureListName, "tree": pureListName, "listfilesandfolders": pureListName,
	"glob": pureListName, "findfiles": pureListName, "filesearchbyname": pureListName, "findfilebyname": pureListName,
	"grep": pureSearchName, "search": pureSearchName, "searchfiles": pureSearchName, "filesearch": pureSearchName,
	"grepsearch": pureSearchName, "ripgrep": pureSearchName, "rg": pureSearchName, "codebasesearch": pureSearchName,
	"searchcode": pureSearchName, "searchinfiles": pureSearchName, "findinfiles": pureSearchName,
}

// pureFileArgs are the argument names models use, per field of ours.
var (
	pathKeys    = []string{"path", "file_path", "filePath", "filepath", "file", "filename", "file_name", "target_file", "absolute_path", "uri", "dir", "directory", "folder", "dir_path", "target_directory", "relative_workspace_path", "root", "cwd", "location"}
	offsetKeys  = []string{"offset", "start_line", "startLine", "line_start", "start", "from", "line"}
	limitKeys   = []string{"limit", "max_lines", "lines", "line_count", "count", "n"}
	endKeys     = []string{"end_line", "endLine", "line_end", "end", "to"}
	depthKeys   = []string{"depth", "max_depth", "maxDepth", "levels", "level"}
	patternKeys = []string{"pattern", "query", "regex", "search", "text", "q", "search_term", "term", "needle", "keyword"}
	globKeys    = []string{"glob", "include", "includes", "file_pattern", "filePattern", "files", "filter", "name", "glob_pattern", "type"}
)

func firstStr(m map[string]any, keys []string) string {
	for _, k := range keys {
		switch v := m[k].(type) {
		case string:
			if s := strings.TrimSpace(v); s != "" {
				return s
			}
		case []any:
			for _, x := range v {
				if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
					return strings.TrimSpace(s)
				}
			}
		}
	}
	return ""
}

func firstInt(m map[string]any, keys []string) (int, bool) {
	for _, k := range keys {
		switch v := m[k].(type) {
		case float64:
			return int(v), true
		case string:
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
				return n, true
			}
		}
	}
	return 0, false
}

// pureFileArgsFor rewrites the arguments a model sent into the shape the tool takes. alias is the normalised name the
// model called ("glob" sends its pattern as a name filter). The result is JSON with only our field names.
func pureFileArgsFor(tool, alias, raw string) string {
	m := map[string]any{}
	raw = strings.TrimSpace(raw)
	if raw != "" {
		if json.Unmarshal([]byte(raw), &m) != nil {
			if p, ok := llm.ParseArgs(raw); ok {
				m = p
			} else {
				var s string
				if json.Unmarshal([]byte(raw), &s) == nil {
					raw = s
				}
				m = map[string]any{"path": strings.Trim(raw, "\"' ")}
			}
		}
	}
	// cat x / ls x / grep foo x sent as one command string
	if cmd := firstStr(m, []string{"command", "cmd", "args", "argv"}); cmd != "" && firstStr(m, pathKeys) == "" && firstStr(m, patternKeys) == "" {
		f := strings.Fields(cmd)
		if _, prog := pureFileAliases[normName(filepath.Base(firstOr(f)))]; len(f) > 0 && (prog || normName(f[0]) == alias) {
			f = f[1:]
		}
		var plain []string
		for _, x := range f {
			if !strings.HasPrefix(x, "-") {
				plain = append(plain, strings.Trim(x, "\"'"))
			}
		}
		switch {
		case tool == pureSearchName && len(plain) > 0:
			m["pattern"] = plain[0]
			if len(plain) > 1 {
				m["path"] = plain[1]
			}
		case len(plain) > 0:
			m["path"] = plain[0]
		}
	}
	out := map[string]any{}
	switch tool {
	case pureReadName:
		out["path"] = firstStr(m, pathKeys)
		if ps := pathList(m); len(ps) > 1 || (len(ps) == 1 && out["path"] == "") {
			out["paths"] = ps
			delete(out, "path")
		}
		off, hasOff := firstInt(m, offsetKeys)
		if vr, ok := m["view_range"].([]any); ok && len(vr) == 2 { // str_replace_editor's view
			a, _ := vr[0].(float64)
			b, _ := vr[1].(float64)
			off, hasOff = int(a), true
			if b >= a {
				out["limit"] = int(b-a) + 1
			}
		}
		if hasOff && off > 0 {
			out["offset"] = off
		}
		if l, ok := firstInt(m, limitKeys); ok && l > 0 {
			out["limit"] = l
		} else if e, ok := firstInt(m, endKeys); ok && e > 0 {
			start := max(off, 1)
			if e >= start {
				out["limit"] = e - start + 1
			}
		}
	case pureListName:
		if p := firstStr(m, pathKeys); p != "" {
			out["path"] = p
		}
		if d, ok := firstInt(m, depthKeys); ok && d > 0 {
			out["depth"] = d
		}
		g := firstStr(m, globKeys)
		if g == "" && (alias == "glob" || alias == "findfiles" || alias == "filesearchbyname" || alias == "findfilebyname") {
			g = firstStr(m, patternKeys)
		}
		if g != "" {
			out["glob"] = g
		}
	case pureSearchName:
		out["pattern"] = firstStr(m, patternKeys)
		if p := firstStr(m, pathKeys); p != "" {
			out["path"] = p
		}
		if g := firstStr(m, globKeys); g != "" {
			out["glob"] = g
		}
		if w := fileWaitOf(m); w > 0 {
			out["wait"] = int(w / time.Second)
		}
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// pureResolveIn maps a tool name a model wrote to one of the tools this turn sent ("" = none of them), and returns the
// normalised name it came as (for argument shapes that depend on it, like glob).
func pureResolveIn(name string, sent []string) (string, string) {
	s := strings.TrimSpace(name)
	for _, sep := range []string{".", ":", "/"} {
		if i := strings.LastIndex(s, sep); i >= 0 {
			s = s[i+1:]
		}
	}
	n := normName(s)
	has := func(t string) bool {
		for _, x := range sent {
			if x == t {
				return true
			}
		}
		return false
	}
	for _, t := range sent {
		if s == t || n == normName(t) {
			return t, n
		}
	}
	if t := pureScreenResolve(n); t != "" && has(t) { // Stage 9: distro_desktop, computer, desktop_screenshot …
		return t, n
	}
	if t := pureBrowserResolve(n); t != "" && has(t) { // 0.39.0: browser_navigate, browser_snapshot, take_screenshot …
		return t, n
	}
	if t := pureMemoryResolve(n); t != "" && has(t) { // 0.38.0: memory_search, save_memory, delete_memory …
		return t, n
	}
	if t := pureBrowserAliases[n]; t != "" && has(t) { // 0.40.0: browser_navigate, playwright, evaluate_js …
		return t, n
	}
	if t := pureWebResolve(n); t != "" && has(t) { // 0.37.0: google_search, fetch_url, browse …
		return t, n
	}
	if t := pureStage5Resolve(n); t != "" && has(t) { // 0.36.0: git_status, execute_code, pip_install …
		return t, n
	}
	if t, ok := pureJobAliases[n]; ok && has(t) { // 0.35.0: bash_output, kill_shell, send_input …
		return t, n
	}
	if t := pureDocResolve(n); t != "" && has(t) { // read_pdf, create_docx, edit_excel …
		return t, n
	}
	if t, ok := pureFileAliases[n]; ok && has(t) {
		return t, n
	}
	if t, ok := pureWriteAliases[n]; ok && has(t) { // 0.34.0: write_file, str_replace, edit_file …
		return t, n
	}
	if has(pureShellName) {
		if r := pureResolve(name); r == pureShellName {
			return r, n
		}
	}
	return llm.ResolveName(s, sent), n
}

// ---------------- running a call ----------------

// pureFileRun answers one file call: the tool's real output, or why it didn't run. Every answer is a fact.
func (a *App) pureFileRun(ctx context.Context, s *session, c llm.ToolCall) string {
	if d := pureDocFor(c.Function.Name, c.Function.Arguments); d != "" {
		c.Function.Name = d // a PDF, Word, Excel or PowerPoint file is read as a document (pure_docs.go)
		return a.pureDocRun(ctx, s, c)
	}
	m := map[string]any{}
	_ = json.Unmarshal([]byte(c.Function.Arguments), &m)
	name := c.Function.Name
	switch name {
	case pureReadName:
		if ps := pathList(m); len(ps) > 0 {
			return a.pureReadMany(ctx, s, m, ps)
		}
		if p, _ := m["path"].(string); strings.TrimSpace(p) == "" {
			return "Not run: the call had no path. " + pureReadName + " takes {\"path\": \"…\"} or {\"paths\": [\"…\", \"…\"]}."
		}
		if _, ok := m["limit"]; !ok {
			m["limit"] = pureReadLines
		}
	case pureSearchName:
		if p, _ := m["pattern"].(string); strings.TrimSpace(p) == "" {
			return "Not run: the call had no pattern. " + pureSearchName + " takes {\"pattern\": \"…\"}."
		}
	}
	env := *a.tenv(s)
	if g, _ := m["glob"].(string); name == pureListName && g != "" {
		return capHead(pureGlob(ctx, &env, m), pureFileCap, name)
	}
	wait := time.Duration(0)
	if name == pureSearchName {
		wait = fileWaitOf(m)
		delete(m, "wait") // the search itself takes no wait (pure_filewait.go waits around it)
	}
	b, _ := json.Marshal(m)
	var out, waited string
	if wait > 0 {
		root, _ := m["path"].(string)
		if full, ok := env.LocalPath(firstNonEmpty(root, ".")); ok {
			root = full
		}
		o, took, found := waitSearch(ctx, root, wait, func() string { return tools.RunCtx(ctx, &env, name, string(b)) })
		out = o
		switch {
		case found && took > 0:
			waited = "Waited " + jobDur(took) + " for a match. "
		case !found && ctx.Err() == nil:
			waited = "Waited " + jobDur(took) + "; nothing matched. "
		}
	} else {
		out = tools.RunCtx(ctx, &env, name, string(b))
	}
	out = capHead(waited+pureFileFacts(out), pureFileCap, name)
	if name == pureReadName {
		out += pureWholeFile(&env, m, out)
	}
	return out
}

// pathList is the files a read names as a list: "paths" (or a "path" sent as an array).
func pathList(m map[string]any) []string {
	var raw []any
	for _, k := range []string{"paths", "file_paths", "filePaths", "path", "files"} {
		if v, ok := m[k].([]any); ok {
			raw = v
			break
		}
	}
	var out []string
	for _, v := range raw {
		if p, ok := v.(string); ok && strings.TrimSpace(p) != "" {
			out = append(out, strings.TrimSpace(p))
		}
	}
	return out
}

// pureReadMany reads several files in one call, each under a "== path ==" line, and ends with the files whose bytes
// are the same. 5 Dec 2026 (real-task eval, Nemotron 3 Ultra): asked whether any files under docs/ are duplicates,
// the model read the five files one call each (6-7 calls) and compared them by eye; a read of several files is one
// call, and comparing bytes is the tool's job.
func (a *App) pureReadMany(ctx context.Context, s *session, m map[string]any, paths []string) string {
	const most = 20
	var b strings.Builder
	if len(paths) > most {
		fmt.Fprintf(&b, "[%d files named; the first %d are read]\n", len(paths), most)
		paths = paths[:most]
	}
	env := *a.tenv(s)
	sum := map[string][]string{}
	var order []string
	for i, p := range paths {
		one := map[string]any{"path": p, "limit": pureReadLines}
		for _, k := range []string{"offset", "limit"} {
			if v, ok := m[k]; ok {
				one[k] = v
			}
		}
		raw, _ := json.Marshal(one)
		var out string
		if pureDocFor(pureReadName, string(raw)) != "" {
			out = a.pureDocRead(ctx, s, p, map[string]any{}) // a document among the files (pure_docs.go)
		} else {
			out = pureFileFacts(tools.RunCtx(ctx, &env, pureReadName, string(raw)))
			out += pureWholeFile(&env, one, out)
		}
		if i > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString("== " + p + " ==\n" + out)
		if strings.HasPrefix(out, "Error") {
			continue
		}
		if full, ok := env.LocalPath(p); ok {
			if st, err := os.Stat(full); err == nil && !st.IsDir() && st.Size() <= 1<<20 {
				if data, err := os.ReadFile(full); err == nil {
					h := fmt.Sprintf("%x", sha256.Sum256(data))
					if _, seen := sum[h]; !seen {
						order = append(order, h)
					}
					sum[h] = append(sum[h], p)
				}
			}
		}
	}
	var same []string
	for _, h := range order {
		if len(sum[h]) > 1 {
			same = append(same, strings.Join(sum[h], " = "))
		}
	}
	tail := ""
	if len(order) > 1 || len(same) > 0 {
		if len(same) == 0 {
			tail = "\n\n[same bytes: none of these files]"
		} else {
			tail = "\n\n[same bytes: " + strings.Join(same, "; ") + "]"
		}
	}
	return capHead(b.String(), pureFileCap-len(tail), pureReadName) + tail
}

// pureWholeFile is the line under a read that showed the whole file: its lines, words and bytes, counted the way wc
// counts them. 5 Dec 2026 (real-task eval, Nemotron 3 Ultra): asked how many words essay.md has, the model read it
// and counted 43 of 44 in its head; counting is the tool's job, and the read already has the file.
func pureWholeFile(env *tools.Env, m map[string]any, out string) string {
	if strings.HasPrefix(out, "Error") || strings.Contains(out, "[result cut") {
		return ""
	}
	if off, ok := m["offset"].(float64); ok && off > 1 {
		return ""
	}
	p, _ := m["path"].(string)
	full, ok := env.LocalPath(p)
	if !ok {
		return ""
	}
	st, err := os.Stat(full)
	if err != nil || st.IsDir() || st.Size() > 1<<20 {
		return ""
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return ""
	}
	lines := strings.Count(string(data), "\n")
	if len(data) > 0 && data[len(data)-1] != '\n' {
		lines++
	}
	limit := pureReadLines
	if l, ok := m["limit"].(float64); ok {
		limit = int(l)
	} else if l, ok := m["limit"].(int); ok {
		limit = l
	}
	if lines > limit {
		return ""
	}
	return fmt.Sprintf("\n[whole file: %d lines, %d words, %d bytes]", lines, len(strings.Fields(string(data))), len(data))
}

// pureFileFacts takes the old loop's advice out of a file tool's result: the result says what happened, not what to
// do next ("[hint: use file_list to see what's there]" was written for the old agent's prompt).
func pureFileFacts(s string) string {
	s = strings.ReplaceAll(s, "\n[hint: use file_list to see what's there]", "")
	return s
}

// capHead keeps the start of a long file result (a file is read from the top) and says, as a fact, where it was cut.
func capHead(s string, n int, name string) string {
	if len(s) <= n {
		return s
	}
	cut := s[:n]
	if i := strings.LastIndexByte(cut, '\n'); i > 0 {
		cut = cut[:i]
	}
	shown := strings.Count(cut, "\n") + 1
	total := strings.Count(strings.TrimRight(s, "\n"), "\n") + 1
	if name == pureReadName {
		last := cut[strings.LastIndexByte("\n"+cut, '\n'):]
		if f := strings.Fields(last); len(f) > 0 {
			if ln, err := strconv.Atoi(f[0]); err == nil {
				return cut + fmt.Sprintf("\n[result cut after line %d: the next line is offset=%d]", ln, ln+1)
			}
		}
	}
	return cut + fmt.Sprintf("\n[result cut: %d of %d lines shown]", shown, total)
}

// pureGlob lists the files under path whose name (or path below it) matches a glob: what "glob" and "find files"
// calls ask for. ** matches any folders.
func pureGlob(ctx context.Context, e *tools.Env, m map[string]any) string {
	root, _ := m["path"].(string)
	g, _ := m["glob"].(string)
	g = strings.TrimSpace(strings.ReplaceAll(g, "\\", "/"))
	root, ok := e.LocalPath(root) // ~, relative to the shell's folder, an instance's folder
	if !ok {
		return "Not run: no working folder."
	}
	if why := tools.TooBroad(e, root, g); why != "" { // a glob of everything under ~ or / (the owner, 2026-12-04)
		return why
	}
	re := globRe(g)
	var hits []string
	stopped, timedOut := false, false
	if ctx == nil {
		ctx = context.Background()
	}
	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, tools.SearchBudget)
	defer cancel()
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil { // Stop, or the time budget, ends the walk (the owner, 2026-12-04)
			stopped, timedOut = parent.Err() != nil, parent.Err() == nil
			return filepath.SkipAll
		}
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != root && skipGlobDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if re.MatchString(rel) || (!strings.Contains(g, "/") && re.MatchString(d.Name())) {
			hits = append(hits, rel)
			if len(hits) >= 500 {
				return filepath.SkipAll
			}
		}
		return nil
	})
	if stopped && len(hits) == 0 {
		return "Stopped by the user before any file matched."
	}
	if timedOut && len(hits) == 0 {
		return fmt.Sprintf("No files match %s in the part of %s read before the %ds limit. A narrower folder finishes.", g, e.Shown(root), int(tools.SearchBudget.Seconds()))
	}
	if len(hits) == 0 {
		return "No files match " + g + " under " + e.Shown(root) + "."
	}
	sort.Strings(hits)
	out := e.Shown(root) + "\n" + strings.Join(hits, "\n")
	switch {
	case stopped:
		out += "\n[stopped by the user, so the list isn't complete]"
	case timedOut:
		out += fmt.Sprintf("\n[stopped at the %ds limit, so the list isn't complete: a narrower folder finishes]", int(tools.SearchBudget.Seconds()))
	}
	return out
}

var skipGlobDirs = map[string]bool{".git": true, "node_modules": true, ".venv": true, "venv": true, "__pycache__": true}

// globRe turns a glob into a regular expression: * is anything but /, ** is any folders, ? one character, {a,b} either.
func globRe(g string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(g); i++ {
		c := g[i]
		switch c {
		case '*':
			if i+1 < len(g) && g[i+1] == '*' {
				i++
				if i+1 < len(g) && g[i+1] == '/' {
					i++
					b.WriteString("(?:.*/)?")
				} else {
					b.WriteString(".*")
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		case '{':
			if j := strings.IndexByte(g[i:], '}'); j > 0 {
				parts := strings.Split(g[i+1:i+j], ",")
				for k := range parts {
					parts[k] = regexp.QuoteMeta(parts[k])
				}
				b.WriteString("(?:" + strings.Join(parts, "|") + ")")
				i += j
			} else {
				b.WriteString(regexp.QuoteMeta(string(c)))
			}
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	re, err := regexp.Compile("(?i)" + b.String())
	if err != nil {
		return regexp.MustCompile("^$")
	}
	return re
}

// pureTextNames are the names a call written as text is recovered under: the tools sent, plus the common other names
// for the file tools (a text call to read_file is recovered as read_file, then pureFixCalls maps it to file_read).
func pureTextNames(sent []string) []string {
	out := append([]string{}, sent...)
	for _, n := range sent {
		if isPureBrowser(n) {
			out = append(out, "browser_navigate", "browser_snapshot", "browser_take_screenshot", "browser_fill", "browser")
			break
		}
	}
	for _, n := range sent {
		if isPureMemory(n) {
			out = append(out, "memory_search", "search_memory", "save_memory", "add_memory", "memory_save", "memorize", "delete_memory", "forget_memory")
			break
		}
	}
	for _, n := range sent {
		if isPureWeb(n) {
			out = append(out, "google_search", "search_web", "brave_web_search", "fetch_url", "web_fetch", "read_url", "browse")
			break
		}
	}
	for _, n := range sent {
		if isPureStage5(n) {
			out = append(out, "git_status", "git_diff", "git_log", "git_commit", "git_add", "execute_code", "code_interpreter", "run_python", "install_package", "pip_install", "npm_install")
			break
		}
	}
	for _, n := range sent {
		if isPureJob(n) {
			out = append(out, "bash_output", "kill_shell", "send_input", "write_stdin")
			break
		}
	}
	for _, n := range sent {
		if isPureWrite(n) {
			out = append(out, "write_file", "create_file", "edit_file", "str_replace", "str_replace_editor")
			break
		}
	}
	for _, n := range sent {
		if isPureFile(n) {
			return append(out, "read_file", "list_files", "list_dir", "grep", "glob", "search_files")
		}
	}
	return out
}

func firstOr(f []string) string {
	if len(f) == 0 {
		return ""
	}
	return f[0]
}
