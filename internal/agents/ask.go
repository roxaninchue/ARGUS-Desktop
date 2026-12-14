package agents

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// ask_user, interactive questions (Unreleased). The tool takes either the old shape, {question, choices}, or a card
// of one or more questions, {question?, questions: [{id, prompt, options, allow_free_text}]}. Both reach the UI as
// one Ask: the old shape becomes a single question (id "q1") with its choices as options and a free answer, so every
// card renders the same way. The UI sends back either plain text (an old card, or an old build of the page) or the
// card's answers as JSON; FormatAnswer turns either into the line the agent reads.

// Limits on one card, so a runaway call can't draw a wall of radios.
const (
	MaxAskQuestions = 8
	MaxAskOptions   = 12
)

// AskOption is one choice under a question. Description is an optional second line.
type AskOption struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// AskQuestion is one question on the card.
type AskQuestion struct {
	ID            string      `json:"id"`
	Prompt        string      `json:"prompt"`
	Options       []AskOption `json:"options"`
	AllowFreeText bool        `json:"allow_free_text"`
}

// Ask is one ask_user call, normalised.
type Ask struct {
	Title     string        // the call's question when it also sends questions: a heading over the card
	Questions []AskQuestion // always at least one after ParseAsk
	Legacy    bool          // the call used the old {question, choices} shape: the answer reads as it always did
}

// askToolDesc is ask_user's description for a sub-agent, a browser task or a bot: the card is the task's own.
const askToolDesc = "Show the user a question on this task's card and wait for their answer. Approvals for commands and file changes show on the card by themselves. " +
	"For one plain question send question (and choices to offer). To ask several things at once (\"What color? What size?\") send them all in questions: " +
	"they show as one card with one Submit, and the answer maps each question id to the option picked or the text typed."

// AskTool lets a sub-agent ask the user a question (shown on its card): one plain question, or a card of several.
func AskTool() llm.Tool { return AskToolWith(askToolDesc) }

// AskToolWith is ask_user with another description (the main chat's card sits in the conversation, not on a task's
// card); the schema, and so ParseAsk and FormatAnswer, are the same for every asker.
func AskToolWith(desc string) llm.Tool {
	option := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"label":       str("The option as the user sees it, a few words."),
			"description": str("Optional: one short line under the label."),
		},
		"required": []string{"label"},
	}
	question := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"id":     str("Short id for this question, e.g. color. The answer comes back under it."),
			"prompt": str("The question itself."),
			"options": map[string]any{"type": "array", "items": option,
				"description": "Choices to pick one from (radio buttons). Omit for a question that only takes a typed answer."},
			"allow_free_text": map[string]any{"type": "boolean",
				"description": "Show a \"type your own answer\" field beside the options. Default true; false makes the user pick an option."},
		},
		"required": []string{"prompt"},
	}
	return tool("ask_user", desc,
		map[string]any{
			"question":  str("The question. With questions, an optional heading over them."),
			"choices":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Short answers to offer for question (optional)."},
			"questions": map[string]any{"type": "array", "items": question, "description": "Optional: one or more questions shown together on one card with one Submit."},
		})
}

// ParseAsk reads ask_user's arguments. It is forgiving about shapes models send (options as plain strings, questions
// as a JSON string, "question"/"text" for prompt, "choices" for options) and returns an error to show the model when
// there is nothing to ask.
func ParseAsk(raw string) (Ask, error) {
	var in struct {
		Question  string          `json:"question"`
		Choices   json.RawMessage `json:"choices"`
		Questions json.RawMessage `json:"questions"`
	}
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &in); err != nil {
			return Ask{}, fmt.Errorf("the arguments weren't valid JSON; call it again with a JSON object")
		}
	}
	qs, err := parseQuestions(in.Questions)
	if err != nil {
		return Ask{}, err
	}
	title := strings.TrimSpace(in.Question)
	if len(qs) == 0 {
		if title == "" {
			return Ask{}, fmt.Errorf("write the question")
		}
		return Ask{Questions: []AskQuestion{{ID: "q1", Prompt: title, Options: parseOptions(in.Choices), AllowFreeText: true}}, Legacy: true}, nil
	}
	if len(qs) > MaxAskQuestions {
		return Ask{}, fmt.Errorf("at most %d questions fit on one card; ask the most important ones first", MaxAskQuestions)
	}
	return Ask{Title: title, Questions: qs}, nil
}

func parseQuestions(raw json.RawMessage) ([]AskQuestion, error) {
	raw = unquoteJSON(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var items []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("questions must be a list of objects, each with a prompt")
	}
	var out []AskQuestion
	seen := map[string]bool{}
	for i, it := range items {
		q := AskQuestion{AllowFreeText: true}
		q.Prompt = firstString(it, "prompt", "question", "text", "label")
		if q.Prompt == "" {
			return nil, fmt.Errorf("question %d has no prompt", i+1)
		}
		q.ID = cleanAskID(firstString(it, "id", "key", "name"))
		if q.ID == "" || seen[q.ID] {
			for n := i + 1; q.ID == "" || seen[q.ID]; n++ {
				q.ID = "q" + strconv.Itoa(n)
			}
		}
		seen[q.ID] = true
		opts := it["options"]
		if len(opts) == 0 {
			opts = it["choices"]
		}
		q.Options = parseOptions(opts)
		if b, ok := it["allow_free_text"]; ok {
			var v bool
			if json.Unmarshal(b, &v) == nil {
				q.AllowFreeText = v
			} else if s := strings.ToLower(strings.Trim(string(b), `" `)); s == "false" || s == "no" || s == "0" {
				q.AllowFreeText = false
			}
		}
		if len(q.Options) == 0 {
			q.AllowFreeText = true // nothing to pick: the user has to be able to type
		}
		out = append(out, q)
	}
	return out, nil
}

// parseOptions takes ["Red","Blue"] or [{"label":"Red","description":"…"}], drops blanks and repeats, and caps the list.
func parseOptions(raw json.RawMessage) []AskOption {
	raw = unquoteJSON(raw)
	if len(raw) == 0 {
		return nil
	}
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil {
		return nil
	}
	var out []AskOption
	seen := map[string]bool{}
	for _, it := range items {
		var o AskOption
		var s string
		if json.Unmarshal(it, &s) == nil {
			o.Label = s
		} else {
			var m map[string]json.RawMessage
			if json.Unmarshal(it, &m) != nil {
				continue
			}
			o.Label = firstString(m, "label", "text", "value", "title")
			o.Description = firstString(m, "description", "detail", "hint")
		}
		o.Label = strings.TrimSpace(o.Label)
		o.Description = strings.TrimSpace(o.Description)
		k := strings.ToLower(o.Label)
		if o.Label == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, o)
		if len(out) == MaxAskOptions {
			break
		}
	}
	return out
}

// unquoteJSON turns a JSON string holding JSON ("[{...}]") into that JSON; anything else is returned as it is.
func unquoteJSON(raw json.RawMessage) json.RawMessage {
	t := strings.TrimSpace(string(raw))
	if strings.HasPrefix(t, `"`) {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			if s = strings.TrimSpace(s); strings.HasPrefix(s, "[") {
				return json.RawMessage(s)
			}
			return nil
		}
	}
	return raw
}

func firstString(m map[string]json.RawMessage, keys ...string) string {
	for _, k := range keys {
		var s string
		if b, ok := m[k]; ok && json.Unmarshal(b, &s) == nil && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

// cleanAskID keeps an id short and safe to show and to send back: letters, digits, - and _.
func cleanAskID(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		case r == ' ' || r == '.':
			b.WriteByte('_')
		}
		if b.Len() >= 40 {
			break
		}
	}
	return b.String()
}

// Event is what the UI gets: the old fields (question, choices) so an older page still shows something sensible,
// plus the card itself.
func (k Ask) Event() map[string]any {
	q := k.Title
	if q == "" {
		q = k.Questions[0].Prompt
	}
	var choices []string
	if len(k.Questions) == 1 {
		for _, o := range k.Questions[0].Options {
			choices = append(choices, o.Label)
		}
	}
	return map[string]any{"question": q, "choices": choices, "title": k.Title, "questions": k.Questions}
}

// Summary is one line for a notification: the title, or the prompts joined.
func (k Ask) Summary() string {
	if k.Title != "" {
		return k.Title
	}
	var p []string
	for _, q := range k.Questions {
		p = append(p, q.Prompt)
	}
	return strings.Join(p, " ")
}

// AskAnswer is one answer as the card sends it: the option picked (Choice) or the text typed (Text).
type AskAnswer struct {
	ID     string `json:"id"`
	Choice string `json:"choice,omitempty"`
	Text   string `json:"text,omitempty"`
}

// FormatAnswer is the result the agent reads. A legacy ask answered in plain text reads exactly as before ("The user
// answered: …"). A card's JSON answers ({"answers":[{id, choice|text}]}) become one line per question naming its id,
// its prompt and whether the user picked an option or typed their own answer. Anything that isn't the card's JSON is
// taken as the user's typed answer to the first question.
func (k Ask) FormatAnswer(reply string) string {
	reply = strings.TrimSpace(reply)
	got, structured := parseAnswers(reply)
	if !structured {
		got = map[string]AskAnswer{}
		if len(k.Questions) > 0 && reply != "" {
			got[k.Questions[0].ID] = AskAnswer{ID: k.Questions[0].ID, Text: reply}
		}
	}
	if k.Legacy && len(k.Questions) == 1 {
		a := got[k.Questions[0].ID]
		v := a.Choice
		if v == "" {
			v = a.Text
		}
		if !structured {
			v = reply
		}
		return "The user answered: " + v
	}
	var b strings.Builder
	if len(k.Questions) == 1 {
		b.WriteString("The user answered the question:")
	} else {
		fmt.Fprintf(&b, "The user answered %d questions:", len(k.Questions))
	}
	for _, q := range k.Questions {
		fmt.Fprintf(&b, "\n- %s (%q): %s", q.ID, q.Prompt, describeAnswer(q, got[q.ID]))
	}
	return b.String()
}

func describeAnswer(q AskQuestion, a AskAnswer) string {
	choice, text := strings.TrimSpace(a.Choice), strings.TrimSpace(a.Text)
	if choice != "" {
		for _, o := range q.Options {
			if strings.EqualFold(o.Label, choice) {
				return fmt.Sprintf("chose option %q", o.Label)
			}
		}
		text = choice // not one of the options: say it is the user's own words, never that they picked it
	}
	if text != "" {
		return fmt.Sprintf("typed their own answer %q", text)
	}
	return "no answer"
}

// parseAnswers reads the card's reply. ok is false when the reply isn't the card's JSON.
func parseAnswers(reply string) (map[string]AskAnswer, bool) {
	if !strings.HasPrefix(reply, "{") {
		return nil, false
	}
	var in struct {
		Answers []AskAnswer `json:"answers"`
	}
	if json.Unmarshal([]byte(reply), &in) != nil || in.Answers == nil {
		return nil, false
	}
	out := map[string]AskAnswer{}
	for _, a := range in.Answers {
		out[a.ID] = a
	}
	return out, true
}
