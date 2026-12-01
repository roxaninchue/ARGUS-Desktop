package main

import "testing"

func runJoin(prev string, chunks ...string) (shown string, retracted bool) {
	c := &contJoin{prev: prev, emit: func(t string) { shown += t }, retract: func(string) { retracted = true }}
	for _, t := range chunks {
		c.write(t)
	}
	c.flush()
	return
}

func TestContJoinRestartReplacesCutText(t *testing.T) {
	got, r := runJoin("Honestly? Yeah, a good chunk is garbage or straight copies", "Most of what's stored", " is duplicates. Let me give you the real count.")
	if !r || got != "Most of what's stored is duplicates. Let me give you the real count." {
		t.Fatalf("restart: retracted=%v shown=%q", r, got)
	}
	got, r = runJoin("Honestly? Yeah, a good chunk is garbage", "Honestly? Yeah, a good chunk is garbage or copies.")
	if !r || got != "Honestly? Yeah, a good chunk is garbage or copies." {
		t.Fatalf("repeat: retracted=%v shown=%q", r, got)
	}
}

func TestContJoinRealContinuationJoins(t *testing.T) {
	got, r := runJoin("keeping one copy of each real", " fact and dropping the stale snapshots.")
	if r || got != " fact and dropping the stale snapshots." {
		t.Fatalf("mid-sentence: retracted=%v shown=%q", r, got)
	}
	got, r = runJoin("I merged the three Linux entries.", "Then I dropped the directory snapshot.")
	if r || got != " Then I dropped the directory snapshot." {
		t.Fatalf("after a sentence: retracted=%v shown=%q", r, got)
	}
	got, r = runJoin("each real fact", "s.")
	if r || got != "s." {
		t.Fatalf("short tail: retracted=%v shown=%q", r, got)
	}
}
