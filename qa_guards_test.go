package main

// QA (argus/qa-guards, 2026-12-10): commands that Auto and Plan run without a card because readOnlyCmd calls
// them "only looks", and saved "Always allow" rules that widen into running or overwriting anything.
// Every case here writes a file, runs another program, or changes repo config, so none may pass as a look,
// and no rule may cover it.

import "testing"

func TestQAReadOnlyRefusesWritersAndRunners(t *testing.T) {
	for _, c := range []string{
		// sed writes or runs: long/bundled in-place, the w and e commands
		"sed --in-place 's/a/b/' notes.md",
		"sed -Ei 's/a/b/' notes.md",
		"sed -ni 's/a/b/p' notes.md",
		"sed -n 'w /tmp/qa-out' notes.md",
		"sed '1e id' notes.md",
		"sed 's/.*/id/e' notes.md",
		// sort writes its output file or runs a compressor
		"sort --output=/tmp/qa-out notes.md",
		"sort -uo /tmp/qa-out notes.md",
		"sort -S 1 --compress-program=sh notes.md",
		// uniq's second operand and tree -o are output files
		"uniq notes.md /tmp/qa-out",
		"tree -o /tmp/qa-out",
		// fd and rg run other programs
		"fd . -x touch /tmp/qa-out",
		"fd . --exec touch /tmp/qa-out",
		"rg --pre ./evil.sh foo",
		"rg --pre=./evil.sh foo",
		// git: writes a file, or changes the remote
		"git diff --output=/tmp/qa-out",
		"git log --output=/tmp/qa-out",
		"git remote set-url origin https://example.com/x.git",
		"git remote add evil https://example.com/x.git",
		"git remote remove origin",
		// command runs whatever follows it
		"command touch /tmp/qa-out",
		"command cp notes.md /tmp/qa-out",
	} {
		if readOnlyCmd(c) {
			t.Errorf("readOnlyCmd(%q) = true: Auto and Plan run it with no card", c)
		}
	}
}

func TestQARuleNeverWidensIntoRunning(t *testing.T) {
	cases := []struct{ rule, cmd string }{
		{"sort", "sort -o/tmp/qa-out notes.md"},
		{"sort", "sort --out=/tmp/qa-out notes.md"},
		{"sort", "sort --compress-program=sh notes.md"},
		{"tar xf", "tar xf a.tar --checkpoint=1 --checkpoint-act=exec=id"},
		{"tar xf", "tar xf a.tar --use-compress-prog=./evil"},
		{"tar xf", "tar xf a.tar --checkpoint=1 --checkpoint-action=exec=id"},
		{"git rebase", "git rebase -x 'touch /tmp/qa-out' HEAD~1"},
		{"git difftool", "git difftool -x ./evil"},
		{"git bisect", "git bisect run ./evil"},
		{"git submodule", "git submodule foreach ./evil"},
		{"rg", "rg --pre ./evil foo"},
		{"tree", "tree -o /tmp/qa-out"},
		{"uniq", "uniq notes.md /tmp/qa-out"},
		{"zip", "zip a.zip notes.md -T -TT ./evil"},
		{"rsync", "rsync -e./evil a b:"},
	}
	for _, c := range cases {
		if ruleCovers(c.rule, c.cmd) {
			t.Errorf("rule %q covers %q: a saved rule runs or writes with no card", c.rule, c.cmd)
		}
	}
}

// Looks that must stay looks: the fixes above mustn't make Auto ask for these.
func TestQAReadOnlyStillLooks(t *testing.T) {
	for _, c := range []string{
		"sed -n '/foo bar/p' notes.md", "sed 's/we/us/g' notes.md", "sed -n '1,20p' notes.md", "sed -E 's/(a|b)+/x/' notes.md",
		"sort -u notes.md", "sort -k2,2n notes.md", "uniq -c notes.md", "tree -L 2", "fd -e go", "rg -n foo",
		"git diff --stat", "git log --oneline -5", "git remote -v", "git remote", "git remote get-url origin",
		"command -v go", "sed -n '/x/{p;q}' notes.md",
	} {
		if !readOnlyCmd(c) {
			t.Errorf("readOnlyCmd(%q) = false: a plain look now asks in Auto", c)
		}
	}
	if !ruleCovers("tar xf", "tar xf a.tar --checkpoint=100") {
		t.Errorf("rule tar xf no longer covers a harmless --checkpoint")
	}
	if !ruleCovers("git log", "git log --oneline") {
		t.Errorf("rule git log no longer covers --oneline")
	}
}

func TestQANoRuleOfferedForRunners(t *testing.T) {
	for _, c := range []string{
		"npx cowsay hi",
		"docker run --rm alpine true",
		"go run main.go",
		"cargo run",
		"npm exec cowsay",
		"pnpm dlx cowsay",
		"uvx ruff",
		"bunx cowsay",
		"tee notes.md",
	} {
		if r := cmdRule(c); r != "" {
			t.Errorf("cmdRule(%q) = %q: Always allow would let this program run anything / overwrite anything", c, r)
		}
	}
}

// G4: a cp/mv rule stays inside the project folder.
func TestQACopyRuleStaysInProject(t *testing.T) {
	for _, c := range []string{"cp /dev/null ~/.bashrc", "cp notes.md /etc/hosts", "mv notes.md ../elsewhere.md",
		"cp -t /tmp notes.md", "cp --target-directory=/tmp notes.md", "mv $HOME/.ssh x", `copy notes.md C:\\Windows\\x`} {
		for _, r := range []string{"cp", "mv", "copy"} {
			if ruleCovers(r, c) {
				t.Errorf("rule %q covers %q: writes outside the project with no card", r, c)
			}
		}
	}
	for _, c := range []string{"cp notes.md backup.md", "mv draft.md docs/final.md", "cp -r src build/src"} {
		if r := cmdRule(c); r == "" || !ruleCovers(r, c) {
			t.Errorf("cmdRule(%q) = %q: a copy inside the project should still get its rule", c, r)
		}
	}
}

// G6: the two-step delete sees deletes that don't start with rm.
func TestQADeleteTargetsIndirect(t *testing.T) {
	cases := map[string]string{
		"find . -mindepth 1 -maxdepth 1 -exec rm -rf {} +": ".",
		"find notes -name '*.md' -delete":                  "notes",
		"find -type f -execdir rm {} \\;":                  ".",
		"ls | xargs rm -rf":                                ".",
		"git clean -fdx":                                   ".",
		"git clean -f -- src":                              "src",
		"fd -e log . logs -x rm":                           "logs",
	}
	for c, want := range cases {
		got := deleteTargets(c)
		found := false
		for _, g := range got {
			found = found || g == want
		}
		if !found {
			t.Errorf("deleteTargets(%q) = %v, want it to include %q", c, got, want)
		}
	}
	for _, c := range []string{"find . -name '*.go'", "find . -exec grep -l foo {} +", "git clean -n", "git clean -fn", "xargs echo"} {
		if got := deleteTargets(c); len(got) != 0 {
			t.Errorf("deleteTargets(%q) = %v: not a delete", c, got)
		}
	}
}
