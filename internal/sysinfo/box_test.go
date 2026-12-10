package sysinfo

import (
	"sync"
	"testing"
)

// The full profile replaces the quick one while tools read it; under -race
// this must be clean, and readers see one whole Info, never a mix.
func TestBoxConcurrentSetGet(t *testing.T) {
	var b Box
	quick := Info{OS: "linux", Shell: "sh", ShellPath: "/bin/sh"}
	full := Info{OS: "linux", OSName: "Debian", Shell: "bash", ShellPath: "/bin/bash", Tools: map[string]string{"git": "2.47"}}
	b.Set(quick)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 1000; i++ {
			if i%2 == 0 {
				b.Set(full)
			} else {
				b.Set(quick)
			}
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 1000; i++ {
			in := b.Get()
			if (in.Shell == "bash") != (in.ShellPath == "/bin/bash") {
				t.Errorf("torn read: %q %q", in.Shell, in.ShellPath)
				return
			}
		}
	}()
	wg.Wait()
	b.Update(func(i *Info) { i.Home = "/home/argus" })
	if b.Get().Home != "/home/argus" {
		t.Fatal("Update lost")
	}
	var nilBox *Box
	if nilBox.Get().OS != "" {
		t.Fatal("nil Box must read as the zero Info")
	}
}
