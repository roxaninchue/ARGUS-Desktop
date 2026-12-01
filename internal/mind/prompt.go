package mind

import (
	"encoding/json"
	"fmt"
	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"strings"
)

// ---------- shared prompt text (mirrored by Argus Android; see plan-one-mind.md) ----------

// MindRule goes in every system prompt.
const MindRule = `ONE MIND
- This is one continuous conversation with the user; there are no separate chats. What you know lives in the memory table and the journal, not in this prompt.
- WHAT YOU KNOW (below) is only the pinned core and an index of subjects. Before answering anything about the user, their people, projects, plans or past conversations, call memory_search (and search_chat for exact earlier words). Never ask the user to repeat something you could look up.
- Saving is automatic: after every turn what lasts is saved for you. Call memory_save only when the user asks you to remember something; one line, their own conditions kept exactly. When a saved line changed, memory_update it (never keep two versions). When the user asks you to forget something, call forget and say what was removed; never save a note about forgetting.
- Never save procedure, one-off values (prices, counts, codes) or secrets. How the user wants this one answer done ("leave out the refund") is not a preference unless they say it lasts.
- Who said it matters. Only the user's own words are "you said / you asked / you flagged". A line that is your own earlier finding or claim ("` + brand.NAME + ` said…", "` + brand.NAME + ` found…") is yours: say "I said earlier…", and check it before you build on it.
- Use a memory only when it bears on the task in front of you. Notes about another project or job (a design, an event, another folder) stay out of this one unless the user brings them in.`

// LookupRule is added when the context ladder dropped the history (level Lookup).
const LookupRule = `CONTEXT RESET: earlier turns are NOT in this prompt. You don't remember them; look them up. Use memory_search for facts, preferences and decisions, and search_chat / read_turn for exact earlier words, before you answer. Don't guess and don't ask the user to repeat.`

// ExtractPrompt is the cheap after-turn pass and the idle review. 0.27.2 (Mark's live test, 1 Dec
// 2026: 96 lines from 42 turns, 21 of them "vegetarian"): EXISTING carries ids, a line that is
// already there in other words is skipped, a correction names the line it replaces, a forget
// request deletes, and the bad saves the test found are written out as examples.
const ExtractPrompt = `You maintain the user's memory for ` + brand.NAME + `. From the conversation below, list only what is NEW and worth remembering for months: profile facts (name, work, where they live), standing preferences (with every condition the user attached), people in their life and who they are to them, project state with a lasting goal or deadline, decisions and why.
EXISTING is what is already saved, each with its [id]. Before adding a line, check EXISTING:
- Already there, even in other words ("vegetarian" = "doesn't eat meat" = "no meat for me"): skip it. Most turns add nothing: answer [] then.
- It changed or the user corrected it ("she moved to Kitwe", "scrap the bullets, short paragraphs"): write the new line with "replaces": <id of the old line>. Never keep the old and the new.
- The user asks you to forget something: answer {"forget": <id>} for every EXISTING line about it, and save nothing about the request itself.
Never save:
- the user's message copied word for word, a question they asked, or what they asked for this one time (A request is not a preference.) ("just the code this time", "make it shorter") unless they say it lasts ("always", "from now on");
- one-off values: invoice or order numbers, totals, prices, counts, codes, what is in their kitchen today;
- hypotheticals ("if I were vegan…") or what something is NOT ("not vegan");
- other people's business the user only passed on (a neighbour's snake);
- ` + brand.NAME + `'s own offers, plans or next steps ("will apply the fix once…", "can draft a checklist"); an ` + brand.NAME + ` finding only when it matters later, written "` + brand.NAME + ` found …";
- procedure, small talk, secrets.
Keep who said it: only what the USER said is the user's; ` + brand.NAME + `'s claims are written "` + brand.NAME + ` said/found …". The user is "user" (subject "user"), never a third person, whatever name they go by. A quote of someone else ("Thandi always says 'I hate mornings'") is about that person. Subject = the person or thing the line is about ("user", "Lina", "Kazi invoicing tool"), never a chat topic title. Write lines no broader or firmer than the user said; mark inferences "(inferred)".
Answer ONLY a JSON array, [] when nothing: [{"kind":"profile|preference|person|project|decision|fact","subject":"who or what","text":"one line","replaces":<id or omit>}, {"forget":<id>}]`

// ---------- the context ladder ----------

// Level is how much history goes into the prompt.
type Level int

const (
	Recent  Level = iota // the recent turns word for word
	Summary              // rolling summary + recent turns (long-chat engine), at 60% of context
	Lookup               // pinned core + memory index + the last few turns; the agent looks up the rest
)

func (l Level) String() string { return [...]string{"recent", "summary", "lookup"}[l] }

// LookupTail is how many messages stay word for word at level Lookup.
const LookupTail = 6

// Ladder picks the level: history under budget → Recent; over it → Summary; when the
// summary plus the recent tail would itself pass the hard limit (90% of the context
// window), or summarising failed → Lookup.
func Ladder(historyTokens, summaryTokens, tailTokens, budget, window int, summaryErr bool) Level {
	if summaryErr {
		return Lookup
	}
	if historyTokens <= budget {
		return Recent
	}
	hard := window * 9 / 10
	if window <= 0 || hard < budget {
		hard = budget * 3 / 2
	}
	if summaryTokens+tailTokens > hard {
		return Lookup
	}
	return Summary
}

// ---------- prompt block ----------

// Block is the WHAT YOU KNOW section: the pinned core and the subject index.
func Block(core []Memory, index map[string][]string) string {
	var b strings.Builder
	b.WriteString("\nWHAT YOU KNOW (pinned core; memory_search for the rest)\n")
	if len(core) == 0 {
		b.WriteString("- (nothing pinned yet)\n")
	}
	for _, m := range core {
		fmt.Fprintf(&b, "- [%s] %s: %s\n", m.Kind, m.Subject, m.Text)
	}
	if len(index) > 0 {
		b.WriteString("MEMORY INDEX (subjects you have notes on; look them up)\n")
		for _, k := range Kinds {
			if l := index[k]; len(l) > 0 {
				fmt.Fprintf(&b, "- %s: %s\n", k, strings.Join(l, ", "))
			}
		}
	}
	return b.String()
}

// ParseExtract reads the model's JSON array (tolerating code fences and prose around it).
// Entries may carry "replaces": id (a correction) or be {"forget": id}.
func ParseExtract(s string) []Memory {
	i, j := strings.Index(s, "["), strings.LastIndex(s, "]")
	if i < 0 || j <= i {
		return nil
	}
	var raw []struct {
		Kind, Subject, Text, Related string
		Replaces                     any `json:"replaces"`
		Forget                       any `json:"forget"`
	}
	if json.Unmarshal([]byte(s[i:j+1]), &raw) != nil {
		return nil
	}
	var out []Memory
	for _, r := range raw {
		if id := anyID(r.Forget); id > 0 {
			out = append(out, Memory{Forget: id})
			continue
		}
		if strings.TrimSpace(r.Text) == "" {
			continue
		}
		out = append(out, Memory{Kind: NormKind(r.Kind), Subject: r.Subject, Text: r.Text, Related: r.Related, Replaces: anyID(r.Replaces)})
	}
	return out
}

// anyID reads 12, "12" or "#12".
func anyID(v any) int64 {
	switch x := v.(type) {
	case float64:
		return int64(x)
	case string:
		var n int64
		if _, err := fmt.Sscanf(strings.TrimPrefix(strings.TrimSpace(x), "#"), "%d", &n); err == nil {
			return n
		}
	}
	return 0
}

// Transcript renders journal turns for the review prompt.
func Transcript(ts []Turn) string {
	var b strings.Builder
	for _, t := range ts {
		c := t.Content
		if len(c) > 2000 {
			c = c[:2000] + " …"
		}
		fmt.Fprintf(&b, "[%d %s] %s\n", t.ID, t.Role, c)
	}
	return b.String()
}
