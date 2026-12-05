package llm

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The ways a person writes a program's path all find it (held-out from the case that was reported: a path missing
// its leading slash with different capitals).
func TestLocateProgramReadsPathsLoosely(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix paths")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	app := filepath.Join(home, "Apps", "Writer-Tool.AppImage")
	_ = os.MkdirAll(filepath.Dir(app), 0o755)
	_ = os.WriteFile(app, []byte("#!/bin/sh\n"), 0o644) // downloaded: not runnable yet
	rel := strings.TrimPrefix(app, "/")                  // as typed without the leading slash
	t.Setenv("ARGUS_TEST_APPS", filepath.Join(home, "Apps"))
	cases := map[string]string{
		"as is":              app,
		"no leading slash":   rel,
		"quoted":             `"` + app + `"`,
		"single quoted":      "'" + app + "'",
		"file link":          "file://" + app,
		"tilde":              "~/Apps/Writer-Tool.AppImage",
		"home relative":      "Apps/Writer-Tool.AppImage",
		"env var":            "$ARGUS_TEST_APPS/Writer-Tool.AppImage",
		"other capitals":     filepath.Join(home, "Apps", "writer-tool.appimage"),
	}
	for name, in := range cases {
		f, why := locateProgram(in)
		if f.Path == "" {
			t.Fatalf("%s (%q): %s", name, in, why)
		}
		if !strings.EqualFold(f.Path, app) {
			t.Fatalf("%s: found %s", name, f.Path)
		}
	}
	if st, _ := os.Stat(app); st.Mode()&0o100 == 0 {
		t.Fatal("an AppImage the user pointed at should be marked runnable")
	}
}

// A folder or app bundle holding one program, and a bare name in an app folder, are found.
func TestLocateProgramFoldersAndBareNames(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix paths")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", "/nonexistent")
	bundle := filepath.Join(home, "Applications", "Note Bot.app")
	bin := filepath.Join(bundle, "Contents", "MacOS", "Note Bot")
	_ = os.MkdirAll(filepath.Dir(bin), 0o755)
	_ = os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755)
	if f, why := locateProgram(bundle); f.Path != bin {
		t.Fatalf("app bundle: %q %s", f.Path, why)
	}
	tool := filepath.Join(home, "Downloads", "sum-agent")
	_ = os.MkdirAll(filepath.Join(tool, "bin"), 0o755)
	_ = os.WriteFile(filepath.Join(tool, "bin", "sum-agent"), []byte("#!/bin/sh\n"), 0o755)
	_ = os.WriteFile(filepath.Join(tool, "README.md"), []byte("x"), 0o644)
	if f, why := locateProgram(tool); f.Path != filepath.Join(tool, "bin", "sum-agent") {
		t.Fatalf("folder: %q %s", f.Path, why)
	}
	img := filepath.Join(home, "Applications", "Code-Helper.AppImage")
	_ = os.WriteFile(img, []byte("#!/bin/sh\n"), 0o755)
	if f, why := locateProgram("code_helper"); f.Path != img {
		t.Fatalf("bare name: %q %s", f.Path, why)
	}
	// A bare name never picks a document that only shares the name.
	_ = os.WriteFile(filepath.Join(home, "Downloads", "plans.txt"), []byte("x"), 0o644)
	if f, _ := locateProgram("plans"); f.Path != "" {
		t.Fatalf("picked a document: %s", f.Path)
	}
}

// When nothing matches, the error names the nearest file instead of only asking for a full path.
func TestLocateProgramSuggests(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix paths")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	_ = os.MkdirAll(filepath.Join(home, "bin"), 0o755)
	_ = os.WriteFile(filepath.Join(home, "bin", "mail-agent-2.1.AppImage"), []byte("x"), 0o755)
	_, why := locateProgram(filepath.Join(home, "bin", "mail-agent.AppImage"))
	if !strings.Contains(why, "Did you mean") || !strings.Contains(why, "mail-agent-2.1.AppImage") {
		t.Fatalf("%s", why)
	}
	if _, why := locateProgram(filepath.Join(home, "nowhere", "x")); !strings.Contains(why, "Couldn't find") {
		t.Fatalf("%s", why)
	}
}
