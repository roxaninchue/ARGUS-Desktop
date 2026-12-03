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
	"strings"
	"syscall"
	"time"
)

// WebSearchFacts runs the web_search sources in order and returns the first list of results as plain facts.
func WebSearchFacts(ctx context.Context, q string, n int) string {
	if n <= 0 {
		n = 8
	}
	if n > 20 {
		n = 20
	}
	var fails []string
	for _, s := range pureSources(q) {
		if ctx != nil && ctx.Err() != nil {
			return "Not searched: the turn was stopped."
		}
		code, body, err := searchGet(ctx, s.url(q))
		switch {
		case err != nil:
			fails = append(fails, s.name+": "+shortErr(err))
			continue
		case code >= 300:
			fails = append(fails, fmt.Sprintf("%s: HTTP %d", s.name, code))
			continue
		}
		hs := s.parse(body, n)
		if len(hs) == 0 {
			fails = append(fails, s.name+": no results")
			continue
		}
		if !onTopic(q, hs) {
			fails = append(fails, s.name+": nothing matching the query")
			continue
		}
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
	return "No results: every search source failed from this computer (" + strings.Join(fails, "; ") + ")."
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
	"are": true, "was": true, "release": true, "released": true, "update": true, "updates": true, "best": true, "about": true}

var wordRe = regexp.MustCompile(`[\p{L}\p{N}][\p{L}\p{N}.+#-]*`)

// onTopic is true when at least one result names a word of the query (a word of 2+ letters that isn't a filler).
// A query of fillers only is always on topic.
func onTopic(q string, hs []hit) bool {
	var words []string
	for _, w := range wordRe.FindAllString(strings.ToLower(q), -1) {
		if len(w) >= 2 && !stopWords[w] {
			words = append(words, w)
		}
	}
	if len(words) == 0 {
		return true
	}
	for _, h := range hs {
		t := strings.ToLower(h.Title + " " + h.Snippet + " " + h.Link)
		for _, w := range words {
			if strings.Contains(t, w) {
				return true
			}
		}
	}
	return false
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
