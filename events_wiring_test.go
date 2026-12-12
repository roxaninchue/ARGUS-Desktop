package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Every event the frontend subscribes to with runtime.EventsOn("…") must be emitted somewhere in the Go code. A
// listener for a name Go never sends (rails.js listened for "agent_update", Go sends "agent") silently does nothing.
func TestFrontendEventsAreEmitted(t *testing.T) {
	js, _ := filepath.Glob(filepath.Join("frontend", "dist", "*.js"))
	if len(js) == 0 {
		t.Skip("no frontend/dist")
	}
	var goSrc strings.Builder
	_ = filepath.WalkDir(".", func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() && (d.Name() == "frontend" || d.Name() == "node_modules" || strings.HasPrefix(d.Name(), ".")) && p != "." {
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") {
			b, _ := os.ReadFile(p)
			goSrc.Write(b)
		}
		return nil
	})
	src := goSrc.String()
	re := regexp.MustCompile(`runtime\.EventsOn\("([A-Za-z0-9_:.-]+)"`)
	for _, f := range js {
		b, _ := os.ReadFile(f)
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			if !strings.Contains(src, `"`+m[1]+`"`) {
				t.Errorf("%s listens for %q, which no Go code emits", filepath.Base(f), m[1])
			}
		}
	}
}
