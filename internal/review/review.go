// Package review is the reviewer for the answer itself, not only the files a turn wrote (the owner, 11 Dec 2026:
// "rather than just checking whether tests pass, and not just syntax checks, because that can be easily correct and
// then still produce garbage … it needs to yield results across mathematical, physics proofs, explanations of dense
// technical theories and papers").
//
// A separate model call with no tools reads the request, the task note (its Done when is the rubric), the evidence
// the turn produced (commands and their exit codes, what the output files really contain) and the reply, and judges
// the reply through the lens that fits the kind of work. It names concrete defects, each with where it is, what is
// wrong, how to fix it and, when the claim can be settled by computing or looking, the check that settles it. A
// review never rewrites the answer; the assistant does, with the defects in hand.
package review

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// Issue is one defect.
type Issue struct {
	Where   string `json:"where"`             // the step, claim, section or file
	Problem string `json:"problem"`           // what is wrong, concretely
	Fix     string `json:"fix,omitempty"`     // what to do instead
	Check   string `json:"check,omitempty"`   // the computation or observation that settles it
	Serious bool   `json:"serious,omitempty"` // wrong or missing, not a matter of polish
}

// Verdict is a review's outcome.
type Verdict struct {
	Pass     bool        `json:"-"`
	Raw      string      `json:"verdict"`
	Issues   []Issue     `json:"issues"`
	Criteria []Criterion `json:"criteria,omitempty"`
}

// Criterion is one Done when item and whether the reply and the evidence show it (12 Dec 2026: the rubric is
// settled item by item, so a reply can't pass with a Done when item left unshown, whatever the verdict says).
type Criterion struct {
	Item     string `json:"item"`
	Met      bool   `json:"met"`
	Evidence string `json:"evidence,omitempty"` // where the reply or the evidence shows it, or what's missing
	// Asked is false when the user's request doesn't call for the item: the task note misread it. Such an item never
	// counts against the reply (Dec 2026: a note built from an older request sent a right answer back seven times).
	Asked *bool `json:"asked,omitempty"`
}

// counts is whether an unmet item holds the reply back.
func (c Criterion) counts() bool {
	return !c.Met && strings.TrimSpace(c.Item) != "" && (c.Asked == nil || *c.Asked)
}

// Input is what a review reads.
type Input struct {
	Request  string
	Kind     string // notepad.Kind
	TaskNote string // the task note, whose Done when is the rubric
	Evidence []string
	Reply    string
}

// Lens is what a reviewer looks hardest at, by kind of work.
func Lens(kind string) string {
	switch kind {
	case "math":
		return `Mathematics. Check every step follows from the ones before it and from stated facts; name the first step that doesn't. Watch quantifiers and their order, hidden assumptions (nonzero, positive, finite, distinct, continuous, convergent), division by zero, boundary and degenerate cases, a special case or the converse proved in place of the claim, circular reasoning, and "clearly"/"obviously" covering a real gap. Every number, identity, integral, limit or eigenvalue that can be computed must be: say which and give the exact computation (sympy, a numeric check at sample points) in check.`
	case "science":
		return `Science. Check units and dimensions in every equation, the signs, limiting cases (zero, infinity, small-angle, nonrelativistic, classical), conservation laws, symmetry, and orders of magnitude against known values. Physical constants and data must be right and stated with units. Approximations must be named with when they hold. Any value the answer states that can be computed must be computed: give the computation in check.`
	case "research":
		return `A paper, theory or body of research. Every claim must be supported by the source or by well-established knowledge; flag anything invented: results, numbers, quotes, citations, authors, dates, benchmark scores. Definitions must be precise, the central argument reconstructed correctly, assumptions and limitations stated, and the difference between what the authors show and what they speculate kept. Flag oversimplifications that change the meaning, and missing pieces the request asked about.`
	case "code", "3d", "data":
		return `Software and data. Check the reply's claims against the evidence: tests that really ran, their exit codes and output. Flag results stated without a run, behaviour the code can't have, wrong math (3D transforms, physics steps, statistics), unhandled inputs the request implies, and anything the request asked for that is missing.`
	case "video", "image", "audio":
		return `Media. Judge the output by the evidence about the file itself (its probe, its frames, the text read back from them, its loudness), not by the reply's description. Flag every Done when the evidence doesn't show, and a reply that describes content the file doesn't have.`
	case "web":
		return `A web page or site. Check that every element the request names is really there and works as described, that the content fits the request (not an earlier topic), and that claims about it match what was built.`
	case "doc":
		return `A document. Check that it says what was asked, accurately, complete in the sections the request named, with no invented facts or references.`
	}
	return `Check that the reply answers what was asked, accurately and completely, with no invented facts.`
}

// System is the reviewer's brief.
func System(kind string) string {
	return `You are a strict reviewer. You judge an assistant's finished reply before the user sees it. You never rewrite it; you list what is wrong so the assistant can fix it.
` + Lens(kind) + `
The request is the user's own words and outranks the task note. The task note is the assistant's own reading of it and can be wrong (built from an older request, or reading more into it than is there). Judge against the task note's Done when (the rubric) only where the request supports it. When the reply answers what the request actually asks, correctly, it passes, even where it departs from the note. Use the evidence: commands and checks that really ran, and what the output files really contain. A claim the evidence contradicts is wrong. A claim that could have been computed or looked at but wasn't is unverified: say so and give the check.
Be silent about style, tone and length unless the request set them. Report only real defects, most serious first, at most 8. Don't invent problems; a correct reply passes.
Settle every Done when item one by one in criteria: met only when the reply states it and the evidence (or the reply's own shown work) supports it; otherwise not met, with what is missing. Set asked to false on an item the request doesn't call for; it then never counts against the reply.
Reply with JSON only:
{"verdict":"pass"|"fix","criteria":[{"item":"...","met":true,"asked":true,"evidence":"..."}],"issues":[{"where":"...","problem":"...","fix":"...","check":"...","serious":true}]}`
}

// User is the reviewer's input.
func User(in Input) string {
	var w strings.Builder
	w.WriteString("The request:\n" + clip(in.Request, 6000) + "\n")
	if strings.TrimSpace(in.TaskNote) != "" {
		w.WriteString("\nThe task note (Done when is the rubric):\n" + clip(in.TaskNote, 2500) + "\n")
	}
	if len(in.Evidence) > 0 {
		w.WriteString("\nEvidence from this turn:\n")
		for _, e := range in.Evidence[max(0, len(in.Evidence)-20):] {
			w.WriteString("- " + clip(strings.ReplaceAll(e, "\n", " "), 600) + "\n")
		}
	} else {
		w.WriteString("\nEvidence from this turn: none. Nothing was run or checked.\n")
	}
	w.WriteString("\nThe reply to review:\n" + clip(in.Reply, 24000) + "\n")
	return w.String()
}

var (
	fence = regexp.MustCompile("(?s)```(?:json)?\\s*(.*?)\\s*```")
	obj   = regexp.MustCompile(`(?s)\{.*\}`)
)

// Parse reads a review's JSON. ok is false when there is no verdict in it.
func Parse(out string) (v Verdict, ok bool) {
	s := strings.TrimSpace(out)
	if m := fence.FindStringSubmatch(s); m != nil {
		s = m[1]
	}
	if m := obj.FindString(s); m != "" {
		s = m
	}
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		return Verdict{}, false
	}
	v.Raw = strings.ToLower(strings.TrimSpace(v.Raw))
	if v.Raw != "pass" && v.Raw != "fix" {
		return Verdict{}, false
	}
	var keep []Issue
	for _, is := range v.Issues {
		is.Problem = strings.TrimSpace(is.Problem)
		if is.Problem != "" {
			keep = append(keep, is)
		}
	}
	for _, c := range v.Criteria {
		item := strings.TrimSpace(c.Item)
		if !c.counts() {
			continue
		}
		dup := false
		for _, is := range keep {
			if strings.Contains(strings.ToLower(is.Problem), strings.ToLower(clip(item, 40))) {
				dup = true
				break
			}
		}
		if !dup {
			p := "Done when not shown: " + item
			if e := strings.TrimSpace(c.Evidence); e != "" {
				p += " (" + e + ")"
			}
			keep = append(keep, Issue{Where: "Done when", Problem: p, Fix: "establish it with a step or a check, or say plainly why it can't be", Serious: true})
		}
	}
	if len(keep) > 8 {
		keep = keep[:8]
	}
	v.Issues = keep
	// A verdict of pass with a Done when item not met is a fix: the rubric decides, not the reviewer's mood.
	v.Pass = len(keep) == 0 || (v.Raw == "pass" && !anyUnmet(v.Criteria))
	if v.Pass {
		v.Issues = nil
	}
	return v, true
}

func anyUnmet(cs []Criterion) bool {
	for _, c := range cs {
		if c.counts() {
			return true
		}
	}
	return false
}

// Line is what the assistant is told when a review sends its reply back: each defect, and what is needed before the
// reply can stand. marker opens it so the app can drop it from the history when the turn ends.
func Line(marker string, v Verdict, canRun bool) string {
	var w strings.Builder
	w.WriteString(marker + " A review of your reply against the request and the task note found ")
	w.WriteString(fmt.Sprintf("%d problem%s, so the reply wasn't shown:\n", len(v.Issues), plural(len(v.Issues))))
	checks := 0
	for i, is := range v.Issues {
		w.WriteString(fmt.Sprintf("%d. ", i+1))
		if is.Where != "" {
			w.WriteString(is.Where + ": ")
		}
		w.WriteString(is.Problem)
		if is.Fix != "" {
			w.WriteString(" Fix: " + is.Fix)
		}
		if is.Check != "" {
			checks++
			w.WriteString(" Check: " + is.Check)
		}
		w.WriteString("\n")
	}
	if checks > 0 && canRun {
		w.WriteString("Run the checks that settle these (compute with code; don't recall or estimate), fix what they show, then give the whole corrected answer. If a point is actually right, show the computation that proves it.")
	} else {
		w.WriteString("Fix each, then give the whole corrected answer. If a point is actually right, say why in one line.")
	}
	return w.String()
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && s[cut]&0xC0 == 0x80 {
		cut--
	}
	return s[:cut] + "\n… (cut)"
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
