package tools

import (
	"encoding/json"
	"fmt"
	"strings"
)

// parallelSafe are tools that only read, with no approval prompt and no shared state,
// so several of them from one model reply can run at the same time (the Argus CLI's
// list, by Desktop names). Writes, commands, git, installs, schedules, anything that
// asks for approval and system_info (it refreshes the shared PC profile) are left out:
// they run one by one and end a run of reads.
var parallelSafe = map[string]bool{
	"file_read": true, "file_list": true, "file_search": true,
	"web_search": true, "fetch_page": true, "get_weather": true, "recall": true,
	"load_skill": true, "use_skill": true, "job_log": true,
}

// ParallelSafe reports whether a call can run beside other read-only calls.
func ParallelSafe(name string) bool { return parallelSafe[name] }

// Concurrent reports whether a call can start beside the other calls of its reply and
// keep running after the reply's other results went back to the model (0.27.0 async
// tool calls, llm.RunAsync): the reads above, and commands and code that don't ask the
// user first (blocked or risky ones run in order, so one approval shows at a time). A GET
// request is a read. Everything else (writes, git, installs, schedules, approvals) runs in
// order.
func Concurrent(name, raw string) bool {
	if parallelSafe[name] {
		return true
	}
	var a map[string]any
	if json.Unmarshal([]byte(raw), &a) != nil {
		return false
	}
	str := func(k string) string { s, _ := a[k].(string); return s }
	switch name {
	case "run_shell":
		cmd := strings.TrimSpace(str("command"))
		return cmd != "" && blocked(cmd) == "" && !risky(cmd)
	case "run_code":
		g := str("code")
		if arr, ok := a["packages"].([]any); ok {
			for _, x := range arr {
				g += "\n" + fmt.Sprint(x)
			}
		}
		return strings.TrimSpace(g) != "" && blocked(g) == "" && !risky(g)
	case "http_request":
		m := strings.ToUpper(strings.TrimSpace(str("method")))
		return m == "" || m == "GET"
	}
	return false
}
