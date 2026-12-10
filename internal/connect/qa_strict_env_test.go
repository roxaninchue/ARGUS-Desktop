package connect

import (
	"strings"
	"testing"
)

// QA 2026-12-10 (QS-04): local MCP servers don't inherit secret-looking variables.
func TestMCPBaseEnvDropsSecrets(t *testing.T) {
	in := []string{"PATH=/usr/bin", "HOME=/home/qa", "LANG=C", "GROQ_API_KEY=gsk", "OPENAI_API_KEY=sk", "AWS_SECRET_ACCESS_KEY=x", "AWS_PROFILE=p", "GITHUB_TOKEN=t", "DB_PASSWORD=p", "SSH_AUTH_SOCK=/tmp/a", "NODE_OPTIONS=--x", "ARGUS_SESSION_TOKEN=s", "=C:=C:\\"}
	out := strings.Join(mcpBaseEnv(in), "\n")
	for _, keep := range []string{"PATH=", "HOME=", "LANG=", "NODE_OPTIONS="} {
		if !strings.Contains(out, keep) {
			t.Errorf("dropped %s", keep)
		}
	}
	for _, drop := range []string{"GROQ", "OPENAI", "AWS_", "GITHUB_TOKEN", "DB_PASSWORD", "SSH_AUTH_SOCK", "ARGUS_SESSION_TOKEN"} {
		if strings.Contains(out, drop) {
			t.Errorf("kept %s", drop)
		}
	}
}
