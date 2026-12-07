package main

// Unreleased (the owner, 6 Dec 2026): "the files being written stream the model's text as it's being written rather
// than just waiting until the model is done." A file_write or file_edit call streams its arguments like any reply;
// until now the app only looked at them once the call was whole, so a 400-line file showed nothing for a minute and
// then appeared at once. Now the stream parser hands each call's arguments so far to the turn (llm.WithToolDelta),
// the turn pulls the path and the file text out of the incomplete JSON, and the screen gets "file_stream" events:
//
//	{"slot": 0, "tool": "file_write", "path": "sim/ball.py", "append": "…new text…"}
//	{"slot": 0, "tool": "file_write", "path": "sim/ball.py", "done": true, "lines": 212}
//
// Nothing is written while it streams: the file lands only when the whole call has arrived and passed the usual
// approval (pure_writes.go). The live card is a preview of what the model is typing.

import (
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// pureTextSlot is the preview slot of a call the model writes as text (native calls use 0, 1, …).
const pureTextSlot = 1000

// Unreleased (the owner, 7 Dec 2026: "it doesn't always trigger"): a model that writes its call as text
// (<tool_call>{"name":"file_write","arguments":{…}}, a ```json block, file_write {…}) streamed nothing to the
// preview: the TextGuard held the text back, the call was recovered once the step ended, and the file appeared at once.
// textWriteName finds the write tool a held text-form call names, in its first 300 characters ("" = none). Only
// names that can't be ordinary words count ("write", "edit", "replace" don't), so code or prose held in a fence never
// opens a preview.
func textWriteName(held string) string {
	head := held
	if len(head) > 300 {
		head = head[:300]
	}
	for _, w := range strings.FieldsFunc(head, func(r rune) bool {
		return !(r == '_' || r == '-' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9')
	}) {
		if len(normName(w)) < 8 {
			continue
		}
		if t := streamWriteTool(w); t != "" {
			return t
		}
	}
	return ""
}

// textDelta feeds a held text-form call to the preview: the held text is the call's arguments so far (the path and
// content keys are found wherever they sit in it).
func (f *fileStreamer) textDelta(held string) {
	if f == nil || !pureStreamOn || held == "" {
		return
	}
	if t := textWriteName(held); t != "" {
		f.delta(pureTextSlot, t, held)
	}
}

// drop takes a preview off the screen: held text that turned out to be prose, not a call.
func (f *fileStreamer) drop(slot int) {
	if f == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if c := f.calls[slot]; c != nil {
		c.closed = true
		f.emit(map[string]any{"slot": slot, "tool": c.tool, "path": c.path, "drop": true})
	}
}

// pureStreamOn switches the live file preview on.
var pureStreamOn = true

const (
	pureStreamEvery = 60 * time.Millisecond // at most one event per call this often (the screen renders per frame)
	pureStreamChunk = 512                   // …unless this many new characters are waiting
)

// streamWriteTool is the write tool a streaming call's name means ("" = not a write). The name may still be arriving.
func streamWriteTool(name string) string {
	n := normName(name)
	if n == "" {
		return ""
	}
	if n == normName(pureWriteName) || n == normName(pureEditName) {
		if n == normName(pureWriteName) {
			return pureWriteName
		}
		return pureEditName
	}
	if t, ok := pureWriteAliases[n]; ok {
		return t
	}
	return ""
}

// fileStreamer turns streamed call fragments into file_stream events for one model call.
type fileStreamer struct {
	emit func(d map[string]any)
	now  func() time.Time

	mu    sync.Mutex
	calls map[int]*streamingCall
}

type streamingCall struct {
	tool   string
	path   string
	sent   int // characters of the text already sent
	last   time.Time
	text   string
	closed bool
}

func newFileStreamer(emit func(map[string]any)) *fileStreamer {
	return &fileStreamer{emit: emit, now: time.Now, calls: map[int]*streamingCall{}}
}

// delta is the llm.ToolDelta for the call.
func (f *fileStreamer) delta(slot int, name, args string) {
	if f == nil || !pureStreamOn {
		return
	}
	tool := streamWriteTool(name)
	if tool == "" {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.calls[slot]
	if c == nil {
		c = &streamingCall{tool: tool}
		f.calls[slot] = c
	}
	if c.closed {
		return
	}
	if c.path == "" {
		if p, done := partialJSONString(args, pathKeys); done {
			c.path = p
		}
	}
	keys := contentKeys
	if tool == pureEditName {
		keys = newKeys
	}
	text, _ := partialJSONString(args, keys)
	if len(text) < len(c.text) {
		return // a restart or an odd fragment: never take text back from the screen mid-call
	}
	c.text = text
	now := f.now()
	if len(c.text)-c.sent < pureStreamChunk && now.Sub(c.last) < pureStreamEvery {
		return
	}
	f.flushLocked(slot, c, now)
}

func (f *fileStreamer) flushLocked(slot int, c *streamingCall, now time.Time) {
	if c.path == "" && c.text == "" {
		return
	}
	add := c.text[c.sent:]
	if add == "" && c.sent > 0 {
		return
	}
	c.sent = len(c.text)
	c.last = now
	f.emit(map[string]any{"slot": slot, "tool": c.tool, "path": c.path, "append": add})
}

// finish sends what is still waiting and closes each call's preview.
func (f *fileStreamer) finish() {
	if f == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for slot, c := range f.calls {
		if c.closed {
			continue
		}
		f.flushLocked(slot, c, f.now())
		c.closed = true
		if c.path != "" || c.text != "" {
			f.emit(map[string]any{"slot": slot, "tool": c.tool, "path": c.path, "done": true, "lines": lineCount(c.text)})
		}
	}
}

// streamCtx wires a streamer into a model call's context.
func (f *fileStreamer) hook() llm.ToolDelta {
	if f == nil || !pureStreamOn {
		return nil
	}
	return f.delta
}

// partialJSONString finds the first of keys in raw (a JSON object that may be cut anywhere) and decodes its string
// value as far as it goes. done is true when the value's closing quote has arrived. An escape cut in half is left
// for the next fragment, so the text only ever grows.
func partialJSONString(raw string, keys []string) (val string, done bool) {
	best := -1
	for _, k := range keys {
		needle := `"` + k + `"`
		from := 0
		for {
			i := strings.Index(raw[from:], needle)
			if i < 0 {
				break
			}
			i += from
			j := i + len(needle)
			for j < len(raw) && (raw[j] == ' ' || raw[j] == '\n' || raw[j] == '\r' || raw[j] == '\t') {
				j++
			}
			if j < len(raw) && raw[j] == ':' && keyPosition(raw, i) {
				if best < 0 || i < best {
					best = i
					val, done = decodeFrom(raw, j+1)
				}
				break
			}
			from = i + 1
		}
	}
	return val, done
}

// keyPosition is whether the quote at i starts a key (after { or , outside any string), not text inside a value.
func keyPosition(raw string, i int) bool {
	in, esc := false, false
	for k := 0; k < i; k++ {
		ch := raw[k]
		if esc {
			esc = false
			continue
		}
		if in && ch == '\\' {
			esc = true
			continue
		}
		if ch == '"' {
			in = !in
		}
	}
	if in {
		return false
	}
	for k := i - 1; k >= 0; k-- {
		switch raw[k] {
		case ' ', '\n', '\r', '\t':
			continue
		case '{', ',':
			return true
		default:
			return false
		}
	}
	return false
}

// decodeFrom decodes a JSON string starting at or after j (skipping white space to its opening quote).
func decodeFrom(raw string, j int) (string, bool) {
	for j < len(raw) && (raw[j] == ' ' || raw[j] == '\n' || raw[j] == '\r' || raw[j] == '\t') {
		j++
	}
	if j >= len(raw) || raw[j] != '"' {
		return "", false
	}
	j++
	var b strings.Builder
	for j < len(raw) {
		ch := raw[j]
		switch {
		case ch == '"':
			return b.String(), true
		case ch == '\\':
			if j+1 >= len(raw) {
				return b.String(), false
			}
			e := raw[j+1]
			switch e {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'r':
				b.WriteByte('\r')
			case 'b':
				b.WriteByte('\b')
			case 'f':
				b.WriteByte('\f')
			case '/', '\\', '"':
				b.WriteByte(e)
			case 'u':
				if j+6 > len(raw) {
					return b.String(), false
				}
				r, ok := hex4(raw[j+2 : j+6])
				if !ok {
					return b.String(), false
				}
				if r >= 0xD800 && r < 0xDC00 { // a surrogate pair: wait for its second half
					if j+12 > len(raw) {
						return b.String(), false
					}
					if raw[j+6] == '\\' && raw[j+7] == 'u' {
						if r2, ok2 := hex4(raw[j+8 : j+12]); ok2 && r2 >= 0xDC00 && r2 < 0xE000 {
							b.WriteRune(rune((r-0xD800)<<10 + (r2 - 0xDC00) + 0x10000))
							j += 12
							continue
						}
					}
					b.WriteRune(utf8.RuneError)
					j += 6
					continue
				}
				b.WriteRune(rune(r))
				j += 6
				continue
			default:
				b.WriteByte(e)
			}
			j += 2
		default:
			b.WriteByte(ch)
			j++
		}
	}
	return b.String(), false
}

func hex4(s string) (int, bool) {
	if len(s) != 4 {
		return 0, false
	}
	n := 0
	for _, c := range s {
		n <<= 4
		switch {
		case c >= '0' && c <= '9':
			n += int(c - '0')
		case c >= 'a' && c <= 'f':
			n += int(c-'a') + 10
		case c >= 'A' && c <= 'F':
			n += int(c-'A') + 10
		default:
			return 0, false
		}
	}
	return n, true
}
