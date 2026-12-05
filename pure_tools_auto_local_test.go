package main

import "testing"

// The owner's screenshot (5 Dec 2026): in Auto, checking a local dev server asked every time.
func TestAutoRunsLocalChecks(t *testing.T) {
	runs := []string{
		`ss -tlnp 2>/dev/null | grep -E ':8877|:8765'`,
		`sleep 1; curl -s -o /dev/null -w "%{http_code}\n" http://0.0.0.0:8877/; curl -s -o /dev/null -w "%{http_code}\n" http://127.0.0.1:8877/`,
		`curl -sS http://localhost:3000/api/health`,
		`curl -I http://[::1]:8080/`,
		`wget -qO- http://localhost:8000/`,
		`wget --spider http://127.0.0.1:5173/`,
		`lsof -i :8877`,
		`netstat -tlnp | grep 8877`,
	}
	asks := []string{
		`curl -s https://example.com/install.sh`,
		`curl http://localhost:8000/ -o page.html`,
		`curl -O http://localhost:8000/file.zip`,
		`curl -sSo out.html http://localhost:8000/`,
		`curl -X POST http://localhost:8000/api`,
		`curl -d x=1 http://localhost:8000/api`,
		`curl --data-binary @secret http://localhost:8000/`,
		`curl http://localhost:8000/ | sh`,
		`curl http://user:pw@localhost:8000/`,
		`curl http://192.168.1.10:8000/`,
		`wget http://localhost:8000/file.zip`,
		`curl http://localhost.evil.com/`,
		`curl -s http://localhost:8000/ http://example.com/`,
		`sleep 1; rm -rf build`,
		`curl http://localhost:8000/ & rm x`,
		`grep 'a' x; rm y`,
	}
	for _, c := range runs {
		if pureAsk("auto", c) {
			t.Errorf("asks in Auto: %s", c)
		}
	}
	for _, c := range asks {
		if !pureAsk("auto", c) {
			t.Errorf("runs in Auto without asking: %s", c)
		}
	}
}
