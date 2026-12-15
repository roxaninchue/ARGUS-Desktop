package main

// Student pack (v0.15+): low-data mode, the flashcards behind the Learn view, and the
// bindings the frontend uses. Classroom tools live in internal/connect/classroom.go and
// the skills (study-planner, tutor, lecture-notes, essay-coach, group-project,
// classroom-sync) in skills/.

import (
	"encoding/json"

	"github.com/lacksonkapapahue/argus-desktop/internal/flashcards"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// lowDataDrop are the tools low-data mode hides: they send screenshots or images.
var lowDataDrop = map[string]bool{"see_screen": true}

// SetLowData turns low-data mode on or off (Settings › Behaviour › Data).
func (a *App) SetLowData(on bool) { a.setPrefs(func(pr *Prefs) { pr.LowData = on }) }

func (a *App) lowDataLine() string {
	if !a.prefs.LowData {
		return ""
	}
	return "\nLOW-DATA MODE (the user is on limited mobile data)\n" +
		"- Text first: use read_screen, never screenshots; don't download, generate or open images, video or big files unless the user asks for that file.\n" +
		"- Prefer fetch_page on one good source over many searches; read only the part you need.\n" +
		"- Keep answers compact. Skip previews and optional extras that load data.\n"
}

func (a *App) lowDataTools(all []llm.Tool) []llm.Tool {
	if !a.prefs.LowData {
		return all
	}
	out := make([]llm.Tool, 0, len(all))
	for _, t := range all {
		if !lowDataDrop[t.Function.Name] {
			out = append(out, t)
		}
	}
	return out
}

// callBytes is roughly what one model call moved over the network: the request's
// messages as JSON plus the reply. The live card adds them up as MB per task.
func callBytes(sent []llm.Message, r *llm.Result) int {
	b, _ := json.Marshal(sent)
	n := len(b)
	if r != nil {
		n += len(r.Text)
		for _, tc := range r.ToolCalls {
			n += len(tc.Function.Name) + len(tc.Function.Arguments)
		}
	}
	return n
}

// ---------- Learn view: flashcards ----------

func (a *App) FlashDecks() []flashcards.Deck { return flashcards.Decks() }

func (a *App) FlashDue(deck string) []flashcards.Card { return flashcards.Due(deck, 50) }

func (a *App) FlashReview(id string, grade int) string {
	_, err := flashcards.Review(id, grade)
	return errStr(err)
}

// ---------- Learn app (v0.34): browse, edit, decks, practice, stats ----------

// FlashResult is a card change for the Learn app: the card, or plain words.
type FlashResult struct {
	Card  flashcards.Card `json:"card"`
	Error string          `json:"error,omitempty"`
}

func flashRes(c flashcards.Card, err error) FlashResult {
	return FlashResult{Card: c, Error: errStr(err)}
}

func (a *App) FlashCards(deck string) []flashcards.Card { return flashcards.Cards(deck) }

func (a *App) FlashPractice(deck string, n int, starred bool) []flashcards.Card {
	return flashcards.Practice(deck, n, starred)
}

func (a *App) FlashStats() flashcards.Stats { return flashcards.GetStats() }

func (a *App) FlashAdd(deck, front, back string) FlashResult {
	return flashRes(flashcards.AddOne(deck, front, back))
}

func (a *App) FlashUpdate(id, front, back string) FlashResult {
	return flashRes(flashcards.Update(id, front, back))
}

func (a *App) FlashStar(id string, on bool) FlashResult { return flashRes(flashcards.Star(id, on)) }

func (a *App) FlashReset(id string) FlashResult { return flashRes(flashcards.Reset(id)) }

func (a *App) FlashDelete(id string) string { return errStr(flashcards.Delete(id)) }

func (a *App) FlashRenameDeck(old, name string) string {
	return errStr(flashcards.RenameDeck(old, name))
}

func (a *App) FlashDeleteDeck(name string) string { return errStr(flashcards.DeleteDeck(name)) }

// FlashImport adds "front :: back" (or tab-separated) lines to deck.
func (a *App) FlashImport(deck, text string) map[string]any {
	n, skipped, err := flashcards.Import(deck, text)
	return map[string]any{"added": n, "skipped": skipped, "error": errStr(err)}
}
