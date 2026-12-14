package tools

import (
	"strings"
	"testing"
)

// Push B review (2026-12-14), Argus_Loop.md Invariant 7: each of these ran in Full access with no card, because the
// floor read the raw text. Each must be on the floor, and ask in Auto (risky).
func TestFloorReadsWhatRuns(t *testing.T) {
	del := "it permanently deletes files that may be yours"
	pub := "it publishes outside this computer"
	for c, want := range map[string]string{
		// 7a: a script's argument list
		`subprocess.run(['git','push','origin','main'])`:                                   pub,
		`subprocess.run(["npm","publish"], check=True)`:                                    pub,
		`import subprocess; subprocess.check_call(["npm", "publish"])`:                     pub,
		"const { execFileSync } = require('child_process');\nexecFileSync('git',['push'])": pub,
		`execFileSync('git', ['push', 'origin', 'HEAD'], {stdio: 'inherit'})`:              pub,
		`require('child_process').spawn('rm',['-rf', os.homedir()+'/x'])`:                  del,
		`spawnSync("rm", ["-rf", path.join(os.homedir(), "stuff")])`:                       del,
		`subprocess.run(['rm', '-rf', os.path.expanduser('~/stuff')])`:                     del,
		`os.system("git push origin main")`:                                                pub,
		`subprocess.call('npm publish', shell=True)`:                                       pub,
		`child_process.execSync(` + "`git push`" + `)`:                                     pub,
		`cmd = ['git', 'push']` + "\nsubprocess.run(cmd)":                                  pub,
		`args = ["rm", "-rf", folder]` + "\nsubprocess.run(args)":                          del,
		`os.system(f"rm -rf {folder}")`:                                                    del,
		`Process.Start("git", "push")`:                                                     pub,
		// 7b: a heredoc fed to an interpreter
		"bash <<'EOF'\nrm -rf ~/x\nEOF":                                             del,
		"bash <<EOF\ngit push origin main\nEOF":                                     pub,
		"cat <<EOF | sh\nrm -rf ~/x\nEOF":                                           del,
		"cat <<'EOF' | bash -s\nnpm publish\nEOF":                                   pub,
		"python3 - <<EOF\nimport os\nos.remove('/home/me/thesis.docx')\nEOF":        del,
		"python3 - <<'PY'\nimport subprocess\nsubprocess.run(['git','push'])\nPY":   pub,
		"node <<'JS'\nrequire('child_process').execFileSync('npm',['publish'])\nJS": pub,
		"sh <<-EOF\n\trm -rf ~/x\n\tEOF":                                            del,
		"perl <<'EOF'\nsystem('git push');\nEOF":                                    pub,
		"zsh << END\ncd site && npm publish\nEND":                                   pub,
		"cat <<EOF > x.sh && bash x.sh\nrm -rf ~/x\nEOF":                            del,
		"bash <<< 'rm -rf ~/x'":                                                     del,
		"echo 'rm -rf ~/x' | sh":                                                    del,
		"printf 'git push\\n' | bash":                                               pub,
		// 7c: wrappers, shell options that take a value, + options
		"bash -euo pipefail -c 'rm -rf ~/x'":                      del,
		"bash -o pipefail -c 'git push'":                          pub,
		"bash -O extglob -c 'rm -rf ~/x'":                         del,
		"bash +o posix -c 'npm publish'":                          pub,
		"bash +e -c 'git push'":                                   pub,
		"sh -ec 'git push'":                                       pub,
		"bash -lc 'cd site && npm publish'":                       pub,
		"zsh -f -c 'rm -rf ~/x'":                                  del,
		"bash --norc --noprofile -c 'git push'":                   pub,
		"bash --rcfile /dev/null -c 'git push'":                   pub,
		"env -i PATH=/usr/bin git push":                           pub,
		"env -u HOME -C /tmp git push":                            pub,
		"env -S 'git push origin'":                                pub,
		"sudo -E git push":                                        pub,
		"sudo -u me -E rm -rf /home/me/x":                         del,
		"time -p git push":                                        pub,
		"nohup npm publish &":                                     pub,
		"exec git push":                                           pub,
		"command git push":                                        pub,
		"xargs -I{} git push origin {}":                           pub,
		"echo x | xargs -n 1 -P 4 rm -f":                          del,
		"strace -f -e trace=file git push":                        pub,
		"strace -o /tmp/t.log -s 200 npm publish":                 pub,
		"parallel -j 4 rm ::: a.txt b.txt":                        del,
		"parallel git push ::: origin backup":                     pub,
		"nice -n 10 git push":                                     pub,
		"ionice -c 3 -n 7 rm -rf ~/x":                             del,
		"timeout -s KILL 30 git push":                             pub,
		"timeout 5m npm publish":                                  pub,
		"stdbuf -oL -e0 git push":                                 pub,
		"watch -n 5 'git push'":                                   pub,
		"su -c 'rm -rf /home/me/x' me":                            del,
		"eval 'git push'":                                         pub,
		"find . -name '*.md' -exec sh -c 'rm -f \"$1\"' _ {} \\;": del,
		"sudo env FOO=1 nice -n 5 timeout 60 bash -c 'git push'":  pub,
		"busybox sh -c 'rm -rf ~/x'":                              del,
		"x=git; $x push":                                          pub,
		"cmd /c git push":                                         pub,
		// 7e: closed cases
		`"git" push`: pub, `g\it push`: pub, `'git' 'push'`: pub, `g""it push`: pub, `$'\x67\x69\x74' push`: pub,
		"git${IFS}push":                          pub,
		"sh -c 'git push'":                       pub,
		"git --no-pager push":                    pub,
		"cd site && git push":                    pub,
		"(cd site && npm publish)":               pub,
		"$(git push)":                            pub,
		"echo \"$(git push)\"":                   pub,
		"rm -rf ~/stuff":                         del,
		"cd ~ && rm -rf stuff":                   del,
		"(rm -rf docs)":                          del,
		"find . -name '*.txt' | xargs rm":        del,
		"find ~/Documents -name '*.bak' -delete": del,
		"git commit -m 'x' && git push":          pub,
		"git commit -m \"$(git push)\"":          pub,
	} {
		if got := FloorReason(c); got != want {
			t.Errorf("FloorReason(%q) = %q, want %q\n  runs: %q", c, got, want, runsOf(c))
		}
		if !risky(c) {
			t.Errorf("%q runs without asking in Auto", c)
		}
	}
}

// git clean -f deletes untracked files for good: on the floor, in any spelling; a dry run isn't.
func TestFloorGitClean(t *testing.T) {
	for _, c := range []string{"git clean -fd", "git --no-pager clean -fdx", "git -C repo clean -f", "cd repo && git clean -xdf",
		"git clean --force", "bash -c 'git clean -fd'", `subprocess.run(['git','clean','-fdx'])`} {
		if FloorReason(c) == "" || !risky(c) {
			t.Errorf("%q isn't on the floor (runs: %q)", c, runsOf(c))
		}
	}
	for _, c := range []string{"git clean -n", "git clean -nd", "git clean --dry-run -fd", "git status", "git clean -i"} {
		if r := FloorReason(c); r != "" {
			t.Errorf("%q is on the floor: %s", c, r)
		}
	}
}

// 7d: words inside a message, a printout, a search or a lookup aren't commands. None of these is on the floor, and
// none asks in Auto.
func TestFloorIgnoresText(t *testing.T) {
	for _, c := range []string{
		"command -v rm", "command -V git", "which rm", "type rm", "type -a git", "whereis rm", "man rm",
		"git commit -m 'Fix git push docs'", `git commit -m "npm publish notes"`, "git commit -am 'rm -rf the old cache docs'",
		"git commit --message='git push now works'", "git commit --message 'git push now works'", "git commit -m'git push fix'",
		"git tag -a v1 -m 'npm publish v1'", "git stash push -m 'before git push'", "git merge -m 'merge before npm publish' dev",
		`echo "npm publish"`, "echo 'git push origin main'", "echo git push", "printf '%s\\n' 'rm -rf ~/x'",
		`grep -r "rm -rf" .`, `grep -rn "git push" docs/`, "rg 'npm publish' -g '*.md'", `git grep "git push"`,
		`git log --grep="push"`, "if command -v rm >/dev/null; then echo ok; fi",
		"which git && git status", "cat README.md | grep 'npm publish'",
		"cat > deploy.sh <<'EOF'\ngit push origin main\nnpm publish\nEOF",
		"cat > clean.sh <<EOF\nrm -rf ~/x\nEOF\nchmod +x clean.sh",
		"python3 -c 'print(1)'", "x = 1  # git push later",
	} {
		if r := FloorReason(c); r != "" {
			t.Errorf("%q is on the floor: %s (runs: %q)", c, r, runsOf(c))
		}
		if risky(c) {
			t.Errorf("%q asks in Auto (runs: %q)", c, runsOf(c))
		}
	}
}

// The reader itself: what a few commands read as.
func TestRunsOf(t *testing.T) {
	for c, want := range map[string]string{
		"sudo -E git push":                               "git push",
		"bash -euo pipefail -c 'rm -rf ~/x'":             "rm -rf ~/x",
		"git commit -m 'Fix git push docs'":              "git commit -m",
		"command -v rm":                                  "command",
		`subprocess.run(['git','push','origin','main'])`: "git push origin main",
		"timeout -k 5 30 nice -n 2 git push":             "git push",
	} {
		lines := strings.Split(runsOf(c), "\n")
		found := false
		for _, l := range lines {
			if l == want {
				found = true
			}
		}
		if !found {
			t.Errorf("runsOf(%q) = %q, want a line %q", c, lines, want)
		}
	}
	// Bounded: a long text with stray apostrophes reads quickly and stops at its limit.
	long := strings.Repeat("don't stop ", 40000)
	if r := runsOf(long); len(r) == 0 {
		t.Error("a long text read as nothing")
	}
	// A "<<" that never ends isn't a heredoc: the lines after it are still read.
	if FloorReason("echo $((1<<2))\nrm -rf ~/x") == "" {
		t.Error("an unterminated << hid the next line")
	}
}
