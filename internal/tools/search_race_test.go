package tools

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

const raceRSS = `<rss><channel><item><title>golang/go license</title><link>https://example.com/%s</link><description>BSD</description></item></channel></rss>`

func raceFake(t *testing.T, delay map[string]time.Duration, fail map[string]bool) {
	old := searchGet
	t.Cleanup(func() { searchGet = old })
	searchGet = func(ctx context.Context, u string) (int, string, error) {
		host := u[strings.Index(u, "//")+2:]
		host = host[:strings.Index(host, "/")]
		select {
		case <-time.After(delay[host]):
		case <-ctx.Done():
			return 0, "", ctx.Err()
		}
		if fail[host] {
			return 0, "", errors.New("timeout")
		}
		if strings.Contains(host, "duckduckgo") {
			body := `<a class="result__a" href="https://example.com/ddg">golang/go license</a> <a class="result__snippet">BSD</a>`
			if strings.HasPrefix(host, "lite") {
				body = `<a href="https://example.com/lite" class='result-link'>golang/go license</a> <td class='result-snippet'>BSD</td>`
			}
			return 200, body, nil
		}
		return 200, strings.Replace(raceRSS, "%s", host, 1), nil
	}
}

// A dead first source no longer costs its timeout: the search takes as long as the fastest good source.
func TestSearchRaceSkipsSlowSource(t *testing.T) {
	raceFake(t, map[string]time.Duration{"html.duckduckgo.com": 3 * time.Second, "lite.duckduckgo.com": 3 * time.Second}, map[string]bool{"html.duckduckgo.com": true, "lite.duckduckgo.com": true})
	start := time.Now()
	got := WebSearchFacts(context.Background(), "golang go license", 5)
	if el := time.Since(start); el > time.Second {
		t.Fatalf("took %v", el)
	}
	if !strings.Contains(got, "from Bing") {
		t.Fatalf("want Bing: %s", got)
	}
}

// A more preferred source that answers within the grace wins over a faster one.
func TestSearchRacePrefersWithinGrace(t *testing.T) {
	raceFake(t, map[string]time.Duration{"html.duckduckgo.com": 150 * time.Millisecond}, nil)
	got := WebSearchFacts(context.Background(), "golang go license", 5)
	if !strings.Contains(got, "from DuckDuckGo for") {
		t.Fatalf("want DuckDuckGo: %s", got)
	}
}

// When every source fails, the result says why each failed.
func TestSearchRaceAllFail(t *testing.T) {
	raceFake(t, nil, map[string]bool{"html.duckduckgo.com": true, "www.bing.com": true, "lite.duckduckgo.com": true, "news.google.com": true})
	got := WebSearchFacts(context.Background(), "golang go license", 5)
	for _, w := range []string{"No results", "DuckDuckGo: ", "Bing: ", "Google News: "} {
		if !strings.Contains(got, w) {
			t.Fatalf("missing %q: %s", w, got)
		}
	}
}

// Stop ends a search at once.
func TestSearchRaceStop(t *testing.T) {
	raceFake(t, map[string]time.Duration{"html.duckduckgo.com": 5 * time.Second, "www.bing.com": 5 * time.Second, "lite.duckduckgo.com": 5 * time.Second, "news.google.com": 5 * time.Second}, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	got := WebSearchFacts(ctx, "golang go license", 5)
	if time.Since(start) > time.Second || !strings.Contains(got, "stopped") {
		t.Fatalf("%v %s", time.Since(start), got)
	}
}
