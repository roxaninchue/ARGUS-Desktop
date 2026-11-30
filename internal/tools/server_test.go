package tools

import (
	"net/http"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
)

// 0.25.2: commands that keep running go to a job by themselves; what they serve is read from their output.
func TestLooksLikeServer(t *testing.T) {
	yes := []string{"go run .", "cd /root/hello_server && go run .", "npm run dev", "pnpm dev", "python3 -m http.server 8000", "flask run", "uvicorn app:app --port 8000", "node server.js", "php -S localhost:8000", "npx vite"}
	no := []string{"go build ./...", "go test ./...", "npm run build", "npm test", "go run . &", "nohup go run . > log &", "ls -la", "go version", "python3 script.py", "go run . --help"}
	for _, c := range yes {
		if !LooksLikeServer(c) {
			t.Errorf("should be a server: %q", c)
		}
	}
	for _, c := range no {
		if LooksLikeServer(c) {
			t.Errorf("not a server: %q", c)
		}
	}
	urls := map[string]string{
		"Serving HTTP on 0.0.0.0 port 8000 (http://0.0.0.0:8000/) ...": "http://localhost:8000",
		"Listening on :8080":                   "http://localhost:8080",
		"server started on port 3000":          "http://localhost:3000",
		"  ➜  Local:   http://localhost:5173/": "http://localhost:5173",
		"compiling...":                         "",
	}
	for in, want := range urls {
		if got := ServerURL(in); got != want {
			t.Errorf("ServerURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestServerInForegroundBecomesJob(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("posix shell")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("needs python3")
	}
	e := &Env{Shell: NewShell("bash", "/bin/bash", t.TempDir()), Jobs: &Jobs{}, Yolo: true, JobOwner: "bot:x"}
	t0 := time.Now()
	out := Run(e, "run_shell", `{"command":"python3 -u -m http.server 18432 --bind 127.0.0.1"}`)
	if time.Since(t0) > 20*time.Second || !strings.Contains(out, "background job 1") || !strings.Contains(out, "[server on http://localhost:18432") {
		t.Fatalf("after %s: %q", time.Since(t0), out)
	}
	if _, err := http.Get("http://localhost:18432/"); err != nil {
		t.Fatalf("not serving: %v", err)
	}
	if js := e.Jobs.Owned("bot:x"); len(js) != 1 || js[0].URL != "http://localhost:18432" {
		t.Fatalf("owned: %+v", js)
	}
	if got := Run(&Env{Jobs: e.Jobs, JobOwner: "bot:other"}, "job_stop", `{"id":1}`); got != "No such job." {
		t.Fatalf("another owner stopped it: %q", got)
	}
	Run(e, "job_stop", `{"id":1}`)
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if _, err := http.Get("http://localhost:18432/"); err != nil {
			return
		}
	}
	t.Fatal("job_stop left the server running")
}
