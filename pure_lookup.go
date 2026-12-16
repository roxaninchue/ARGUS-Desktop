package main

// find_tools (docs/PURE-MODELS.md: "find_tools or a small tool-picking model comes back only past about 15 to 20
// tools, as a soft filter on top of an always-loaded core, measured against the usage log first"). The full set
// is 46 tools. With pureLookupOn, a core is sent every call and the rest wait in groups the model loads by
// name with find_tools; a loaded group is sent for the rest of the turn. The system line still names every tool, so
// the model knows what exists.
//
// On since the tool list was measured on 2026-12-15: 46 tools, about 29,100 bytes (~7,300 tokens) a turn, most of
// a 12k-token mail check. The core keeps what most turns call (shell, files, web, memory, opening and reading a
// page, accounts); the browser's extra controls, documents, skills, views, programs and the rest wait in groups.
// A lookup costs the model one more call (seconds); a cached schema costs little, so a tool used in most turns
// belongs in the core. `go run ./cmd/tool-usage -top 5` on real chats says what to move back.
//
// Cache: the core is the same bytes every call, then find_tools, then the groups loaded this turn in the order
// they were loaded, so a load only changes what comes after the core.

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// pureLookupOn sends the core plus find_tools instead of every tool.
var pureLookupOn = true

const pureFindName = "find_tools"

// pureLookupGroups are the tools that wait for find_tools, a group at a time (a browser tool is no use without
// the others). A first cut from what each is for; the usage log decides the real one.
var pureLookupGroups = []struct {
	Name, What string
	Tools      []string
}{
	{"browser", "click, type, swipe, screenshots, page APIs, several steps at once, watching a page, every tab, the page's pictures and media in an open browser tab, and closing it", []string{"browser_click", "browser_type", "browser_screenshot", "browser_api", "browser_close", "browser_media", "browser_swipe", "browser_watch", "browser_tabs", "browser_steps"}},
	{"documents", "read, write and edit PDF, Word, Excel and PowerPoint files", []string{"doc_read", "doc_write", "doc_edit"}},
	{"skills", "write or update a skill", []string{"write_skill"}},
	{"views", "open a view or a player in the app", []string{"open_view"}},
	{"programs", "use an agent program on this computer as a model", []string{"add_model_program"}},
	{"secrets", "the user's saved keys and logins: ask for one on a secure form, list, update, remove", []string{"request_secret", "list_secrets", "update_secret", "remove_secret"}},
	{"jobs", "type into or stop a long job that is running", []string{"job_input", "job_stop"}},
	{"media", "play and control music and video", []string{pureMediaName}},
	{"status", "Argus's own state: version, model, usage, settings", []string{"argus_status"}},
	{"install", "install a program or package", []string{"install_tool"}},
	{"forget", "delete something from memory", []string{"forget"}},
	{"extras", "look at the user's screen, transcribe audio, clipboard, notifications, checkpoints and restoring files", []string{pureExtrasName}},
}

func pureLookupGroupOf(name string) int {
	for i, g := range pureLookupGroups {
		if toolNamed(g.Tools, name) {
			return i
		}
	}
	return -1
}

// pureOffer is what a call is sent: every tool with lookup off, else the core, find_tools and the groups loaded.
func pureOffer(s *session, sent []llm.Tool) []llm.Tool {
	if !pureLookupOn || len(sent) == 0 {
		return sent
	}
	var core []llm.Tool
	waiting := map[int]bool{}
	for _, t := range sent {
		if g := pureLookupGroupOf(t.Function.Name); g >= 0 {
			waiting[g] = true
			continue
		}
		core = append(core, t)
	}
	if len(waiting) == 0 {
		return sent
	}
	out := append(core, pureFindTool(sent))
	for _, g := range s.found {
		for _, t := range sent {
			if pureLookupGroupOf(t.Function.Name) == g {
				out = append(out, t)
			}
		}
	}
	return out
}

// pureFindTool's schema names the groups this set has, so it is the same bytes while the set is.
func pureFindTool(sent []llm.Tool) llm.Tool {
	var gs []string
	for _, g := range pureAvailGroups(sent) {
		gs = append(gs, pureLookupGroups[g].Name+" ("+pureLookupGroups[g].What+")")
	}
	return pureTool(pureFindName, "Load more tools for this turn. Groups: "+strings.Join(gs, "; ")+".",
		map[string]any{"group": str("A group name, or words for what you need")}, "group")
}

func pureAvailGroups(sent []llm.Tool) []int {
	seen := map[int]bool{}
	var out []int
	for _, t := range sent {
		if g := pureLookupGroupOf(t.Function.Name); g >= 0 && !seen[g] {
			seen[g] = true
			out = append(out, g)
		}
	}
	sort.Ints(out)
	return out
}

// pureFindRun loads the group a find_tools call names (by group name, a tool's name, or words from what it is
// for) and says which tools the next call has.
func pureFindRun(s *session, sent []llm.Tool, args string) string {
	m := map[string]any{}
	if err := json.Unmarshal([]byte(args), &m); err != nil {
		return "Not run: the arguments weren't valid JSON."
	}
	q, _ := m["group"].(string)
	if q == "" {
		q, _ = m["query"].(string)
	}
	q = strings.ToLower(strings.TrimSpace(q))
	avail := pureAvailGroups(sent)
	var names []string
	for _, g := range avail {
		names = append(names, pureLookupGroups[g].Name)
	}
	if q == "" {
		return "Not run: the call had no group. One of: " + strings.Join(names, ", ") + "."
	}
	pick := -1
	for _, g := range avail { // a group's name, or one of its tools' names
		if q == pureLookupGroups[g].Name || toolNamed(pureLookupGroups[g].Tools, q) {
			pick = g
			break
		}
	}
	if pick < 0 { // else the group whose description shares the most words with the request
		best := 0
		for _, g := range avail {
			n := 0
			hay := " " + pureLookupGroups[g].Name + " " + pureLookupGroups[g].What + " " + strings.Join(pureLookupGroups[g].Tools, " ") + " "
			for _, w := range strings.FieldsFunc(q, func(r rune) bool { return r == ' ' || r == ',' || r == '_' }) {
				if len(w) > 2 && strings.Contains(hay, w) {
					n++
				}
			}
			if n > best {
				best, pick = n, g
			}
		}
	}
	if pick < 0 {
		return "No group matches " + q + ". Groups: " + strings.Join(names, ", ") + "."
	}
	for _, g := range s.found {
		if g == pick {
			return "Already loaded: " + strings.Join(pureLookupGroups[pick].Tools, ", ") + "."
		}
	}
	s.found = append(s.found, pick)
	return "Loaded for this turn: " + strings.Join(pureLookupGroups[pick].Tools, ", ") + "."
}
