package main

// 0.26.2: a job cut off by the app closing is picked up, not forgotten.
//
// Bake sale test (2026-11-30): the window closed mid-turn while Argus was building a page.
// After the restart nothing said so; the user only found out by asking. The design it had
// written wasn't in Designs either, because a turn files its designs when it ends.
//
// Every turn on this computer now leaves a small marker while it runs
// (~/.argus/desktop/running/<chat>.json: the request, the folder, the files it wrote). A
// turn that ends removes it. At startup a marker that is still there means the turn was
// cut off: its chat gets a note saying what was unfinished (the model sees it too, so
// "carry on" works), the pages it wrote are filed in Designs, and the user is told.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

type runMarker struct {
	Conv    string    `json:"conv"`
	Prompt  string    `json:"prompt"`
	Folder  string    `json:"folder,omitempty"`
	Started time.Time `json:"started"`
	Files   []string  `json:"files,omitempty"` // design files written so far (absolute)
	Step    string    `json:"step,omitempty"`  // the last tool that ran
	// Tools: every tool the turn ran, in order, once each. Finn, 2026-12-09, on a cut-off turn that had
	// pulled, built and installed but was told "Nothing was saved yet": "is there anything we need to fix
	// ourselves". The note counted design files only, so shell work never showed.
	Tools []string `json:"tools,omitempty"`
}

var runMarkMu sync.Mutex

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]`)

func runningDir() string { return filepath.Join(config.Dir(), "desktop", "running") }

func runMarkerPath(conv string) string {
	return filepath.Join(runningDir(), unsafeName.ReplaceAllString(conv, "_")+".json")
}

// markRunning records that a turn started in this chat.
func markRunning(conv, prompt, folder string) {
	if conv == "" || isPrivate(conv) {
		return
	}
	writeMarker(runMarker{Conv: conv, Prompt: prompt, Folder: folder, Started: time.Now()})
}

// markProgress records what the turn has done so far.
func markProgress(conv, step string, files []string) {
	if conv == "" || isPrivate(conv) {
		return
	}
	runMarkMu.Lock()
	defer runMarkMu.Unlock()
	b, err := os.ReadFile(runMarkerPath(conv))
	if err != nil {
		return
	}
	var m runMarker
	if json.Unmarshal(b, &m) != nil {
		return
	}
	if step != "" {
		m.Step = step
		if !containsStr(m.Tools, step) {
			m.Tools = append(m.Tools, step)
		}
	}
	for _, f := range files {
		if !containsStr(m.Files, f) {
			m.Files = append(m.Files, f)
		}
	}
	writeMarkerLocked(m)
}

// clearRunning: the turn ended (done, stopped or failed with a message the user saw).
func clearRunning(conv string) {
	if conv == "" {
		return
	}
	runMarkMu.Lock()
	_ = os.Remove(runMarkerPath(conv))
	runMarkMu.Unlock()
}

func writeMarker(m runMarker) {
	runMarkMu.Lock()
	defer runMarkMu.Unlock()
	writeMarkerLocked(m)
}

func writeMarkerLocked(m runMarker) {
	_ = os.MkdirAll(runningDir(), 0o700)
	b, _ := json.Marshal(m)
	tmp := runMarkerPath(m.Conv) + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, runMarkerPath(m.Conv))
	}
}

// takeInterrupted reads and removes every marker left by a turn that never ended.
func takeInterrupted() []runMarker {
	runMarkMu.Lock()
	defer runMarkMu.Unlock()
	ents, _ := os.ReadDir(runningDir())
	var out []runMarker
	for _, d := range ents {
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".json") {
			continue
		}
		p := filepath.Join(runningDir(), d.Name())
		b, err := os.ReadFile(p)
		_ = os.Remove(p)
		var m runMarker
		if err != nil || json.Unmarshal(b, &m) != nil || m.Conv == "" {
			continue
		}
		if time.Since(m.Started) > 7*24*time.Hour {
			continue // too old to be useful
		}
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Started.Before(out[j].Started) })
	return out
}

// interruptedNote is the line left in the chat (the user and the model both read it).
func interruptedNote(m runMarker) string {
	ask := strings.TrimSpace(m.Prompt)
	if len(ask) > 160 {
		ask = ask[:160] + "…"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s closed before I finished this: “%s”.", brand.NAME, ask)
	if len(m.Files) > 0 {
		names := make([]string, 0, len(m.Files))
		for _, f := range m.Files {
			names = append(names, shortPath(f))
		}
		if len(names) > 4 {
			names = append(names[:4], fmt.Sprintf("and %d more", len(names)-4))
		}
		fmt.Fprintf(&b, " I had written %s, but I hadn't checked it.", strings.Join(names, ", "))
	} else if len(m.Tools) > 0 {
		// Commands may have changed files, git or installed programs; the note says so instead of
		// claiming nothing happened (2026-12-09).
		tools := m.Tools
		if len(tools) > 4 {
			tools = append(append([]string{}, tools[:4]...), fmt.Sprintf("and %d more", len(tools)-4))
		}
		fmt.Fprintf(&b, " I had already used %s, so some changes may be in place.", strings.Join(tools, ", "))
	} else {
		b.WriteString(" Nothing was saved yet.")
	}
	b.WriteString(" Say “carry on” and I'll check what's there and finish it.")
	return b.String()
}

// recoverInterrupted runs at startup: notes each cut-off turn in its chat, files the pages
// it wrote under Designs, and tells the user. It returns what it found.
func (a *App) recoverInterrupted() []runMarker {
	ms := takeInterrupted()
	for _, m := range ms {
		note := interruptedNote(m)
		appendToConv(m.Conv, llm.Message{Role: "assistant", Content: note})
		if len(m.Files) > 0 && a.pv != nil {
			var keep []string
			for _, f := range m.Files {
				if st, err := os.Stat(f); err == nil && !st.IsDir() {
					keep = append(keep, f)
				}
			}
			if len(keep) > 0 {
				s := &session{id: m.Conv, folder: m.Folder}
				conv := readConvFile(m.Conv)
				s.hist = conv.Messages
				a.recordDesignTurn(s, keep, nil, m.Prompt)
			}
		}
	}
	if len(ms) > 0 {
		go func() {
			time.Sleep(3 * time.Second) // let the window draw first
			text := "I was in the middle of “" + clipWords(ms[len(ms)-1].Prompt, 60) + "” when " + brand.NAME + " closed. The chat says what's unfinished."
			if len(ms) > 1 {
				text = fmt.Sprintf("%d jobs were cut off when %s closed. Each chat says what's unfinished.", len(ms), brand.NAME)
			}
			a.emit("toast", map[string]string{"text": text, "kind": "warn"})
			a.emit("interrupted", ms)
		}()
	}
	return ms
}

func readConvFile(id string) Conv {
	var c Conv
	if b, err := os.ReadFile(filepath.Join(convDir(), id+".json")); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	return c
}

func clipWords(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len([]rune(s)) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}
