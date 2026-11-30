package tools

import (
	"encoding/json"
	"testing"
)

func pj(m map[string]any) string { b, _ := json.Marshal(m); return string(b) }

type call struct{ name, args, res string }

func run(cs ...call) *Proof {
	p := &Proof{}
	for _, c := range cs {
		p.Note(c.name, c.args, c.res)
	}
	return p
}

func TestProof(t *testing.T) {
	writeScript := call{"file_write", pj(map[string]any{"path": "/home/luke/.local/bin/free", "content": "#!/bin/sh\n"}), "Wrote /home/luke/.local/bin/free"}
	chmod := call{"run_shell", pj(map[string]any{"command": "chmod +x ~/.local/bin/free"}), "exit 0 · cwd /home/luke\n"}
	ls := call{"run_shell", pj(map[string]any{"command": "ls -la ~/.local/bin/free && which free"}), "exit 0 · cwd /home/luke\n-rwx free"}
	readBack := call{"file_read", pj(map[string]any{"path": "/home/luke/.local/bin/free"}), "#!/bin/sh"}
	runIt := call{"run_shell", pj(map[string]any{"command": "cd /tmp && free -p \"hello\""}), "exit 0 · cwd /tmp\nHi there!"}
	runFails := call{"run_shell", pj(map[string]any{"command": "cd /tmp && free -p \"hello\""}), "exit 1 · cwd /tmp\nGray: command not found"}

	cases := []struct {
		name     string
		calls    []call
		untested bool
	}{
		{"nothing changed", []call{{"web_search", `{"query":"x"}`, "results"}}, false},
		{"the free script: written, chmod, said done", []call{writeScript, chmod}, true},
		{"ls/which is not running it", []call{writeScript, chmod, ls}, true},
		{"reading a script back is not running it", []call{writeScript, readBack}, true},
		{"ran it and it worked", []call{writeScript, chmod, runIt}, false},
		{"ran it and it failed", []call{writeScript, chmod, runFails}, true},
		{"failed, fixed, ran again", []call{writeScript, runFails, {"file_edit", pj(map[string]any{"path": "/home/luke/.local/bin/free"}), "Edited"}, runIt}, false},
		{"edit after the good run", []call{writeScript, runIt, {"file_edit", pj(map[string]any{"path": "/home/luke/.local/bin/free"}), "Edited"}}, true},
		{"notes file read back", []call{{"file_write", pj(map[string]any{"path": "notes/plan.md"}), "Wrote"}, {"file_read", pj(map[string]any{"path": "notes/plan.md"}), "# plan"}}, false},
		{"notes file not read back", []call{{"file_write", pj(map[string]any{"path": "notes/plan.md"}), "Wrote"}}, true},
		{"refused write changes nothing", []call{{"file_write", pj(map[string]any{"path": "a.py"}), "Refused: the user did NOT approve"}}, false},
		{"heredoc write is a change", []call{{"run_shell", pj(map[string]any{"command": "cat > ~/bin/x <<'EOF'\ncurl https://api.free.ai/v1/chat/ -d \"$1\"\nEOF\nchmod +x ~/bin/x"}), "exit 0"}}, true},
		{"install then version check", []call{{"install_tool", `{"name":"jq"}`, "Installed jq"}, {"run_shell", `{"command":"jq --version"}`, "exit 0\njq-1.7"}}, false},
		{"go test after an edit", []call{{"file_edit", pj(map[string]any{"path": "main.go"}), "Edited"}, {"run_shell", `{"command":"go test ./..."}`, "exit 0\nok"}}, false},
		{"server checked with curl", []call{{"file_write", pj(map[string]any{"path": "server.py"}), "Wrote"}, {"run_shell", `{"command":"python3 server.py","background":true}`, "[server on http://localhost:8000]"}, {"http_request", `{"url":"http://localhost:8000"}`, "200 OK"}}, false},
		{"git status after commit is not a check", []call{{"file_edit", pj(map[string]any{"path": "a.go"}), "Edited"}, {"git", `{"args":"status"}`, "clean"}}, true},
	}
	for _, c := range cases {
		if got := run(c.calls...).Untested(); got != c.untested {
			t.Errorf("%s: Untested() = %v, want %v", c.name, got, c.untested)
		}
	}
	if n := run(writeScript, chmod).VerifyNote(); n != VerifyRunNote {
		t.Errorf("a script needs the run note, got %q", n)
	}
	if n := run(writeScript, runFails).VerifyNote(); n != VerifyFailedNote {
		t.Errorf("a failed run needs the failed note, got %q", n)
	}
	if n := run(call{"file_write", pj(map[string]any{"path": "a.md"}), "Wrote"}).VerifyNote(); n != VerifyNote {
		t.Errorf("a doc needs the plain note, got %q", n)
	}
}

func TestShellKind(t *testing.T) {
	for cmd, want := range map[string]string{
		"mkdir -p ~/.config/free && echo 'k' > ~/.config/free/api_key && chmod 600 ~/.config/free/api_key": "change",
		"pip install requests":                  "change",
		"ls -la && cat x":                       "read",
		"free -p hi":                            "check",
		"cd /tmp && ./run.sh":                   "check",
		"echo \"a; python3 x\" > f":             "change",
		"curl -s https://api.free.ai/health":    "check",
		"sed -i 's/Gray:/Gray/' ~/.local/bin/f": "change",
		"echo argus-43-ok":                      "read",
		"echo hi > out.txt":                     "change",
		"cd /tmp":                               "",
	} {
		if got, _ := shellKind(cmd); got != want {
			t.Errorf("shellKind(%q) = %q, want %q", cmd, got, want)
		}
	}
}
