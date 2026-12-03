package main

// 0.37.0 candidate, Stage 6 (docs/PURE-MODELS.md): web_search and fetch_page in the pure chat. The old loop's
// sources, but the results are facts only; a page on this computer or its network asks before it is read,
// in Ask and Auto, and Plan mode doesn't read it. The address is checked when the connection is made, so a
// redirect or a DNS name that lands on a private address is refused rather than read. The schemas are in
// pure_catalog.go; aliases and other agents' argument shapes are repaired there too.

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

const (
	pureFetchMax = 12000
	pureFetchCap = 40000
)

// The hooks replace the network in tests (nil = the real sources).
var (
	pureSearchHook func(q string, n int) string
	pureFetchHook  func(u string, allowPrivate bool) (code int, final, ctype, text string, err error)
	pureHostHook   func(host string) bool
)

// pureWebSearchRun returns the first source's results as facts. It only reads, so it never asks.
func (a *App) pureWebSearchRun(ctx context.Context, m map[string]any) string {
	q, _ := m["query"].(string)
	q = strings.TrimSpace(q)
	if q == "" {
		return "Not searched: the call had no query. web_search takes {\"query\": \"…\"}."
	}
	n := 8
	if v, ok := firstInt(m, []string{"count"}); ok && v > 0 {
		n = min(v, 20)
	}
	if pureSearchHook != nil {
		return pureSearchHook(q, n)
	}
	return tools.WebSearchFacts(ctx, q, n)
}

// pureFetchPageRun reads an http(s) page as text, cut at max_chars with the offset to read on.
func (a *App) pureFetchPageRun(ctx context.Context, m map[string]any) string {
	raw, _ := m["url"].(string)
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "Not fetched: the call had no url. fetch_page takes {\"url\": \"https://…\"}."
	}
	if strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "~") || strings.HasPrefix(strings.ToLower(raw), "file:") ||
		(len(raw) > 2 && raw[1] == ':' && (raw[2] == '\\' || raw[2] == '/')) {
		return "Not fetched: " + raw + " is a file on this computer, not a web address. " + pureReadName + " reads files."
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "Not fetched: " + raw + " isn't a web address."
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "Not fetched: only http and https addresses are read (this one is " + u.Scheme + ")."
	}
	off, maxChars := 0, pureFetchMax
	if v, ok := firstInt(m, []string{"offset"}); ok && v > 0 {
		off = v
	}
	if v, ok := firstInt(m, []string{"max_chars"}); ok && v > 0 {
		maxChars = min(v, pureFetchCap)
	}
	private := false
	if pureHostHook != nil {
		private = pureHostHook(u.Hostname())
	} else {
		private = tools.PrivateHost(ctx, u.Hostname())
	}
	if private {
		if a.workMode() == "plan" {
			return "Not fetched: Plan mode. " + u.Host + " is on this computer or its network."
		}
		if a.approval() != "autopilot" {
			if held := pureCheckDeclined(ctx, "Not fetched"); held != "" {
				return held
			}
			why := u.Host + " is on this computer or its network, not the public web."
			if a.pureChoiceWith(ctx, "Read this page?", u.String(), why, "", map[string]any{"kind": "fetch"}) == 0 {
				if ctx.Err() != nil {
					return "Not fetched: the turn was stopped."
				}
				pureRecordDecline(ctx, u.String(), "a page on this network")
				return "Not fetched: the user declined reading this page."
			}
		}
	}
	var code int
	var final, ctype, text string
	if pureFetchHook != nil {
		code, final, ctype, text, err = pureFetchHook(u.String(), private)
	} else {
		code, final, ctype, text, err = tools.FetchText(ctx, u.String(), private)
	}
	if err != nil {
		if ctx.Err() != nil {
			return "Not fetched: the turn was stopped."
		}
		if strings.Contains(err.Error(), tools.ErrPrivate.Error()) {
			return "Not fetched: " + u.String() + " led to a private address (" + privateFrom(err.Error()) + "), which needs the user's yes. Ask for it with its own address."
		}
		return "Not fetched: " + u.String() + ": " + shortNetErr(err.Error())
	}
	head := fmt.Sprintf("HTTP %d · %s", code, final)
	if final != u.String() {
		head += " (from " + u.String() + ")"
	}
	if text == "" && ctype != "" {
		return head + "\nNot text (" + ctype + "), so nothing of it is shown."
	}
	r := []rune(text)
	total := len(r)
	if off >= total && total > 0 {
		return head + fmt.Sprintf("\nThe page has %d characters; offset %d is past its end.", total, off)
	}
	end := min(off+maxChars, total)
	body := string(r[off:end])
	if off > 0 || end < total {
		head += fmt.Sprintf(" · characters %d to %d of %d", off, end, total)
	}
	out := head + "\n\n" + strings.TrimSpace(body)
	if end < total {
		out += fmt.Sprintf("\n…cut here; offset=%d reads on.", end)
	}
	return out
}

// privateFrom names the private address in a FetchText error.
func privateFrom(e string) string {
	i := strings.Index(e, tools.ErrPrivate.Error()+" ")
	if i < 0 {
		return "a private address"
	}
	rest := e[i+len(tools.ErrPrivate.Error())+1:]
	if j := strings.IndexAny(rest, " :"); j >= 0 {
		rest = rest[:j]
	}
	return rest
}

func shortNetErr(e string) string {
	if i := strings.LastIndex(e, ": "); i >= 0 && i+2 < len(e) {
		return e[i+2:]
	}
	return e
}
