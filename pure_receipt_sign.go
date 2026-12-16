package main

// Host-signed tool receipts (harness-proof-plan.md, before launch). A receipt line is only worth something if the model
// can't write one: every receipt item the host builds is signed with a key that lives on this computer and is never
// in a prompt, so a receipt read back later (from a trace, a results file, a pasted log) can be checked against the
// calls that really ran. Each item also carries a digest of the tool's result, so the result it stands for can be
// matched too.
//
// The second half is the output check: a reply that shows a block of command or tool output, introduced as output
// ("Output:", "it printed:", "the result is:"), is matched line by line against what the turn's tools really
// returned (and the chat's earlier results). A block mostly made of lines no tool returned is listed as unproven,
// like a claim with no call behind it: the model wrote that output itself.

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// receiptKeyPath is where this computer's receipt key is kept (0600, never sent anywhere).
func receiptKeyPath() string { return filepath.Join(config.Dir(), "receipt.key") }

var receiptKeyOnce struct {
	sync.Mutex
	key []byte
}

// receiptKey is this computer's signing key, made on first use. A key that can't be saved still signs this run.
func receiptKey() []byte {
	receiptKeyOnce.Lock()
	defer receiptKeyOnce.Unlock()
	if receiptKeyOnce.key != nil {
		return receiptKeyOnce.key
	}
	p := receiptKeyPath()
	if b, err := os.ReadFile(p); err == nil {
		if k, err := hex.DecodeString(strings.TrimSpace(string(b))); err == nil && len(k) == 32 {
			receiptKeyOnce.key = k
			return k
		}
	}
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		panic("receipt key: " + err.Error())
	}
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	_ = os.WriteFile(p, []byte(hex.EncodeToString(k)+"\n"), 0o600)
	receiptKeyOnce.key = k
	return k
}

// resultDigest names a tool's result: the first 16 bytes of its SHA-256, in hex.
func resultDigest(res string) string {
	h := sha256.Sum256([]byte(res))
	return hex.EncodeToString(h[:16])
}

// receiptPayload is what a signature covers, one field per line so no field can run into the next.
func receiptPayload(it receiptItem) string {
	return strings.Join([]string{"receipt v1", it.Tool, it.On, it.Outcome, strconv.FormatBool(it.OK), it.Digest, strconv.FormatInt(it.At, 10)}, "\n")
}

func receiptMAC(key []byte, it receiptItem) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(receiptPayload(it)))
	return hex.EncodeToString(m.Sum(nil))
}

// signReceipts signs each item as it stands now (after any "kept by" note on its On), in place, and returns items.
func signReceipts(items []receiptItem) []receiptItem {
	k := receiptKey()
	for i := range items {
		items[i].Sig = receiptMAC(k, items[i])
	}
	return items
}

// verifyReceipt reports whether this computer signed the item exactly as it reads.
func verifyReceipt(it receiptItem) bool {
	if it.Sig == "" {
		return false
	}
	want := receiptMAC(receiptKey(), it)
	return hmac.Equal([]byte(want), []byte(it.Sig))
}

// ---------------- output the reply shows that no tool returned ----------------

var (
	outFenceRe = regexp.MustCompile("(?s)```([A-Za-z0-9_+-]*)[^\\n]*\\n(.*?)```")
	// outIntroRe: the words just before a block that present it as output.
	outIntroRe = regexp.MustCompile(`(?i)(?:\boutput|\bprint(?:s|ed)?|\breturn(?:s|ed)?|\bresults?|\bshow(?:s|ed)|\bsays|\bsaid|\bgot|\bgives|\bgave|\blogs?|\breads|\bresponded|\bresponse)\b[^\n.]{0,40}:?\s*$`)
)

// outputLangs are fence tags that hold output rather than code to run or read.
var outputLangs = map[string]bool{"": true, "text": true, "txt": true, "console": true, "output": true, "log": true, "shell-session": true, "terminal": true, "plaintext": true}

// unbackedOutput lists each output block in the reply that no tool result (or call) of the chat shows: more than
// half of its lines appear in none of sources.
func unbackedOutput(text string, sources []string) []string {
	var out []string
	for _, m := range outFenceRe.FindAllStringSubmatchIndex(text, -1) {
		lang := strings.ToLower(text[m[2]:m[3]])
		if !outputLangs[lang] {
			continue
		}
		before := text[:m[0]]
		if len(before) > 120 {
			before = before[len(before)-120:]
		}
		if !outIntroRe.MatchString(strings.TrimRight(before, " \t\n")) {
			continue
		}
		var lines []string
		for _, l := range strings.Split(text[m[4]:m[5]], "\n") {
			l = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "$ "))
			if len(l) >= 4 {
				lines = append(lines, l)
			}
		}
		if len(lines) == 0 {
			continue
		}
		missing := 0
		for _, l := range lines {
			found := false
			for _, s := range sources {
				if strings.Contains(s, l) {
					found = true
					break
				}
			}
			if !found {
				missing++
			}
		}
		if missing*2 > len(lines) {
			first := lines[0]
			if r := []rune(first); len(r) > 60 {
				first = string(r[:59]) + "…"
			}
			out = append(out, fmt.Sprintf("%q: output no tool returned (%d of %d lines)", first, missing, len(lines)))
		}
	}
	return out
}

// outputSources is everything a tool gave or was given in the chat: results, and the arguments of each call (a
// file the model wrote can be shown back).
func outputSources(hist []llm.Message) []string {
	var src []string
	for _, m := range hist {
		if m.Role == "tool" {
			src = append(src, m.Content)
		}
		for _, c := range m.ToolCalls {
			src = append(src, c.Function.Arguments)
		}
	}
	return src
}
