package main

// Bot kits (0.25.0): a bot works with real tools, but only the ones its job needs. A kit is a
// named bundle of Argus tools ("Web research" = web_search + fetch_page …). A bot's tool list is
// exactly the union of its kits, nothing else: no find_tools, no agent control, no app switching,
// so a Writer can't run commands and a Researcher can't touch your files.
//
// Where a bot works ("place"):
//   - sandbox: its own isolated Linux computer (a terminal instance it owns, with a virtual desktop
//     and a browser). Commands and files act inside it; nothing reaches this computer. The default
//     whenever a bot has the Terminal or Linux desktop kit and the computer can run instances.
//   - computer: a folder on this computer (its workspace). Files and commands act there, and
//     anything outside it or risky asks you first, the same approvals as the main chat.

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// BotKit is one tool bundle a bot can be given.
type BotKit struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Icon  string   `json:"icon"` // Lucide name
	Desc  string   `json:"desc"`
	Tools []string `json:"tools"` // on this computer (place "computer")
	// Sandbox is the tool list when the bot works in its own Linux computer (nil = same as Tools,
	// empty = this kit has nothing safe to offer in a sandbox).
	Sandbox []string `json:"sandbox,omitempty"`
	// NeedsSandbox: the kit only works with the bot's own Linux computer (the desktop kit).
	NeedsSandbox bool   `json:"needs_sandbox,omitempty"`
	Prompt       string `json:"-"` // one line for the bot's system prompt
}

var botKits = []BotKit{
	{
		ID: "web", Name: "Web research", Icon: "globe",
		Desc:   "Searches the web and reads pages and APIs.",
		Tools:  []string{"web_search", "fetch_page", "http_request"},
		Prompt: "Web research: web_search for anything current or unknown (never answer from memory when a search would settle it), fetch_page to read the sources you cite, http_request for JSON APIs. Cite the pages you used.",
	},
	{
		ID: "files", Name: "Files", Icon: "folder",
		Desc:    "Reads and writes files in its workspace.",
		Tools:   []string{"file_read", "file_write", "file_edit", "file_list", "file_search", "download_file"},
		Sandbox: []string{"file_read", "file_write", "file_edit", "file_list", "file_search"},
		Prompt:  "Files: keep your work in your workspace folder. Read before you edit; write deliverables as real files and name their paths in your reply.",
	},
	{
		ID: "terminal", Name: "Terminal", Icon: "square-terminal",
		Desc:    "Runs commands, scripts and git.",
		Tools:   []string{"run_shell", "run_code", "git", "job_log", "job_input", "job_stop"},
		Sandbox: []string{"run_shell"},
		Prompt:  "Terminal: run commands to check things instead of guessing, and verify your work (tests, a run, the output) before you report it done.",
	},
	{
		ID: "desktop", Name: "Linux desktop", Icon: "monitor",
		Desc:         "Its own virtual Linux desktop with a browser, which you can watch and take over.",
		Tools:        []string{"distro_browser", "distro_desktop", "terminal_env"},
		NeedsSandbox: true,
		Prompt:       "Linux desktop: you have your own virtual desktop. For websites use distro_browser (the page as text with numbered elements; click and type by number). Use distro_desktop only for apps that aren't web pages. The user can watch you live and take over.",
	},
	{
		ID: "memory", Name: "Memory", Icon: "brain",
		Desc:   "Knows what you've told Argus and can save new facts.",
		Tools:  []string{"memory_search", "recall", "memory_save", "memory_update"},
		Prompt: "Memory: it's the user's one memory, shared with Argus. memory_search before answering anything personal or about past plans; memory_save only for lasting facts the user states (never guesses, never task notes); memory_update to correct a line instead of adding a second one.",
	},
	{
		ID: "data", Name: "Data & reports", Icon: "chart-column",
		Desc:    "Cleans CSVs, charts them and writes PDF reports.",
		Tools:   []string{"csv_report", "csv_summary", "file_read", "file_list"},
		Sandbox: []string{},
		Prompt:  "Data: csv_report cleans and charts a CSV and writes the report; then csv_summary with 2-5 sentences that use only the figures it reported.",
	},
	{
		ID: "alerts", Name: "Alerts", Icon: "bell",
		Desc:   "Sends you a notification when something needs you.",
		Tools:  []string{"notify"},
		Prompt: "Alerts: notify when the user needs to act or know something now (a price dropped, a check failed, something needs their decision). Don't notify just to say you finished: Argus already tells them when you finish while they're away.",
	},
}

func botKitByID(id string) *BotKit {
	for i := range botKits {
		if botKits[i].ID == id {
			return &botKits[i]
		}
	}
	return nil
}

// botCleanKits keeps known kit ids, once each, in catalogue order.
func botCleanKits(in []string) []string {
	want := map[string]bool{}
	for _, k := range in {
		want[strings.ToLower(strings.TrimSpace(k))] = true
	}
	out := []string{}
	for _, k := range botKits {
		if want[k.ID] {
			out = append(out, k.ID)
		}
	}
	return out
}

// botDefaultKits is what a bot without saved kits gets (bots made before 0.25.0, or a model
// that drafted one without kits): read from its role.
func botDefaultKits(label, portfolio string) []string {
	s := strings.ToLower(label + " " + portfolio)
	has := func(re string) bool { return regexp.MustCompile(re).MatchString(s) }
	switch {
	case has(`engineer|code|coder|dev|software|reliab|ops\b|sysadmin|infra`):
		return []string{"web", "files", "terminal", "desktop"}
	case has(`design|ui|ux|visual`):
		return []string{"web", "files", "desktop"}
	case has(`data|analy|finance|report|spreadsheet|csv`):
		return []string{"web", "files", "data"}
	case has(`writ|edit|copy|content|doc`):
		return []string{"web", "files", "memory"}
	case has(`research|intel|market|compet`):
		return []string{"web", "files", "desktop"}
	case has(`sales|account|pipeline|crm`):
		return []string{"web", "files", "memory"}
	case has(`support|inbox|customer|faq`):
		return []string{"web", "memory"}
	case has(`plan|schedul|assistant|personal`):
		return []string{"web", "memory", "alerts"}
	case has(`tutor|learn|teach|study`):
		return []string{"web", "memory"}
	}
	return []string{"web", "memory"}
}

// botSandboxSupported: this computer can give bots their own Linux computer.
func botSandboxSupported() bool {
	return runtime.GOOS == "linux" && termIsolator() != ""
}

// botWantsComputer: the bot's kits need a computer to act on (commands or a desktop).
func botWantsComputer(kits []string) bool {
	for _, k := range kits {
		if k == "terminal" || k == "desktop" || k == "files" || k == "data" {
			return true
		}
	}
	return false
}

// botPlace is where the bot works, given what this computer supports.
func botPlace(b Bot) string {
	if b.Place == "computer" || !botSandboxSupported() {
		return "computer"
	}
	for _, k := range b.Kits {
		if k == "terminal" || k == "desktop" {
			return "sandbox"
		}
	}
	if b.Place == "sandbox" {
		return "sandbox"
	}
	return "computer"
}

// botToolNames is the bot's exact tool list for its place.
func botToolNames(b Bot) []string {
	place := botPlace(b)
	seen := map[string]bool{}
	var out []string
	for _, id := range b.Kits {
		k := botKitByID(id)
		if k == nil {
			continue
		}
		if k.NeedsSandbox && place != "sandbox" {
			continue
		}
		list := k.Tools
		if place == "sandbox" && k.Sandbox != nil {
			list = k.Sandbox
		}
		for _, t := range list {
			if !seen[t] {
				seen[t] = true
				out = append(out, t)
			}
		}
	}
	return out
}

// botFolder is the bot's workspace on this computer (place "computer").
func botFolder(b Bot) string {
	if f := strings.TrimSpace(b.Folder); f != "" {
		if st, err := os.Stat(f); err == nil && st.IsDir() {
			return f
		}
	}
	d := filepath.Join(botDir(b.ID), "workspace")
	_ = os.MkdirAll(d, 0o700)
	return d
}

// BotKitsInfo is the editor's catalogue.
type BotKitsInfo struct {
	Kits    []BotKit `json:"kits"`
	Sandbox bool     `json:"sandbox"` // bots can get their own Linux computer here
	Distros []string `json:"distros"`
}

// BotKits lists the kits and whether this computer can give bots a sandbox.
func (a *App) BotKits() BotKitsInfo {
	return BotKitsInfo{Kits: botKits, Sandbox: botSandboxSupported(), Distros: []string{"alpine", "debian", "ubuntu", "fedora", "arch"}}
}
