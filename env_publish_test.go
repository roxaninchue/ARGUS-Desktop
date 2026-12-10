package main

import (
	"sync"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/sysinfo"
)

// The PC profile is replaced (full profile after startup, RefreshPC) and the
// main env rebuilt (folder change) while chats start and read both. Under
// -race this must be clean, and a chat must never copy a half-built env.
func TestInfoAndEnvSwapWhileChatsStart(t *testing.T) {
	a := testApp(t)
	a.newEnv()
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			a.info.Set(sysinfo.Info{OS: "linux", Shell: "sh", ShellPath: "/bin/sh", Home: t.TempDir()})
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			a.newEnv()
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			s := &session{}
			a.mu.Lock()
			a.startSession(s, func() {})
			e := s.env
			delete(a.live, s.id)
			a.mu.Unlock()
			if e == nil || e.Conv == nil || e.Confirm == nil || e.Approve == nil {
				t.Error("a chat copied a half-built env")
				return
			}
			_ = e.Info.Get().Shell
		}
	}()
	wg.Wait()
}
