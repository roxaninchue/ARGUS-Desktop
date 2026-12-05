package tools

import (
	"strings"
	"testing"
)

// 0.37.0: Google News comes first only for a news query; "latest Go release" goes to DuckDuckGo first.
func TestPureSourcesOrder(t *testing.T) {
	for q, first := range map[string]string{"latest Go release": "DuckDuckGo", "current price of copper": "DuckDuckGo",
		"Zambia news today": "Google News", "breaking headlines": "Google News"} {
		if got := pureSources(q)[0].name; got != first {
			t.Errorf("%q: %s first, want %s", q, got, first)
		}
	}
}

// A result list that names none of the query's words is skipped for the next source.
func TestOnTopic(t *testing.T) {
	off := []hit{{Title: "House passes Epstein records bill", Snippet: "PBS"}}
	on := []hit{{Title: "Release History - The Go Programming Language", Link: "https://go.dev/doc/devel/release"}}
	if onTopic("latest Golang release", off) || !onTopic("latest Golang release", []hit{{Title: "golang 1.26"}}) || !onTopic("go release", on) {
		t.Fatal("onTopic")
	}
	if !onTopic("latest news today", off) {
		t.Fatal("fillers only are on topic")
	}
}

// 0.37.0: a <header> isn't a <head>, and one element's removal ends at its own closing tag.
func TestHTMLTextKeepsBodyAfterHeader(t *testing.T) {
	page := `<html><head><title>R</title><style>x{}</style></head><body><header class="h"><svg><path/></svg>Menu</header>` +
		`<main><h2>go1.27.0 (released 2026-08-19)</h2><script>var a="</svg>"</script><p>Body text</p></main></body></html>`
	got := htmlText(page)
	for _, want := range []string{"R", "Menu", "go1.27.0 (released 2026-08-19)", "Body text"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q: %q", want, got)
		}
	}
	if strings.Contains(got, "x{}") || strings.Contains(got, "var a") {
		t.Fatalf("kept script/style: %q", got)
	}
}

// 5 Dec 2026: a list whose results each share only one word with the query is not an answer (Bing RSS: Apache
// Pizza for "apache/kafka GitHub repository license"), and the results that name the most words come first.
func TestOnTopicNeedsHalfTheWords(t *testing.T) {
	q := "apache/kafka GitHub repository license"
	junk := []hit{{Title: "Apache Pizza. Pizza Delivery & Takeaway Stores", Link: "https://www.apache.ie/"}, {Title: "GitHub · Change is constant", Link: "https://github.com/"}}
	if onTopic(q, junk) {
		t.Fatal("junk passed")
	}
	good := append(junk, hit{Title: "GitHub - apache/kafka: Mirror of Apache Kafka", Link: "https://github.com/apache/kafka"})
	if !onTopic(q, good) {
		t.Fatal("good list failed")
	}
	r := rankHits(q, good)
	if len(r) != 3 || r[0].Link != "https://github.com/apache/kafka" {
		t.Fatalf("rank: %+v", r)
	}
	if onTopic("USD to EUR exchange rate today", []hit{{Title: "BBC News - Breaking news", Snippet: "today's top stories"}}) {
		t.Fatal("fillers matched")
	}
	if rankHits("USD EUR", []hit{{Title: "Weather"}, {Title: "USD/EUR rate"}})[0].Title != "USD/EUR rate" || len(rankHits("USD EUR", []hit{{Title: "Weather"}, {Title: "USD/EUR rate"}})) != 1 {
		t.Fatal("zero-word results kept")
	}
}
