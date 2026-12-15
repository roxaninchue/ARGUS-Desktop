package main

// Interactive questions in the main chat (Unreleased). The chat gets ask_user, the same tool background agents,
// browser tasks and bots use (internal/agents/ask.go: one schema, ParseAsk, Ask.Event, Ask.FormatAnswer), so a question
// with discrete answers shows as the shared card (frontend/dist/questions.js) inline in the conversation instead of as
// a list in the reply's text.
//
// The turn waits on the card, the way it waits on an approval card (pureChoiceWith):
//   - Submit sends the card's answers through AnswerAgent (the binding agents' and bots' cards already use) and the
//     tool result is Ask.FormatAnswer's per-question line, so the turn goes on with it.
//   - Stop (or Send and interrupt, or a stop-word message, which cancel the turn) ends the wait: the result is
//     "Not answered: the turn was stopped…" and "chat_question_gone" folds the card to Stopped, as confirm_gone does.
//   - A message sent mid-turn (steer.go) ends the wait too, as it ends a job wait or a sleep: the user chose to type
//     instead of using the card. The result says so, the card folds to "Answered in chat", and the message joins the
//     turn at its next step (takeSteer), so the model reads it as the answer.
//   - Closing the app ends it ("… closed before the user answered").
//   - Full access (Autopilot): the card still shows, but waits at most askAwayWait (bgagents.go); unanswered by then,
//     the call gets the away-reply an agent's question gets, the card folds to "No answer, decided", and the turn goes on.
//
// While the card waits, the session keeps it (s.asking), so a chat reopened mid-turn shows the live card again
// (Conv.Asking). The saved chat keeps the call's arguments and its result, which is how an answered card is drawn
// again on reload, disabled, with the picks (QuestionCard.fromResult). Time spent waiting on the card doesn't count
// against the turn's time budget (runPure).

import (
	"context"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/agents"
	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

const pureAskName = "ask_user"

// pureAskOn switches ask_user into the main chat.
var pureAskOn = true

// pureAskDesc is the main chat's description of ask_user: the card sits in the conversation.
const pureAskDesc = "Show the user a question card in this chat and wait for their answer; the turn continues with it. " +
	"Each question shows its options as choices to pick from, plus a field to type their own answer. " +
	"For one plain question send question (and choices to offer). To ask several things at once (\"What color? What size?\") send them all in questions: " +
	"they show as one card with one Submit, and the answer maps each question id to the option picked or the text typed. " +
	"Approvals for commands and file changes show by themselves; this is for questions only the user can answer."

// pureAskLine is ask_user's clause in the tools line (pureToolsLine). A background agent's line says where its card is
// instead (agentSystemLine: pureAskTaskLine).
const (
	pureAskLine     = "ask_user, which shows the user a question (or several on one card, each with options to pick and a field to type their own answer) as a card in this chat and returns their answer"
	pureAskTaskLine = "ask_user, which shows the user a question (or several on one card, each with options to pick and a field to type their own answer) on this task's card and returns their answer"
)

func pureAskTool() llm.Tool { return agents.AskToolWith(pureAskDesc) }

// pureAskVoice is the chat's line about when the card is used. It rides with the tools line only when ask_user is sent.
const pureAskVoice = " A question for the user with a few discrete answers (which option, which file, a go-ahead) goes on an ask_user card, each answer an option and the recommended one first, instead of as a list in the reply; several such questions share one card. " +
	"A question only the user can answer in their own words is a card question with no options. " +
	"The reply's text before the card says in a line why it asks."

// pureAskVoiceFor is pureAskVoice when ask_user is among the turn's tools, or "".
func pureAskVoiceFor(names []string) string {
	if !toolNamed(names, pureAskName) {
		return ""
	}
	return pureAskVoice
}

// withAskTool adds ask_user to a turn that has tools, in a chat someone can answer: not a background shadow turn
// (runs_app.go, nothing reaches the screen) and not an agent's stand-in chat.
func (a *App) withAskTool(s *session, sent []llm.Tool) []llm.Tool {
	if !pureAskOn || len(sent) == 0 || s == nil || s.bg != nil || isAgentConv(s.id) || toolSent(sent, pureAskName) {
		return sent
	}
	return append(sent, pureAskTool())
}

// chatAsk is the card a chat's turn is waiting on (a.mu).
type chatAsk struct {
	id    string
	event map[string]any
}

// pureAskWhy are the results of a wait that ended without an answer.
const (
	pureAskStopped = "Not answered: the turn was stopped before the user answered the question card."
	pureAskSteered = "Not answered: the user sent a message instead of answering the question card. Their message comes next; read it as their answer."
)

// chatQuestion is ask_user for the main chat: the card in the conversation, and the turn waits for it.
func (a *App) chatQuestion(ctx context.Context, s *session, c llm.ToolCall) string {
	k, err := agents.ParseAsk(c.Function.Arguments)
	if err != nil {
		return "Not asked: " + err.Error() + "."
	}
	awayC, awayReply, stopAway := awayTimer(a)
	defer stopAway()
	id := newID()
	ch := make(chan string, 1)
	ev := k.Event()
	ev["id"], ev["call"] = id, c.ID
	if s != nil {
		ev["conv"] = s.id
	}
	a.mu.Lock()
	if a.questions == nil {
		a.questions = map[string]chan string{}
	}
	a.questions[id] = ch
	if s != nil {
		s.asking = &chatAsk{id: id, event: ev}
	}
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.questions, id)
		if s != nil && s.asking != nil && s.asking.id == id {
			s.asking = nil
		}
		a.mu.Unlock()
	}()
	a.temit(s, "chat_question", ev)
	conv := ""
	if s != nil {
		conv = s.id
	}
	a.needsYou(conv, brand.NAME+" has a question", k.Summary())
	gone := func(why string) {
		a.temit(s, "chat_question_gone", map[string]any{"id": id, "call": c.ID, "why": why})
	}
	var closed <-chan struct{}
	if a.ctx != nil {
		closed = a.ctx.Done()
	}
	select {
	case ans := <-ch:
		return k.FormatAnswer(ans)
	case <-ctx.Done():
		gone("stopped")
		return pureAskStopped
	case <-tools.Nudged(ctx):
		gone("message")
		return pureAskSteered
	case <-awayC:
		gone("away")
		return awayReply
	case <-closed:
		return "Not answered: " + brand.NAME + " closed before the user answered the question card."
	}
}

// askingEvent is the card s's turn waits on, for a chat reopened mid-turn (nil when none).
func (s *session) askingEvent() map[string]any {
	if s == nil || s.asking == nil {
		return nil
	}
	out := make(map[string]any, len(s.asking.event))
	for k, v := range s.asking.event {
		out[k] = v
	}
	return out
}

// isPureAskWait reports whether a call is the main chat's question card (its wait isn't the turn's work time).
func isPureAskWait(name string) bool { return strings.EqualFold(name, pureAskName) }
