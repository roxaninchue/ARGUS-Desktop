package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

func bigSession(id string, n int) *session {
	s := &session{id: id, started: true}
	body := strings.Repeat("lorem ipsum dolor sit amet ", 40)
	for i := 0; i < n; i++ {
		s.hist = append(s.hist, llm.Message{Role: "user", Content: body})
	}
	return s
}

// Saving a long chat must not hold a.mu while it encodes and writes: streaming
// and Stop take a.mu and would stall until the save finishes.
func TestSaveConvDoesNotHoldMainLock(t *testing.T) {
	a := testApp(t)
	s := bigSession("20261210-120000-lock", 30000)

	start := time.Now()
	a.saveConv(s) // warm-up, and how long one save takes here
	took := time.Since(start)
	if took < 60*time.Millisecond {
		t.Skipf("a save took only %v here; too fast to measure lock hold", took)
	}

	done := make(chan struct{})
	var maxWait time.Duration
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-done:
				return
			default:
			}
			t0 := time.Now()
			a.mu.Lock()
			w := time.Since(t0)
			a.mu.Unlock()
			if w > maxWait {
				maxWait = w
			}
			time.Sleep(time.Millisecond)
		}
	}()
	a.saveConv(s)
	close(done)
	wg.Wait()
	if maxWait > took/2 {
		t.Fatalf("a.mu was held for %v during a %v save; the encode and write must run outside it", maxWait, took)
	}
}

// A chat deleted while its save is in flight must not come back.
func TestSaveConvAfterDeleteStaysDeleted(t *testing.T) {
	a := testApp(t)
	for i := 0; i < 30; i++ {
		id := "20261210-120000-d" + string(rune('a'+i%26)) + string(rune('a'+i/26))
		s := bigSession(id, 2000)
		a.mu.Lock()
		a.live[id] = s
		a.mu.Unlock()
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); a.saveConv(s) }()
		go func() { defer wg.Done(); a.DeleteConversation(id) }()
		wg.Wait()
		if _, err := os.Stat(filepath.Join(convDir(), id+".json")); err == nil {
			t.Fatalf("chat %s came back after it was deleted", id)
		}
	}
}

// Appending to a chat while it is being saved must not race the encoder.
func TestSaveConvWhileTurnAppends(t *testing.T) {
	a := testApp(t)
	s := bigSession("20261210-120000-append", 500)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			a.mu.Lock()
			s.hist = append(s.hist, llm.Message{Role: "assistant", Content: "x"})
			a.mu.Unlock()
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			a.saveConv(s)
		}
	}()
	wg.Wait()
}
