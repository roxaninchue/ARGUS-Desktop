package main

// Unreleased (the owner, 11 Dec 2026): the verify gate looks at the videos, pictures and sounds a turn makes, not
// only at its code. "For the video where it had created its own, it was absolutely horrible": a white slab for a
// logo and two mangled glyphs for a title, from a render command that exited 0. Now a media file a command or a
// write produced this turn goes through internal/mediacheck (probe, sampled frames, the text the request named
// read back with OCR, loudness). Its problems keep it red like a failing test: the reply is held and the model gets
// what the check saw. It goes green when a new version passes; nothing else counts as a test for it.

import (
	"context"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/mediacheck"
	"github.com/lacksonkapapahue/argus-desktop/internal/ocr"
)

var pureMediaCheckOn = true

// mediaCheckHook stands in for mediacheck.Check in tests.
var mediaCheckHook func(ctx context.Context, path string, o mediacheck.Options) mediacheck.Report

var mediaPathRe = regexp.MustCompile(`(?i)(?:~|[A-Za-z]:)?[\w./\\~+-]*?[\w+-]\.(?:` + strings.Join(mediacheck.Exts(), "|") + `)\b`)

const mediaPerCall = 6 // media files looked at after one call, at most

// afterMedia checks the media files a call names (in its command, its arguments or its result) that changed since
// the turn began, and adds what the check found to the result.
func (g *verifyGate) afterMedia(ctx context.Context, c llm.ToolCall, res string) string {
	if g == nil || !pureMediaCheckOn || pureNotRun(res) {
		return res
	}
	if c.Function.Name == pureShellName || c.Function.Name == pureCodeName {
		if !vgExitLine.MatchString(res) {
			return res // still running as a job: its files aren't finished
		}
	}
	env := g.env()
	if env == nil {
		return res
	}
	text := c.Function.Arguments + "\n" + res
	if c.Function.Name == pureShellName {
		text = pureCommand(c.Function.Arguments) + "\n" + res
	}
	seen := map[string]bool{}
	var lines []string
	for _, m := range mediaPathRe.FindAllString(text, -1) {
		if len(seen) >= mediaPerCall {
			break
		}
		full, ok := env.LocalPath(strings.Trim(m, `"'`))
		if !ok || seen[full] {
			continue
		}
		seen[full] = true
		st, err := os.Stat(full)
		if err != nil || !st.Mode().IsRegular() || st.Size() == 0 || st.ModTime().Before(g.since.Add(-2*time.Second)) {
			continue
		}
		g.mu.Lock()
		f := g.files[full]
		same := f != nil && f.media && f.mtime.Equal(st.ModTime()) && f.msize == st.Size()
		g.mu.Unlock()
		if same {
			continue // already looked at this version
		}
		kind := mediacheck.Kind(full)
		o := mediacheck.Options{}
		if kind == "video" || kind == "image" {
			o.Expect = mediacheck.ExpectedText(g.request)
			if name, _ := ocr.Engine(); name != "" {
				o.OCR = ocr.Text
			}
		}
		var rep mediacheck.Report
		if mediaCheckHook != nil {
			rep = mediaCheckHook(ctx, full, o)
		} else {
			rep = mediacheck.Check(ctx, full, o)
		}
		g.mu.Lock()
		if f == nil || !f.media {
			if f == nil {
				g.order = append(g.order, full)
			}
			f = &vfile{full: full, shown: pureShown(env, full), lang: kind, media: true}
			g.files[full] = f
		}
		f.ver++
		f.mtime, f.msize = st.ModTime(), st.Size()
		f.syntaxBy, f.syntaxOK, f.syntaxOut, f.stubs, f.failOut, f.failCmd, f.criticIssues = "media check", rep.OK, rep.Line(), nil, "", "", nil
		if rep.OK {
			f.testedVer = f.ver
		}
		if rep.Read != "" {
			f.syntaxOut += "\nText read in it: " + rep.Read
		}
		shown := f.shown
		g.ran = append(g.ran, "media check · "+shown+": "+notesFlat(f.syntaxOut, 300))
		g.mu.Unlock()
		lines = append(lines, "Media check ("+shown+", "+kind+"): "+f.syntaxOut)
	}
	if len(lines) == 0 {
		return res
	}
	return strings.TrimRight(res, "\n") + "\n" + strings.Join(lines, "\n")
}

// Evidence is what the turn really established, for the answer review: the checks that ran with their exit codes,
// what the media checks saw, and each changed file's state.
func (g *verifyGate) Evidence() []string {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	out := append([]string(nil), g.ran...)
	for _, full := range g.order {
		f := g.files[full]
		st := "passing"
		if !f.green() {
			st = "not passing: " + f.why()
		}
		out = append(out, "file "+f.shown+" ("+f.lang+"): "+st)
	}
	return out
}
