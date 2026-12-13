package main

// Argus_Loop.md, Stopping partway: "On any early exit … the handoff note lists exactly what changed, what's
// half-applied and what's left." A turn that ends early (Stop, a new message, a model error, stuck, out of
// steps) after it changed something now says what it changed. The chat shows the list under "Stopped" or the
// error, and the chat's next turn gets it as a note in its instructions, so it checks what is in place instead
// of redoing a step. The note never enters the conversation itself: a reload shows the turn as it was, and the
// unfinished-request tracking (focus.go) still sees a stopped turn as unfinished. Nothing is undone on its own:
// an undo is a step and goes through the gate.

import (
	"fmt"
	"strings"
)

// partwayMax is how many changes the note names; the rest are counted.
const partwayMax = 12

// partwayLines is what the turn changed, in order, then the calls still running when it stopped (those may be
// half-applied), at most partwayMax plus a count of the rest. total is how many there were.
func partwayLines(ac *asyncCalls) (lines []string, total int) {
	if ac == nil {
		return nil, 0
	}
	lines = ac.changes()
	for _, l := range ac.open() {
		line := actLine(l.callName, l.callArgs)
		if l.p == nil || !l.p.Done() {
			line += " (still running when it stopped)"
		}
		lines = append(lines, line)
	}
	total = len(lines)
	if total > partwayMax {
		lines = append(append([]string{}, lines[:partwayMax]...), fmt.Sprintf("and %d more", total-partwayMax))
	}
	return lines, total
}

// partwayNote is the handoff the chat's next turn reads.
func partwayNote(why string, lines []string) string {
	return fmt.Sprintf("\n\n## Your last turn in this chat stopped partway\nIt ended early because %s. It had already done:\n- %s\nNothing was undone, and the last of these may be half-applied. This is a note about that turn, not the current request: if the user picks it up (Continue, carry on, or the same ask), first check what is in place, then do only what is left, and never redo a send, a payment or a publish without checking whether it already happened.\n",
		why, strings.Join(lines, "\n- "))
}

// partway keeps the handoff for a turn that ends early and adds the changes to its event payload. With no
// changes it returns the payload as it was. why says what ended it; a new message overrides a Stop.
func (a *App) partway(s *session, ac *asyncCalls, why string, payload map[string]any) map[string]any {
	lines, total := partwayLines(ac)
	if len(lines) == 0 {
		return payload
	}
	if payload == nil {
		payload = map[string]any{}
	}
	payload["changed"] = lines
	payload["changed_total"] = total
	a.mu.Lock()
	if s.handoff {
		why = "a new message from the user interrupted it"
	}
	s.partway = partwayNote(why, lines)
	a.mu.Unlock()
	return payload
}

// takePartway hands the next turn the note the last one left, once.
func (a *App) takePartway(s *session) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := s.partway
	s.partway = ""
	return n
}
