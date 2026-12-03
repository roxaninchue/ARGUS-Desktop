package main

// Pure-turn full tool catalog: every tool Argus Desktop offers, wired into runPure with short factual schemas
// (no prompt instructions, no persona bloat).
//
// Tier 1 (always in pureSet when pureMoreOn is true):
//   Stage 1-4: run_shell, file_read, file_list, file_search, file_write, file_edit, job_log, job_input, job_stop
//   Stage 5+:  git, run_code, install_tool, web_search, fetch_page, browser, memory_search, memory_save, forget,
//              read_screen, see_screen, clipboard, find_tools
//
// Tier 2 (activated on demand by find_tools, or directly by name/alias, and available on the next step of the same
// turn): safe file cleanup, HTTP/downloads/open_url/show_image, system/schedule/notify/views/weather/Home/Design/
// Projects, chat history & skills, Music/Video/CSV/Flashcards/Phone, Linux sandboxes, connected accounts & MCP
// servers, Bot Team, background agents & specialists, self-knowledge & self-update.

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/agents"
	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/media"
	"github.com/lacksonkapapahue/argus-desktop/internal/selfknow"
)

// pureMoreOn switches the expanded pure toolset on. Off, pureSet() is pureJobSet() (the 0.35.0 9-tool set).
var pureMoreOn = true

const (
	pureGitName          = "git"
	pureRunCodeName      = "run_code"
	pureInstallName      = "install_tool"
	pureWebSearchName    = "web_search"
	pureFetchPageName    = "fetch_page"
	pureBrowserName      = "browser"
	pureMemSearchName    = "memory_search"
	pureMemSaveName      = "memory_save"
	pureForgetName       = "forget"
	pureReadScreenName   = "read_screen"
	pureSeeScreenName    = "see_screen"
	pureClipboardName    = "clipboard"
	pureFindToolsName    = "find_tools"
	pureConnectorLoad    = "connector_tools"
	pureConnectorSuggest = "suggest_connector"
)

type pureToolSpec struct {
	tool         llm.Tool
	clause       string // factual clause for pureToolsLine: "<name>, which <clause>"
	tags         string // search keywords for find_tools
	privateBlock bool   // omitted and refused in private chats
}

func pTool(name, desc string, props map[string]any, req ...string) llm.Tool {
	var t llm.Tool
	t.Type = "function"
	t.Function.Name = name
	t.Function.Description = desc
	if props == nil {
		props = map[string]any{}
	}
	if req == nil {
		req = []string{}
	}
	t.Function.Parameters = map[string]any{
		"type":       "object",
		"properties": props,
		"required":   req,
	}
	return t
}

func pStr(desc string) map[string]any  { return map[string]any{"type": "string", "description": desc} }
func pInt(desc string) map[string]any  { return map[string]any{"type": "integer", "description": desc} }
func pNum(desc string) map[string]any  { return map[string]any{"type": "number", "description": desc} }
func pBool(desc string) map[string]any { return map[string]any{"type": "boolean", "description": desc} }
func pArrStr(desc string) map[string]any {
	return map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": desc}
}
func pArrObj(desc string) map[string]any {
	return map[string]any{"type": "array", "items": map[string]any{"type": "object"}, "description": desc}
}
func pObj(desc string) map[string]any { return map[string]any{"type": "object", "description": desc} }

// pureCoreMoreSpecs are the 13 high-frequency tools added to pureSet() beside Stage 1-4.
var pureCoreMoreSpecs = []pureToolSpec{
	{
		tool: pTool(pureGitName,
			"Run a git command in a repository and return its exit code and output.",
			map[string]any{
				"args": pStr("Arguments after git, e.g. status, diff, log --oneline -15, commit -m \"msg\""),
				"path": pStr("Repository folder, default the current folder"),
			}, "args"),
		clause: "runs a git command in a repository and returns its output",
		tags:   "git repo commit diff status branch log push pull clone stash",
	},
	{
		tool: pTool(pureRunCodeName,
			"Run a Python, Node.js, shell or PowerShell snippet and return its exit code and output.",
			map[string]any{
				"language":  pStr("python, node, shell or powershell"),
				"code":      pStr("The code to run"),
				"packages":  pArrStr("Optional packages to install first in a private environment"),
				"timeout_s": pInt("Timeout in seconds, default 120"),
			}, "language", "code"),
		clause: "runs a Python, Node.js, shell or PowerShell snippet and returns its output",
		tags:   "code python node javascript script eval calculate data",
	},
	{
		tool: pTool(pureInstallName,
			"Install a program or package with this computer's package manager.",
			map[string]any{"name": pStr("Program or package name")}, "name"),
		clause: "installs a program or package with this computer's package manager",
		tags:   "install package program setup brew apt pacman winget",
	},
	{
		tool: pTool(pureWebSearchName,
			"Search the web and return titles, URLs, dates and snippets.",
			map[string]any{
				"query": pStr("Search query"),
				"count": pInt("Number of results, default 8"),
			}, "query"),
		clause: "searches the web and returns titles, URLs, dates and snippets",
		tags:   "web search internet news lookup query",
	},
	{
		tool: pTool(pureFetchPageName,
			"Read a web page as plain text. A long page is cut, and the result gives the offset to read on from.",
			map[string]any{
				"url":       pStr("http or https address"),
				"offset":    pInt("Character to start from, default 0"),
				"max_chars": pInt("Default 12000, at most 40000"),
			}, "url"),
		clause: "reads a web page as plain text",
		tags:   "web fetch page url article read html",
	},
	{
		tool: pTool(pureBrowserName,
			"Control the built-in web browser (open, read, click, type, key, scroll, back, forward, reload, tabs, screenshot) and return page text with numbered elements.",
			map[string]any{
				"action":    pStr("open, read, click, type, key, scroll, back, forward, reload, tabs or screenshot"),
				"url":       pStr("Web address for open"),
				"ref":       pInt("Element number for click, type or scroll; tab number for tabs"),
				"text":      pStr("Text for type, or option label for a dropdown"),
				"submit":    pBool("Press Enter after typing"),
				"double":    pBool("Double click for click"),
				"key":       pStr("Key name for key, e.g. Enter, Tab, Escape, ArrowDown"),
				"direction": pStr("Scroll direction: down, up, top or bottom"),
				"full":      pBool("Return the full page instead of the viewport"),
				"question":  pStr("Optional visual question for a screenshot"),
			}, "action"),
		clause: "controls the built-in web browser and returns page text with numbered elements",
		tags:   "browser website web page open click type form tab screenshot",
	},
	{
		tool: pTool(pureMemSearchName,
			"Search saved memories about the user and return matching entries with their ids.",
			map[string]any{
				"query": pStr("Search words or subject"),
				"kind":  pStr("Optional filter: profile, preference, person, project, decision or fact"),
				"limit": pInt("Maximum results, default 10"),
			}, "query"),
		clause: "searches saved memories about the user",
		tags:   "memory recall remember profile preferences facts past",
	},
	{
		tool: pTool(pureMemSaveName,
			"Save a lasting fact or detail about the user to memory and return its id.",
			map[string]any{
				"text":     pStr("Fact or detail to remember"),
				"kind":     pStr("profile, preference, person, project, decision or fact"),
				"subject":  pStr("Who or what the memory is about, default user"),
				"replaces": pStr("Optional memory id that this item replaces"),
				"related":  pStr("Optional comma-separated related subjects"),
			}, "text"),
		clause:       "saves a fact or detail about the user to memory",
		tags:         "memory save remember store preference fact",
		privateBlock: true,
	},
	{
		tool: pTool(pureForgetName,
			"Delete saved memories by id or matching words and return what was removed.",
			map[string]any{"text": pStr("Memory id (e.g. 12) or words describing the memories to remove")}, "text"),
		clause:       "deletes saved memories by id or matching words",
		tags:         "memory forget delete remove erase",
		privateBlock: true,
	},
	{
		tool: pTool(pureReadScreenName,
			"Read the text of the frontmost window from the operating system accessibility tree.",
			map[string]any{
				"full":  pBool("Return the entire window text instead of changes only"),
				"fresh": pBool("Skip the short cache and read now"),
			}),
		clause: "reads the text of the frontmost window from the accessibility tree",
		tags:   "screen window accessibility text ui read",
	},
	{
		tool: pTool(pureSeeScreenName,
			"Take a screenshot of the frontmost window or screen and return a visual description.",
			map[string]any{
				"question":     pStr("What to look for on the screen"),
				"whole_screen": pBool("Capture the whole screen instead of the front window"),
				"region":       pStr("Optional crop x,y,w,h in window coordinates"),
			}),
		clause: "takes a screenshot of the frontmost window or screen and describes it",
		tags:   "screen screenshot vision image look visual display",
	},
	{
		tool: pTool(pureClipboardName,
			"Read text from the system clipboard or write text to it.",
			map[string]any{
				"action": pStr("read or write"),
				"text":   pStr("Text to copy to the clipboard when action is write"),
			}, "action"),
		clause: "reads text from the system clipboard or writes text to it",
		tags:   "clipboard copy paste text selection",
	},
	{
		tool: pTool(pureFindToolsName,
			"Search and enable additional app tools for this chat (file cleanup, HTTP APIs, downloads, schedules, weather, notifications, app views, images, media, CSV reports, flashcards, chat history, skills, Home board, Design studio, projects, Linux sandboxes, phone, connected accounts, bots and background agents).",
			map[string]any{
				"query": pStr("Capability or tool name to search for; empty lists all additional tools"),
			}, "query"),
		clause: "searches and enables additional app tools for this chat",
		tags:   "tools discover search enable load more",
	},
}

// pureExtraSpecs holds all specialized Argus tools activated via find_tools (or direct call).
var pureExtraSpecs []pureToolSpec
var pureSpecByName map[string]pureToolSpec

func init() {
	pureExtraSpecs = buildPureExtraSpecs()
	pureSpecByName = make(map[string]pureToolSpec, len(pureCoreMoreSpecs)+len(pureExtraSpecs))
	for _, s := range pureCoreMoreSpecs {
		pureSpecByName[s.tool.Function.Name] = s
	}
	for _, s := range pureExtraSpecs {
		pureSpecByName[s.tool.Function.Name] = s
	}
}

func buildPureExtraSpecs() []pureToolSpec {
	kitIDs := make([]string, 0, len(botKits))
	for _, k := range botKits {
		kitIDs = append(kitIDs, k.ID)
	}
	return []pureToolSpec{
		// ---- Safe file cleanup & organization ----
		{
			tool: pTool("file_delete", "Move one file or folder to the Trash (restorable).",
				map[string]any{"path": pStr("File or folder path")}, "path"),
			clause: "moves one file or folder to the Trash",
			tags:   "files delete remove trash recycle rm unlink",
		},
		{
			tool: pTool("file_move", "Move or rename a batch of files safely without overwriting existing files; logged for file_undo.",
				map[string]any{
					"moves": pArrObj("List of {\"from\": \"…\", \"to\": \"…\"} moves"),
					"note":  pStr("Optional label for the undo log"),
				}, "moves"),
			clause: "moves or renames files without overwriting and logs the batch for undo",
			tags:   "files move rename mv tidy organize sort",
		},
		{
			tool: pTool("file_trash", "Move a list of files or folders to the Trash in one batch; logged for file_undo.",
				map[string]any{
					"paths":   pArrStr("List of file or folder paths to move to the Trash"),
					"why":     pStr("Reason for moving these items"),
					"differs": pStr("How removed items differ from kept items with the same check"),
				}, "paths"),
			clause: "moves a batch of files or folders to the Trash",
			tags:   "files trash delete remove clean duplicates junk batch",
		},
		{
			tool: pTool("file_undo", "Undo a previous file_move or file_trash batch by id or \"last\".",
				map[string]any{"id": pStr("Batch id or \"last\"")}, "id"),
			clause: "restores a previous file_move or file_trash batch",
			tags:   "files undo restore revert move trash",
		},
		{
			tool: pTool("file_inventory", "Inspect every file in a folder: size, date, real content type, SHA-256 hash, copies and duplicates.",
				map[string]any{
					"path":      pStr("Folder path, default the current folder"),
					"recursive": pBool("Include subfolders"),
					"max":       pInt("Maximum files to list, default 500"),
				}),
			clause: "inspects files in a folder for sizes, types, hashes and duplicates",
			tags:   "files inventory tidy organize downloads duplicates hash audit",
		},
		{
			tool: pTool("file_plan", "Check a folder tidy plan of moves and trash items against the folder inventory without moving anything.",
				map[string]any{
					"path":  pStr("Folder path"),
					"moves": pArrObj("Planned moves [{\"from\": \"…\", \"to\": \"…\"}]"),
					"trash": pArrStr("Planned trash paths"),
				}, "path"),
			clause: "checks a folder tidy plan against the folder inventory",
			tags:   "files plan tidy organize counts verify",
		},

		// ---- Web APIs, downloads, opening & inline images ----
		{
			tool: pTool("http_request", "Send an HTTP request (GET, POST, PUT, PATCH, DELETE) and return status, headers and body.",
				map[string]any{
					"url":     pStr("Request URL"),
					"method":  pStr("HTTP method, default GET"),
					"headers": pObj("Optional HTTP headers map"),
					"body":    pStr("Optional request body"),
				}, "url"),
			clause: "sends an HTTP API request and returns status, headers and body",
			tags:   "http api request curl webhook rest post get put patch delete network",
		},
		{
			tool: pTool("download_file", "Download a file from a URL to disk (default ~/Downloads).",
				map[string]any{
					"url":  pStr("Download URL"),
					"path": pStr("Destination file or folder path"),
				}, "url"),
			clause: "downloads a file from a URL to disk",
			tags:   "download file url save web wget",
		},
		{
			tool: pTool("open_url", "Open a URL, file or folder in the operating system's default application.",
				map[string]any{"target": pStr("URL or local file/folder path")}, "target"),
			clause: "opens a URL, file or folder with the operating system default app",
			tags:   "open url link file folder launch app xdg-open",
		},
		{
			tool: pTool("show_image", "Register a local image file (png, jpg, gif, webp or svg) so it renders inline in chat.",
				map[string]any{"path": pStr("Path to the local image file")}, "path"),
			clause: "registers a local image file so it displays inline in chat",
			tags:   "image picture photo chart diagram svg png jpg show display preview",
		},

		// ---- System, schedules, notifications, views, weather, Home, Design, Projects ----
		{
			tool: pTool("system_info", "Return fresh hardware and environment details for this computer (OS, CPU, RAM, GPU, disk, shell, package managers, installed tools).",
				map[string]any{}),
			clause: "returns hardware, OS, disk and installed-tool details for this computer",
			tags:   "system hardware cpu ram gpu disk os info specs computer",
		},
		{
			tool: pTool("schedule", "Add, list or remove recurring or one-time scheduled shell commands or prompts.",
				map[string]any{
					"action":  pStr("add, list or remove"),
					"name":    pStr("Short unique job name"),
					"when":    pStr("Schedule: daily 07:00, hourly, every 30m, weekly mon 09:00, once YYYY-MM-DD HH:MM, boot or cron"),
					"command": pStr("Shell command to run"),
					"prompt":  pStr("Prompt for " + brand.NAME + " to run"),
				}, "action"),
			clause:       "adds, lists or removes scheduled commands and reminders",
			tags:         "schedule cron timer reminder alarm recurring later",
			privateBlock: true,
		},
		{
			tool: pTool("notify", "Show a native operating system notification on this computer.",
				map[string]any{
					"title": pStr("Short notification title"),
					"body":  pStr("Notification message body"),
				}, "title", "body"),
			clause: "shows a native desktop notification",
			tags:   "notify notification alert desktop toast reminder",
		},
		{
			tool: pTool("open_view", "Switch the app window to one of its views (design, memory, jobs, schedule, accounts, doctor, settings, router, phone, music, video or chat).",
				map[string]any{
					"view":   pStr("View id: design, memory, jobs, schedule, accounts, doctor, settings, router, phone, music, video or chat"),
					"ask":    pBool("Ask before switching views"),
					"reason": pStr("Short reason shown if asking"),
					"path":   pStr("Optional HTML or image path for design view"),
				}, "view"),
			clause: "switches the app window to a named view",
			tags:   "view open tab design memory jobs schedule accounts doctor settings router phone music video chat",
		},
		{
			tool: pTool("get_weather", "Return current weather conditions, temperature, wind and rain for a location.",
				map[string]any{
					"place": pStr("City or place name, optional"),
					"lat":   pNum("Latitude, optional"),
					"lon":   pNum("Longitude, optional"),
				}),
			clause: "returns current weather for a place or the user's location",
			tags:   "weather temperature rain wind forecast climate",
		},
		{
			tool: pTool("home_board", "Inspect or update the Life / Home board cards (list, add, remove, set_city, refresh).",
				map[string]any{
					"action": pStr("list, add, remove, set_city or refresh"),
					"text":   pStr("Card description for add (e.g. weather in Lusaka, bitcoin price, tech news)"),
					"id":     pStr("Card id for remove, set_city or refresh"),
					"city":   pStr("City name for set_city"),
				}, "action"),
			clause: "lists, adds, removes or updates cards on the Life / Home board",
			tags:   "home life board widgets cards dashboard feed",
		},
		{
			tool: pTool("design_tool", "Inspect or manage Design Studio artboards, exports, versions and brand kit.",
				map[string]any{
					"action":  pStr("status, formats, new, export, brand, set_brand, versions or restore"),
					"format":  pStr("Artboard format id for new"),
					"name":    pStr("Design name for new, or brand name for set_brand"),
					"kind":    pStr("Export format for export: png or pdf"),
					"version": pInt("Version number for restore"),
					"colors":  pStr("Comma-separated hex colors for set_brand"),
					"fonts":   pStr("Comma-separated font names for set_brand"),
				}, "action"),
			clause: "manages Design Studio artboards, exports, versions and brand kit",
			tags:   "design studio artboard poster slide export png pdf brand kit versions",
		},
		{
			tool: pTool("project_tool", "List, inspect, create or switch Projects.",
				map[string]any{
					"action": pStr("list, info, create or open"),
					"id":     pStr("Project id or name for info or open"),
					"folder": pStr("Folder path for create"),
					"name":   pStr("Project name for create"),
				}, "action"),
			clause: "lists, inspects, creates or switches Projects",
			tags:   "project workspace folder switch list open create",
		},

		// ---- Memory update, chat history & skills ----
		{
			tool: pTool("memory_update", "Update one saved memory line by id.",
				map[string]any{
					"id":      pInt("Memory id"),
					"text":    pStr("Replacement memory text"),
					"kind":    pStr("Optional new kind"),
					"subject": pStr("Optional new subject"),
				}, "id", "text"),
			clause:       "updates a saved memory item by id",
			tags:         "memory update edit rewrite",
			privateBlock: true,
		},
		{
			tool: pTool("search_chat", "Search earlier messages in this chat or across all past conversations in the journal.",
				map[string]any{
					"query":      pStr("Words to search for"),
					"limit":      pInt("Maximum results, default 5"),
					"everywhere": pBool("Search every past conversation too"),
				}, "query"),
			clause: "searches earlier messages in this chat or past conversations",
			tags:   "chat history search journal earlier past conversation",
		},
		{
			tool: pTool("read_turn", "Read one earlier message in full by turn id or journal id.",
				map[string]any{
					"id":         pInt("Turn id in this conversation"),
					"journal_id": pInt("Journal entry id from search_chat"),
				}),
			clause: "reads one earlier conversation message in full",
			tags:   "chat turn read history journal",
		},
		{
			tool: pTool("read_artifact", "Read lines from a saved long tool output artifact by id.",
				map[string]any{
					"id":    pStr("Artifact id"),
					"from":  pInt("First line, 1-based"),
					"lines": pInt("Number of lines, default 200"),
				}, "id"),
			clause: "reads lines from a saved long output artifact",
			tags:   "artifact output read long history",
		},
		{
			tool: pTool("update_brief", "Replace this project's pinned brief.",
				map[string]any{"brief": pStr("Full new project brief")}, "brief"),
			clause:       "replaces this project's pinned brief",
			tags:         "brief project summary notes update",
			privateBlock: true,
		},
		{
			tool: pTool("load_skill", "Read a saved skill file from the local skills folder.",
				map[string]any{"name": pStr("Skill name")}, "name"),
			clause: "reads a saved skill file",
			tags:   "skill load read playbook instructions",
		},
		{
			tool: pTool("write_skill", "Create or update a reusable skill in the local skills folder.",
				map[string]any{
					"name":        pStr("kebab-case skill name"),
					"description": pStr("Short description"),
					"body":        pStr("Markdown skill body"),
					"tags":        pStr("Optional comma-separated tags"),
				}, "name", "description", "body"),
			clause:       "creates or updates a reusable local skill",
			tags:         "skill write save create playbook",
			privateBlock: true,
		},

		// ---- Music, Video, CSV, Flashcards & Phone ----
		{
			tool: pTool("music_play", "Control the built-in music player (play, queue, pause, resume, toggle, next, previous, stop, shuffle, repeat, volume, seek, now).",
				map[string]any{
					"action":   pStr("play, queue, pause, resume, toggle, next, previous, stop, shuffle, repeat, volume, seek or now"),
					"query":    pStr("Song title, artist, album or mood"),
					"playlist": pStr("Playlist or mix name"),
					"shuffle":  pBool("Shuffle playback"),
					"on":       pBool("Toggle flag for shuffle"),
					"mode":     pStr("Repeat mode: off, all or one"),
					"level":    pNum("Volume 0-100"),
					"seconds":  pNum("Seek position in seconds"),
				}, "action"),
			clause: "controls the built-in music player",
			tags:   "music play song audio player pause volume playlist",
		},
		{
			tool: pTool("music_ops", "Manage music playlists, DJ mode, listening stats, equalizer ("+strings.Join(media.EQOrder, "/")+"), crossfade, sleep timer, imports and tags.",
				map[string]any{
					"action":  pStr("dj, mixes, play_list, wrapped, eq, crossfade, data_saver, sleep, import or fix_tags"),
					"on":      pBool("Toggle flag"),
					"name":    pStr("Mix or playlist name"),
					"shuffle": pBool("Shuffle playlist"),
					"period":  pStr("Stats period: month, year or all"),
					"preset":  pStr("EQ preset name"),
					"seconds": pInt("Crossfade seconds"),
					"minutes": pInt("Sleep timer minutes"),
					"url":     pStr("Playlist or album URL for import"),
				}, "action"),
			clause: "manages music mixes, EQ, stats, imports and tags",
			tags:   "music dj mixes playlist wrapped eq equalizer sleep import tags",
		},
		{
			tool: pTool("video_ops", "Control the built-in video player (play, series, subtitles, translate_subtitles, recap, settings).",
				map[string]any{
					"action":          pStr("play, series, subtitles, translate_subtitles, recap or settings"),
					"query":           pStr("Video title"),
					"language":        pStr("Subtitle language or off"),
					"autoplay":        pBool("Autoplay toggle"),
					"smart_downloads": pBool("Smart downloads toggle"),
					"data_saver":      pBool("Data saver toggle"),
				}, "action"),
			clause: "controls the built-in video player and subtitles",
			tags:   "video movie play series subtitles translate recap",
		},
		{
			tool: pTool("media_download", "Download songs or videos from YouTube into the local music or video library.",
				map[string]any{
					"items":   pArrObj("Items to download: [{\"query\":\"Artist - Title\"}] or [{\"id\":\"video id\"}]"),
					"kind":    pStr("audio or video"),
					"quality": pStr("best, high, small, or video height like 720 or 1080"),
					"format":  pStr("m4a or opus for audio"),
				}, "items"),
			clause: "downloads audio or video from YouTube into the local media library",
			tags:   "media download youtube song music video mp3 m4a",
		},
		{
			tool: pTool("jamendo_setup", "Save and check a Jamendo API client_id for the Jamendo music store.",
				map[string]any{"client_id": pStr("Jamendo client id")}, "client_id"),
			clause: "configures a Jamendo API client id for the music store",
			tags:   "jamendo music store setup api",
		},
		{
			tool: pTool("csv_report", "Clean a CSV/TSV file, compute grouped totals, draw a bar or line chart, and save cleaned CSV, SVG/PNG chart, Markdown and PDF reports.",
				map[string]any{
					"path":     pStr("CSV or TSV file path"),
					"group_by": pStr("Category or date column to group by"),
					"value":    pStr("Numeric column to aggregate"),
					"agg":      pStr("sum, count or mean"),
					"chart":    pStr("bar or line"),
					"from":     pStr("Start date YYYY-MM-DD"),
					"to":       pStr("End date YYYY-MM-DD"),
				}, "path"),
			clause: "cleans a CSV file and creates grouped totals, charts and PDF/Markdown reports",
			tags:   "csv tsv spreadsheet data table clean chart plot graph report pdf",
		},
		{
			tool: pTool("csv_summary", "Write a summary into a CSV report's Markdown and PDF files by report id.",
				map[string]any{
					"report":  pStr("Report id returned by csv_report"),
					"summary": pStr("Written summary text"),
				}, "report", "summary"),
			clause: "writes a summary section into an existing CSV report",
			tags:   "csv report summary pdf markdown",
		},
		{
			tool: pTool("flashcards_add", "Save flashcards ('front :: back', one per line) to a deck in the Learn view.",
				map[string]any{
					"deck":   pStr("Deck name"),
					"cards":  pStr("Cards, one per line as 'front :: back'"),
					"source": pStr("Optional source file or topic"),
				}, "deck", "cards"),
			clause: "saves flashcards to a spaced-repetition deck",
			tags:   "flashcards study learn deck quiz spaced repetition cards",
		},
		{
			tool: pTool("flashcards_due", "List flashcard decks or return due cards for one deck.",
				map[string]any{
					"deck":  pStr("Optional deck name; empty lists all decks"),
					"limit": pInt("Maximum due cards, default 10"),
				}),
			clause: "lists flashcard decks or due flashcards",
			tags:   "flashcards due study learn quiz deck",
		},
		{
			tool: pTool("flashcards_review", "Record a spaced-repetition review grade (0 again, 1 hard, 2 good, 3 easy) for a flashcard.",
				map[string]any{
					"id":    pStr("Card id"),
					"grade": pInt("Grade 0, 1, 2 or 3"),
				}, "id", "grade"),
			clause: "records a spaced-repetition review grade for a flashcard",
			tags:   "flashcards review grade study learn",
		},
		{
			tool: pTool("phone_ask", "Send a plain-language request to the paired Android phone over "+brand.NAME+" Link.",
				map[string]any{"task": pStr("Request for the phone")}, "task"),
			clause: "sends a request to the paired Android phone",
			tags:   "phone android sms text call alarm contacts location link",
		},

		// ---- Isolated Linux sandboxes ----
		{
			tool: pTool("terminal_env", "Manage isolated Linux distro instances (Alpine, Ubuntu, Debian, Fedora, Arch): list, install_distro, create_instance, delete_instance, run, stop, idle, freeze, wake, select_workspace, checkpoint, rollback.",
				map[string]any{
					"action":        pStr("list, install_distro, create_instance, delete_instance, run, stop, idle, freeze, wake, select_workspace, checkpoint or rollback"),
					"distro":        pStr("alpine, ubuntu, debian, fedora or arch"),
					"instance_id":   pStr("Instance id, or host for select_workspace"),
					"name":          pStr("Optional instance name"),
					"command":       pStr("Command for run"),
					"checkpoint_id": pStr("Checkpoint id for rollback"),
				}, "action"),
			clause: "manages isolated Linux distro workspaces and checkpoints",
			tags:   "terminal linux distro alpine ubuntu debian fedora arch sandbox container instance workspace checkpoint rollback",
		},
		{
			tool: pTool("distro_desktop", "Control the virtual desktop (Xvfb + Openbox) inside an isolated Linux distro instance.",
				map[string]any{
					"instance_id": pStr("Isolated Linux instance id"),
					"action":      pStr("start, screenshot, open_url, actions, click, double_click, right_click, move, drag, type, key, scroll, open_app or stop"),
					"url":         pStr("URL for open_url"),
					"actions":     pArrObj("Batch of desktop steps"),
					"x":           pInt("X coordinate"),
					"y":           pInt("Y coordinate"),
					"to_x":        pInt("Drag destination X"),
					"to_y":        pInt("Drag destination Y"),
					"text":        pStr("Text for type"),
					"key":         pStr("Key name for key"),
					"delta":       pInt("Scroll delta"),
					"app":         pStr("Command for open_app"),
					"question":    pStr("Optional visual question"),
				}, "instance_id"),
			clause: "controls the virtual desktop inside an isolated Linux instance",
			tags:   "desktop gui xvfb sandbox linux click type mouse keyboard",
		},
		{
			tool: pTool("distro_browser", "Control Chromium inside an isolated Linux distro instance and return page text with numbered elements.",
				map[string]any{
					"instance_id": pStr("Isolated Linux instance id"),
					"action":      pStr("open, read, click, type, key, scroll, back, forward, reload, tabs or screenshot"),
					"url":         pStr("Web address for open"),
					"ref":         pInt("Element or tab number"),
					"text":        pStr("Text for type"),
					"submit":      pBool("Press Enter after typing"),
					"double":      pBool("Double click"),
					"key":         pStr("Key name"),
					"direction":   pStr("Scroll direction"),
					"full":        pBool("Return the full page"),
					"question":    pStr("Optional visual question"),
				}, "instance_id"),
			clause: "controls Chromium inside an isolated Linux instance",
			tags:   "browser chromium sandbox linux web page",
		},

		// ---- Connected accounts & MCP servers ----
		{
			tool: pTool(pureConnectorLoad, "Load the tools of a connected account (Gmail, Calendar, Drive, Contacts, GitHub, Notion, Slack, Spotify) or an MCP server.",
				map[string]any{"group": pStr("Account or MCP group name")}, "group"),
			clause: "loads tools from a connected account or MCP server",
			tags:   "connectors accounts mcp gmail email calendar drive contacts github notion slack spotify",
		},
		{
			tool: pTool(pureConnectorSuggest, "Show a card offering to connect or enable an account (google, github, notion, slack, spotify).",
				map[string]any{
					"connector": pStr("Connector id"),
					"reason":    pStr("Short reason"),
				}, "connector", "reason"),
			clause: "shows a card to connect or enable an external account",
			tags:   "connectors suggest account connect oauth",
		},

		// ---- Bot Team ----
		{
			tool: pTool("team_list", "List the bots on the user's team with their roles, kits and running status.",
				map[string]any{}),
			clause:       "lists the bots on the user's team",
			tags:         "team bots list members",
			privateBlock: true,
		},
		{
			tool: pTool("ask_bot", "Hand a self-contained task to one of the user's bots; it runs in its own thread and reports back.",
				map[string]any{
					"bot":  pStr("Bot name or id"),
					"task": pStr("Self-contained task brief"),
				}, "bot", "task"),
			clause:       "hands a task to one of the user's bots",
			tags:         "team bot delegate handoff task",
			privateBlock: true,
		},
		{
			tool: pTool("create_bot", "Create a new bot on the user's team with specified kits.",
				map[string]any{
					"name":         pStr("Bot name"),
					"label":        pStr("Short role label"),
					"portfolio":    pStr("What the bot owns"),
					"instructions": pStr("Bot instructions"),
					"kits":         map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": kitIDs}, "description": "Kit ids"},
					"color":        pStr("Optional #RRGGBB color"),
				}, "name", "label", "kits"),
			clause:       "creates a new bot on the user's team",
			tags:         "team bot create add new",
			privateBlock: true,
		},
		{
			tool: pTool("schedule_bot", "Add a recurring routine to one of the user's bots.",
				map[string]any{
					"bot":   pStr("Bot name or id"),
					"task":  pStr("Task brief for each run"),
					"every": map[string]any{"type": "string", "enum": []string{"hourly", "daily", "weekdays", "weekly"}},
					"at":    pStr("Local time HH:MM"),
					"day":   pStr("Day for weekly: mon..sun"),
				}, "bot", "task", "every"),
			clause:       "adds a recurring schedule routine to a bot",
			tags:         "team bot schedule routine recurring",
			privateBlock: true,
		},

		// ---- Background Agents & Parallel Specialists ----
		{
			tool: pTool("dispatch_agent", "Start a background agent with a self-contained task brief; its report comes back when finished.",
				map[string]any{
					"handle": pStr("Short lowercase handle"),
					"task":   pStr("Self-contained task brief"),
					"tools":  pArrStr("Optional tool name allowlist"),
				}, "handle", "task"),
			clause:       "starts a background agent for an asynchronous task",
			tags:         "agent background subagent async dispatch worker",
			privateBlock: true,
		},
		{
			tool: pTool("message_agent", "Send a steering message to a running background agent.",
				map[string]any{"handle": pStr("Agent handle"), "message": pStr("Message text")}, "handle", "message"),
			clause:       "sends a message to a running background agent",
			tags:         "agent background message steer",
			privateBlock: true,
		},
		{
			tool: pTool("cancel_agent", "Stop a running or queued background agent.",
				map[string]any{"handle": pStr("Agent handle")}, "handle"),
			clause:       "stops a running or queued background agent",
			tags:         "agent background cancel stop",
			privateBlock: true,
		},
		{
			tool: pTool("list_agents", "List this chat's background agents with their status.",
				map[string]any{}),
			clause:       "lists this chat's background agents and their status",
			tags:         "agent background list status",
			privateBlock: true,
		},
		{
			tool: pTool("dispatch_specialist", "Start a parallel specialist in its own isolated git worktree or copy of a folder.",
				map[string]any{
					"name":    pStr("Short lowercase specialist name"),
					"brief":   pStr("Self-contained brief"),
					"workdir": pStr("Folder path, default the current folder"),
					"mode":    map[string]any{"type": "string", "enum": []string{"build", "direct", "plan"}, "description": "build, direct or plan"},
				}, "name", "brief"),
			clause:       "starts a specialist worker in an isolated copy of a folder",
			tags:         "specialist parallel worktree isolate delegate",
			privateBlock: true,
		},
		{
			tool: pTool("check_specialist", "Return a specialist's status, changed files and optional diff.",
				map[string]any{
					"name": pStr("Specialist name; empty for all"),
					"diff": pBool("Include unified diff of changes"),
				}),
			clause:       "returns a specialist's status and optional diff",
			tags:         "specialist check status diff review",
			privateBlock: true,
		},
		{
			tool: pTool("message_specialist", "Send an update to a running specialist.",
				map[string]any{"name": pStr("Specialist name"), "message": pStr("Update text")}, "name", "message"),
			clause:       "sends an update to a running specialist",
			tags:         "specialist message steer",
			privateBlock: true,
		},
		{
			tool: pTool("cancel_specialist", "Stop a running or queued specialist.",
				map[string]any{"name": pStr("Specialist name")}, "name"),
			clause:       "stops a running or queued specialist",
			tags:         "specialist cancel stop",
			privateBlock: true,
		},
		{
			tool: pTool("apply_specialist", "Apply or discard a finished specialist's isolated changes.",
				map[string]any{
					"name":   pStr("Specialist name"),
					"action": map[string]any{"type": "string", "enum": []string{"apply", "discard"}},
				}, "name", "action"),
			clause:       "applies or discards a finished specialist's changes",
			tags:         "specialist apply discard merge",
			privateBlock: true,
		},

		// ---- Self-knowledge & self-update ----
		{
			tool: pTool(selfknow.ToolName, "Return details about this app's version, configuration, capabilities and health checks.",
				map[string]any{"section": pStr("Optional section: " + strings.Join(selfknow.Sections, ", "))}),
			clause: "returns details about this app's version, configuration and health checks",
			tags:   "about argus version settings config doctor help self",
		},
		{
			tool:   pTool("update_argus", "Check for an app update and start installing it if a newer version is available.", map[string]any{}),
			clause: "checks for and installs updates to this app",
			tags:   "update upgrade argus app version release",
		},

		// ---- Documents: PDFs, Word, Excel and images ----
		{
			tool: pTool("pdf_read", "Read the text of a PDF page by page (pages=\"2-5\" for a range), with its page count.",
				map[string]any{
					"path":      pStr("Path to the PDF"),
					"pages":     pStr("all, 3 or 2-5"),
					"max_chars": pInt("Most characters returned, default 20000"),
				}, "path"),
			clause: "reads a PDF's text page by page",
			tags:   "pdf document contract report receipt form slides scan pages read",
		},
		{
			tool: pTool("docx_read", "Read a Word (.docx) document's text: paragraphs as lines and table rows with tab-separated cells.",
				map[string]any{
					"path":      pStr("Path to the .docx"),
					"max_chars": pInt("Most characters returned, default 16000"),
				}, "path"),
			clause: "reads a Word document's text, tables included",
			tags:   "docx word document letter report cv plan contract read",
		},
		{
			tool: pTool("xlsx_read", "Read an Excel (.xlsx) workbook: its sheet names, or a sheet's rows with tab-separated cells and real dates.",
				map[string]any{
					"path":  pStr("Path to the .xlsx"),
					"sheet": pStr("Sheet name; empty reads the first sheet"),
					"rows":  pInt("Most rows returned, default 60"),
				}, "path"),
			clause: "reads rows of an Excel workbook",
			tags:   "xlsx excel spreadsheet sheet cells rows sales stock budget data read",
		},
		{
			tool: pTool("ocr", "Read the text in an image (screenshot, scan, photo) with the OS's own recognition, and return its size and main colours.",
				map[string]any{"path": pStr("Path to the image")}, "path"),
			clause: "reads the text in an image with the OS's own recognition",
			tags:   "ocr image screenshot scan photo text recognition read",
		},
		{
			tool: pTool("docx_write", "Create or replace a Word (.docx) document: each line of text is a paragraph, blank lines keep the spacing, and title is a heading at the top. Returns the path and how many paragraphs it wrote. It asks first with the text change as a unified diff.",
				map[string]any{
					"path":  pStr("Path for the .docx"),
					"title": pStr("Heading for the top of the document (optional)"),
					"text":  pStr("The document's text: one paragraph per line"),
				}, "path", "text"),
			clause: "creates a Word document, one paragraph per line, from text",
			tags:   "docx word document letter report cv plan contract write create",
		},
		{
			tool: pTool("xlsx_write", "Create or replace an Excel (.xlsx) workbook with one sheet: rows is the sheet's cells as lines with tab-separated cells, and a cell that is a number is stored as a number. Returns the path, sheet and how many rows it wrote. It asks first with the change as a unified diff.",
				map[string]any{
					"path":  pStr("Path for the .xlsx"),
					"sheet": pStr("Sheet name, default Sheet1"),
					"rows":  pStr("The sheet as lines of tab-separated cells"),
				}, "path", "rows"),
			clause: "creates an Excel workbook from rows of tab-separated cells",
			tags:   "xlsx excel spreadsheet sheet cells rows sales stock budget data write create",
		},
		{
			tool: pTool("pdf_fill", "Fill a PDF's text form fields and save the file, with the new values drawn by the viewer (/NeedAppearances). values is one field per line as name=value; it returns the fields it set and any names the form doesn't have. It asks first with the change as a unified diff.",
				map[string]any{
					"path":   pStr("Path to the PDF form"),
					"values": pStr("Field values, one per line as name=value"),
				}, "path", "values"),
			clause: "fills a PDF's text form fields and saves the file",
			tags:   "pdf form field fill value clerk admin",
		},
	}
}

// pureCoreMoreTools returns the 13 everyday tools added on top of pureJobSet().
func pureCoreMoreTools() []llm.Tool {
	out := make([]llm.Tool, 0, len(pureCoreMoreSpecs))
	for _, s := range pureCoreMoreSpecs {
		out = append(out, s.tool)
	}
	return out
}

// pureCatalogHas reports whether name is a known tool in the pure core-more or extra catalog.
func pureCatalogHas(name string) bool {
	_, ok := pureSpecByName[name]
	return ok
}

// isPureCoreMore reports whether name is one of the 13 Stage 5+ core tools.
func isPureCoreMore(name string) bool {
	for _, s := range pureCoreMoreSpecs {
		if s.tool.Function.Name == name {
			return true
		}
	}
	return false
}

// pureCatalogClause returns the factual clause for pureToolsLine, or a factual fallback for dynamic tools.
func pureCatalogClause(name string) string {
	if sp, ok := pureSpecByName[name]; ok {
		return sp.clause
	}
	if strings.HasPrefix(name, "mcp__") || strings.HasPrefix(name, "mcp_") {
		return "calls a connected MCP server tool"
	}
	if strings.Contains(name, "_") {
		return "runs a connected account tool"
	}
	return ""
}

// pureToolsFor returns the active tool schemas for session s on the current step of a pure turn.
func (a *App) pureToolsFor(s *session) []llm.Tool {
	base := a.pureTools()
	if len(base) == 0 {
		return nil
	}
	// If pureToolsHook restricted the set (e.g. unit tests for Stages 1-4), don't inject extra tools unless find_tools is in base.
	out := make([]llm.Tool, 0, len(base)+8)
	have := map[string]bool{}
	private := s != nil && isPrivate(s.id)
	add := func(t llm.Tool) {
		n := t.Function.Name
		if have[n] {
			return
		}
		if private && purePrivateBlocked(n) {
			return
		}
		have[n] = true
		out = append(out, t)
	}
	for _, t := range base {
		add(t)
	}
	if !toolSent(base, pureFindToolsName) {
		return out
	}
	// Active Linux workspace: make terminal_env immediately available.
	if ws := a.activeWorkspace(); ws != "" && ws != "host" {
		if sp, ok := pureSpecByName["terminal_env"]; ok {
			add(sp.tool)
		}
	}
	// Connected accounts & MCP servers: include connector_tools when any account/MCP is ready, plus any loaded group tools.
	if a.conn != nil {
		for _, ct := range a.conn.Tools() {
			if ct.Function.Name == pureConnectorSuggest && (s == nil || !s.hasExtra(pureConnectorSuggest)) {
				continue // suggest_connector stays discoverable via find_tools unless enabled
			}
			add(ct)
		}
	}
	// Session-activated extra tools (turned on via find_tools or direct call earlier in this chat).
	if s != nil {
		for _, n := range s.extraList() {
			if sp, ok := pureSpecByName[n]; ok {
				add(sp.tool)
			}
		}
	}
	return out
}

func purePrivateBlocked(name string) bool {
	if privateBlocked[name] || agents.IsMainTool(name) || isTeamTool(name) {
		return true
	}
	if sp, ok := pureSpecByName[name]; ok && sp.privateBlock {
		return true
	}
	return false
}

// ---------------- session extra-tool tracking ----------------

func (s *session) activateExtra(names ...string) {
	if s == nil || len(names) == 0 {
		return
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	if s.extra == nil {
		s.extra = map[string]bool{}
	}
	for _, n := range names {
		if n != "" {
			s.extra[n] = true
		}
	}
}

func (s *session) hasExtra(name string) bool {
	if s == nil {
		return false
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	return s.extra[name]
}

func (s *session) extraList() []string {
	if s == nil {
		return nil
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	if len(s.extra) == 0 {
		return nil
	}
	out := make([]string, 0, len(s.extra))
	for n := range s.extra {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// ---------------- aliases & argument normalization ----------------

var pureCatalogAliases = map[string]string{
	// git
	"rungit": pureGitName, "gitcommand": pureGitName, "gitcmd": pureGitName, "gittool": pureGitName,
	// run_code
	"executecode": pureRunCodeName, "runscript": pureRunCodeName, "evalcode": pureRunCodeName,
	"codeexec": pureRunCodeName, "runpython": pureRunCodeName, "python": pureRunCodeName, "py": pureRunCodeName,
	"runnode": pureRunCodeName, "runjs": pureRunCodeName,
	// install_tool
	"installpackage": pureInstallName, "pkginstall": pureInstallName, "install": pureInstallName,
	// web_search
	"searchweb": pureWebSearchName, "websearch": pureWebSearchName, "searchtheweb": pureWebSearchName,
	"googlesearch": pureWebSearchName, "google": pureWebSearchName, "internetsearch": pureWebSearchName,
	"searchinternet": pureWebSearchName, "bingsearch": pureWebSearchName, "bravewebsearch": pureWebSearchName,
	"bravesearch": pureWebSearchName, "duckduckgosearch": pureWebSearchName, "ddgsearch": pureWebSearchName,
	"tavilysearch": pureWebSearchName, "exasearch": pureWebSearchName, "searchonline": pureWebSearchName,
	"onlinesearch": pureWebSearchName, "browsersearch": pureWebSearchName, "searchquery": pureWebSearchName,
	"webquery": pureWebSearchName,
	// fetch_page
	"webfetch": pureFetchPageName, "fetchurl": pureFetchPageName, "fetchpage": pureFetchPageName,
	"fetchwebpage": pureFetchPageName, "fetchwebsite": pureFetchPageName, "urlfetch": pureFetchPageName,
	"readurl": pureFetchPageName, "readpage": pureFetchPageName, "readwebpage": pureFetchPageName,
	"getpage": pureFetchPageName, "getwebpage": pureFetchPageName, "geturl": pureFetchPageName,
	"openpage": pureFetchPageName, "browseurl": pureFetchPageName, "fetch": pureFetchPageName,
	"visit": pureFetchPageName, "visitpage": pureFetchPageName, "scrape": pureFetchPageName,
	"scrapeurl": pureFetchPageName, "scrapepage": pureFetchPageName, "httpget": pureFetchPageName,
	"webread": pureFetchPageName, "readwebsite": pureFetchPageName, "fetchcontent": pureFetchPageName,
	"getcontents": pureFetchPageName,
	// browser
	"webbrowser": pureBrowserName, "openbrowser": pureBrowserName, "browse": pureBrowserName,
	"browseropen": pureBrowserName, "browserread": pureBrowserName, "browserclick": pureBrowserName,
	"browsertype": pureBrowserName, "browserscreenshot": pureBrowserName, "browserscroll": pureBrowserName,
	// memory
	"recall": pureMemSearchName, "searchmemory": pureMemSearchName, "getmemory": pureMemSearchName,
	"memoryget": pureMemSearchName, "findmemory": pureMemSearchName,
	"remember": pureMemSaveName, "savememory": pureMemSaveName, "addmemory": pureMemSaveName,
	"storememory":  pureMemSaveName,
	"memorydelete": pureForgetName, "deletememory": pureForgetName, "removememory": pureForgetName,
	"memoryforget": pureForgetName, "forgetmemory": pureForgetName,
	// screen
	"screenread": pureReadScreenName, "getscreen": pureReadScreenName, "screentext": pureReadScreenName,
	"accessibilitytree": pureReadScreenName,
	"screenshot":        pureSeeScreenName, "takescreenshot": pureSeeScreenName, "capturescreen": pureSeeScreenName,
	"lookscreen": pureSeeScreenName, "viewscreen": pureSeeScreenName, "screenvision": pureSeeScreenName,
	// clipboard
	"readclipboard": pureClipboardName, "getclipboard": pureClipboardName, "clipboardread": pureClipboardName,
	"writeclipboard": pureClipboardName, "setclipboard": pureClipboardName, "clipboardwrite": pureClipboardName,
	"copytoclipboard": pureClipboardName, "copy": pureClipboardName,
	// find_tools
	"searchtools": pureFindToolsName, "listtools": pureFindToolsName, "loadtools": pureFindToolsName,
	"discovertools": pureFindToolsName, "enabletools": pureFindToolsName, "moretools": pureFindToolsName,
	// extra catalog aliases
	"deletefile": "file_delete", "removefile": "file_delete", "rmfile": "file_delete", "unlinkfile": "file_delete",
	"movefile": "file_move", "renamefile": "file_move", "mvfile": "file_move",
	"trashfile": "file_trash", "trashfiles": "file_trash",
	"undofiles": "file_undo", "restorefiles": "file_undo",
	"inventory": "file_inventory", "folderinventory": "file_inventory",
	"http": "http_request", "fetchapi": "http_request", "apirequest": "http_request",
	"download": "download_file", "saveurl": "download_file",
	"openlink": "open_url", "launchurl": "open_url",
	"displayimage": "show_image", "viewimage": "show_image", "previewimage": "show_image",
	"weather": "get_weather", "checkweather": "get_weather", "forecast": "get_weather",
	"cron": "schedule", "remind": "schedule", "setreminder": "schedule", "scheduletask": "schedule",
	"sendnotification": "notify", "desktopnotify": "notify", "notification": "notify",
	"homewidgets": "home_board", "lifeboard": "home_board", "homecards": "home_board",
	"designstudio": "design_tool", "artboard": "design_tool", "exportdesign": "design_tool", "newdesign": "design_tool",
	"projects": "project_tool", "listprojects": "project_tool", "switchproject": "project_tool",
	"chatsearch": "search_chat", "searchhistory": "search_chat",
	"useskill": "load_skill",
	"sysinfo":  "system_info", "pcinfo": "system_info",
}

// pureResolveCatalog resolves an alias to a catalog tool when that tool is in sent (or extra catalog when find_tools is sent).
func pureResolveCatalog(rawName string, sent []string) (string, string) {
	s := strings.TrimSpace(rawName)
	for _, sep := range []string{".", ":", "/"} {
		if i := strings.LastIndex(s, sep); i >= 0 {
			s = s[i+1:]
		}
	}
	k := normName(s)
	hasFind := toolNamed(sent, pureFindToolsName)
	allowed := func(target string) bool {
		if toolNamed(sent, target) {
			return true
		}
		if hasFind && pureCatalogHas(target) {
			return true
		}
		return false
	}
	if allowed(s) {
		return s, k
	}
	// Exact normalized match against sent tools (handles camelCase or connector tools).
	for _, n := range sent {
		if normName(n) == k {
			return n, k
		}
	}
	if hasFind {
		for n := range pureSpecByName {
			if normName(n) == k {
				return n, k
			}
		}
	}
	if target, ok := pureCatalogAliases[k]; ok && allowed(target) {
		return target, k
	}
	return "", ""
}

// pureFixCatalogArgs normalizes common model argument shapes for Stage 5+ and catalog tools.
func pureFixCatalogArgs(name, alias, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = "{}"
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		// Bare string argument support (e.g. web_search "golang", fetch_page "https://...", git "status").
		var bare string
		if json.Unmarshal([]byte(raw), &bare) == nil && strings.TrimSpace(bare) != "" {
			bare = strings.TrimSpace(bare)
			switch name {
			case pureGitName:
				m = map[string]any{"args": strings.TrimPrefix(bare, "git ")}
			case pureWebSearchName, pureMemSearchName, pureFindToolsName, "search_chat":
				m = map[string]any{"query": bare}
			case pureFetchPageName, "http_request", "download_file":
				m = map[string]any{"url": bare}
			case pureMemSaveName, pureForgetName:
				m = map[string]any{"text": bare}
			case pureInstallName, "load_skill":
				m = map[string]any{"name": bare}
			case "open_url":
				m = map[string]any{"target": bare}
			case "show_image", "file_delete", "file_inventory", "csv_report":
				m = map[string]any{"path": bare}
			case pureBrowserName:
				m = map[string]any{"action": "open", "url": bare}
			case "get_weather":
				m = map[string]any{"place": bare}
			case "phone_ask":
				m = map[string]any{"task": bare}
			default:
				return raw
			}
			b, _ := json.Marshal(m)
			return string(b)
		}
		if parsed, ok := llm.ParseArgs(raw); ok {
			m = parsed
		} else {
			return "{}"
		}
	}
	if m == nil {
		m = map[string]any{}
	}
	strFirst := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
		return ""
	}
	strFirstList := func(keys ...string) string {
		if v := strFirst(keys...); v != "" {
			return v
		}
		for _, k := range keys {
			if l, ok := m[k].([]any); ok && len(l) > 0 {
				if v, ok := l[0].(string); ok && strings.TrimSpace(v) != "" {
					return strings.TrimSpace(v)
				}
			}
		}
		return ""
	}
	switch name {
	case pureGitName:
		if a := strFirst("args", "command", "cmd", "subcommand"); a != "" {
			a = strings.TrimSpace(strings.TrimPrefix(a, "git "))
			m["args"] = a
		}
		if p := strFirst("path", "dir", "repo", "cwd", "directory"); p != "" {
			m["path"] = p
		}
	case pureRunCodeName:
		if l := strFirst("language", "lang"); l != "" {
			m["language"] = l
		} else if alias == "python" || alias == "runpython" || alias == "py" {
			m["language"] = "python"
		} else if alias == "runnode" || alias == "runjs" {
			m["language"] = "node"
		}
		if c := strFirst("code", "script", "source", "command"); c != "" {
			m["code"] = c
		}
		if m["packages"] == nil && m["deps"] != nil {
			m["packages"] = m["deps"]
		}
		if m["timeout_s"] == nil && m["timeout"] != nil {
			m["timeout_s"] = m["timeout"]
		}
	case pureInstallName:
		if n := strFirst("name", "package", "pkg", "tool"); n != "" {
			m["name"] = n
		}
	case pureWebSearchName:
		if q := strFirstList("query", "q", "search_query", "searchQuery", "search", "queries", "text", "keywords", "term", "search_term", "input", "prompt", "question"); q != "" {
			m["query"] = q
		}
		if m["count"] == nil {
			if l, ok := firstInt(m, []string{"count", "num", "num_results", "numResults", "max_results", "maxResults", "limit", "n", "k", "top_k"}); ok && l > 0 {
				m["count"] = l
			}
		}
	case pureFetchPageName:
		if u := strFirstList("url", "uri", "link", "href", "page", "address", "website", "site", "target", "urls"); u != "" {
			m["url"] = u
		}
		if m["offset"] == nil {
			if l, ok := firstInt(m, []string{"offset", "start", "start_index", "startIndex", "from"}); ok && l >= 0 {
				m["offset"] = l
			}
		}
		if m["max_chars"] == nil {
			if l, ok := firstInt(m, []string{"max_chars", "maxChars", "max_length", "maxLength", "limit", "length", "max"}); ok && l > 0 {
				m["max_chars"] = l
			}
		}
	case pureBrowserName:
		if a := strFirst("action"); a == "" {
			switch alias {
			case "browseropen":
				m["action"] = "open"
			case "browserread":
				m["action"] = "read"
			case "browserclick":
				m["action"] = "click"
			case "browsertype":
				m["action"] = "type"
			case "browserscreenshot":
				m["action"] = "screenshot"
			case "browserscroll":
				m["action"] = "scroll"
			default:
				if strFirst("url", "uri", "link") != "" {
					m["action"] = "open"
				} else {
					m["action"] = "read"
				}
			}
		}
		if u := strFirst("url", "uri", "link"); u != "" {
			m["url"] = u
		}
	case pureMemSearchName:
		if q := strFirst("query", "q", "text", "topic"); q != "" {
			m["query"] = q
		}
	case pureMemSaveName:
		if t := strFirst("text", "fact", "content", "memory", "note"); t != "" {
			m["text"] = t
		}
	case pureForgetName:
		if t := strFirst("text", "query", "topic"); t != "" {
			m["text"] = t
		} else if id, ok := firstInt(m, []string{"id", "memory_id"}); ok && id > 0 {
			m["text"] = fmt.Sprint(id)
		}
	case pureSeeScreenName:
		if q := strFirst("question", "prompt"); q != "" {
			m["question"] = q
		}
		if m["whole_screen"] == nil && m["full_screen"] != nil {
			m["whole_screen"] = m["full_screen"]
		}
	case pureClipboardName:
		if a := strFirst("action"); a == "" {
			switch alias {
			case "readclipboard", "getclipboard", "clipboardread":
				m["action"] = "read"
			case "writeclipboard", "setclipboard", "clipboardwrite", "copytoclipboard", "copy":
				m["action"] = "write"
			default:
				if strFirst("text", "content", "value") != "" {
					m["action"] = "write"
				} else {
					m["action"] = "read"
				}
			}
		}
		if t := strFirst("text", "content", "value"); t != "" {
			m["text"] = t
		}
	case pureFindToolsName:
		if q := strFirst("query", "q", "name", "tool", "tools", "search"); q != "" {
			m["query"] = q
		} else if arr, ok := m["tools"].([]any); ok {
			var parts []string
			for _, x := range arr {
				if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
					parts = append(parts, strings.TrimSpace(s))
				}
			}
			m["query"] = strings.Join(parts, " ")
		}
	case "file_delete", "show_image", "file_inventory", "csv_report":
		if p := strFirst("path", "file", "file_path", "target"); p != "" {
			m["path"] = p
		}
	case "file_move":
		if m["moves"] == nil {
			from := strFirst("from", "source", "src", "old_path")
			to := strFirst("to", "destination", "dst", "dest", "new_path")
			if from != "" && to != "" {
				m["moves"] = []map[string]any{{"from": from, "to": to}}
			}
		}
	case "open_url":
		if t := strFirst("target", "url", "path", "file"); t != "" {
			m["target"] = t
		}
	case "docx_write", "xlsx_write", "pdf_fill":
		if p := strFirst("path", "file"); p != "" {
			m["path"] = p
		}
	case "get_weather":
		if p := strFirst("place", "city", "location", "query"); p != "" {
			m["place"] = p
		}
	case "design_tool":
		if a := strFirst("action"); a == "" {
			switch alias {
			case "exportdesign":
				m["action"] = "export"
			case "newdesign":
				m["action"] = "new"
			default:
				m["action"] = "status"
			}
		}
	case "project_tool":
		if a := strFirst("action"); a == "" {
			switch alias {
			case "listprojects":
				m["action"] = "list"
			case "switchproject":
				m["action"] = "open"
			default:
				m["action"] = "list"
			}
		}
	}
	b, _ := json.Marshal(m)
	return string(b)
}

// pureCatalogTextNames appends common model aliases for Stage 5+ tools so TextGuard / recoverTextCalls catch text calls.
func pureCatalogTextNames(sent []string) []string {
	var extra []string
	if toolNamed(sent, pureWebSearchName) {
		extra = append(extra, "search_web", "google_search", "web_fetch", "fetch_url", "read_url")
	}
	if toolNamed(sent, pureGitName) {
		extra = append(extra, "run_git", "execute_code", "run_python", "install_package")
	}
	if toolNamed(sent, pureMemSearchName) {
		extra = append(extra, "recall", "remember", "search_memory", "save_memory")
	}
	if toolNamed(sent, pureClipboardName) {
		extra = append(extra, "read_clipboard", "write_clipboard", "copy_to_clipboard")
	}
	if toolNamed(sent, pureSeeScreenName) {
		extra = append(extra, "screenshot", "take_screenshot")
	}
	if toolNamed(sent, pureFindToolsName) {
		extra = append(extra, "search_tools", "list_tools", "load_tools")
		for _, sp := range pureExtraSpecs {
			extra = append(extra, sp.tool.Function.Name)
		}
	}
	return extra
}
