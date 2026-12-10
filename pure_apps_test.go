package main

import (
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/connect"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// 0.34.0: apps from the gateway reach the pure chat as two tools, app_tools and app_run; connected accounts and
// app_connect joined them (internal/connect/lean.go).
func TestPureAppToolsLine(t *testing.T) {
	old := pureAppNamesHook
	pureAppNamesHook = func() []string { return []string{"GitHub", "Gmail"} }
	defer func() { pureAppNamesHook = old }()
	line := pureToolsLine(pureTerm{Shell: "bash", OS: "Linux"}, pureShellName, connect.AppToolsName, connect.AppRunName, connect.AppConnectName)
	if !strings.Contains(line, "Four tools are connected") || !strings.Contains(line, "app_tools, which lists the tools of the user's connected accounts and apps (GitHub, Gmail)") ||
		!strings.Contains(line, "app_run, which runs one of those tools") || !strings.Contains(line, "and app_connect, which shows the user a card to connect an account or app that isn't connected yet") {
		t.Fatalf("line: %s", line)
	}
}

func TestPureFixCallsAppName(t *testing.T) {
	calls := []llm.ToolCall{{ID: "c1"}}
	calls[0].Function.Name = "app_github_list_repos"
	calls[0].Function.Arguments = `{"per_page":5}`
	out, repairs := pureFixCalls(calls, pureShellName, connect.AppToolsName, connect.AppRunName)
	if len(out) != 1 || out[0].Function.Name != connect.AppRunName || len(repairs) != 1 {
		t.Fatalf("out %+v repairs %v", out, repairs)
	}
	if out[0].Function.Arguments != `{"arguments":{"per_page":5},"name":"github_list_repos"}` {
		t.Fatalf("args: %s", out[0].Function.Arguments)
	}
	// app_run itself is left as it is
	calls[0].Function.Name, calls[0].Function.Arguments = connect.AppRunName, `{"name":"github_list_repos"}`
	out, _ = pureFixCalls(calls, pureShellName, connect.AppToolsName, connect.AppRunName)
	if out[0].Function.Name != connect.AppRunName || out[0].Function.Arguments != `{"name":"github_list_repos"}` {
		t.Fatalf("app_run: %+v", out[0])
	}
}
