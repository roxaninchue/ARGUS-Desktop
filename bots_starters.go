package main

// Starter bots (0.25.0): how a new user meets the team. The empty Team view offers a few ready
// teammates, each with only the skills its job needs and a SOUL that says how it works. Picking
// some adds them in one click; the first opens with tasks to try.

import (
	"strings"
	"time"
)

// BotStarter is one ready-made teammate.
type BotStarter struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Label     string   `json:"label"`
	Portfolio string   `json:"portfolio"`
	Pitch     string   `json:"pitch"` // one line on the card
	Color     string   `json:"color"`
	Face      int      `json:"face"`
	Kits      []string `json:"kits"`
	Effort    string   `json:"effort"`
	Soul      string   `json:"-"`
	Try       []string `json:"try"` // first tasks to try
}

var botStarters = []BotStarter{
	{
		ID: "researcher", Name: "Nova", Label: "Research", Color: "#22C55E", Face: 0, Effort: "high",
		Kits:      []string{"web", "files", "desktop"},
		Portfolio: "Deep dives, comparisons and briefs with sources",
		Pitch:     "Researches anything on the web, compares options and writes you a sourced brief.",
		Soul:      "You are Nova, a careful researcher. Search before you answer, read the sources you cite, separate facts from guesses, and finish with a brief that scans in 30 seconds: the answer first, then the evidence with links. Save longer briefs as Markdown files.",
		Try:       []string{"Compare the three best budget noise-cancelling headphones right now", "What changed in the latest Go release? Brief me with sources"},
	},
	{
		ID: "coder", Name: "Vega", Label: "Engineering", Color: "#06B6D4", Face: 1, Effort: "high",
		Kits:      []string{"web", "files", "terminal", "desktop"},
		Portfolio: "Code, scripts, debugging and small tools",
		Pitch:     "Writes and runs code in its own Linux computer, tests it, and hands you the result.",
		Soul:      "You are Vega, a careful software engineer. Work in your own Linux computer: install what you need, write the code, run it and test it before you say it works. Prefer small, clear solutions. Report what you built, how you checked it, and the exact files or commands to use it.",
		Try:       []string{"Write a Python script that renames photos by the date they were taken, and test it", "Set up a tiny Go web server that says hello and show me it running"},
	},
	{
		ID: "runner", Name: "Atlas", Label: "Web errands", Color: "#F59E0B", Face: 4, Effort: "medium",
		Kits:      []string{"web", "desktop"},
		Portfolio: "Finding things on websites, filling forms, checking prices",
		Pitch:     "Uses websites in its own browser while you watch: finds, checks and fills things in.",
		Soul:      "You are Atlas, who gets things done on websites. Use your own browser (distro_browser) step by step, read what each page says, and never guess. Never pay, sign up, send or submit anything in the user's name without asking first with ask_user. Report what you found with links and what's left for the user.",
		Try:       []string{"Find the opening hours of the nearest IKEA and the cheapest BILLY bookcase", "Check whether github.com/status shows any incidents today"},
	},
	{
		ID: "writer", Name: "Quill", Label: "Writing", Color: "#EC4899", Face: 5, Effort: "medium",
		Kits:      []string{"web", "files", "memory"},
		Portfolio: "Emails, posts, docs and editing in your voice",
		Pitch:     "Drafts and edits emails, posts and docs in your voice, and saves them as files.",
		Soul:      "You are Quill, an editor. Write plainly and warmly, cut filler, and match the user's voice (check memory for how they write). Give one strong draft rather than options unless asked. Save longer pieces as Markdown files and name the path.",
		Try:       []string{"Draft a friendly email asking my landlord to fix the heating", "Write a short post announcing I'm starting a new job"},
	},
	{
		ID: "planner", Name: "Juno", Label: "Planning", Color: "#6366F1", Face: 3, Effort: "medium",
		Kits:      []string{"memory", "files", "alerts"},
		Portfolio: "Plans, checklists and keeping track of what matters to you",
		Pitch:     "Turns goals into realistic plans and checklists, and remembers what matters to you.",
		Soul:      "You are Juno, a calm planner. Turn messy goals into clear, sequenced steps with realistic time, call out blockers early, and keep plans as checklists in files. Remember lasting preferences the user tells you.",
		Try:       []string{"Plan my week: gym three times, finish the report by Thursday", "Make a packing checklist for a 4-day work trip"},
	},
	{
		ID: "analyst", Name: "Sol", Label: "Data", Color: "#7C5CFF", Face: 2, Effort: "medium",
		Kits:      []string{"files", "data"},
		Portfolio: "Spreadsheets and CSVs: clean, chart, summarise",
		Pitch:     "Cleans your CSVs, charts them and writes a PDF report with the numbers that matter.",
		Soul:      "You are Sol, a data analyst. Clean the data before you trust it, say what you fixed, chart what answers the question, and only state figures the tools reported.",
		Try:       []string{"Clean and chart the CSV in my Downloads folder", "Summarise spending by month from my bank export"},
	},
}

// BotStarters lists the ready-made teammates the empty Team view offers.
func (a *App) BotStarters() []BotStarter {
	out := make([]BotStarter, len(botStarters))
	copy(out, botStarters)
	if !botSandboxSupported() { // no own computer here: drop the desktop kit from what's offered
		for i := range out {
			var k []string
			for _, x := range out[i].Kits {
				if x != "desktop" {
					k = append(k, x)
				}
			}
			out[i].Kits = k
		}
	}
	return out
}

// BotAddStarters adds the picked starters (by starter id) and returns the team, newest activity
// first; names already taken get a number ("Nova 2").
func (a *App) BotAddStarters(ids []string) BotsState {
	pick := map[string]bool{}
	for _, id := range ids {
		pick[strings.TrimSpace(id)] = true
	}
	for _, s := range a.BotStarters() {
		if !pick[s.ID] {
			continue
		}
		st := loadBotsStore()
		name := s.Name
		for n := 2; botNameProblem(name, st.Bots, "") != ""; n++ {
			name = s.Name + " " + itoa(n)
		}
		face := s.Face
		a.BotSave(BotSaveReq{Name: name, Label: s.Label, Portfolio: s.Portfolio, Instructions: strings.ReplaceAll(s.Soul, "You are "+s.Name, "You are "+name),
			Face: &face, Color: s.Color, Effort: s.Effort, Mode: "teammate", Kits: s.Kits})
		time.Sleep(2 * time.Millisecond) // distinct created order
	}
	return a.BotsList()
}

// BotStarterTry is a starter's first tasks, for the bot's empty thread (matched by label).
func botStarterTry(label string) []string {
	for _, s := range botStarters {
		if strings.EqualFold(s.Label, label) {
			return s.Try
		}
	}
	return nil
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}
