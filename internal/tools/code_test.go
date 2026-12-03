package tools

import "testing"

// Shell snippets sent with no language run as bash, not Python (0.36.0 Stage 5 review).
func TestGuessLangShell(t *testing.T) {
	for code, want := range map[string]string{
		"echo hi": "bash", "ls -la": "bash", "cd src && make": "bash",
		"print(1)": "python", "console.log(1)": "node", "package main\nfunc main(){}": "go",
		"x = [y for y in range(3)]": "python", "#!/bin/sh\necho hi": "bash",
	} {
		if got := GuessLang(code); got != want {
			t.Errorf("%q: %s, want %s", code, got, want)
		}
	}
}

// A language as run_code takes it, and one it doesn't ("" = not one of them).
func TestLangName(t *testing.T) {
	for in, want := range map[string]string{"py": "python", "Python3": "python", "js": "node", "shell": "bash", "golang": "go", "pwsh": "powershell"} {
		if got := LangName(in); got != want {
			t.Errorf("LangName(%q) = %q, want %q", in, got, want)
		}
	}
	if got := LangName("cobol"); got != "" {
		t.Errorf("cobol: %q", got)
	}
}
