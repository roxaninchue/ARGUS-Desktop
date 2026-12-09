package tools

import "testing"

// Audit 2026-12-09: moving the user's files out of the project or emptying a file asks first in Auto.
func TestRiskyMovesAndEmpties(t *testing.T) {
	for _, c := range []string{
		"mv ~ /tmp/gone", "mv ~/Documents /tmp/x", "mv ~/.ssh /tmp/x", "mv /etc/hosts /tmp/h", "mv -f ../src /tmp/x",
		"truncate -s 0 ~/notes.txt", "truncate -s0 notes.txt", ": > ~/thesis.docx", "> report.docx", "true > a.txt",
		"cd src && mv ~/.config/app /tmp/a", "Move-Item ~/Documents C:/tmp", "Clear-Content notes.txt",
	} {
		if !Risky(c) {
			t.Errorf("Risky(%q) = false, want true", c)
		}
	}
	for _, c := range []string{"mv build/a.o build/b.o", "mv old.txt new.txt", "git mv a b", "echo hi >> log.txt", "ls -la", "go test ./..."} {
		if Risky(c) {
			t.Errorf("Risky(%q) = true, want false", c)
		}
	}
}
