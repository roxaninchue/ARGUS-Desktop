package main

// Past chats through recall (12 Dec 2026, the owner: asked "Can you read past chats?", Argus said "Not directly — I
// can't open another chat's conversation", then "Let's add it"). No new schema, so the turn sends nothing more:
// recall takes chats=true to list or search past chats (titles, dates, ids, a matching line) and chat=<id> to read
// one, a page of messages at a time. Private chats are never listed, searched or read, and the chat asking isn't
// listed (it's already in context).

import (
	"fmt"
	"sort"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

const (
	pastChatsList  = 12   // chats a list or a search returns
	pastChatPage   = 20   // messages read_chat returns per page
	pastChatMsgMax = 1500 // characters of one message in a read
	pastChatSnip   = 160
)

// pastChat is one chat file as recall shows it.
type pastChat struct {
	ID, Title, Project, When string
	Msgs                     []llm.Message
}

// pastChatsAll reads every chat file but private ones and the one asking, newest first.
func (a *App) pastChatsAll(self string) []pastChat {
	names := map[string]string{}
	for _, p := range a.projectsQuick() {
		names[p[0]] = p[1]
	}
	var out []pastChat
	for _, c := range allConvFiles() {
		if c.ID == "" || c.ID == self || isPrivate(c.ID) || designOf(c.ID) != "" {
			continue
		}
		t := c.Title
		if tm, ok := getTitle(c.ID); ok && strings.TrimSpace(tm.Title) != "" {
			t = tm.Title
		}
		if strings.TrimSpace(t) == "" {
			for _, m := range c.Messages {
				if m.Role == "user" && strings.TrimSpace(m.Content) != "" {
					t = pastClip(m.Content, 60)
					break
				}
			}
		}
		out = append(out, pastChat{ID: c.ID, Title: firstNonEmpty(t, "Untitled"), Project: names[c.Project], When: c.Updated.Format("2 Jan 2006 15:04"), Msgs: c.Messages})
	}
	return out
}

func pastClip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func (p pastChat) head() string {
	where := ""
	if p.Project != "" {
		where = ", project " + p.Project
	}
	return fmt.Sprintf("%s — %q (%s%s, %d messages)", p.ID, p.Title, p.When, where, len(p.Msgs))
}

// pastChatsRun answers recall with chats=true or chat=<id>.
func (a *App) pastChatsRun(self string, m map[string]any) string {
	if isPrivate(self) {
		return "Not run: this is a private chat, so other chats aren't opened from it."
	}
	all := a.pastChatsAll(self)
	if id, _ := m["chat"].(string); strings.TrimSpace(id) != "" {
		id = strings.TrimSpace(id)
		for _, p := range all {
			if p.ID == id {
				from := 0
				if v, ok := anyInt(m["from"]); ok && v > 0 {
					from = v
				}
				return pastChatRead(p, from)
			}
		}
		return "No past chat with id " + id + ". recall with chats=true lists them."
	}
	q, _ := m["query"].(string)
	q = strings.ToLower(strings.TrimSpace(q))
	n := pastChatsList
	if v, ok := anyInt(m["limit"]); ok && v > 0 {
		n = min(v, 40)
	}
	var b strings.Builder
	if q == "" {
		if len(all) == 0 {
			return "No past chats yet."
		}
		fmt.Fprintf(&b, "%d past chats, newest first:\n", len(all))
		for i, p := range all {
			if i == n {
				fmt.Fprintf(&b, "… and %d older (limit to see more).\n", len(all)-n)
				break
			}
			b.WriteString(p.head() + "\n")
		}
		b.WriteString("recall {chat: id} reads one.")
		return b.String()
	}
	words := strings.Fields(q)
	type hit struct {
		p     pastChat
		score int
		snip  string
	}
	var hits []hit
	for _, p := range all {
		score, snip := 0, ""
		title := strings.ToLower(p.Title)
		for _, w := range words {
			if strings.Contains(title, w) {
				score += 3
			}
		}
		for _, msg := range p.Msgs {
			if (msg.Role != "user" && msg.Role != "assistant") || msg.Content == "" {
				continue
			}
			low := strings.ToLower(msg.Content)
			k := 0
			for _, w := range words {
				if strings.Contains(low, w) {
					k++
				}
			}
			if k > 0 {
				score += k
				if snip == "" || k == len(words) {
					i := strings.Index(low, words[0])
					if i < 0 {
						i = 0
					}
					st := max(0, i-60)
					for st > 0 && st < len(msg.Content) && (msg.Content[st]&0xC0) == 0x80 {
						st--
					}
					snip = msg.Role + ": " + pastClip(msg.Content[st:], pastChatSnip)
				}
			}
		}
		if score > 0 {
			hits = append(hits, hit{p, score, snip})
		}
	}
	if len(hits) == 0 {
		return "No past chat mentions that. Try other words, or recall without chats for saved memory."
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	fmt.Fprintf(&b, "%d past chats match:\n", len(hits))
	for i, h := range hits {
		if i == n {
			break
		}
		b.WriteString(h.p.head() + "\n")
		if h.snip != "" {
			b.WriteString("  " + h.snip + "\n")
		}
	}
	b.WriteString("recall {chat: id} reads one.")
	return b.String()
}

// pastChatRead is a page of one chat: the user's and Argus's words, tools left out.
func pastChatRead(p pastChat, from int) string {
	var msgs []llm.Message
	for _, m := range p.Msgs {
		if (m.Role == "user" || m.Role == "assistant") && strings.TrimSpace(m.Content) != "" {
			msgs = append(msgs, m)
		}
	}
	var b strings.Builder
	b.WriteString(p.head() + "\n")
	if from >= len(msgs) {
		fmt.Fprintf(&b, "No messages from %d (it has %d).", from, len(msgs))
		return b.String()
	}
	end := min(len(msgs), from+pastChatPage)
	for i := from; i < end; i++ {
		c := strings.TrimSpace(msgs[i].Content)
		if r := []rune(c); len(r) > pastChatMsgMax {
			c = string(r[:pastChatMsgMax]) + "… (cut)"
		}
		who := "User"
		if msgs[i].Role == "assistant" {
			who = "Argus"
		}
		fmt.Fprintf(&b, "[%d] %s: %s\n", i, who, c)
	}
	if end < len(msgs) {
		fmt.Fprintf(&b, "Messages %d-%d of %d. recall {chat: %q, from: %d} for the next page.", from, end-1, len(msgs), p.ID, end)
	} else {
		fmt.Fprintf(&b, "End of chat (%d messages).", len(msgs))
	}
	return b.String()
}
