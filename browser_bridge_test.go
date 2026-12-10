//go:build linux

package main

// A dev bridge for screenshots of the Browser view with a real browser behind it (ci/browser_shots.py):
// BROWSER_BRIDGE=127.0.0.1:8765 go test -run TestBrowserBridge -timeout 10m .
// It serves the App's Browser* methods at POST /call/<Method> (JSON array of args), the browser
// tool at POST /tool (its JSON args), and the events at GET /events (server-sent events).
// Skipped unless BROWSER_BRIDGE is set.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

func TestBrowserBridge(t *testing.T) {
	addr := os.Getenv("BROWSER_BRIDGE")
	if addr == "" {
		t.Skip("set BROWSER_BRIDGE=host:port")
	}
	a, _ := browserTest(t)
	var mu sync.Mutex
	subs := map[chan string]bool{}
	setTermEmitHook(func(name string, payload any) {
		b, _ := json.Marshal(map[string]any{"name": name, "data": payload})
		mu.Lock()
		for ch := range subs {
			select {
			case ch <- string(b):
			default:
			}
		}
		mu.Unlock()
	})
	cors := func(w http.ResponseWriter) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "*")
	}
	mux := http.NewServeMux()
	mux.Handle(browserFrameRoute, browserFrameHandler(http.NotFoundHandler()))
	mux.HandleFunc("/call/", func(w http.ResponseWriter, r *http.Request) {
		cors(w)
		if r.Method == http.MethodOptions {
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/call/")
		m := reflect.ValueOf(a).MethodByName(name)
		if !m.IsValid() || !strings.HasPrefix(name, "Browser") {
			http.Error(w, "no method", 404)
			return
		}
		var raw []json.RawMessage
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &raw)
		in := make([]reflect.Value, m.Type().NumIn())
		for i := range in {
			p := reflect.New(m.Type().In(i))
			if i < len(raw) {
				_ = json.Unmarshal(raw[i], p.Interface())
			}
			in[i] = p.Elem()
		}
		out := m.Call(in)
		var res any
		if len(out) > 0 {
			res = out[0].Interface()
		}
		_ = json.NewEncoder(w).Encode(res)
	})
	mux.HandleFunc("/tool", func(w http.ResponseWriter, r *http.Request) {
		cors(w)
		if r.Method == http.MethodOptions {
			return
		}
		body, _ := io.ReadAll(r.Body)
		fmt.Fprint(w, tools.Run(a.env, "browser", string(body)))
	})
	mux.HandleFunc("/events", func(w http.ResponseWriter, r *http.Request) {
		cors(w)
		w.Header().Set("Content-Type", "text/event-stream")
		fl, _ := w.(http.Flusher)
		ch := make(chan string, 64)
		mu.Lock()
		subs[ch] = true
		mu.Unlock()
		defer func() { mu.Lock(); delete(subs, ch); mu.Unlock() }()
		for {
			select {
			case s := <-ch:
				fmt.Fprintf(w, "data: %s\n\n", s)
				if fl != nil {
					fl.Flush()
				}
			case <-r.Context().Done():
				return
			}
		}
	})
	srv := &http.Server{Addr: addr, Handler: mux}
	go func() { _ = srv.ListenAndServe() }()
	defer srv.Close()
	d := 8 * time.Minute
	if s := os.Getenv("BROWSER_BRIDGE_FOR"); s != "" {
		if v, err := time.ParseDuration(s); err == nil {
			d = v
		}
	}
	t.Logf("bridge on %s for %s", addr, d)
	time.Sleep(d)
}
