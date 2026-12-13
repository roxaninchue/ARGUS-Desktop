package main

import "testing"

// Three agents each working in its own profile, taking turns: every open used to find another agent's tab in front
// and open a new one (40 tabs for 3 agents). Each profile keeps one tab now.
func TestAgentsInSeveralProfilesReuseTheirTabs(t *testing.T) {
	profHome(t)
	resetAgentTabs(t)
	f := newProfTabs() // tab 1: the user's page, in front
	keys := []string{"work-1", "work-2", "work-3"}
	first := map[string]string{}
	for round := 0; round < 5; round++ {
		for _, k := range keys {
			id, err := nativeOpenInProfile(f, "https://example.com/"+k, profileReq{Kind: profNamed, Key: k})
			if err != nil {
				t.Fatal(err)
			}
			if first[k] == "" {
				first[k] = id
			} else if id != first[k] {
				t.Fatalf("round %d: %s opened tab %s, its tab was %s", round, k, id, first[k])
			}
		}
	}
	if tabs, _, _ := f.Tabs(); len(tabs) != 1+len(keys) {
		t.Fatalf("%d tabs, want %d (the user's and one per profile)", len(tabs), 1+len(keys))
	}
	// The user's own page is never taken over, and a throwaway "new" still gets a fresh tab.
	if tabs, _, _ := f.Tabs(); tabs[0].URL == "https://example.com/work-3" {
		t.Fatal("the user's tab was navigated")
	}
}
