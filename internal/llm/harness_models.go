package llm

// Finding every model an installed agent CLI offers, not just "default" (Finn, 12 Dec 2026: the picker showed
// only "default" for Perch while Perch's own picker lists four Roost tiers and some forty named models).
//
// Why it showed "default": Perch's ACP mode (perch acp, v2.4.148) answers session/new with its permission modes
// only, no "models" state and no model config option, and it has no session/set_config_option, so over ACP Argus
// can neither list nor pick a Perch model. Perch now has its own driver (KindPerch): `perch run --json --model <m>`
// runs one reply, and the models come from Perch itself (an unknown --model makes it print every model it takes).
//
// For every other CLI the order is: what its ACP session offers (models state or model config option, including a
// config_option_update sent just after session/new), else its own list command, else the model choices its
// --help prints for --model / -m, else the names Argus knows, else "default".

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// listOutput runs a listing command and returns stdout and stderr together: some CLIs print their model list as
// part of an error ("Unknown model: x. Try … a named model (a, b, c)") on stderr.
func listOutput(ctx context.Context, h *Harness, args ...string) string {
	dir, err := os.MkdirTemp("", "argus-harness-")
	if err != nil {
		return ""
	}
	defer os.RemoveAll(dir)
	lctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	c := harnessCmd(lctx, h, dir, args...)
	c.Stdin = strings.NewReader("")
	var out bytes.Buffer
	c.Stdout, c.Stderr = &out, &out
	_ = c.Run()
	return out.String()
}

// ---------------- Perch ----------------

// perchListArgs makes Perch name every model it takes: an unknown --model is refused with the full list, before
// any sign-in check and without running a turn.
var perchListArgs = []string{"run", "--model", "argus-list-models", "x"}

// perchModels is "default" (Perch's own current pick), its Roost tiers, then its named models, as Perch lists them.
func perchModels(ctx context.Context, h *Harness) ([]string, error) {
	out := listOutput(ctx, h, perchListArgs...)
	ids := proseModelList(out)
	if len(ids) == 0 {
		return nil, nil
	}
	return append([]string{"default"}, ids...), nil
}

var (
	// "a tier (standard, standard 1m, pro, pro 1m)", "a named model (a, b, c)", "models: a, b, c"
	proseListRe = regexp.MustCompile(`(?i)\b(?:tiers?|models?)\s*(?:\(([^()]*)\)|:\s*([^\n.]*(?:\.[0-9][^\n.]*)*))`)
	modelWordRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._:/@+-]{0,63}$`)
)

// proseModelList reads model names listed in a sentence, in order: every "(…)" or ": …" list after "tier" or
// "model", split on commas.
func proseModelList(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range proseListRe.FindAllStringSubmatch(s, -1) {
		list := m[1]
		if list == "" {
			list = m[2]
		}
		if !strings.Contains(list, ",") {
			continue
		}
		for _, w := range strings.Split(list, ",") {
			w = strings.Trim(strings.TrimSpace(w), "`'\"")
			w = strings.TrimPrefix(w, "or ")
			if w == "" || seen[w] || !modelWordRe.MatchString(w) || len(strings.Fields(w)) > 3 {
				continue
			}
			seen[w] = true
			out = append(out, w)
		}
	}
	return out
}

// runPerch runs one reply: `perch run --json` in ask mode with its local tools off, the prompt on stdin, in an
// empty folder. A tier with a size ("standard 1m") goes as two words, the way Perch reads it.
func runPerch(ctx context.Context, h *Harness, model, prompt, dir string) (string, error) {
	args := []string{"run", "--json", "--mode", "ask", "--no-local-tools", "--cwd", dir}
	if model != "" {
		args = append(args, "--model")
		args = append(args, strings.Fields(model)...)
	}
	args = append(args, "-")
	out, runErr := runOut(harnessCmd(ctx, h, dir, args...), prompt, h.Name)
	text, msg, ok := perchReply(out)
	switch {
	case ok && strings.TrimSpace(text) != "":
		return text, nil
	case msg != "":
		return "", harnessErr(h.Name, msg)
	case runErr != nil:
		return "", runErr
	case !ok && len(bytes.TrimSpace(out)) > 0:
		return strings.TrimSpace(string(out)), nil
	}
	return "", &HTTPError{Code: 502, Body: h.Name + " gave no reply"}
}

// perchReply reads `perch run --json`: {"ok":…, "status":…, "assistantText":…, "error":…}.
func perchReply(out []byte) (text, errMsg string, ok bool) {
	var r struct {
		OK            *bool  `json:"ok"`
		Status        string `json:"status"`
		AssistantText string `json:"assistantText"`
		Error         any    `json:"error"`
	}
	if json.Unmarshal(lastJSON(out), &r) != nil || (r.OK == nil && r.Status == "" && r.AssistantText == "") {
		return "", "", false
	}
	switch e := r.Error.(type) {
	case string:
		errMsg = e
	case map[string]any:
		if m, _ := e["message"].(string); m != "" {
			errMsg = m
		}
	}
	if errMsg == "" && r.OK != nil && !*r.OK && r.AssistantText == "" {
		errMsg = "the run " + firstNonEmpty(r.Status, "failed")
	}
	return r.AssistantText, errMsg, true
}

// ---------------- --help ----------------

var (
	modelFlagRe  = regexp.MustCompile(`(?:^|[\s,\[])(?:--model|-m)\b`)
	helpChoiceRe = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\(choices:\s*([^)]*)\)`),          // commander: (choices: "a", "b")
		regexp.MustCompile(`(?i)\[possible values:\s*([^\]]*)\]`), // clap: [possible values: a, b]
		regexp.MustCompile(`(?i)\b(?:one of|choose from|available models?):?\s*([^\n]*)`),
		regexp.MustCompile(`\{([^{}\s]+(?:,[^{}\s]+)+)\}`), // argparse: {a,b,c}
	}
	pipeListRe = regexp.MustCompile(`(?:--model|-m)[ =]<?([A-Za-z0-9._:/-]+(?:\|[A-Za-z0-9._:/-]+)+)>?`)
)

// helpModels reads the model choices a program's --help gives for --model or -m. Nothing starts but the help.
func helpModels(ctx context.Context, h *Harness) []string {
	return helpModelChoices(listOutput(ctx, h, "--help"))
}

// helpModelChoices picks the choices out of help text: the entry for --model / -m, with its wrapped lines.
func helpModelChoices(help string) []string {
	lines := strings.Split(help, "\n")
	for i, ln := range lines {
		if !modelFlagRe.MatchString(ln) {
			continue
		}
		entry := ln
		for j := i + 1; j < len(lines) && j < i+8; j++ {
			t := strings.TrimSpace(lines[j])
			if t == "" || strings.HasPrefix(t, "-") {
				break
			}
			entry += " " + t
		}
		if m := pipeListRe.FindStringSubmatch(entry); m != nil {
			return splitChoices(strings.ReplaceAll(m[1], "|", ","))
		}
		for _, re := range helpChoiceRe {
			if m := re.FindStringSubmatch(entry); m != nil {
				if ids := splitChoices(m[1]); len(ids) > 1 {
					return ids
				}
			}
		}
	}
	return nil
}

func splitChoices(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, w := range strings.Split(s, ",") {
		w = strings.Trim(strings.TrimSpace(w), "`'\".")
		if w == "" || seen[w] || strings.ContainsAny(w, " \t") || !modelWordRe.MatchString(w) {
			continue
		}
		seen[w] = true
		out = append(out, w)
	}
	return out
}

// ---------------- known programs added another way ----------------

// adoptKnown gives a harness added by hand or found by a scan the driver and list command Argus knows for its
// program, so `perch` added as an ACP command still gets Perch's own driver and models.
func adoptKnown(h *Harness) {
	if h.Kind == KindCmd && len(h.Args) > 0 {
		return // the user's own command line
	}
	bin := strings.ToLower(strings.TrimSuffix(filepath.Base(h.Path), filepath.Ext(h.Path)))
	for _, s := range knownHarnesses {
		for _, b := range s.bins {
			if b != bin {
				continue
			}
			if s.kind != KindACP && (h.Kind == KindACP || h.Kind == KindCmd || h.Kind == "") {
				h.Kind, h.Args = s.kind, s.args
			}
			if len(h.List) == 0 && (h.Kind == s.kind || s.kind != KindACP) {
				h.List = s.list
			}
			return
		}
	}
}
