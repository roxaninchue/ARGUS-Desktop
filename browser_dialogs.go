package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

// A page dialog (alert, confirm, prompt, beforeunload) freezes the page: DevTools holds every Input and Runtime
// call until it is closed, so a click that opens one used to wait out cdpCallTimeout and fail. read() answers it
// the moment it opens and the action's result says what it said and how it was answered.
//
// Answers: an alert and a leave-page prompt are accepted; a confirm is accepted (the click that opened it was the
// action asked for, and a click that needs the user's yes is gated before it runs); a prompt gets the text set with
// setDialogAnswer (browser_type on the button that opens it), else its default text.

type cdpDialog struct {
	Type          string `json:"type"`
	Message       string `json:"message"`
	DefaultPrompt string `json:"defaultPrompt"`
}

func (c *cdpConn) setDialogAnswer(text string) {
	c.dmu.Lock()
	c.dAnswer = &text
	c.dmu.Unlock()
}

func (c *cdpConn) clearDialogAnswer() {
	c.dmu.Lock()
	c.dAnswer = nil
	c.dmu.Unlock()
}

// answerDialog runs on the read goroutine: it only writes (Send), never waits for a reply.
func (c *cdpConn) answerDialog(raw json.RawMessage) {
	var d cdpDialog
	_ = json.Unmarshal(raw, &d)
	params := map[string]any{"accept": true}
	c.dmu.Lock()
	note := dialogNote(d, c.dAnswer)
	if d.Type == "prompt" {
		text := d.DefaultPrompt
		if c.dAnswer != nil {
			text = *c.dAnswer
		}
		params["promptText"] = text
	}
	c.dAnswer = nil
	c.dNotes = append(c.dNotes, note)
	c.dmu.Unlock()
	_ = c.Send("Page.handleJavaScriptDialog", params)
}

// takeDialogNotes returns what was answered since the last call, one line, or "".
func (c *cdpConn) takeDialogNotes() string {
	if c == nil {
		return ""
	}
	c.dmu.Lock()
	n := c.dNotes
	c.dNotes = nil
	c.dmu.Unlock()
	return strings.Join(n, " ")
}

func dialogNote(d cdpDialog, answer *string) string {
	msg := clipShortCU(strings.TrimSpace(d.Message), 160)
	switch d.Type {
	case "alert":
		return fmt.Sprintf("The page showed an alert %q; it was closed (OK).", msg)
	case "confirm":
		return fmt.Sprintf("The page asked to confirm %q; it was confirmed (OK).", msg)
	case "prompt":
		if answer != nil {
			return fmt.Sprintf("The page's prompt %q was answered with %q.", msg, clipShortCU(*answer, 60))
		}
		return fmt.Sprintf("The page's prompt %q was answered with its default %q. To give your own answer, call browser_type with this button's number and the text.", msg, clipShortCU(d.DefaultPrompt, 60))
	case "beforeunload":
		return "The page asked before leaving; it was allowed to leave."
	}
	return fmt.Sprintf("The page showed a %s dialog %q; it was accepted.", d.Type, msg)
}

// webPressJS says whether element n is a button or link (typing into it means: press it and answer its prompt).
const webPressJS = `((n) => { const el = document.querySelector('[data-argus-ref="' + n + '"]'); if (!el) return false;
 if (el.isContentEditable || el.tagName === "TEXTAREA" || el.tagName === "SELECT") return false;
 if (el.tagName === "INPUT") return ["button", "submit", "reset", "image"].includes((el.type || "").toLowerCase());
 return el.tagName === "BUTTON" || el.tagName === "A" || el.getAttribute("role") === "button"; })(%d)`
