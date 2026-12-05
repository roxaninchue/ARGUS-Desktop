package main

// argus_status (plan step 3, the owner 2026-12-04). Asked where the NVIDIA key lived, Argus searched every file in ~ for
// 2m56s; the key was in the system keychain, which no file search sees. This tool answers questions about Argus
// from Argus in one call: the version, the chat's model, the chain, each provider's key and every place it is
// stored, and the last key sync. It reads only; key values are never in the result.

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

var pureStatusOn = true

const pureStatusName = "argus_status"

func pureStatusTools() []llm.Tool {
	return []llm.Tool{pureTool(pureStatusName, brand.NAME+"'s own state: version, this chat's model, the model chain, each provider's API key and every place it is stored (system keychain, ~/.argus/keys.json, an environment variable), when each key last changed, the providers removed in Settings, and the last key sync. A key in any of these places keeps that provider's models in the model picker, so this is where a provider that stays listed after Remove shows why. Key values are not shown.",
		map[string]any{})}
}

// pureStatusClock is the time argus_status measures "ago" from; tests fix it.
var pureStatusClock = time.Now

func (a *App) pureStatusRun(ctx context.Context, s *session) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s Desktop %s (%s/%s)\n", brand.NAME, version, runtime.GOOS, runtime.GOARCH)
	if a.cfg != nil {
		if s != nil {
			fmt.Fprintf(&b, "This chat's model: %s\n", a.chatModelView(s, s.id).Label)
		}
		var ch []string
		for _, e := range a.cfg.RouteChain() {
			ch = append(ch, config.Name(e.Provider)+" · "+e.Model)
		}
		if len(ch) == 0 {
			b.WriteString("Chain: empty\n")
		} else {
			b.WriteString("Chain: " + strings.Join(ch, " → ") + "\n")
		}
	}
	b.WriteString(pureKeyFacts())
	if t := config.Keys().LastSync(); !t.IsZero() {
		fmt.Fprintf(&b, "Last key sync: %s (%s ago)\n", t.Format("2006-01-02 15:04 MST"), ago(pureStatusClock().Sub(t)))
	} else {
		b.WriteString("Last key sync: never on this computer\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// pureKeyFacts: one line per provider with a key, then one line naming the providers without one.
func pureKeyFacts() string {
	ks := config.Keys()
	var b strings.Builder
	var none []string
	b.WriteString("Keys:\n")
	n := 0
	for _, p := range config.All() {
		if p.ID == config.KeylessID {
			continue
		}
		var where []string
		if p.Env != "" && strings.TrimSpace(os.Getenv(p.Env)) != "" {
			where = append(where, "environment variable "+p.Env+" (Settings can't remove this one; it is set outside "+brand.NAME+")")
		}
		for _, src := range ks.Sources(p.ID) {
			switch src {
			case "keychain":
				where = append(where, "system keychain")
			case "keys.json":
				where = append(where, "~/.argus/keys.json")
			case "config.json":
				where = append(where, "~/.argus/config.json (old format)")
			}
		}
		if config.KeyHook != nil && config.KeyHook(p.ID) != "" {
			where = append(where, brand.NAME+"'s own local key")
		}
		if len(where) == 0 {
			if ms := ks.Changed(p.ID); ms > 0 {
				t := time.UnixMilli(ms)
				none = append(none, fmt.Sprintf("%s (removed %s)", p.Name, t.Format("2006-01-02 15:04 MST")))
			} else {
				none = append(none, p.Name)
			}
			continue
		}
		n++
		line := "- " + p.Name + ": " + strings.Join(where, "; ")
		if extras := len(ks.Extras(p.ID)); extras > 0 {
			line += fmt.Sprintf("; %d extra key(s)", extras)
		}
		if ms := ks.Changed(p.ID); ms > 0 {
			t := time.UnixMilli(ms)
			line += "; last changed " + t.Format("2006-01-02 15:04 MST")
		}
		b.WriteString(line + "\n")
	}
	if n == 0 {
		b.WriteString("- none\n")
	}
	sort.Strings(none)
	if len(none) > 0 {
		b.WriteString("No key: " + strings.Join(none, ", ") + "\n")
	}
	return b.String()
}

func ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "under a minute"
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h", int(d.Hours()))
	}
	return fmt.Sprintf("%d days", int(d.Hours()/24))
}
