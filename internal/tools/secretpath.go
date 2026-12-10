package tools

import (
	"os"
	"path/filepath"
	"strings"
)

// SecretPath (QA 2026-12-10) is true for a file or folder that holds keys, tokens, passwords or a
// browser's saved logins: the credPath and deskCred lists the shell guard already uses. run_shell asks
// before `cat ~/.ssh/id_rsa`-style reads of these, but file_read and the browser's file:// pages read
// them with no card, and the text went to the model provider. Symlinks are followed.
func SecretPath(p string) bool {
	p = strings.TrimSpace(p)
	if p == "" {
		return false
	}
	cands := []string{p}
	if r, err := filepath.EvalSymlinks(p); err == nil && r != p {
		cands = append(cands, r)
	}
	home, _ := os.UserHomeDir()
	for _, c := range cands {
		c = filepath.ToSlash(c)
		forms := []string{c}
		if h := filepath.ToSlash(home); h != "" && strings.HasPrefix(c, h+"/") {
			forms = append(forms, "~/"+strings.TrimPrefix(c, h+"/"))
		}
		for _, f := range forms {
			if credPath.MatchString(" "+f) || deskCred.MatchString(f) {
				return true
			}
		}
	}
	return false
}
