package main

// The notepads make their own model calls (the task note, the review, the session summary). The package's other
// tests script the model's replies one by one, so the notepads stay off for them; pure_notes_test.go turns them on
// with notesHook standing in for the model.
func init() { pureNotesOn = false }
