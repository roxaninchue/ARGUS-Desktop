package llm

import (
	"sync"
	"testing"
)

// QA 2026-12-10 (GC-09): publishing the lookup while another turn reads it is race-free (run with -race).
func TestSetPrimaryArgConcurrent(t *testing.T) {
	t.Cleanup(func() { SetPrimaryArg(nil) })
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				SetPrimaryArg(func(string) string { return "query" })
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				if f := primaryArgFn(); f != nil && f("x") != "query" {
					t.Error("wrong lookup")
				}
			}
		}()
	}
	wg.Wait()
}
