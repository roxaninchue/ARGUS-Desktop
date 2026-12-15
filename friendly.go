package main

import (
	"encoding/json"
	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/lacksonkapapahue/argus-desktop/internal/runevents"
)

// plainRe: a model-written step summary that reads as words, not a command.
var plainRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9 ,.'()]*$`)

var installRe = regexp.MustCompile(`(?i)\b(npm|pnpm|yarn|bun) (i|install|add)\b|\bpip3? install\b|\b(apt|apt-get|dnf|yum|pacman|brew|winget|choco|scoop|cargo|go) (install|-S|get)\b`)

// friendlyTool says what a tool call is doing in plain English (the tray status line;
// app.js has the same phrases for the chat's status line).
func friendlyTool(name, rawArgs string) string {
	var a map[string]any
	_ = json.Unmarshal([]byte(rawArgs), &a)
	v := func(k string) string {
		s, _ := a[k].(string)
		return strings.TrimSpace(strings.SplitN(s, "\n", 2)[0])
	}
	// first non-empty of keys, clipped for a pill line
	vs := func(n int, keys ...string) string {
		for _, k := range keys {
			if x := v(k); x != "" {
				if r := []rune(x); len(r) > n {
					x = strings.TrimSpace(string(r[:n-1])) + "…"
				}
				return x
			}
		}
		return ""
	}
	with := func(prefix, obj, alone string) string {
		if obj == "" {
			return alone
		}
		return prefix + obj
	}
	file := func() string {
		p := v("path")
		if p == "" {
			return "a file"
		}
		return filepath.Base(filepath.FromSlash(p))
	}
	var s string
	switch name {
	case "ask_bot":
		s = with("Handing it to ", vs(24, "bot"), "Handing it to a bot")
	case "create_bot":
		s = with("Adding ", vs(24, "name"), "Adding a bot") + " to your team"
	case "team_list":
		s = "Checking your team"
	case "read_screen":
		s = "Reading your screen"
	case "see_screen":
		s = "Looking at your screen"
	case "notify":
		s = "Sending a notification"
	case "file_read":
		s = "Reading " + file()
	case "file_edit":
		s = "Editing " + file()
	case "file_write":
		s = "Writing " + file()
	case "doc_read":
		s = "Reading " + file()
	case "doc_write":
		s = "Writing " + file()
	case "doc_edit":
		s = "Editing " + file()
	case "file_delete": // 0.26.3: it goes to the Trash, so it never says "Deleted"
		s = "Moving " + file() + " to the Trash"
	case "file_trash":
		s = "Moving " + countOf(a["paths"], "file") + " to the Trash"
	case "file_move":
		s = "Moving " + countOf(a["moves"], "file")
	case "file_undo":
		s = "Putting files back"
	case "file_inventory":
		s = "Checking every file in the folder"
		if p := v("path"); p != "" {
			s = "Checking every file in " + filepath.Base(filepath.FromSlash(p))
		}
	case "file_plan":
		s = "Checking the plan's numbers"
	case "file_list":
		s = "Looking through your files"
	case "file_search":
		s = `Searching your files for "` + orStr(v("pattern"), v("query")) + `"`
	case "web_search":
		s = `Searching the web for "` + v("query") + `"`
	case "fetch_page":
		s = "Reading " + orStr(hostOf(v("url")), "a web page")
	case "run_shell":
		s = "Running a command"
		if installRe.MatchString(v("command")) {
			s = "Installing packages"
		} else if sum := v("summary"); plainRe.MatchString(sum) && utf8.RuneCountInString(sum) <= 60 {
			s = strings.ToUpper(sum[:1]) + sum[1:]
		}
	case "git":
		s = "Checking the project history"
	case "run_code":
		s = "Running " + orStr(v("language"), "some") + " code"
	case "install_tool":
		s = "Installing " + orStr(v("name"), "a tool")
	case "update_argus":
		s = "Checking for an " + brand.NAME + " update"
	case "remember":
		s = "Saving that to memory"
	case "schedule":
		s = "Setting up a schedule"
	case "use_skill", "load_skill":
		s = "Following a saved skill"
	case "recall":
		s = "Checking what I remember"
	case "find_tools":
		s = "Getting the right tools"
	case "system_info":
		s = "Checking your computer"
	case "forget":
		s = "Updating memory"
	case "write_skill":
		s = "Saving a skill"
	case "http_request":
		s = "Calling " + orStr(hostOf(v("url")), "a web service")
	case "download_file":
		s = "Downloading " + orStr(hostOf(v("url")), "a file")
	case "open_url":
		s = "Opening " + orStr(hostOf(orStr(v("target"), v("url"))), "a page")
	case "job_log", "job_input":
		s = "Checking a background job"
	case "job_stop":
		s = "Stopping a background job"
	case "terminal_env":
		switch strings.ToLower(v("action")) {
		case "install_distro":
			s = "Installing " + orStr(v("distro"), "Linux environment")
		case "create_instance":
			s = "Creating Linux environment"
		case "delete_instance":
			s = "Removing Linux environment"
		case "freeze":
			s = "Freezing environment"
		case "idle":
			s = "Pausing environment"
		case "wake", "running":
			s = "Resuming environment"
		case "run":
			s = "Running in Linux environment"
		default:
			s = "Managing terminal environments"
		}
	case "distro_desktop":
		switch strings.ToLower(v("action")) {
		case "start":
			s = "Starting isolated desktop"
		case "screenshot":
			s = "Looking at isolated desktop"
		case "click", "double_click", "right_click":
			s = "Clicking on isolated desktop"
		case "type", "key":
			s = "Typing on isolated desktop"
		case "open_url":
			s = with("Opening ", vs(40, "url"), "Opening a page on isolated desktop")
		case "actions", "":
			s = "Working on isolated desktop"
		default:
			s = "Controlling isolated desktop"
		}
	case "browser":
		switch strings.ToLower(v("action")) {
		case "open", "":
			s = with("Opening ", vs(40, "url"), "Reading the page")
		case "click":
			s = "Clicking on the page"
		case "type":
			s = with("Typing ", vs(30, "text"), "Typing on the page")
		case "screenshot":
			s = "Looking at the page"
		case "scroll":
			s = "Scrolling the page"
		default:
			s = "Using the browser"
		}
	case "distro_browser":
		switch strings.ToLower(v("action")) {
		case "open", "":
			s = with("Opening ", vs(40, "url"), "Reading the page")
		case "click":
			s = "Clicking on the page"
		case "type":
			s = with("Typing ", vs(30, "text"), "Typing on the page")
		case "screenshot":
			s = "Looking at the page"
		default:
			s = "Browsing in the isolated desktop"
		}
	case "csv_report":
		switch g, val := vs(20, "group_by"), vs(20, "value"); {
		case g != "" && val != "":
			s = "Charting " + val + " by " + g
		case g != "":
			s = "Charting " + orStr(baseOf(v("path")), "your CSV") + " by " + g
		default:
			s = with("Making a report from ", baseOf(v("path")), "Making your CSV report")
		}
	case "csv_summary":
		s = "Writing your summary"
	case "memory_save", "memory_update":
		s = with("Remembering ", vs(40, "subject"), "Saving that to memory")
	case "memory_search":
		s = with("Checking what I remember about ", vs(30, "query"), "Checking what I remember")
	case "schedule_add", "reminder_add", "set_reminder":
		switch t, at := vs(36, "text", "title", "what", "message", "task"), vs(16, "at", "when", "time"); {
		case t != "":
			s = "Setting a reminder to " + strings.TrimPrefix(t, "to ")
		case at != "":
			s = "Setting a reminder for " + at
		default:
			s = "Setting up a reminder"
		}
	case "get_weather":
		s = with("Checking the weather in ", vs(30, "place", "location", "city"), "Checking the weather")
	case "search_chat":
		s = with("Looking back through this chat for ", vs(24, "query"), "Looking back through this chat")
	case "read_turn", "read_artifact":
		s = "Rereading an earlier result"
	case "open_view":
		s = with("Opening ", vs(20, "view"), "Opening a view")
	case "update_brief":
		s = "Updating the project brief"
	case "music_play":
		s = with("Playing ", vs(36, "query", "song", "title", "artist"), "Playing music")
	case "media_download":
		s = "Downloading your media"
	case "dispatch_specialist":
		s = runevents.HelpLine(false, orStr(v("brief"), v("task")), "", v("name"))
	case "message_specialist":
		s = runevents.HelpLine(false, v("message"), "", v("name"))
	case "check_specialist":
		s = "Checking on the work in progress"
	case "cancel_specialist":
		s = "Stopping part of the work"
	case "app_tools":
		s = "Checking what your connected apps can do"
		if n := appDisplayName(v("app")); n != "" {
			s = "Checking what " + n + " can do"
		}
	case "app_connect":
		s = with("Asking you to connect ", appDisplayName(v("app")), "Asking you to connect an app")
	case "app_run":
		// the tray says what the account call does, never "app run" (steps.js draws the chat's row the same way)
		if sum := v("summary"); sum != "" && plainRe.MatchString(sum) && utf8.RuneCountInString(sum) <= 60 {
			s = strings.ToUpper(sum[:1]) + sum[1:]
		} else if n := appDisplayName(strings.SplitN(strings.TrimPrefix(v("name"), "app_"), "_", 2)[0]); n != "" {
			s = "Working in " + n
		} else {
			s = "Working in your apps"
		}
	case "apply_specialist":
		s = "Bringing in the reviewed changes"
		if v("action") == "discard" {
			s = "Setting aside the reviewed changes"
		}
	default:
		// an unknown tool still names its real object when the call has one
		switch {
		case v("summary") != "" && plainRe.MatchString(v("summary")):
			s = strings.ToUpper(v("summary")[:1]) + v("summary")[1:]
		case v("path") != "":
			s = "Working on " + baseOf(v("path"))
		case v("query") != "":
			s = `Looking up "` + vs(36, "query") + `"`
		case v("url") != "":
			s = "Working with " + hostOf(v("url"))
		default:
			s = "Working on it"
		}
	}
	if utf8.RuneCountInString(s) > 60 {
		r := []rune(s)
		s = string(r[:59]) + "…"
	}
	return s
}

// appDisplayName is the name a person knows an account app by: "gmail" → "Gmail", "gcal" → "Google Calendar".
func appDisplayName(id string) string {
	id = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(id, "mcp:"), "app:")))
	names := map[string]string{"google": "Google", "gmail": "Gmail", "gcal": "Google Calendar", "calendar": "Google Calendar",
		"drive": "Google Drive", "gcontacts": "Google Contacts", "contacts": "Google Contacts", "youtube": "YouTube",
		"classroom": "Google Classroom", "github": "GitHub", "notion": "Notion", "slack": "Slack", "spotify": "Spotify", "linear": "Linear"}
	if n, ok := names[id]; ok {
		return n
	}
	if id == "" {
		return ""
	}
	return strings.ToUpper(id[:1]) + id[1:]
}

func baseOf(p string) string {
	if p == "" {
		return ""
	}
	return filepath.Base(filepath.FromSlash(p))
}

func hostOf(s string) string {
	if u, err := url.Parse(s); err == nil && u.Host != "" {
		return strings.TrimPrefix(u.Host, "www.")
	}
	return s
}

// countOf says how many things a list argument holds ("4 files", "a file").
func countOf(v any, noun string) string {
	if l, ok := v.([]any); ok {
		if len(l) == 1 {
			return "a " + noun
		}
		return strconv.Itoa(len(l)) + " " + noun + "s"
	}
	return noun + "s"
}
