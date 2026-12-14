package agents

import (
	"encoding/json"
	"strings"
	"testing"
)

// Interactive questions (Unreleased): ask_user takes the old {question, choices} or a card of questions.

func TestAskToolSchemaKeepsQuestionAndAddsQuestions(t *testing.T) {
	tl := AskTool()
	b, _ := json.Marshal(tl.Function.Parameters)
	var p struct {
		Properties map[string]map[string]any `json:"properties"`
		Required   []string                  `json:"required"`
	}
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"question", "choices", "questions"} {
		if p.Properties[k] == nil {
			t.Fatalf("ask_user has no %s: %s", k, b)
		}
	}
	if p.Required == nil || len(p.Required) != 0 {
		t.Fatalf("required must be an empty array (a card may send only questions): %s", b)
	}
	items, _ := p.Properties["questions"]["items"].(map[string]any)
	props, _ := items["properties"].(map[string]any)
	for _, k := range []string{"id", "prompt", "options", "allow_free_text"} {
		if props[k] == nil {
			t.Fatalf("a question has no %s: %s", k, b)
		}
	}
}

func TestParseAskLegacy(t *testing.T) {
	k, err := ParseAsk(`{"question":"Which file?","choices":["a.txt","b.txt"," ","a.txt"]}`)
	if err != nil {
		t.Fatal(err)
	}
	if !k.Legacy || len(k.Questions) != 1 {
		t.Fatalf("want one legacy question, got %+v", k)
	}
	q := k.Questions[0]
	if q.ID != "q1" || q.Prompt != "Which file?" || !q.AllowFreeText || len(q.Options) != 2 || q.Options[1].Label != "b.txt" {
		t.Fatalf("legacy question: %+v", q)
	}
	ev := k.Event()
	if ev["question"] != "Which file?" || len(ev["choices"].([]string)) != 2 {
		t.Fatalf("the event keeps the old fields for an old page: %+v", ev)
	}
}

func TestParseAskErrors(t *testing.T) {
	for _, raw := range []string{``, `{}`, `{"question":"  "}`, `{"questions":[]}`} {
		if _, err := ParseAsk(raw); err == nil || !strings.Contains(err.Error(), "write the question") {
			t.Errorf("%q: want 'write the question', got %v", raw, err)
		}
	}
	if _, err := ParseAsk(`{"questions":[{"id":"a"}]}`); err == nil || !strings.Contains(err.Error(), "no prompt") {
		t.Errorf("a question with no prompt: %v", err)
	}
	if _, err := ParseAsk(`not json`); err == nil {
		t.Error("bad JSON must be an error")
	}
	if _, err := ParseAsk(`{"questions":"nope"}`); err == nil {
		t.Error("questions as a plain string must be an error")
	}
	many := `{"questions":[` + strings.TrimSuffix(strings.Repeat(`{"prompt":"x"},`, MaxAskQuestions+1), ",") + `]}`
	if _, err := ParseAsk(many); err == nil {
		t.Error("too many questions must be an error")
	}
}

func TestParseAskCard(t *testing.T) {
	k, err := ParseAsk(`{"question":"Your order","questions":[
		{"id":"color","prompt":"What color?","options":[{"label":"Red","description":"Bright"},"Blue"]},
		{"id":"size","prompt":"What size?","options":["S","M","L"],"allow_free_text":false},
		{"prompt":"Anything else?"},
		{"id":"color","question":"Gift wrap?","choices":["Yes","No"],"allow_free_text":"false"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if k.Legacy || k.Title != "Your order" || len(k.Questions) != 4 {
		t.Fatalf("card: %+v", k)
	}
	c, s, e, g := k.Questions[0], k.Questions[1], k.Questions[2], k.Questions[3]
	if c.ID != "color" || len(c.Options) != 2 || c.Options[0].Description != "Bright" || c.Options[1].Label != "Blue" || !c.AllowFreeText {
		t.Errorf("color: %+v (free text defaults to true)", c)
	}
	if s.ID != "size" || s.AllowFreeText {
		t.Errorf("size: %+v (allow_free_text false is kept)", s)
	}
	if e.ID != "q3" || !e.AllowFreeText || len(e.Options) != 0 {
		t.Errorf("a question with no id gets q<n> and a text field: %+v", e)
	}
	if g.ID != "q4" || g.Prompt != "Gift wrap?" || len(g.Options) != 2 || g.AllowFreeText {
		t.Errorf("a repeated id is renamed; question/choices and a string false are read: %+v", g)
	}
}

func TestParseAskForgivingShapes(t *testing.T) {
	// questions sent as a JSON string, a question with no options but allow_free_text false, odd ids.
	k, err := ParseAsk(`{"questions":"[{\"id\":\"first name\",\"prompt\":\"Your name?\",\"allow_free_text\":false}]"}`)
	if err != nil {
		t.Fatal(err)
	}
	q := k.Questions[0]
	if q.ID != "first_name" || !q.AllowFreeText {
		t.Fatalf("%+v: the id is cleaned and a question with nothing to pick keeps its text field", q)
	}
	opts := make([]string, MaxAskOptions+5)
	for i := range opts {
		opts[i] = strings.Repeat("o", i+1)
	}
	b, _ := json.Marshal(map[string]any{"questions": []any{map[string]any{"prompt": "Pick", "options": opts}}})
	k, _ = ParseAsk(string(b))
	if len(k.Questions[0].Options) != MaxAskOptions {
		t.Fatalf("options are capped at %d, got %d", MaxAskOptions, len(k.Questions[0].Options))
	}
}

func TestFormatAnswerLegacyReadsAsBefore(t *testing.T) {
	k, _ := ParseAsk(`{"question":"Which file?","choices":["a.txt","b.txt"]}`)
	if got := k.FormatAnswer("a.txt"); got != "The user answered: a.txt" {
		t.Errorf("plain reply: %q", got)
	}
	if got := k.FormatAnswer(`{"answers":[{"id":"q1","choice":"b.txt"}]}`); got != "The user answered: b.txt" {
		t.Errorf("card reply to a legacy ask: %q", got)
	}
	if got := k.FormatAnswer(`{"answers":[{"id":"q1","text":"neither"}]}`); got != "The user answered: neither" {
		t.Errorf("typed reply to a legacy ask: %q", got)
	}
	if got := k.FormatAnswer(`{not json`); got != "The user answered: {not json" {
		t.Errorf("text that only looks like JSON is the answer: %q", got)
	}
}

func TestFormatAnswerCardMapsEveryQuestion(t *testing.T) {
	k, _ := ParseAsk(`{"questions":[
		{"id":"color","prompt":"What color?","options":["Red","Blue"]},
		{"id":"size","prompt":"What size?","options":["S","M"]},
		{"id":"note","prompt":"Anything else?"},
		{"id":"wrap","prompt":"Gift wrap?","options":["Yes","No"]}]}`)
	got := k.FormatAnswer(`{"answers":[{"id":"color","choice":"red"},{"id":"size","text":"XL, loose"},{"id":"note","text":"Ship Friday"},{"id":"wrap","choice":"Maybe"}]}`)
	want := "The user answered 4 questions:\n" +
		"- color (\"What color?\"): chose option \"Red\"\n" +
		"- size (\"What size?\"): typed their own answer \"XL, loose\"\n" +
		"- note (\"Anything else?\"): typed their own answer \"Ship Friday\"\n" +
		"- wrap (\"Gift wrap?\"): typed their own answer \"Maybe\""
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	// A missing answer is said, never guessed; plain text goes to the first question.
	got = k.FormatAnswer(`{"answers":[{"id":"color","choice":"Blue"}]}`)
	if !strings.Contains(got, `size ("What size?"): no answer`) {
		t.Errorf("missing answer: %s", got)
	}
	got = k.FormatAnswer("blue please")
	if !strings.Contains(got, `color ("What color?"): typed their own answer "blue please"`) || !strings.Contains(got, "wrap (\"Gift wrap?\"): no answer") {
		t.Errorf("plain reply to a card: %s", got)
	}
}

func TestFormatAnswerSingleCardQuestion(t *testing.T) {
	k, _ := ParseAsk(`{"questions":[{"id":"plan","prompt":"Which plan?","options":[{"label":"Pro","description":"$10"}]}]}`)
	got := k.FormatAnswer(`{"answers":[{"id":"plan","choice":"Pro"}]}`)
	if got != "The user answered the question:\n- plan (\"Which plan?\"): chose option \"Pro\"" {
		t.Fatalf("%q", got)
	}
	if k.Summary() != "Which plan?" {
		t.Errorf("summary: %q", k.Summary())
	}
}

// The main chat's ask_user (pure_ask.go) is the same tool with its own description: one schema, so one parser and one
// answer format for every asker.
func TestAskToolWithKeepsTheSchema(t *testing.T) {
	a, b := AskTool(), AskToolWith("In the chat.")
	if b.Function.Name != "ask_user" || b.Function.Description != "In the chat." || a.Function.Description == b.Function.Description {
		t.Fatalf("description: %q", b.Function.Description)
	}
	ja, _ := json.Marshal(a.Function.Parameters)
	jb, _ := json.Marshal(b.Function.Parameters)
	if string(ja) != string(jb) {
		t.Fatalf("schemas differ:\n%s\n%s", ja, jb)
	}
}
