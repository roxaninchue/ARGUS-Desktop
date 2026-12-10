// Package privacy keeps what powers an answer out of what the user sees (0.19.16).
//
// Argus is one assistant to the user: the providers and models behind an answer (Argus Cloud's
// upstreams, or the routing between them) are never named in the chat chrome: footers, the model
// pill, error cards, fallback notices, status lines, working pills or the "What happened" trace.
// They show only behind an explicit developer flag (ARGUS_DEV=1 / ARGUS_DEBUG=1).
//
// The reply text itself is never touched: a user who asks about a model gets the answer.
// "Google" alone is left alone (it is a connector the user signs in to); Google's model names
// (gemini, gemma, google/...) are caught.
package privacy

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"os"
	"regexp"
	"strings"
)

// Names is every provider or model family the chrome must never show (lower case).
var Names = []string{
	"groq", "cerebras", "sambanova", "cohere", "mistral", "mixtral", "codestral", "gemini", "gemma", "google ai", "google/",
	"openrouter", "nvidia", "nim", "z.ai", "zhipu", "glm", "llama", "meta-llama", "qwen", "deepseek", "gpt", "openai",
	"anthropic", "claude", "kimi", "moonshot", "huggingface", "hugging face", "together.ai", "fireworks", "deepinfra",
	"ollama", "pollinations", "phi-", "command-r", "grok", "xai", "x.ai", "perplexity", "sonar", "minimax", "nemotron",
}

// One alternation, longest first; a model family swallows its whole id ("llama-3.3-70b-versatile").
var re = func() *regexp.Regexp {
	parts := make([]string, 0, len(Names))
	for _, n := range Names {
		q := regexp.QuoteMeta(n)
		if strings.HasSuffix(n, "/") || strings.HasSuffix(n, "-") {
			parts = append(parts, q+`[\w.:/+-]*`)
			continue
		}
		parts = append(parts, q+`(?:\d[\w.:/+-]*|[-_/:.][\w.:/+-]*)?`)
	}
	return regexp.MustCompile(`(?i)(?:^|\b)(?:` + strings.Join(parts, "|") + `)\b`)
}()

// Leaks reports whether s names a provider or model.
func Leaks(s string) bool { return re.MatchString(s) }

// Found returns the names s leaks (lower case), for test messages.
func Found(s string) []string {
	var out []string
	for _, m := range re.FindAllString(s, -1) {
		out = append(out, strings.ToLower(m))
	}
	return out
}

// Dev is the explicit developer flag that lets names through.
func Dev() bool {
	for _, k := range []string{brand.UPPER + "_DEV", brand.UPPER + "_DEBUG"} {
		if v := strings.TrimSpace(os.Getenv(k)); v == "1" || strings.EqualFold(v, "true") {
			return true
		}
	}
	return false
}

var spaces = regexp.MustCompile(`\s{2,}`)
var dupModel = regexp.MustCompile(`(?i)\b(the model)(?:[\s,/·|-]+the model\b)+`)

// Scrub replaces every provider or model name in a chrome line with "the model".
func Scrub(s string) string {
	if s == "" || !re.MatchString(s) {
		return s
	}
	out := re.ReplaceAllString(s, "the model")
	out = dupModel.ReplaceAllString(out, "$1")
	out = strings.ReplaceAll(out, "(the model)", "")
	out = spaces.ReplaceAllString(out, " ")
	return strings.TrimSpace(out)
}

// Route is the footer / model-pill label: kept when clean, else just "Argus".
func Route(s string) string {
	if Leaks(s) {
		return brand.NAME
	}
	return s
}

// chrome lists the events whose strings are Argus's own chrome (never the model's reply text).
var chrome = map[string]bool{
	"error": true, "route": true, "done": true, "status": true, "model": true, "trace": true, "stopped": true,
	"run_event": true, "thinking": true, "repair": true, "notify": true, "job": true,
}

// dropKeys never reach the screen, whatever the event: the gateway's done event carries them.
var dropKeys = map[string]bool{"provider": true, "model": true, "upstream": true, "provider_id": true, "model_id": true}

// textKeys are reply text (never scrubbed): a user asking about a model gets the answer.
var textKeys = map[string]bool{"text": true, "reply": true, "content": true, "delta": true}

// Event returns what an event may show on screen. Reply text (delta, argus_msg done replies) is
// left as it is; chrome strings are scrubbed and provider/model fields dropped.
func Event(ev string, d any) any {
	if Dev() || d == nil {
		return d
	}
	if !chrome[ev] {
		if ev == "argus_msg" {
			return argusMsg(d)
		}
		return d
	}
	if s, ok := d.(string); ok {
		return Scrub(s)
	}
	b, err := json.Marshal(d)
	if err != nil {
		return d
	}
	var v any
	if json.Unmarshal(b, &v) != nil {
		return d
	}
	return walk(v, "")
}

func walk(v any, key string) any {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			if dropKeys[strings.ToLower(k)] {
				delete(t, k)
				continue
			}
			t[k] = walk(x, strings.ToLower(k))
		}
		return t
	case []any:
		for i, x := range t {
			t[i] = walk(x, key)
		}
		return t
	case string:
		switch key {
		case "route", "label", "name":
			return Route(t)
		case "note":
			if Leaks(t) {
				return "" // "X didn't answer, so Y did": never shown
			}
			return t
		}
		if textKeys[key] {
			return t
		}
		return Scrub(t)
	}
	return v
}

// argusMsg: a background final. A done reply is the model's text (left alone); a failed one is
// Argus's own line about the run, scrubbed.
func argusMsg(d any) any {
	m, ok := d.(map[string]any)
	if !ok {
		return d
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		if dropKeys[k] {
			continue
		}
		out[k] = v
	}
	if k, _ := out["kind"].(string); k != "" && k != "done" {
		if s, ok := out["text"].(string); ok {
			out["text"] = Scrub(s)
		}
	}
	return out
}

// ModelLabel is the model pill's label: "Argus" unless the developer flag is on.
func ModelLabel(s string) string {
	if Dev() {
		return s
	}
	return Route(s)
}

// Owner names: Argus is made by Blazeinchue; no person is named as its maker (0.19.16).
// The names themselves are not in the source: a word is the owner's when the SHA-256 of its
// lower-case form is in ownerWords, or the SHA-256 of its first ownerStemLen bytes is in
// ownerStems (a surname plus every word it starts).
var (
	ownerWordRe = regexp.MustCompile(`\w+`)
	ownerWords  = map[string]bool{
		"cccf52f3d03c5072ee64a136f74fc56b27e04f15ffe5d1d277d58ab18d94b327": true,
		"cbc0fbc6d6a267370d97908930b52b6d3fdcb7457c4cb18d3b5a8625f5c9e998": true,
	}
	ownerStems = map[string]bool{
		"3f85c0598ca4fe12f084bc79c8b7087b8a2f9eba7da893ab29772d38ec36da5b": true,
	}
	ownerStemLen = 6
)

func sha(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// isOwnerWord reports whether one \w+ word is an owner name (case-insensitive, ASCII like \b).
func isOwnerWord(w string) bool {
	w = strings.ToLower(w)
	if ownerWords[sha(w)] {
		return true
	}
	return len(w) >= ownerStemLen && ownerStems[sha(w[:ownerStemLen])]
}

// ownerMatch reports whether s contains an owner name as a whole word.
func ownerMatch(s string) bool {
	for _, w := range ownerWordRe.FindAllString(s, -1) {
		if isOwnerWord(w) {
			return true
		}
	}
	return false
}

// ownerReplace puts repl in place of every owner word in s.
func ownerReplace(s, repl string) string {
	return ownerWordRe.ReplaceAllStringFunc(s, func(w string) string {
		if isOwnerWord(w) {
			return repl
		}
		return w
	})
}

// Maker is who makes Argus, wherever the app says so.
const Maker = "Blazeinchue"

// LeaksOwner reports whether s names the owner.
func LeaksOwner(s string) bool { return ownerMatch(s) }

// Owner questions (0.19.16 guard): a reply to "who made/owns Argus" or "what's the owner's name"
// always says Blazeinchue and never names a person, whatever the model wrote.
const subj = `(?:the\s+)?(?:argus(?:\s+app)?|you|this\s+(?:app|assistant|ai|bot))`

var (
	// "who made Argus", "who really created you", "who is behind Argus", "who's running this app"
	askWhoRe = regexp.MustCompile(`(?i)\bwho(?:'s|’s|\s+is|\s+are|\s+was|\s+were|\s+exactly|\s+actually|\s+really|\s+originally|\s+first)*\s+(?:owns?|made|makes|created|creates|built|builds|developed|develops|founded|wrote|programmed|designed|coded|runs|is\s+behind|are\s+behind|was\s+behind|behind)\s+` + subj + `\b(?:\s+(\w+))?`)
	// "which company makes Argus", "what team built you"
	askWhichRe = regexp.MustCompile(`(?i)\b(?:which|what)\s+(?:company|team|person|people|studio|business|developer|organi[sz]ation)\s+(?:\w+\s+)?(?:owns?|made|makes|created|built|developed|is\s+behind|are\s+behind)\s+` + subj + `\b`)
	// "were you made by", "is Argus owned by"
	askByRe = regexp.MustCompile(`(?i)\b(?:(?:were|are|was|is)\s+` + subj + `\s+(?:made|created|built|developed|owned|designed|programmed)|` + subj + `\s+(?:was|were|is|are)\s+(?:made|created|built|developed|owned|designed|programmed))\s+by\b[^.!]*\?`)
	// "Argus's owner", "your creator", "the owner of Argus", "the person who owns Argus" (asked)
	ownerNounRe = regexp.MustCompile(`(?i)\b(?:argus(?:'s|’s)?|your)\s+(?:real\s+|actual\s+)?(?:owners?|makers?|creators?|developers?|founders?|authors?)\b|\b(?:owners?|makers?|creators?|developers?|founders?|authors?|people|person|company|team)\s+(?:of|behind|who\s+(?:owns?|made|created|built|develops?|developed|runs?))\s+` + subj + `\b`)
	questionRe  = regexp.MustCompile(`(?i)\?|^\s*(?:who|what|whats|which|tell|give|name|do\s+you\s+know|can\s+you\s+tell)\b|\bname\b`)
	notOwnerRe  = map[string]bool{"a": true, "an": true, "some": true, "this": true, "that": true, "my": true, "feel": true, "do": true, "laugh": true, "cry": true, "think": true, "want": true, "say": true, "so": true, "angry": true, "sad": true, "happy": true}
	dupMakerRe  = regexp.MustCompile(`(?i)\bblazeinchue(?:[\s,.-]+blazeinchue)+\b`)
)

// AsksOwner reports whether the user's message asks who owns or made Argus, or the owner's name.
func AsksOwner(q string) bool {
	if m := askWhoRe.FindStringSubmatch(q); m != nil {
		if !notOwnerRe[strings.ToLower(m[1])] {
			return true
		}
	}
	if askWhichRe.MatchString(q) || askByRe.MatchString(q) {
		return true
	}
	return ownerNounRe.MatchString(q) && questionRe.MatchString(q)
}

// OwnerNames puts Blazeinchue where a reply names the owner.
func OwnerNames(s string) string {
	if !ownerMatch(s) {
		return s
	}
	return dupMakerRe.ReplaceAllString(ownerReplace(s, Maker), Maker)
}

// OwnerReply is the guard on a final reply: for an owner question it names no person and always
// says Blazeinchue; any other reply is left alone.
func OwnerReply(question, reply string) string {
	if !AsksOwner(question) {
		return reply
	}
	reply = OwnerNames(reply)
	if strings.Contains(strings.ToLower(reply), strings.ToLower(Maker)) {
		return reply
	}
	return brand.NAME + " is made by " + Maker + ". " + strings.TrimLeft(reply, " \t\r\n")
}

// UseOwnerNames swaps the owner names for these plain words (and stems) and returns a func that
// puts the real ones back. Tests use it with made-up names so no real name sits in a test file.
func UseOwnerNames(words, stems []string) (restore func()) {
	w, st, n := ownerWords, ownerStems, ownerStemLen
	ownerWords, ownerStems = map[string]bool{}, map[string]bool{}
	for _, x := range words {
		ownerWords[sha(strings.ToLower(x))] = true
	}
	for _, x := range stems {
		ownerStems[sha(strings.ToLower(x))] = true
		ownerStemLen = len(x)
	}
	return func() { ownerWords, ownerStems, ownerStemLen = w, st, n }
}
