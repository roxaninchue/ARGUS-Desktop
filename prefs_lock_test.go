package main

import (
	"encoding/json"
	"os"
	"sync"
	"testing"
)

// Settings written from many goroutines at once (the UI's setters, a chat's
// model pick, a turn moving folders) must not race the desktop.json snapshot,
// and the file must end up holding the last value written.
func TestPrefsConcurrentWrites(t *testing.T) {
	a := testApp(t)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				switch (i + j) % 6 {
				case 0:
					a.SetTheme("dark")
				case 1:
					a.SetShowSteps(j%2 == 0)
				case 2:
					a.SetOnboardStep(j % 3)
				case 3:
					a.SetWorkMode("plan")
				case 4:
					a.SetLowData(j%2 == 1)
				case 5:
					a.setChatChoice("chat-1", unpackEntry("gemini|m"))
					a.savePrefs()
				}
			}
		}(i)
	}
	wg.Wait()
	a.SetTheme("light")

	b, err := os.ReadFile(prefsFile())
	if err != nil {
		t.Fatal(err)
	}
	var got Prefs
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("desktop.json is not valid JSON: %v", err)
	}
	if got.Theme != "light" {
		t.Fatalf("theme on disk = %q, want the last write (light)", got.Theme)
	}
}

// An older snapshot must never overwrite a newer one already on disk.
func TestPrefsStaleSnapshotSkipped(t *testing.T) {
	a := testApp(t)
	a.SetTheme("dark")
	a.prefsWriteMu.Lock()
	written := a.prefsWritten
	a.prefsWriteMu.Unlock()
	if written == 0 {
		t.Fatal("first save did not record its generation")
	}
	a.SetTheme("light")
	a.prefsWriteMu.Lock()
	if a.prefsWritten <= written {
		a.prefsWriteMu.Unlock()
		t.Fatal("generation did not advance")
	}
	a.prefsWriteMu.Unlock()
}
