package tools

// 0.37.0 candidate, Stage 6 (docs/PURE-MODELS.md): the pure chat's web_search and fetch_page. Same sources and the
// same reading as the old loop's tools, but the results are facts only: no lines telling the model what to do next.
// fetch_page here never reaches a private address (loopback, LAN, link-local, cloud metadata) unless the caller
// says the user approved it: the address is checked when the connection is made, so a redirect or a name that
// resolves to one is caught too.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"
)

// WebSearchFacts asks every web_search source at once and returns the first list of results, as plain facts, from
// the most preferred source that answers. 5 Dec 2026: the sources were tried one after another, each with an 8 s
// timeout, so a dead DuckDuckGo cost 8 s before Bing (0.6 s) was asked: a search took 8 to 17 s, and searches over
// evalRunCase's per-call limit were most of the web eval's misses. Now a search takes as long as the fastest good
// source, plus at most raceGrace for a more preferred one still on its way.
func WebSearchFacts(ctx context.Context, q string, n int) string {
	if n <= 0 {
		n = 8
	}
	if n > 20 {
		n = 20
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return "Not searched: the turn was stopped."
	}
	s, hs, fails := raceSources(ctx, q, n, pureSources(q))
	if ctx.Err() != nil && hs == nil {
		return "Not searched: the turn was stopped."
	}
	if hs != nil {
		hs = rankHits(q, hs)
		var b strings.Builder
		fmt.Fprintf(&b, "%d results from %s for %q:\n", len(hs), s.name, q)
		for i, h := range hs {
			fmt.Fprintf(&b, "%d. %s\n   %s\n", i+1, h.Title, h.Link)
			var line []string
			if h.Date != "" {
				line = append(line, h.Date)
			}
			if h.Snippet != "" {
				line = append(line, h.Snippet)
			}
			if len(line) > 0 {
				b.WriteString("   " + strings.Join(line, " · ") + "\n")
			}
		}
		return strings.TrimRight(b.String(), "\n")
	}
	return "No results: every search source failed from this computer (" + strings.Join(fails, "; ") + "). " +
		"If you know the page that has the answer (the project's own site, its repository, an official API), fetch it directly."
}

// raceGrace is how long a good answer from a less preferred source waits for a more preferred one still running.
var raceGrace = 400 * time.Millisecond

type raceResult struct {
	i    int
	hits []hit
	fail string
}

// raceSources asks every source at once. It returns the most preferred source with on-topic results among those in
// by the time the first good answer is raceGrace old (or every source above it has failed), and why each other
// source failed when none answered.
func raceSources(ctx context.Context, q string, n int, srcs []source) (source, []hit, []string) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	ch := make(chan raceResult, len(srcs))
	get := searchGet // read once: the losing sources outlive this call, and must not read the var after it returns
	for i, s := range srcs {
		go func(i int, s source) {
			code, body, err := get(ctx, s.url(q))
			switch {
			case err != nil:
				ch <- raceResult{i: i, fail: s.name + ": " + shortErr(err)}
			case code >= 300:
				ch <- raceResult{i: i, fail: fmt.Sprintf("%s: HTTP %d", s.name, code)}
			default:
				hs := s.parse(body, n)
				switch {
				case len(hs) == 0:
					ch <- raceResult{i: i, fail: s.name + ": no results"}
				case !onTopic(q, hs):
					ch <- raceResult{i: i, fail: s.name + ": nothing matching the query"}
				default:
					ch <- raceResult{i: i, hits: hs}
				}
			}
		}(i, s)
	}
	got := make([]*raceResult, len(srcs))
	best := func() int { // the most preferred good answer, if every source above it has reported
		for i, r := range got {
			if r == nil {
				return -1
			}
			if r.hits != nil {
				return i
			}
		}
		return -1
	}
	anyGood := func() int {
		for i, r := range got {
			if r != nil && r.hits != nil {
				return i
			}
		}
		return -1
	}
	var grace <-chan time.Time
	for left := len(srcs); left > 0; {
		select {
		case r := <-ch:
			left--
			got[r.i] = &r
			if b := best(); b >= 0 {
				return srcs[b], got[b].hits, nil
			}
			if grace == nil && r.hits != nil {
				grace = time.After(raceGrace)
			}
		case <-grace:
			b := anyGood()
			return srcs[b], got[b].hits, nil
		case <-ctx.Done():
			if b := anyGood(); b >= 0 {
				return srcs[b], got[b].hits, nil
			}
			return source{}, nil, []string{"stopped"}
		}
	}
	var fails []string
	for _, r := range got {
		if r != nil {
			fails = append(fails, r.fail)
		}
	}
	return source{}, nil, fails
}

// hardNews is a query that asks for news itself. The old loop's newsWords also sends "latest", "release", "update",
// "current" … to Google News first, which answered "latest Go release" with unrelated headlines (0.37.0 live test).
var hardNews = regexp.MustCompile(`(?i)\b(news|headlines?|breaking)\b`)

// pureSources is searchSources with Google News first only for a news query, and last otherwise.
func pureSources(q string) []source {
	if hardNews.MatchString(q) {
		return []source{srcGoogleNews, srcDDG, srcBing, srcDDGLite}
	}
	return []source{srcDDG, srcBing, srcDDGLite, srcGoogleNews}
}

var stopWords = map[string]bool{"the": true, "and": true, "for": true, "what": true, "who": true, "how": true, "latest": true,
	"news": true, "today": true, "current": true, "recent": true, "new": true, "with": true, "from": true, "this": true, "that": true,
	"are": true, "was": true, "to": true, "of": true, "in": true, "on": true, "is": true, "it": true, "an": true, "or": true, "at": true, "by": true, "vs": true, "release": true, "released": true, "update": true, "updates": true, "best": true, "about": true}

var wordRe = regexp.MustCompile(`[\p{L}\p{N}][\p{L}\p{N}.+#-]*`)

// queryWords are the words of q that say what it is about: 2+ characters, not a filler, each once.
func queryWords(q string) []string {
	var words []string
	seen := map[string]bool{}
	for _, w := range wordRe.FindAllString(strings.ToLower(q), -1) {
		w = strings.TrimRight(w, ".-")
		if len(w) >= 2 && !stopWords[w] && !seen[w] {
			seen[w] = true
			words = append(words, w)
		}
	}
	return words
}

// hitScore is how many of words a result names in its title, snippet or address.
func hitScore(words []string, h hit) int {
	t := strings.ToLower(h.Title + " " + h.Snippet + " " + h.Link)
	n := 0
	for _, w := range words {
		if strings.Contains(t, w) {
			n++
		}
	}
	return n
}

// needWords is how many query words one result must name for the list to count as an answer: half of them,
// rounded up, and at least 2 when the query has 3 or more.
func needWords(words []string) int {
	return (len(words) + 1) / 2
}

// onTopic is true when at least one result names enough of the query's words (needWords). A query of fillers only
// is always on topic. 5 Dec 2026: the old test passed a list that named any one word, and Bing's RSS feed answers
// many queries with unrelated pages that share one ("apache/kafka GitHub repository license": Apache Pizza;
// "microsoft/vscode GitHub stars": the Microsoft home page). The model then searched again two or three times, the
// main reason right web answers went over their call budget.
func onTopic(q string, hs []hit) bool {
	words := queryWords(q)
	if len(words) == 0 {
		return true
	}
	need := needWords(words)
	for _, h := range hs {
		if hitScore(words, h) >= need {
			return true
		}
	}
	return false
}

// rankHits puts the results that name the most query words first (ties keep the source's order) and leaves out the
// ones that name none.
func rankHits(q string, hs []hit) []hit {
	words := queryWords(q)
	if len(words) == 0 {
		return hs
	}
	type sh struct {
		h hit
		n int
	}
	var keep []sh
	for _, h := range hs {
		if n := hitScore(words, h); n > 0 {
			keep = append(keep, sh{h, n})
		}
	}
	sort.SliceStable(keep, func(i, j int) bool { return keep[i].n > keep[j].n })
	out := make([]hit, len(keep))
	for i, k := range keep {
		out[i] = k.h
	}
	return out
}

// ErrPrivate is returned by FetchText when the page is on a private address and the caller didn't allow it.
var ErrPrivate = errors.New("private address")

// PrivateIP is true for an address on this computer or its network: loopback, private ranges, link-local (cloud
// metadata included), unspecified, multicast and carrier-grade NAT.
func PrivateIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() ||
		ip.IsMulticast() || ip.IsInterfaceLocalMulticast() {
		return true
	}
	if v4 := ip.To4(); v4 != nil && v4[0] == 100 && v4[1]&0xc0 == 64 { // 100.64.0.0/10
		return true
	}
	return false
}

// PrivateHost is true for a host name or address that is, or resolves to, a private address. A name that doesn't
// resolve is not private (the fetch then fails on its own).
func PrivateHost(ctx context.Context, host string) bool {
	h := strings.Trim(strings.ToLower(host), "[]")
	if h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".internal") {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return PrivateIP(ip)
	}
	if !strings.Contains(h, ".") { // a bare name: a machine on this network
		return true
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, h)
	if err != nil {
		return false
	}
	for _, a := range ips {
		if PrivateIP(a.IP) {
			return true
		}
	}
	return false
}

func fetchClient(allowPrivate bool) *http.Client {
	d := &net.Dialer{Timeout: 15 * time.Second}
	if !allowPrivate {
		d.Control = func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			if PrivateIP(net.ParseIP(host)) {
				return fmt.Errorf("%w %s", ErrPrivate, host)
			}
			return nil
		}
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = d.DialContext
	tr.Proxy = nil // a proxy would hide the address the page is really on
	return &http.Client{Timeout: 40 * time.Second, Transport: tr, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 8 {
			return errors.New("too many redirects")
		}
		return nil
	}}
}

// FetchText reads an http(s) page as plain text (HTML turned into text, anything else as it came, up to 6 MB). It
// returns the status, the address it ended on after redirects, its content type and the text.
func FetchText(ctx context.Context, u string, allowPrivate bool) (code int, final, ctype, text string, err error) {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return 0, u, "", "", err
	}
	req.Header.Set("User-Agent", ua)
	resp, err := fetchClient(allowPrivate).Do(req)
	if err != nil {
		return 0, u, "", "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 6<<20))
	body := string(b)
	ctype = resp.Header.Get("Content-Type")
	if binaryType(ctype) {
		return resp.StatusCode, resp.Request.URL.String(), ctype, "", nil
	}
	t := body
	head := strings.ToLower(body[:min(len(body), 2000)])
	if strings.Contains(strings.ToLower(ctype), "html") || strings.Contains(head, "<html") || strings.Contains(body[:min(len(body), 500)], "<!") {
		t = htmlText(body)
	}
	return resp.StatusCode, resp.Request.URL.String(), ctype, t, nil
}

// binaryType is true for a content type that isn't text (an image, a PDF, an archive …).
func binaryType(ct string) bool {
	ct = strings.ToLower(ct)
	if ct == "" || strings.HasPrefix(ct, "text/") || strings.Contains(ct, "html") || strings.Contains(ct, "json") ||
		strings.Contains(ct, "xml") || strings.Contains(ct, "javascript") || strings.Contains(ct, "csv") || strings.Contains(ct, "yaml") {
		return false
	}
	return true
}
