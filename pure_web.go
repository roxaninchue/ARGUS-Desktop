package main

// 0.37.0 candidate, Stage 6 (docs/PURE-MODELS.md): web_search and fetch_page come back to the pure chat, beside the
// Stage 5 set, under the Stage 1 rules. The owner (2026-12-03): "Next tools please." The plan's order is "… → git,
// run_code, install_tool → web and memory"; Phase 2 puts web_search before memory, so memory is the next stage.
//
//	web_search:  the old loop's sources in its order (DuckDuckGo, Bing RSS, DuckDuckGo Lite; Google News first for a
//	             news-ish query). Results are facts: titles, links, dates and snippets, with no line telling the model
//	             what to do next. It only reads, so it never asks, in any mode, Plan included.
//	fetch_page:  an http(s) page as plain text, cut at max_chars with the next offset stated (as file_read cuts a
//	             long file). A public page never asks, Plan included. A page on this computer or its network
//	             (localhost, a LAN or link-local address, cloud metadata, a bare machine name) asks like a command in
//	             Ask and Auto, Full access reads it, Plan answers "Not fetched: Plan mode." The address is checked
//	             when the connection is made, so a public page that redirects to a private one, or a name that
//	             resolves to one, is refused ("Not fetched: …") rather than read. A local file path is refused with
//	             the fact that file_read reads files.
//
// A no to a private fetch holds for the turn like a declined command (turnDeclines). Both count in the loop guard as
// reads. No prompt text was added beyond the one clause per tool in the system line. Off: pureWebOn = false is the
// 0.36.0 candidate set exactly.

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

var (
	pureWebOn    = true
	pureSearchOn = true
	pureFetchOn  = true
)

const (
	pureWebName   = "web_search"
	pureFetchName = "fetch_page"
	pureFetchMax  = 12000
	pureFetchCap  = 40000
)

func isPureWeb(name string) bool { return name == pureWebName || name == pureFetchName }

// pureWebTools are the two schemas, in the order they are sent.
func pureWebTools() []llm.Tool {
	var out []llm.Tool
	if pureSearchOn {
		out = append(out, pureTool(pureWebName, "Search the web. Returns titles, links, dates and snippets. Unfamiliar packages, versions and products turn up here, or turn up nothing.",
			map[string]any{"query": str("Search words"), "count": num("Results (default 8, at most 20)")}, "query"))
	}
	if pureFetchOn {
		out = append(out, pureTool(pureFetchName, "Read a web page as plain text. A long page is cut, and the result gives the offset to read on from.",
			map[string]any{"url": str("http or https address"), "offset": num("Character to start from (default 0)"), "max_chars": num(fmt.Sprintf("Default %d, at most %d", pureFetchMax, pureFetchCap))}, "url"))
	}
	return out
}

// pureWebAliases are other agents' names for the two tools (normalised). "search" stays file_search's (0.32.1).
var pureWebAliases = map[string]string{
	"websearch": pureWebName, "searchweb": pureWebName, "searchtheweb": pureWebName, "internetsearch": pureWebName,
	"searchinternet": pureWebName, "googlesearch": pureWebName, "google": pureWebName, "bingsearch": pureWebName,
	"bravewebsearch": pureWebName, "bravesearch": pureWebName, "duckduckgosearch": pureWebName, "ddgsearch": pureWebName,
	"tavilysearch": pureWebName, "exasearch": pureWebName, "searchonline": pureWebName, "onlinesearch": pureWebName,
	"browsersearch": pureWebName, "searchquery": pureWebName, "webquery": pureWebName,
	"fetch": pureFetchName, "fetchpage": pureFetchName, "fetchurl": pureFetchName, "webfetch": pureFetchName,
	"fetchwebpage": pureFetchName, "fetchwebsite": pureFetchName, "urlfetch": pureFetchName, "readurl": pureFetchName,
	"readpage": pureFetchName, "readwebpage": pureFetchName, "getpage": pureFetchName, "getwebpage": pureFetchName,
	"geturl": pureFetchName, "openurl": pureFetchName, "openpage": pureFetchName, "browse": pureFetchName,
	"browseurl": pureFetchName, "visit": pureFetchName, "visitpage": pureFetchName, "scrape": pureFetchName,
	"scrapeurl": pureFetchName, "scrapepage": pureFetchName, "httpget": pureFetchName, "webread": pureFetchName,
	"readwebsite": pureFetchName, "fetchcontent": pureFetchName, "getcontents": pureFetchName,
}

func pureWebResolve(n string) string { return pureWebAliases[n] }

var (
	webQueryKeys = []string{"query", "q", "search_query", "searchQuery", "search", "queries", "text", "keywords", "term", "search_term", "input", "prompt", "question"}
	webCountKeys = []string{"count", "num", "num_results", "numResults", "max_results", "maxResults", "limit", "n", "k", "top_k"}
	webURLKeys   = []string{"url", "uri", "link", "href", "page", "address", "website", "site", "target", "urls"}
	webMaxKeys   = []string{"max_chars", "maxChars", "max_length", "maxLength", "limit", "length", "max"}
	webOffKeys   = []string{"offset", "start", "start_index", "startIndex", "from"}
)

// firstVal is the first key of keys set in m, a list's first item for a list ("queries": ["x"]).
func firstVal(m map[string]any, keys []string) (any, bool) {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			if l, ok := v.([]any); ok {
				if len(l) == 0 {
					continue
				}
				v = l[0]
			}
			return v, true
		}
	}
	return nil, false
}

func anyInt(v any) (int, bool) {
	switch x := v.(type) {
	case float64:
		return int(x), true
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(x))
		return n, err == nil
	}
	return 0, false
}

// pureWebArgsFor maps other agents' argument shapes onto {"query","count"} or {"url","offset","max_chars"}.
func pureWebArgsFor(tool, raw string) string {
	m := parseArgsMap(raw)
	out := map[string]any{}
	if tool == pureWebName {
		if v, ok := firstVal(m, webQueryKeys); ok {
			out["query"] = strings.TrimSpace(fmt.Sprint(v))
		} else if r, ok := m["_raw"].(string); ok {
			out["query"] = r
		}
		if v, ok := firstVal(m, webCountKeys); ok {
			if n, ok := anyInt(v); ok {
				out["count"] = n
			}
		}
	} else {
		if v, ok := firstVal(m, webURLKeys); ok {
			out["url"] = strings.TrimSpace(fmt.Sprint(v))
		} else if r, ok := m["_raw"].(string); ok {
			out["url"] = r
		}
		if v, ok := firstVal(m, webOffKeys); ok {
			if n, ok := anyInt(v); ok {
				out["offset"] = n
			}
		}
		if v, ok := firstVal(m, webMaxKeys); ok {
			if n, ok := anyInt(v); ok {
				out["max_chars"] = n
			}
		}
	}
	return canonJSON(out, raw)
}

// canonJSON is out as JSON, or raw unchanged when out says the same thing (so an untouched call isn't "repaired").
func canonJSON(out map[string]any, raw string) string {
	old := parseArgsMap(raw)
	if len(old) == len(out) {
		same := true
		for k, v := range out {
			ov, ok := old[k]
			if !ok {
				same = false
				break
			}
			if n, isInt := v.(int); isInt {
				if f, isF := ov.(float64); !isF || int(f) != n {
					same = false
					break
				}
			} else if fmt.Sprint(ov) != fmt.Sprint(v) {
				same = false
				break
			}
		}
		if same {
			return raw
		}
	}
	return mustJSON(out)
}

// pureWebHook replaces the network in tests (nil = the real sources).
var (
	pureSearchHook func(q string, n int) string
	pureFetchHook  func(u string, allowPrivate bool) (code int, final, ctype, text string, err error)
	pureHostHook   func(host string) bool
)

func (a *App) pureWebRun(ctx context.Context, s *session, c llm.ToolCall) string {
	m := parseArgsMap(c.Function.Arguments)
	if c.Function.Name == pureWebName {
		q, _ := m["query"].(string)
		q = strings.TrimSpace(q)
		if q == "" {
			return "Not searched: the call had no query. " + pureWebName + " takes {\"query\": \"…\"}."
		}
		n := 8
		if v, ok := anyInt(m["count"]); ok && v > 0 {
			n = min(v, 20)
		}
		if pureSearchHook != nil {
			return pureSearchHook(q, n)
		}
		return tools.WebSearchFacts(ctx, q, n)
	}
	return a.pureFetchRun(ctx, m)
}

func (a *App) pureFetchRun(ctx context.Context, m map[string]any) string {
	raw, _ := m["url"].(string)
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "Not fetched: the call had no url. " + pureFetchName + " takes {\"url\": \"https://…\"}."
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
	off, max := 0, pureFetchMax
	if v, ok := anyInt(m["offset"]); ok && v > 0 {
		off = v
	}
	if v, ok := anyInt(m["max_chars"]); ok && v > 0 {
		max = min(v, pureFetchCap)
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
			if h := pureHeld(ctx, "Not fetched:"); h != "" {
				return h
			}
		}
		if a.approval() != "autopilot" && !a.autoLocalPage(u) {
			why := u.Host + " is on this computer or its network, not the public web."
			if a.pureChoiceWith(ctx, "Read this page?", u.String(), why, "", map[string]any{"kind": "fetch"}) == 0 {
				if ctx.Err() != nil {
					return "Not fetched: the turn was stopped."
				}
				pureDeclinedAs(ctx, u.String(), "a page on this network")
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
	end := min(off+max, total)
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
