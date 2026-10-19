// Package voicecall is the pure logic behind "Call Blaze" (v0.19): a hands-free, two-way spoken
// conversation with Blaze in the desktop app. It is ported from Blaze Mobile (ui/CallScreen.kt,
// voice/Voice.kt, voice/ReadAloud.kt, voice/myvoice/SpeechChunker.kt) and has no UI or audio code:
//
//	chunk.go   the reply → speakable pieces (first piece short, then about a sentence), streamed
//	vad.go     voice activity detection: when the caller starts, stops (end of turn) and cuts in
//	route.go   which speech-to-text and text-to-speech the call uses on this PC
//	words.go   "bye", "stop" and the other words that steer the call
//	ostts.go   the system voice command for each OS (say, espeak-ng, spd-say, Windows SAPI)
//	prompt.go  the spoken-style hint added to the system prompt while a call is on
package voicecall

import (
	"regexp"
	"strings"
	"unicode"
)

var abbreviations = map[string]bool{
	"mr": true, "mrs": true, "ms": true, "dr": true, "st": true, "sr": true, "jr": true, "vs": true, "etc": true,
	"e.g": true, "i.e": true, "eg": true, "ie": true, "prof": true, "inc": true, "ltd": true, "no": true,
	"approx": true, "min": true, "max": true, "fig": true,
}

// Chunk sizes, as on mobile (SpeechChunker defaults).
const (
	FirstMax = 90  // the first piece is cut at a comma or word when longer: first audio starts fast
	Max      = 180 // later pieces longer than this are cut at a comma/semicolon, then a word
	MinLen   = 18  // pieces shorter than this are joined to the next one
)

var spaces = regexp.MustCompile(`[ \t\x{00A0}]+`)

// Chunks splits text into speakable pieces (SpeechChunker.chunks).
func Chunks(text string, firstMax, max, minLen int) []string {
	clean := strings.TrimSpace(spaces.ReplaceAllString(text, " "))
	if clean == "" {
		return nil
	}
	var sentences []string
	for _, s := range Sentences(clean) {
		sentences = append(sentences, splitLong(s, max)...)
	}
	var merged []string
	carry := ""
	for _, s := range sentences {
		joined := s
		if carry != "" {
			joined = carry + " " + s
		}
		if len([]rune(joined)) < minLen {
			carry = joined
			continue
		}
		merged = append(merged, joined)
		carry = ""
	}
	if carry != "" {
		if len(merged) == 0 {
			merged = append(merged, carry)
		} else {
			merged[len(merged)-1] += " " + carry
		}
	}
	if len(merged) > 0 && len([]rune(merged[0])) > firstMax {
		a, b := cutOnce(merged[0], firstMax)
		merged = append([]string{a, b}, merged[1:]...)
	}
	out := merged[:0]
	for _, m := range merged {
		m = strings.TrimSpace(m)
		if m != "" && hasWord(m) {
			out = append(out, m)
		}
	}
	return out
}

func hasWord(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

// Sentences splits on . ! ? … and line breaks, keeping "Dr. Smith", "e.g. this" and "3.5" together.
func Sentences(text string) []string {
	rs := []rune(text)
	var out []string
	var sb []rune
	push := func() {
		if s := strings.TrimSpace(string(sb)); s != "" {
			out = append(out, s)
		}
		sb = sb[:0]
	}
	for i := 0; i < len(rs); i++ {
		ch := rs[i]
		if ch == '\n' || ch == '\r' {
			push()
			continue
		}
		sb = append(sb, ch)
		if ch == '.' || ch == '!' || ch == '?' || ch == '…' {
			for i+1 < len(rs) && strings.ContainsRune(".!?…\"'”’)]", rs[i+1]) {
				i++
				sb = append(sb, rs[i])
			}
			atEnd := i+1 >= len(rs)
			spaceNext := !atEnd && rs[i+1] == ' '
			if atEnd || (spaceNext && !isAbbreviation(string(sb), ch)) {
				push()
			}
		}
	}
	push()
	return out
}

func isAbbreviation(s string, mark rune) bool {
	if mark != '.' {
		return false
	}
	s = strings.TrimRight(s, ".\"')")
	w := strings.ToLower(s[strings.LastIndex(s, " ")+1:])
	if abbreviations[w] {
		return true
	}
	r := []rune(w)
	return len(r) == 1 && unicode.IsLetter(r[0])
}

func splitLong(s string, max int) []string {
	if len([]rune(s)) <= max {
		return []string{s}
	}
	var out []string
	rest := s
	for len([]rune(rest)) > max {
		a, b := cutOnce(rest, max)
		out = append(out, a)
		rest = b
	}
	if strings.TrimSpace(rest) != "" {
		out = append(out, rest)
	}
	return out
}

// cutOnce cuts s once at or before limit: a comma/semicolon/colon/dash first, else a space.
func cutOnce(s string, limit int) (string, string) {
	rs := []rune(s)
	window := rs
	if len(window) > limit+1 {
		window = window[:limit+1]
	}
	minCut := limit / 4
	if minCut < 8 {
		minCut = 8
	}
	cut := -1
	for j := len(window) - 1; j >= minCut; j-- {
		c := window[j]
		if (c == ',' || c == ';' || c == ':' || c == '—' || c == '–') && j+1 < len(rs) && rs[j+1] == ' ' {
			cut = j + 1
			break
		}
	}
	if cut < 0 {
		for j := len(window) - 1; j >= minCut; j-- {
			if window[j] == ' ' {
				cut = j
				break
			}
		}
	}
	if cut < 0 {
		cut = min(limit, len(rs))
	}
	return strings.TrimSpace(string(rs[:cut])), strings.TrimSpace(string(rs[cut:]))
}

// ---------------- what gets said ----------------

var (
	mdLink    = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	bareURL   = regexp.MustCompile(`https?://\S+`)
	refMark   = regexp.MustCompile(`(?i)\[(\d+|citation needed|edit)\]`)
	inlineMD  = regexp.MustCompile("[*_`#>|•]+")
	listMark  = regexp.MustCompile(`(?m)^\s*([-+]|\d+[.)])\s+`)
	tagLike   = regexp.MustCompile(`</?[a-zA-Z][^>]*>`)
	reMarker  = regexp.MustCompile(`\[re:[^\]]*\]`)
	manySpace = regexp.MustCompile(`[ \t]+`)
)

// Clean turns a piece of Markdown reply into plain words for a voice (ReadAloud.clean + Voice.speak):
// links keep their text, bare URLs, reference marks, tags and Markdown marks go.
func Clean(s string) string {
	s = reMarker.ReplaceAllString(s, "")
	s = mdLink.ReplaceAllString(s, "$1")
	s = bareURL.ReplaceAllString(s, "")
	s = refMark.ReplaceAllString(s, "")
	s = tagLike.ReplaceAllString(s, "")
	s = listMark.ReplaceAllString(s, "")
	s = inlineMD.ReplaceAllString(s, " ")
	s = manySpace.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

// CodeNote is said once in place of a code block: code is read on screen, not aloud.
const CodeNote = "I've put the code in the chat."

// Streamer speaks a reply while it streams in (Agent.speakAsItStreams on mobile): Feed gets each
// delta and returns the whole sentences that are ready; the unfinished tail waits. Code blocks are
// never spoken (CodeNote once instead). Flush returns what is left when the turn ends.
type Streamer struct {
	buf      strings.Builder // text not yet spoken (outside code)
	inFence  bool
	line     strings.Builder // the current raw line (fence detection)
	saidCode bool
	first    bool // the first piece has gone out
	parts    int
}

// Reset starts a new reply.
func (s *Streamer) Reset() { *s = Streamer{} }

// Parts is how many pieces this reply has produced.
func (s *Streamer) Parts() int { return s.parts }

// Feed adds streamed text and returns pieces ready to say.
func (s *Streamer) Feed(delta string) []string {
	var out []string
	for _, r := range delta {
		if r == '\n' {
			l := s.line.String()
			s.line.Reset()
			if strings.HasPrefix(strings.TrimSpace(l), "```") {
				if !s.inFence {
					// the fence line was already copied into buf rune by rune: take it back out
					b := strings.TrimSuffix(s.buf.String(), l)
					s.buf.Reset()
					s.buf.WriteString(b)
					out = append(out, s.ready(true)...)
					if !s.saidCode {
						s.saidCode = true
						out = append(out, s.emit(CodeNote)...)
					}
				}
				s.inFence = !s.inFence
				continue
			}
			if !s.inFence {
				s.buf.WriteRune('\n')
			}
			continue
		}
		s.line.WriteRune(r)
		if !s.inFence {
			s.buf.WriteRune(r)
		}
	}
	if s.inFence {
		return out
	}
	return append(out, s.ready(false)...)
}

// Flush returns everything still unsaid (the turn is over).
func (s *Streamer) Flush() []string {
	if s.inFence {
		s.buf.Reset()
	} else if l := s.line.String(); strings.HasPrefix(strings.TrimSpace(l), "```") {
		b := strings.TrimSuffix(s.buf.String(), l)
		s.buf.Reset()
		s.buf.WriteString(b)
	}
	s.line.Reset()
	return s.ready(true)
}

// ready cuts whole sentences off buf (all of it when final). The last sentence of a streaming reply
// waits, since more of it may still be coming.
func (s *Streamer) ready(final bool) []string {
	text := s.buf.String()
	end := len(text)
	if !final {
		end = lastSentenceEnd(text)
		if end <= 0 {
			return nil
		}
	}
	head := text[:end]
	s.buf.Reset()
	s.buf.WriteString(text[end:])
	return s.emit(head)
}

func (s *Streamer) emit(text string) []string {
	clean := Clean(text)
	if clean == "" {
		return nil
	}
	fm := FirstMax
	if s.first {
		fm = Max
	}
	ps := Chunks(clean, fm, Max, MinLen)
	if len(ps) > 0 {
		s.first = true
		s.parts += len(ps)
	}
	return ps
}

// lastSentenceEnd is the byte index just after the last sentence end that has text after it
// ("Hi. Th" → 3), or a newline; 0 when no sentence is complete yet. A sentence must be long enough
// to be worth a voice call on its own (MinLen) unless it ends a line.
func lastSentenceEnd(t string) int {
	best := 0
	for i := 0; i < len(t); i++ {
		c := t[i]
		if c == '\n' {
			if strings.TrimSpace(t[:i]) != "" {
				best = i + 1
			}
			continue
		}
		if (c == '.' || c == '!' || c == '?') && i+1 < len(t) && (t[i+1] == ' ' || t[i+1] == '\n') {
			if isAbbreviation(t[:i+1], '.') && c == '.' {
				continue
			}
			if len([]rune(strings.TrimSpace(t[:i+1]))) >= MinLen {
				best = i + 1
			}
		}
	}
	return best
}
