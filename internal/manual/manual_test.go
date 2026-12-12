package manual

import (
	"regexp"
	"strings"
	"testing"
)

func TestPagesLoadAndIndex(t *testing.T) {
	if len(pages) < 10 {
		t.Fatalf("only %d pages", len(pages))
	}
	for _, p := range pages {
		if p.Title == "" || len(p.Sections) == 0 || strings.ContainsAny(p.ID, "0123456789.") {
			t.Fatalf("bad page %+v", p.ID)
		}
	}
	idx := Index()
	if !strings.Contains(idx, "- start: Getting started") || !strings.Contains(idx, "- browser: The browser") {
		t.Fatalf("index: %s", idx)
	}
}

func TestSearchFindsTheRightSection(t *testing.T) {
	for q, want := range map[string]string{
		"where is my API key stored":         "Where keys are stored",
		"close tabs":                         "Tabs",
		"pair my android phone":              "Pairing",
		"what does full access mode do":      "Approval: Ask, Auto, Full access",
		"seek in the mini player":            "The mini player",
		"provider still listed after remove": "A provider stays in the picker after Remove",
	} {
		got := Search(q, 1)
		if !strings.Contains(got, "› "+want+" (") {
			t.Errorf("%q: got %q", q, firstLine(got))
		}
	}
	if Search("the and of", 3) != "" || Search("zzqx", 3) != "" {
		t.Fatal("no words or no match should find nothing")
	}
}

func TestFindAndExtra(t *testing.T) {
	if p, ok := Find("Modes and approvals"); !ok || !strings.Contains(p, "## Shortcuts") {
		t.Fatalf("find by title: %v %q", ok, p)
	}
	live := Parse("tools", "# Tools in this chat\nLive.\n\n## browser_swipe\nSwipes on the page.")
	if _, ok := Find("tools", live); !ok || !strings.Contains(Search("swipe", 1, live), "browser_swipe") {
		t.Fatal("extra pages aren't found")
	}
}

// The guide ships to every user: no service addresses, tokens or secrets.
func TestNoSecretsInTheGuide(t *testing.T) {
	bad := regexp.MustCompile(`(?i)https?://|workers\.dev|admin[_ ]?token|sk-[a-z0-9]|gsk_|AIza|password\s*[:=]`)
	for _, p := range pages {
		if m := bad.FindString(render(p)); m != "" {
			t.Fatalf("page %s has %q", p.ID, m)
		}
	}
}

func firstLine(s string) string { return strings.SplitN(s, "\n", 2)[0] }
