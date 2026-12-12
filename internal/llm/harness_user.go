package llm

// Programs the user adds by hand (Settings › Providers & keys › Add a program). They are kept in
// harnesses.json, the same file a person can edit, so both ways stay in step.

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
)

// ProgramCheck is what a check of a hand-added program found.
type ProgramCheck struct {
	Harness Harness  // ready to save: path resolved, kind and arguments settled
	Models  []string // the models it offers ("default" when it names none)
	Note    string   // how Argus will talk to it, in plain words
}

var progSlug = regexp.MustCompile(`[^a-z0-9]+`)

// UserHarnessID is the provider id a hand-added program gets.
func UserHarnessID(name string) string {
	s := strings.Trim(progSlug.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if s == "" {
		s = "program"
	}
	if len(s) > 24 {
		s = strings.Trim(s[:24], "-")
	}
	return config.HarnessPrefix + "my-" + s
}

// expandHome turns "~/x" into a full path.
func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[1:])
		}
	}
	return p
}

// CheckProgram finds the program and works out how to talk to it, without saving anything.
// kind is "auto" (ACP when it answers the ACP handshake, else a plain command), "acp" or "cmd".
// For a plain command, args may hold {model}; the prompt goes in on stdin and the reply comes out on stdout.
func CheckProgram(ctx context.Context, name, program, kind string, args, models []string) (ProgramCheck, error) {
	program = strings.TrimSpace(program)
	if program == "" {
		return ProgramCheck{}, errors.New("Name the program, like mybot or /opt/ai/bin/mybot.")
	}
	found, why := locateProgram(program)
	if found.Path == "" {
		return ProgramCheck{}, errors.New(why)
	}
	path := found.Path
	name = strings.TrimSpace(name)
	if name == "" {
		name = prettyName(filepath.Base(path), filepath.Base(path))
	}
	h := Harness{ID: UserHarnessID(name), Name: name, Path: path, Args: args}
	out := ProgramCheck{}
	// A desktop app is read before anything starts it: probing it with ACP arguments could open its window. An
	// explicit "acp" or "cmd" choice is the user's say-so and skips this.
	if kind != KindCmd && kind != KindACP && len(args) == 0 {
		if app := readDesktopApp(ctx, path); app.GUI {
			side, note, err := sideDoor(ctx, app, name)
			if err != nil {
				return ProgramCheck{}, err
			}
			h.Path, h.Args, h.Kind = side.Path, side.Args, side.Kind
			found.Note = joinNotes(found.Note, note)
			kind = KindACP
		}
	}
	switch {
	case h.Kind == KindACP:
		// settled above
	case kind == KindCmd:
		h.Kind = KindCmd
	default:
		var ok bool
		if len(args) > 0 {
			pctx, cancel := context.WithTimeout(ctx, 8*time.Second)
			ok = acpHandshake(pctx, &h)
			cancel()
		} else {
			h.Args, ok = probeACP(ctx, scanCandidate{Name: name, Bin: filepath.Base(path), Path: path})
		}
		switch {
		case ok:
			h.Kind = KindACP
		case kind == KindACP:
			return ProgramCheck{}, errors.New(name + " didn't answer in ACP mode. Check its ACP arguments (often acp or --acp), or add it as a plain command.")
		default:
			h.Kind, h.Args = KindCmd, args
		}
	}
	for _, m := range models {
		if m = strings.TrimSpace(m); m != "" {
			h.Models = append(h.Models, m)
		}
	}
	// A program Argus knows (Perch) runs its own way, and every program but a bare command is asked for its
	// models the same way the model picker asks: ACP, then its list command, then its --help choices.
	adoptKnown(&h)
	if h.Kind != KindCmd {
		harnessMu.Lock()
		delete(modelMemo, h.ID) // a check always asks afresh
		harnessMu.Unlock()
		ids, err := listHarnessModels(ctx, &h)
		if err != nil && len(ids) == 0 {
			return ProgramCheck{}, err
		}
		out.Models = uniq(append(ids, h.Models...))
		if h.Kind == KindPerch {
			out.Note = "Argus runs it with perch run --model, so every model your Perch plan offers can be picked."
		} else {
			out.Note = "It speaks ACP" + argWords(h.Args) + ". Argus refuses its own tools and file access, and runs the work itself."
		}
	} else {
		out.Models = h.Models
		out.Note = "Argus will send each turn on stdin" + argWords(h.Args) + " and read the reply from stdout. Put {model} in the arguments to pass the model."
	}
	if len(out.Models) == 0 {
		out.Models = []string{"default"}
	}
	if found.Note != "" {
		out.Note = found.Note + ". " + out.Note
	}
	out.Harness = h
	return out, nil
}

func argWords(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return " (started with " + strings.Join(args, " ") + ")"
}

func readUserFile() []Harness {
	var hs []Harness
	if b, err := os.ReadFile(HarnessFile()); err == nil {
		_ = json.Unmarshal(b, &hs)
	}
	return hs
}

func writeUserFile(hs []Harness) error {
	b, err := json.MarshalIndent(hs, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(HarnessFile()), 0o755); err != nil {
		return err
	}
	return os.WriteFile(HarnessFile(), b, 0o644)
}

// HiddenHarnessFile lists the found programs the user removed (0.33.2): discovery skips them, so a CLI
// Argus finds by itself (Claude Code, Codex, …) stays gone after Remove instead of coming back at once.
//
//	["claude", "codex"]
func HiddenHarnessFile() string {
	return filepath.Join(config.Dir(), "desktop", "harnesses-hidden.json")
}

func readHidden() map[string]bool {
	var ids []string
	if b, err := os.ReadFile(HiddenHarnessFile()); err == nil {
		_ = json.Unmarshal(b, &ids)
	}
	out := map[string]bool{}
	for _, id := range ids {
		out[strings.TrimPrefix(id, config.HarnessPrefix)] = true
	}
	return out
}

func writeHidden(m map[string]bool) error {
	ids := []string{}
	for id := range m {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	b, _ := json.MarshalIndent(ids, "", "  ")
	if err := os.MkdirAll(filepath.Dir(HiddenHarnessFile()), 0o755); err != nil {
		return err
	}
	return os.WriteFile(HiddenHarnessFile(), b, 0o644)
}

// IsHiddenHarness is true for a found program the user removed.
func IsHiddenHarness(id string) bool {
	return readHidden()[strings.TrimPrefix(id, config.HarnessPrefix)]
}

// HideHarness removes a found program from the provider list and keeps discovery from adding it back.
func HideHarness(id string) error {
	short := strings.TrimPrefix(id, config.HarnessPrefix)
	m := readHidden()
	m[short] = true
	err := writeHidden(m)
	full := config.HarnessPrefix + short
	harnessMu.Lock()
	delete(harnesses, full)
	delete(modelMemo, full)
	harnessMu.Unlock()
	config.Unregister(full)
	return err
}

// UnhideHarness lets discovery find the program again (Add a program with the same program brings it back).
func UnhideHarness(id string) {
	short := strings.TrimPrefix(id, config.HarnessPrefix)
	m := readHidden()
	if m[short] {
		delete(m, short)
		_ = writeHidden(m)
	}
}

// SaveUserHarness adds (or replaces) a program in harnesses.json and registers it now.
func SaveUserHarness(h Harness) error {
	short := strings.TrimPrefix(h.ID, config.HarnessPrefix)
	UnhideHarness(short)
	var keep []Harness
	for _, u := range readUserFile() {
		if strings.TrimPrefix(u.ID, config.HarnessPrefix) != short {
			keep = append(keep, u)
		}
	}
	saved := h
	saved.ID = short
	keep = append(keep, saved)
	if err := writeUserFile(keep); err != nil {
		return err
	}
	AddHarness(h)
	harnessMu.Lock()
	delete(modelMemo, config.HarnessPrefix+short)
	harnessMu.Unlock()
	return nil
}

// IsUserHarness is true for a program the user added by hand.
func IsUserHarness(id string) bool {
	short := strings.TrimPrefix(id, config.HarnessPrefix)
	for _, u := range readUserFile() {
		if strings.TrimPrefix(u.ID, config.HarnessPrefix) == short {
			return true
		}
	}
	return false
}

// RemoveUserHarness takes a hand-added program out of harnesses.json and the provider list.
func RemoveUserHarness(id string) bool {
	short := strings.TrimPrefix(id, config.HarnessPrefix)
	var keep []Harness
	found := false
	for _, u := range readUserFile() {
		if strings.TrimPrefix(u.ID, config.HarnessPrefix) == short {
			found = true
			continue
		}
		keep = append(keep, u)
	}
	if !found {
		return false
	}
	_ = writeUserFile(keep)
	full := config.HarnessPrefix + short
	harnessMu.Lock()
	delete(harnesses, full)
	delete(modelMemo, full)
	harnessMu.Unlock()
	config.Unregister(full)
	return true
}
