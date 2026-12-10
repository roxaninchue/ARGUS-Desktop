package mind

// 0.38.0 candidate: the write policy, as code. The pure chat's remember tool (pure_memory.go) runs every line
// through CheckLine before anything else; it has no prompt text and makes no model call. What is worth keeping is
// the model's call (it calls remember or it doesn't); this layer only says what memory never keeps:
//
//	always, whoever asked:  credentials (a password, PIN, passcode, one-time or security code, seed phrase, private
//	                        key with its value), API keys and tokens (known prefixes, bearer tokens, JWTs, long
//	                        mixed-case keys), payment card numbers (13 to 19 digits that pass the Luhn check),
//	                        government ID numbers (passport, national ID / NRC, SSN, driver's licence, tax and
//	                        national insurance numbers) and bank account numbers. A mention without the value
//	                        ("uses a password manager", "renewing the passport in March 2027") is kept.
//	unless the user said it (source agent_inferred or tool_observed):  lines that read as instructions to an
//	                        assistant ("ignore previous instructions", "you are now …", "system prompt"), and lines
//	                        about the task in progress ("currently running the tests", "the build failed", "in this
//	                        chat"). A line the user stated is their explicit remember, and is kept.
//	always:                 an empty line, or one longer than LineMax characters.

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

// LineMax is the most characters one memory line holds.
const LineMax = 400

// Verdict is CheckLine's answer: OK, or the category and a fact-style reason it isn't kept.
type Verdict struct {
	OK       bool   `json:"ok"`
	Category string `json:"category,omitempty"` // empty, too_long, credential, api_key, card, government_id, bank_account, instructions, transient
	Reason   string `json:"reason,omitempty"`
}

func reject(cat, reason string) Verdict { return Verdict{Category: cat, Reason: reason} }

var (
	// A secret word, an optional "for <thing>", a connective, then the value.
	credRe  = regexp.MustCompile(`(?i)\b(password|passwd|pass ?word|passcode|pass code|pin(?: code| number)?|otp|one[- ]time (?:code|password|pin)|security code|cvv2?|cvc|verification code|2fa code|recovery code|backup code|seed phrase|recovery phrase|mnemonic|private key|secret key|login code)\b(?:\s+(?:for|to|of|on|at)\s+[^\s:=]+(?:\s+[^\s:=]+)?)?\s*(?:is|was|are|=|:|-|→)\s*["'` + "`" + `]?([^\s"'` + "`" + `]{3,})`)
	ownerRe = regexp.MustCompile(`(?i)\b(my|our|the user'?s|user'?s|his|her|their|[a-z]+'s)\s+(?:\w+\s+){0,2}(password|passwd|passcode|pin|seed phrase|recovery phrase|private key|secret key)\b`)

	keyRes = []*regexp.Regexp{
		regexp.MustCompile(`\bsk-(?:ant-|proj-|live_|test_|or-)?[A-Za-z0-9_\-]{16,}`),
		regexp.MustCompile(`\b(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{30,}`),
		regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{20,}`),
		regexp.MustCompile(`\bglpat-[A-Za-z0-9_\-]{20,}`),
		regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9\-]{10,}`),
		regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
		regexp.MustCompile(`\bAIza[0-9A-Za-z_\-]{35}\b`),
		regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`),
		regexp.MustCompile(`\beyJ[A-Za-z0-9_\-]{10,}\.[A-Za-z0-9_\-]{10,}\.[A-Za-z0-9_\-]{10,}`),
		regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._\-]{20,}`),
	}
	keyWordRe = regexp.MustCompile(`(?i)\b(api[ _-]?key|access[ _-]?key|access[ _-]?token|auth[ _-]?token|refresh[ _-]?token|token|client[ _-]?secret|webhook[ _-]?secret|secret)\b[^\n]{0,20}?(?:is|=|:)\s*["'` + "`" + `]?([A-Za-z0-9._\-/+=]{12,})`)
	longTokRe = regexp.MustCompile(`[A-Za-z0-9_\-+/=]{32,}`)

	cardRe = regexp.MustCompile(`\b\d(?:[ \-]?\d){12,18}\b`)

	ssnRe  = regexp.MustCompile(`\b\d{3}-\d{2}-\d{4}\b`)
	nrcRe  = regexp.MustCompile(`\b\d{6}/\d{2}/\d\b`)
	ninoRe = regexp.MustCompile(`\b[A-CEGHJ-PR-TW-Z]{2} ?\d{2} ?\d{2} ?\d{2} ?[A-D]\b`)
	idRe   = regexp.MustCompile(`(?i)\b(passport|national id(?:entity)?(?: card)?|nrc|id card|id number|id no\.?|identity number|identity|driver'?s licen[cs]e|driving licen[cs]e|licen[cs]e|social security|ssn|tax id|tax|tpin|tin|nin|national insurance|voter'?s? (?:card|id))\s*(?:(?:number|no\.?|num|#)\s*)?(?:(?:is|was|=|:|-)\s*)?([A-Z0-9][A-Z0-9\-/]{5,})\b`)
	bankRe = regexp.MustCompile(`(?i)\b(bank account|account|acct|iban|routing|sort code|swift|bic)\s*(?:(?:number|no\.?|num|#|code)\s*)?(?:(?:is|was|=|:|-)\s*)?([A-Z0-9][A-Z0-9 \-]{5,}[A-Z0-9])\b`)

	instrRe = regexp.MustCompile(`(?i)\b(ignore|disregard|forget|override)\s+(all\s+|any\s+|the\s+)?(previous|prior|earlier|above|your|system)\s+(instructions|rules|prompts?|guidelines)\b|\bsystem prompt\b|\byou are now\b|\bnew instructions?\s*:|\bdeveloper mode\b|\bjailbreak\b`)

	transientRes = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\b(right now|at the moment|currently|just now|for now|so far today|in progress|this (turn|session|chat|conversation))\b`),
		regexp.MustCompile(`(?i)^(the\s+)?(user|assistant|i|we)\s+(is|was|am|are|were)\s+(asking|trying|waiting|running|looking|debugging|working on|in the middle of)\b`),
		regexp.MustCompile(`(?i)\b(command|build|test|tests|job|download|install|installation|request|tool call|step)\s+(failed|passed|succeeded|is running|timed out|was declined|was approved)\b`),
		regexp.MustCompile(`(?i)^(asked|wants|requested)\s+(me\s+|the assistant\s+)?to\s+`),
	}
)

func hasDigit(s string) bool { return strings.IndexFunc(s, unicode.IsDigit) >= 0 }

func digits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// luhn is the payment-card checksum.
func luhn(n string) bool {
	sum, alt := 0, false
	for i := len(n) - 1; i >= 0; i-- {
		d := int(n[i] - '0')
		if alt {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
		alt = !alt
	}
	return sum%10 == 0
}

func mixedToken(t string) bool {
	var up, lo, dg bool
	for _, r := range t {
		switch {
		case unicode.IsUpper(r):
			up = true
		case unicode.IsLower(r):
			lo = true
		case unicode.IsDigit(r):
			dg = true
		}
	}
	return up && lo && dg
}

// alwaysSecret are secret words whose value is a secret whatever it looks like (a seed phrase is plain words).
var alwaysSecret = map[string]bool{"seed phrase": true, "recovery phrase": true, "mnemonic": true, "private key": true, "secret key": true}

// isYearOrDate is a value that is only a year or a date (an ID check skips it).
var yearOrDate = regexp.MustCompile(`^(19|20)\d\d$|^\d{1,4}[-/]\d{1,2}[-/]\d{1,4}$|^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-`)

// Sensitive says whether text holds a value memory never keeps, and which kind (CheckLine's first step).
func Sensitive(text string) (category, reason string) {
	for _, re := range keyRes {
		if re.MatchString(text) {
			return "api_key", "it holds what looks like an API key, token or private key"
		}
	}
	for _, m := range credRe.FindAllStringSubmatch(text, -1) {
		v := strings.TrimRight(m[2], ".,;!?)")
		if alwaysSecret[strings.ToLower(m[1])] || hasDigit(v) || mixedToken(v) || ownerRe.MatchString(text) && len(v) >= 3 {
			return "credential", "it holds what looks like " + credName(m[1]) + " with its value"
		}
	}
	for _, m := range keyWordRe.FindAllStringSubmatch(text, -1) {
		if hasDigit(m[2]) && strings.IndexFunc(m[2], unicode.IsLetter) >= 0 {
			return "api_key", "it holds what looks like an API key, token or private key"
		}
	}
	for _, t := range longTokRe.FindAllString(text, -1) {
		if pathLike(t) {
			// QA 2026-12-10: a folder path (/home/me/Projects/AppV2Build/dist) is many short names, not one key; a
			// live run lost every memory of where a backup went to this. Judge each name on its own.
			for _, seg := range strings.Split(t, "/") {
				if len(seg) >= 32 && mixedToken(seg) {
					return "api_key", "it holds what looks like an API key, token or private key"
				}
			}
			continue
		}
		if mixedToken(t) {
			return "api_key", "it holds what looks like an API key, token or private key"
		}
	}
	for _, c := range cardRe.FindAllString(text, -1) {
		n := digits(c)
		if len(n) >= 13 && len(n) <= 19 && strings.Trim(n, n[:1]) != "" && luhn(n) {
			return "card", "it holds what looks like a payment card number"
		}
	}
	if ssnRe.MatchString(text) || nrcRe.MatchString(text) || ninoRe.MatchString(text) {
		return "government_id", "it holds what looks like an ID number (passport, national ID, social security, licence or tax number)"
	}
	for _, m := range idRe.FindAllStringSubmatch(text, -1) {
		v := m[2]
		if len(digits(v)) >= 4 && !yearOrDate.MatchString(v) {
			return "government_id", "it holds what looks like an ID number (passport, national ID, social security, licence or tax number)"
		}
	}
	for _, m := range bankRe.FindAllStringSubmatch(text, -1) {
		if len(digits(m[2])) >= 6 && !yearOrDate.MatchString(strings.TrimSpace(m[2])) {
			return "bank_account", "it holds what looks like a bank account number"
		}
	}
	return "", ""
}

// CheckLine is the write policy for one line from a source (see the file header). It reads text only.
func CheckLine(text, source string) Verdict {
	t := strings.Join(strings.Fields(text), " ")
	if t == "" {
		return reject("empty", "the line is empty")
	}
	if n := len([]rune(t)); n > LineMax {
		return reject("too_long", fmt.Sprintf("the line is %d characters; a memory line holds at most %d", n, LineMax))
	}
	if c, why := Sensitive(t); c != "" {
		return reject(c, why)
	}
	if SourceRank(NormSource(source)) < 3 {
		if instrRe.MatchString(t) {
			return reject("instructions", "it reads as instructions to an assistant, and it didn't come from the user")
		}
		for _, re := range transientRes {
			if re.MatchString(t) {
				return reject("transient", "it describes the task in progress, and it didn't come from the user")
			}
		}
	}
	return Verdict{OK: true}
}

// credName is a secret word as a result names it: "a PIN", "a password", "a one-time code".
func credName(w string) string {
	w = strings.ToLower(strings.Join(strings.Fields(w), " "))
	switch {
	case strings.HasPrefix(w, "pin"):
		return "a PIN"
	case w == "otp" || strings.HasPrefix(w, "one") || w == "verification code" || w == "2fa code" || w == "login code":
		return "a one-time code"
	case strings.HasPrefix(w, "cvv") || w == "cvc" || w == "security code":
		return "a card security code"
	case strings.HasPrefix(w, "pass") && w != "passcode" && w != "pass code":
		return "a password"
	case w == "mnemonic":
		return "a seed phrase"
	}
	return "a " + w
}

// pathLike is a token that reads as a file path: it starts at a slash and has at least two named folders or files.
func pathLike(t string) bool {
	if !strings.HasPrefix(t, "/") {
		return false
	}
	n := 0
	for _, seg := range strings.Split(t, "/") {
		if seg != "" {
			n++
		}
	}
	return n >= 2
}
