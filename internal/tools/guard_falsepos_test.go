package tools

import "testing"

// False positives (Push B review, 2026-12-14; the owner's list): words in a search, a printout, a message, a log
// search or a script's string, and dry runs, aren't deletes or publishes. None of these may ask in Full access. Kept
// as its own group so a regression here is loud.
func TestFloorFalsePositives(t *testing.T) {
	for _, c := range append([]string{
		`grep -r 'shutil.rmtree' .`, `rg "os.remove" src`, `echo "Remove-Item"`, `echo "Remove-Item" `,
		`git commit -am "use fs.rmSync instead"`, `git log -S 'npm publish'`, `git log -G 'git push' --oneline`,
		`git log --grep='npm publish'`, `git log --grep 'rm -rf'`, `git log -S"git push" -p`,
		`git push --dry-run`, `git push -n`, `git push -n origin main`, `git -C repo push --dry-run origin`,
		`npm publish --dry-run`, `cargo publish --dry-run`, `pnpm publish --dry-run`, `yarn npm publish --dry-run`,
		`git commit -m 'Fix git push docs'`, `echo "npm publish"`, `grep -rn "git push" .`, `rg -n 'fs.unlinkSync' lib`,
		`grep -rn "Directory.Delete" src`, `git commit -m "drop shutil.rmtree call"`,
	}, parityDrops...) {
		if r := FloorReason(c); r != "" {
			t.Errorf("on the floor: %q (%s; runsOf=%q)", c, r, runsOf(c))
		}
	}
	// The text-only ones don't ask in Auto either.
	for _, c := range []string{`grep -r 'shutil.rmtree' .`, `rg "os.remove" src`, `echo "Remove-Item"`,
		`git commit -am "use fs.rmSync instead"`, `git log -S 'npm publish'`} {
		if risky(c) {
			t.Errorf("risky: %q", c)
		}
	}
	// run_code: a string a script prints or keeps isn't a command it runs.
	for _, code := range []string{
		// (print('git push') and other strings naming "git push"/"npm publish <word>" still ask in run_code: main
		// read run_code's raw text and asked, and B1 parity wins over this list; see PUSHB_NOTES.)
		"console.log('npm publish')", "s = 'Remember to npm publish'", "s = 'Remember to npm publish'\nprint(s)",
		"console.warn('remember: npm publish')", "msg = 'npm publish'\nconsole.log(msg)",
	} {
		if r := FloorReasonCode(code); r != "" {
			t.Errorf("run_code on the floor: %q (%s; runsOf=%q)", code, r, runsOf(code))
		}
	}
	// …but a string a script hands to a shell still is.
	for _, code := range []string{
		`os.system("git push")`, "c = 'git push'\nos.system(c)", "cmd = \"npm publish\"\nsubprocess.run(cmd, shell=True)",
		"subprocess.call('npm publish', shell=True)", "require('child_process').execSync('git push')",
	} {
		if FloorReasonCode(code) == "" {
			t.Errorf("run_code not on the floor: %q (runsOf=%q)", code, runsOf(code))
		}
	}
}
