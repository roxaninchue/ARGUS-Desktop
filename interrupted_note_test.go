package main

import (
	"strings"
	"testing"
)

// Finn, 2026-12-09: a turn cut off after a pull, a build and an install was told "Nothing was saved yet".
func TestInterruptedNoteNamesToolsThatRan(t *testing.T) {
	fixHome(t)
	markRunning("c1", "update the launcher app", "")
	markProgress("c1", "run_shell", nil)
	markProgress("c1", "file_edit", nil)
	markProgress("c1", "run_shell", nil)
	ms := takeInterrupted()
	if len(ms) != 1 {
		t.Fatalf("markers: %+v", ms)
	}
	if got := ms[0].Tools; len(got) != 2 || got[0] != "run_shell" || got[1] != "file_edit" {
		t.Fatalf("tools: %v", got)
	}
	note := interruptedNote(ms[0])
	if strings.Contains(note, "Nothing was saved") {
		t.Fatalf("note claims nothing happened: %s", note)
	}
	if !strings.Contains(note, "run_shell, file_edit") || !strings.Contains(note, "some changes may be in place") {
		t.Fatalf("note: %s", note)
	}
}

func TestInterruptedNoteWithNoToolsSaysNothingSaved(t *testing.T) {
	note := interruptedNote(runMarker{Conv: "c2", Prompt: "hi"})
	if !strings.Contains(note, "Nothing was saved yet.") {
		t.Fatalf("note: %s", note)
	}
}

func TestInterruptedNoteCapsToolList(t *testing.T) {
	note := interruptedNote(runMarker{Conv: "c3", Prompt: "x", Tools: []string{"a", "b", "c", "d", "e", "f"}})
	if !strings.Contains(note, "a, b, c, d, and 2 more") {
		t.Fatalf("note: %s", note)
	}
}
