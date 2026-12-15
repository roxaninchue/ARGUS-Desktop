package main

// Learn app (v0.34): Argus inside Learn. One quick model call, shown in place, for the
// things a student reaches for while studying: an answer for a new card, a plain
// explanation, a memory hook, a hint, a clearer card, and a deck made from pasted notes.
// Nothing is saved until the user says so (the frontend calls FlashAdd or FlashImport).

import (
	"context"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// LearnAssistResult is what came back: text to show, or plain words about why not.
type LearnAssistResult struct {
	Text  string `json:"text"`
	Error string `json:"error,omitempty"`
}

var learnAssistModes = map[string]string{
	"answer":   "Write the back of this flashcard: the correct answer to the front, under 40 words, plain and exact. Return only the answer.",
	"explain":  "Explain this flashcard to a student who just got it wrong: why the answer is right, in 3 to 5 short sentences, with one concrete example. No preamble.",
	"mnemonic": "Give one short, memorable mnemonic or memory hook for this flashcard's answer (a phrase, acronym or vivid image), then one line on how it maps to the answer. No preamble.",
	"hint":     "Give a one-line hint for this flashcard that nudges toward the answer without saying it. Return only the hint.",
	"improve":  "Rewrite this flashcard so it is clearer and tests one fact. Return exactly two lines: 'Front: ...' and 'Back: ...' (back under 40 words).",
}

const learnGenerateSys = "You turn study notes into flashcards. Write one card per line as 'front :: back'. " +
	"Each front asks one thing (a question or a term); each back is correct, under 40 words, and self-contained. " +
	"Cover the most important facts first, skip trivia, and never number the lines. Return only the cards."

// LearnAssist runs one Argus helper on a card (mode: answer, explain, mnemonic, hint, improve).
func (a *App) LearnAssist(mode, deck, front, back string) LearnAssistResult {
	sys, ok := learnAssistModes[mode]
	if !ok {
		return LearnAssistResult{Error: "Unknown helper."}
	}
	if strings.TrimSpace(front) == "" {
		return LearnAssistResult{Error: "Write the front of the card first."}
	}
	card := "Deck: " + deck + "\nFront: " + strings.TrimSpace(front)
	if strings.TrimSpace(back) != "" {
		card += "\nBack: " + strings.TrimSpace(back)
	}
	return a.learnAsk(sys, card, 90*time.Second)
}

// LearnGenerate drafts up to n cards (default 12) from pasted notes, as 'front :: back' lines.
func (a *App) LearnGenerate(deck, notes string, n int) LearnAssistResult {
	notes = strings.TrimSpace(notes)
	if len(notes) < 40 {
		return LearnAssistResult{Error: "Paste a bit more: a paragraph or two of notes is enough."}
	}
	if len(notes) > 60000 {
		notes = notes[:60000]
	}
	if n <= 0 || n > 40 {
		n = 12
	}
	user := "Deck: " + deck + "\nMake about " + itoa(n) + " cards from these notes:\n\n" + notes
	r := a.learnAsk(learnGenerateSys, user, 3*time.Minute)
	if r.Error == "" {
		var keep []string
		for _, l := range strings.Split(r.Text, "\n") {
			if strings.Contains(l, "::") {
				keep = append(keep, strings.TrimSpace(strings.TrimLeft(l, "-*0123456789. ")))
			}
		}
		if len(keep) == 0 {
			return LearnAssistResult{Error: brand.NAME + " couldn't find cards in those notes. Try notes with a few clear facts."}
		}
		r.Text = strings.Join(keep, "\n")
	}
	return r
}

func (a *App) learnAsk(sys, user string, limit time.Duration) LearnAssistResult {
	if why := a.capReached(); why != "" {
		return LearnAssistResult{Error: why}
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	msgs := []llm.Message{{Role: "system", Content: sys}, {Role: "user", Content: user}}
	r, err := llm.CompleteWith(ctx, a.cfg, msgs, nil, llm.Opts{})
	if err != nil {
		if ctx.Err() != nil {
			return LearnAssistResult{Error: "That took too long. Try again in a moment."}
		}
		return LearnAssistResult{Error: brand.NAME + " couldn't do that right now: " + err.Error()}
	}
	return LearnAssistResult{Text: strings.TrimSpace(r.Text)}
}
