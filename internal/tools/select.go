package tools

// Tool selection (v0.5.1). Sending every tool's JSON schema on every turn costs
// thousands of tokens, so a turn gets a small core set and the rest are indexed
// in argus.db: find_tools(query) searches that index and turns the matches on for
// the rest of the conversation. Calling an extra tool by its exact name also
// works and turns it on.

import (
	"fmt"
	"sort"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/store"
)

// core tools are sent every turn (0.22 lean set, like Argus Mobile's lean harness): what a
// turn must be able to do with no lookup. Everything else lives in the tool table in argus.db,
// where find_tools finds it. Don't grow this list to advertise a feature: register the tool and
// write its description for search (docs/LEAN-TOOLS.md).
var core = map[string]bool{
	"run_shell": true, "file_read": true, "file_write": true, "file_edit": true, "file_list": true, "file_search": true,
	"web_search": true, "fetch_page": true, "job_log": true,
	"memory_search": true, "memory_save": true, "forget": true, "search_chat": true,
	"load_skill": true, "find_tools": true,
}

// hidden tools still run when called but are never offered (old aliases).
var hidden = map[string]bool{"use_skill": true, "remember": true, "recall": true} // 0.27.2: one memory store; the old names still run

// groups make find_tools match on what a tool is for, not only its wording.
var groups = map[string]string{
	"file_delete": "files", "file_inventory": "files folder tidy organize sort clean up downloads duplicates junk inventory hash",
	"file_move": "files folder tidy organize sort move rename downloads", "file_trash": "files delete remove trash recycle junk duplicates clean up",
	"file_undo": "files undo restore put back moved trashed", "file_plan": "files folder tidy organize sort plan counts trash downloads", "http_request": "web api network", "download_file": "web files download",
	"open_url": "web browser screen", "run_code": "code python node script", "install_tool": "install packages setup",
	"system_info": "pc hardware system", "schedule": "schedule cron timer later recurring", "job_input": "jobs background",
	"job_stop": "jobs background kill", "write_skill": "skills", "read_screen": "screen vision", "see_screen": "screen vision image",
	"terminal_env":   "terminal linux distro alpine ubuntu debian fedora arch instance container workspace freeze idle rollback checkpoint",
	"distro_desktop": "desktop computer use gui screen click type mouse keyboard xvfb distro sandbox",
	"distro_browser": "browser web website page open url click link form search order buy sign in chromium internet",
	"browser":        "browser built-in web website page open url click link form search order buy sign in log in chrome internet tab",
	"csv_report":     "csv tsv spreadsheet excel data table clean chart plot graph bar line report pdf markdown",
	"csv_summary":    "csv report written summary pdf markdown",
	"pdf_read":       "documents pdf contract report receipt form slides scan pages read clerk admin",
	"docx_read":      "documents docx word letter report cv plan contract read clerk admin",
	"xlsx_read":      "documents xlsx excel spreadsheet sheet cells rows sales stock budget data read clerk admin",
	"ocr":            "documents ocr image screenshot scan photo text recognition read clerk admin",
	"docx_write":     "documents docx word letter report cv plan contract write create clerk admin",
	"xlsx_write":     "documents xlsx excel spreadsheet sheet cells rows sales stock budget data write create clerk admin",
	"pdf_fill":       "documents pdf form fill field value clerk admin",
}

// IsCore says whether a tool is always sent.
func IsCore(name string) bool { return core[name] }

// Extra lists the tools that are only sent on demand, sorted.
func Extra() []string {
	var out []string
	for n := range registry {
		if !core[n] && !hidden[n] {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// SyncIndex writes the tool registry into the database's tools table (cheap when
// nothing changed). Call it after every Register.
func SyncIndex() {
	d := DB()
	if d == nil {
		return
	}
	var rows []store.ToolRow
	for n, t := range registry {
		if hidden[n] {
			continue
		}
		rows = append(rows, store.ToolRow{Name: n, Desc: t.tool.Function.Description, Group: groups[n]})
	}
	_ = d.SyncTools(rows)
}

// Select is the tool list for one step of a conversation: the core set plus the
// tools that conversation turned on. With no database it falls back to All().
func Select(conv string) []llm.Tool {
	d := DB()
	if d == nil {
		return All()
	}
	on := map[string]bool{}
	for _, n := range d.Active(conv) {
		on[n] = true
	}
	var out []llm.Tool
	for _, t := range All() {
		n := t.Function.Name
		if (core[n] || on[n]) && !hidden[n] {
			out = append(out, t)
		}
	}
	return out
}

// Activate turns tools on for a conversation.
func Activate(conv string, names ...string) {
	if d := DB(); d != nil && conv != "" {
		_ = d.Activate(conv, names...)
	}
}

// ExtraLine is the prompt's pointer to the tool table. It is the same text every turn (no list
// of names that changes as tools turn on), so the prompt stays short and cacheable; find_tools
// searches the table.
func ExtraLine(conv string) string {
	if len(Extra()) == 0 {
		return ""
	}
	return moreTools
}

const moreTools = "\nMORE TOOLS: the tool table holds the rest (git, downloads, HTTP APIs, running code, installing programs, schedules, the screen, background jobs, notifications, views, reading saved outputs and older turns, connected accounts, questions about " + brand.NAME + " itself, updating this app…). find_tools(query) finds them and turns them on from your next step. A tool these instructions name that isn't in your list is in the table: find_tools with its name turns it on.\n"

func (e *Env) conv() string {
	if e == nil || e.Conv == nil {
		return ""
	}
	return e.Conv()
}

func init() {
	register("find_tools", "Find and turn on more tools from the tool table for this conversation (git, downloads, HTTP APIs, running code, installing programs, schedules, the screen, background jobs, notifications, views, saved outputs and older turns, project briefs, questions about "+brand.NAME+" itself, updating "+brand.NAME+", deleting files…). They're usable from your next step.",
		[]prop{p("query", "string", "What you need to do, e.g. 'download a file' or 'schedule a daily task'. Empty lists every extra tool.")}, []string{"query"},
		func(e *Env, a args) string {
			q := strings.TrimSpace(a.s("query"))
			var names []string
			// An exact tool name (the prompt names a tool that's in the table) turns that one on first.
			for _, w := range strings.FieldsFunc(q, func(r rune) bool { return r == ',' || r == ' ' }) {
				if x, ok := registry[w]; ok && !core[w] && !hidden[w] && x.run != nil {
					names = append(names, w)
				}
			}
			if d := DB(); d != nil && q != "" {
				for _, n := range d.SearchTools(q, 12) {
					if !core[n] && !hidden[n] && registry[n].run != nil && !contains(names, n) {
						names = append(names, n)
					}
					if len(names) == 5 {
						break
					}
				}
			}
			if len(names) == 0 {
				var b strings.Builder
				if q != "" {
					b.WriteString("No extra tool matches \"" + q + "\". ")
				}
				b.WriteString("Extra tools (call find_tools with one of these names to turn it on):\n")
				for _, n := range Extra() {
					fmt.Fprintf(&b, "- %s: %s\n", n, firstSentence(registry[n].tool.Function.Description))
				}
				return b.String()
			}
			Activate(e.conv(), names...)
			var b strings.Builder
			b.WriteString("Turned on for this conversation (use them from your next step):\n")
			for _, n := range names {
				fmt.Fprintf(&b, "- %s: %s\n", n, registry[n].tool.Function.Description)
			}
			return b.String()
		})
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

func firstSentence(s string) string {
	if i := strings.Index(s, ". "); i > 0 {
		return s[:i+1]
	}
	return s
}
