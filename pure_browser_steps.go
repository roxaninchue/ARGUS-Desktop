package main

// browser_steps (Dec 2026, browser speed; Finn, 2026-12-15: "make browsing super quick… 10 times faster", then "I'm
// okay with your plan", which included bringing back batched steps after his 2026-12-04 no). Most of a browser task's
// time is model turns, not the browser: filling a search box and pressing Enter, or a form's three fields and its
// button, was one model call each. browser_steps runs up to browserStepsMax of the per-step tools in one call and
// returns the page once, at the end.
//
// It adds no new power and no shortcut past a check: each step runs through pureBrowserRun exactly as its own tool
// call would, so a click that buys, sends or signs in, a password field, a private address or Plan mode asks or
// refuses at that step, as it does alone. The batch stops:
//   - at the first step that wasn't done ("Not clicked: …", a no on the card, the turn stopped), with what was done;
//   - before a step that names an element number once an earlier step moved the browser to another address, since
//     the numbers belong to the page they were read from (an open, or a read, may still follow);
//   - after browserStepsMax steps (a longer list is refused before anything runs).

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

const (
	pureBStepsName  = "browser_steps"
	browserStepsMax = 8
)

// pureBStepsOn sends browser_steps beside the browser tools.
var pureBStepsOn = true

func pureBStepsTools() []llm.Tool {
	if !pureBStepsOn {
		return nil
	}
	step := map[string]any{"type": "object", "properties": map[string]any{
		"do":     map[string]any{"type": "string", "enum": []string{"click", "type", "open", "read"}, "description": "What the step does"},
		"ref":    num("Element number from the page text (click, type)"),
		"text":   str("Text to type (type)"),
		"submit": boolSchema("Press Enter after typing (type)"),
		"url":    str("Address to open (open)"),
	}, "required": []string{"do"}}
	return []llm.Tool{pureTool(pureBStepsName, fmt.Sprintf("Run up to %d browser steps in order in one call (for example type into a field, then click its button) and return the page once, after the last. "+
		"Each step is checked as its own browser_click, browser_type or browser_open would be. It stops at the first step not done, and before an element number once the page address changed; the result says which steps ran.", browserStepsMax),
		map[string]any{"steps": map[string]any{"type": "array", "items": step, "description": "The steps, in order"}}, "steps")}
}

// pureStepsRun runs a browser_steps call.
func (a *App) pureStepsRun(ctx context.Context, s *session, m map[string]any) string {
	const not = "Not run:"
	raw, _ := m["steps"].([]any)
	if len(raw) == 0 {
		return not + " the call had no steps. " + pureBStepsName + ` takes {"steps": [{"do": "type", "ref": 3, "text": "…"}, {"do": "click", "ref": 4}]}.`
	}
	if len(raw) > browserStepsMax {
		return fmt.Sprintf("%s %d steps; %s runs at most %d in one call.", not, len(raw), pureBStepsName, browserStepsMax)
	}
	type planned struct {
		tool  string
		args  map[string]any
		ref   bool
		label string
	}
	var plan []planned
	for i, r := range raw {
		st, _ := r.(map[string]any)
		if st == nil {
			return fmt.Sprintf("%s step %d isn't an object.", not, i+1)
		}
		do := strings.ToLower(strings.TrimSpace(fmt.Sprint(st["do"])))
		p := planned{args: map[string]any{}}
		switch do {
		case "click":
			p.tool, p.ref = pureBClickName, true
			p.args["ref"] = st["ref"]
		case "type":
			p.tool, p.ref = pureBTypeName, true
			p.args["ref"], p.args["text"] = st["ref"], st["text"]
			if b, _ := anyBool(st["submit"]); b {
				p.args["submit"] = true
			}
		case "open":
			p.tool = pureBOpenName
			p.args["url"] = st["url"]
		case "read":
			p.tool = pureBReadName
		default:
			return fmt.Sprintf("%s step %d: do is click, type, open or read (not %q).", not, i+1, do)
		}
		if p.ref && browserRefOf(st["ref"]) <= 0 {
			return fmt.Sprintf("%s step %d (%s) has no element number.", not, i+1, do)
		}
		if do == "type" {
			if _, ok := st["text"]; !ok {
				return fmt.Sprintf("%s step %d (type) has no text.", not, i+1)
			}
		}
		p.label = do
		plan = append(plan, p)
	}

	var done []string
	last, startURL, curURL := "", "", ""
	stop := ""
	for i, p := range plan {
		if p.ref && startURL == "" { // the page the numbers were read from: where the browser is now
			if el, err := browserInspect(ctx, browserRefOf(p.args["ref"])); err == nil && el.Page != "" {
				startURL, curURL = el.Page, el.Page
			}
		}
		if p.ref && startURL != "" && curURL != "" && curURL != startURL {
			stop = fmt.Sprintf("Stopped before step %d: the page is now %s, so the element numbers read before are gone. The page:", i+1, browserShortURL(curURL))
			break
		}
		if ctx.Err() != nil {
			stop = "Stopped: the turn was stopped."
			break
		}
		b, _ := json.Marshal(p.args)
		var call llm.ToolCall
		call.Function.Name, call.Function.Arguments = p.tool, string(b)
		out := a.pureBrowserRun(ctx, s, call)
		if strings.HasPrefix(out, "Not ") {
			stop = fmt.Sprintf("Stopped at step %d: %s", i+1, out)
			if last != "" {
				stop += "\nThe page before it:"
			}
			break
		}
		last = out
		done = append(done, fmt.Sprintf("%d. %s", i+1, stepHead(out, p.label)))
		if mm := pagePrefix.FindStringSubmatch(out); mm != nil {
			curURL = mm[1]
			// The numbers belong to the page they were read from: the first page seen, or the page an open or a read
			// just returned (its numbers are fresh).
			if startURL == "" || p.tool == pureBOpenName || p.tool == pureBReadName {
				startURL = curURL
			}
		}
	}
	var sb strings.Builder
	if len(done) > 0 {
		fmt.Fprintf(&sb, "Ran %d of %d steps:\n%s\n", len(done), len(plan), strings.Join(done, "\n"))
	}
	if stop != "" {
		sb.WriteString(stop + "\n")
	}
	if last != "" {
		sb.WriteString(pageOf(last))
	}
	return strings.TrimSpace(sb.String())
}

// stepHead is what a step's result said it did: the text before the page.
func stepHead(out, label string) string {
	if i := strings.Index(out, "Page: \""); i > 0 {
		if h := strings.TrimRight(strings.TrimSpace(out[:i]), "·. \n"); h != "" {
			return stepOK.ReplaceAllString(firstLine(h), "")
		}
	}
	if i := strings.Index(out, "\n"); i > 0 && !strings.HasPrefix(out, "Page: ") {
		return strings.TrimSpace(out[:i])
	}
	return strings.ToUpper(label[:1]) + label[1:] + " done"
}

// stepOK is the timing prefix a browser result starts with ("OK (0.4s) · ").
var stepOK = regexp.MustCompile(`^OK \([^)]*\) · `)

// pageOf is the page part of a step's result (from "Page:" on), or the whole result.
func pageOf(out string) string {
	if i := strings.Index(out, "Page: \""); i >= 0 {
		return out[i:]
	}
	return out
}
