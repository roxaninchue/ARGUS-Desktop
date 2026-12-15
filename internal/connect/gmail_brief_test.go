package connect

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// A fixed inbox: one gmail_search call returns what an email brief needs (2026-12-15 review, item 7): the inbox's
// unread count, each email's time on the user's clock, its unread/important/category flags, and how to brief from it.
func TestGmailSearchIsBriefReady(t *testing.T) {
	zone := time.FixedZone("CAT", 2*3600)
	now := time.Date(2026, 12, 15, 15, 0, 0, 0, zone)
	ms := func(t time.Time) string { return fmt.Sprint(t.UnixMilli()) }
	inbox := map[string]string{
		"m1": `{"id":"m1","labelIds":["INBOX","UNREAD","IMPORTANT"],"internalDate":"` + ms(time.Date(2026, 12, 15, 7, 12, 0, 0, time.UTC)) + `","snippet":"Can you confirm by 5 pm?",
		  "payload":{"headers":[{"name":"From","value":"Project Lead <lead@example.com>"},{"name":"Subject","value":"Contract sign-off today"},{"name":"Date","value":"Tue, 15 Dec 2026 07:12:00 +0000"}]}}`,
		"m2": `{"id":"m2","labelIds":["INBOX","UNREAD","CATEGORY_UPDATES"],"internalDate":"` + ms(time.Date(2026, 12, 14, 16, 40, 0, 0, time.UTC)) + `","snippet":"Your statement is ready",
		  "payload":{"headers":[{"name":"From","value":"Example Bank <no-reply@bank.example>"},{"name":"Subject","value":"December statement"}]}}`,
		"m3": `{"id":"m3","labelIds":["INBOX","CATEGORY_PROMOTIONS"],"internalDate":"` + ms(time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)) + `","snippet":"40% off this weekend",
		  "payload":{"headers":[{"name":"From","value":"Shop <deals@shop.example>"},{"name":"Subject","value":"Weekend sale"}]}}`,
		"m4": `{"id":"m4","labelIds":["INBOX","STARRED"],"snippet":"Minutes attached",
		  "payload":{"headers":[{"name":"From","value":"Club <club@example.org>"},{"name":"Subject","value":"AGM minutes"},{"name":"Date","value":"Mon, 3 Nov 2025 10:00:00 +0000"}]}}`,
	}
	var mu inFlight
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/gmail/v1/users/me/messages":
			if r.URL.Query().Get("q") != "in:inbox newer_than:60d" {
				w.WriteHeader(400)
				return
			}
			io.WriteString(w, `{"messages":[{"id":"m1"},{"id":"m2"},{"id":"m3"},{"id":"m4"}]}`)
		case r.URL.Path == "/gmail/v1/users/me/labels/INBOX":
			io.WriteString(w, `{"id":"INBOX","messagesUnread":14}`)
		case strings.HasPrefix(r.URL.Path, "/gmail/v1/users/me/messages/"):
			mu.inc()
			time.Sleep(30 * time.Millisecond) // a real read takes a while: the four run together, not one after another
			mu.dec()
			io.WriteString(w, inbox[strings.TrimPrefix(r.URL.Path, "/gmail/v1/users/me/messages/")])
		default:
			w.WriteHeader(404)
		}
	}))
	defer api.Close()
	oldAPI, oldClock := gmailAPI, mailClock
	gmailAPI, mailClock = api.URL+"/gmail/v1/users/me", func() time.Time { return now }
	defer func() { gmailAPI, mailClock = oldAPI, oldClock }()

	rec := &recorder{}
	m := NewWith(t.TempDir(), &MemSecrets{}, rec.host(), Catalog, BuiltinTools())
	_ = m.Store().SetToken("google", &Token{AccessToken: "x"})
	_ = m.Store().Update("google", func(s *ConnState) { s.Connected = true; s.Scopes = []string{gScope + "gmail.readonly"} })
	out := m.Run(context.Background(), "gmail_search", `{"query":"in:inbox newer_than:60d"}`)

	for _, want := range []string{
		"Inbox: 14 unread.",
		"4 emails, 2 unread, newest first. Times are the user's local time (now Tue 15 Dec 15:00 CAT).",
		"[m1] today 09:12 · unread, important · Project Lead <lead@example.com> · Contract sign-off today",
		"[m2] yesterday 18:40 · unread, updates · Example Bank",
		"[m3] Sat 10:00 · promotions · Shop",
		"[m4] 3 Nov 2025 · starred · Club", // no internalDate: the Date header, with the year
		"open with the unread count; group what needs the user by urgency",
		"end with one next step",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "+0000") || strings.Contains(out, "07:12") {
		t.Errorf("times must be the user's, never the header's UTC:\n%s", out)
	}
	if i1, i4 := strings.Index(out, "[m1]"), strings.Index(out, "[m4]"); i1 < 0 || i4 < i1 {
		t.Errorf("parallel reads keep Gmail's order:\n%s", out)
	}
	if mu.max < 2 {
		t.Errorf("the message reads ran one after another (at most %d at once)", mu.max)
	}

	// Nothing matched: the count still answers "anything new?", and no brief guide for an empty result.
	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/labels/INBOX") {
			io.WriteString(w, `{"messagesUnread":0}`)
			return
		}
		io.WriteString(w, `{}`)
	}))
	defer empty.Close()
	gmailAPI = empty.URL
	if out := m.Run(context.Background(), "gmail_search", `{"query":"is:unread"}`); !strings.Contains(out, "Inbox: 0 unread.") || !strings.Contains(out, "No emails matched.") || strings.Contains(out, "inbox brief") {
		t.Errorf("empty search: %q", out)
	}
}

// inFlight counts the reads running at once.
type inFlight struct {
	mu       sync.Mutex
	cur, max int
}

func (c *inFlight) inc() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cur++
	if c.cur > c.max {
		c.max = c.cur
	}
}

func (c *inFlight) dec() { c.mu.Lock(); c.cur--; c.mu.Unlock() }

// A gateway Gmail read gets the same brief guide, plus the ask to convert its UTC times; other gateway calls don't.
func TestHubMailNote(t *testing.T) {
	old := mailClock
	mailClock = func() time.Time { return time.Date(2026, 12, 15, 15, 0, 0, 0, time.FixedZone("CAT", 2*3600)) }
	defer func() { mailClock = old }()
	for _, tool := range []string{"list_messages", "gmail_list_messages", "search_emails", "fetch_emails", "list_threads"} {
		if n := hubMailNote("gmail", tool); !strings.Contains(n, "user's local time (now Tue 15 Dec 15:00 CAT)") || !strings.Contains(n, gmailBrief) {
			t.Errorf("%s: %q", tool, n)
		}
	}
	for _, c := range [][2]string{{"gmail", "send_email"}, {"gmail", "create_draft"}, {"github", "list_messages"}, {"slack", "search_messages"}} {
		if n := hubMailNote(c[0], c[1]); n != "" {
			t.Errorf("%s %s should carry no mail note: %q", c[0], c[1], n)
		}
	}
}
