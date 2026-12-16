package envsnap

import "testing"

func TestParseAndLine(t *testing.T) {
	out := "some profile noise\n" +
		"tool\tGo\tgo version go1.27.5 linux/arm64\n" +
		"tool\tPython\tPython 3.12.3\n" +
		"tool\tgit\tgit version 2.45.1\n" +
		"repo\tmain\t2827fe4\t3\n"
	s := Parse(out)
	want := " Checked before this turn: installed: Go 1.27.5, Python 3.12.3, git 2.45.1; the folder is a git repository on branch main at 2827fe4, 3 files with uncommitted changes."
	if got := s.Line(); got != want {
		t.Fatalf("Line:\n%s\nwant\n%s", got, want)
	}
}

func TestLineEdgeCases(t *testing.T) {
	if got := Parse("").Line(); got != "" {
		t.Fatalf("empty snapshot says %q", got)
	}
	// A detached head names no branch; a clean tree says so; a tool with no version is left out.
	s := Parse("tool\tNode\tnot a version\nrepo\tHEAD\tabc1234\t0\n")
	want := " Checked before this turn: the folder is a git repository at abc1234, no uncommitted changes."
	if got := s.Line(); got != want {
		t.Fatalf("got %q", got)
	}
}
