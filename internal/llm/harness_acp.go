package llm

// ACP (Agent Client Protocol, agentclientprotocol.com): JSON-RPC 2.0 over the agent's
// stdin/stdout, one JSON message per line. Argus is the client. It offers the agent no file
// system and no terminal, refuses every permission it asks for, and keeps only the text the
// agent writes: the agent is a model source, never the one acting.

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
)

type rpcMsg struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

type acpConn struct {
	w       io.Writer
	wmu     sync.Mutex
	next    int
	pmu     sync.Mutex
	pending map[string]chan rpcMsg
	onText  func(string)
	done    chan struct{}
	err     error
}

func (c *acpConn) send(m any) error {
	b, _ := json.Marshal(m)
	c.wmu.Lock()
	defer c.wmu.Unlock()
	_, err := c.w.Write(append(b, '\n'))
	return err
}

func (c *acpConn) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	c.pmu.Lock()
	c.next++
	id := fmt.Sprint(c.next)
	ch := make(chan rpcMsg, 1)
	c.pending[id] = ch
	c.pmu.Unlock()
	if err := c.send(map[string]any{"jsonrpc": "2.0", "id": c.next, "method": method, "params": params}); err != nil {
		return nil, err
	}
	select {
	case m := <-ch:
		if m.Error != nil {
			return nil, &HTTPError{Code: 502, Body: fmt.Sprintf("%s: %s", method, m.Error.Message)}
		}
		return m.Result, nil
	case <-c.done:
		if c.err != nil {
			return nil, c.err
		}
		return nil, errNoReply
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// read handles everything the agent sends until its output closes.
func (c *acpConn) read(r io.Reader) {
	defer close(c.done)
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "{") {
			continue // some agents log to stdout
		}
		var m rpcMsg
		if json.Unmarshal([]byte(line), &m) != nil {
			continue
		}
		switch {
		case m.Method != "" && len(m.ID) > 0:
			c.answer(m)
		case m.Method == "session/update":
			c.update(m.Params)
		case m.Method == "" && len(m.ID) > 0:
			id := strings.Trim(string(m.ID), `"`)
			c.pmu.Lock()
			ch := c.pending[id]
			delete(c.pending, id)
			c.pmu.Unlock()
			if ch != nil {
				ch <- m
			}
		}
	}
	c.err = sc.Err()
}

// answer replies to a request from the agent: every permission is refused, and the file
// system and terminal aren't offered.
func (c *acpConn) answer(m rpcMsg) {
	if m.Method == "session/request_permission" {
		var p struct {
			Options []struct {
				OptionID string `json:"optionId"`
				Kind     string `json:"kind"`
			} `json:"options"`
		}
		_ = json.Unmarshal(m.Params, &p)
		outcome := map[string]any{"outcome": "cancelled"}
		for _, o := range p.Options {
			if strings.HasPrefix(o.Kind, "reject") {
				outcome = map[string]any{"outcome": "selected", "optionId": o.OptionID}
				break
			}
		}
		_ = c.send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{"outcome": outcome}})
		return
	}
	_ = c.send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32601, "message": "not offered by this client"}})
}

func (c *acpConn) update(raw json.RawMessage) {
	var p struct {
		Update struct {
			Kind    string `json:"sessionUpdate"`
			Content struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"update"`
	}
	if json.Unmarshal(raw, &p) == nil && p.Update.Kind == "agent_message_chunk" && p.Update.Content.Type == "text" && c.onText != nil {
		c.onText(p.Update.Content.Text)
	}
}

type acpSession struct {
	conn   *acpConn
	id     string
	models []string
	stop   func()
}

// startACP launches the agent and opens a session in dir.
func startACP(ctx context.Context, h *Harness, dir string, onText func(string)) (*acpSession, error) {
	cmd := harnessCmd(ctx, h, dir, h.Args...)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var errb strings.Builder
	cmd.Stderr = &limitWriter{b: &errb, n: 4000}
	if err := cmd.Start(); err != nil {
		return nil, &HTTPError{Code: 502, Body: h.Name + " didn't start: " + err.Error()}
	}
	c := &acpConn{w: in, pending: map[string]chan rpcMsg{}, onText: onText, done: make(chan struct{})}
	go c.read(out)
	stop := func() {
		_ = in.Close()
		select {
		case <-c.done:
		case <-time.After(2 * time.Second):
		}
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}
	fail := func(err error) (*acpSession, error) {
		stop()
		if e := strings.TrimSpace(errb.String()); e != "" {
			if len(e) > 400 {
				e = e[len(e)-400:]
			}
			return nil, &HTTPError{Code: 502, Body: fmt.Sprintf("%s: %v (%s)", h.Name, err, e)}
		}
		return nil, err
	}
	_, err = c.call(ctx, "initialize", map[string]any{
		"protocolVersion":    1,
		"clientCapabilities": map[string]any{"fs": map[string]any{"readTextFile": false, "writeTextFile": false}, "terminal": false},
		"clientInfo":         map[string]any{"name": "argus-desktop", "version": "1"},
	})
	if err != nil {
		return fail(err)
	}
	res, err := c.call(ctx, "session/new", map[string]any{"cwd": dir, "mcpServers": []any{}})
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "auth") {
			err = &HTTPError{Code: 401, Body: h.Name + " isn't signed in. Sign in to it once in a terminal, then try again."}
		}
		return fail(err)
	}
	var s struct {
		SessionID string `json:"sessionId"`
		Models    struct {
			Available []struct {
				ModelID string `json:"modelId"`
			} `json:"availableModels"`
		} `json:"models"`
	}
	_ = json.Unmarshal(res, &s)
	if s.SessionID == "" {
		return fail(errNoReply)
	}
	ss := &acpSession{conn: c, id: s.SessionID, stop: stop}
	for _, m := range s.Models.Available {
		ss.models = append(ss.models, m.ModelID)
	}
	return ss, nil
}

func runACP(ctx context.Context, h *Harness, model, prompt, dir string) (string, error) {
	var mu sync.Mutex
	var b strings.Builder
	s, err := startACP(ctx, h, dir, func(t string) {
		mu.Lock()
		b.WriteString(t)
		mu.Unlock()
	})
	if err != nil {
		return "", err
	}
	defer s.stop()
	if model != "" {
		if _, err := s.conn.call(ctx, "session/set_model", map[string]any{"sessionId": s.id, "modelId": model}); err != nil && len(s.models) > 0 {
			return "", &HTTPError{Code: 404, Body: fmt.Sprintf("%s has no model %q", h.Name, model)}
		}
	}
	if _, err := s.conn.call(ctx, "session/prompt", map[string]any{"sessionId": s.id, "prompt": []any{map[string]any{"type": "text", "text": prompt}}}); err != nil {
		return "", err
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.TrimSpace(b.String()) == "" {
		return "", &HTTPError{Code: 502, Body: h.Name + " gave no reply"}
	}
	return b.String(), nil
}

// acpModels asks an ACP agent which models its session offers.
func acpModels(ctx context.Context, h *Harness) []string {
	dir, err := os.MkdirTemp("", "argus-harness-")
	if err != nil {
		return nil
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	s, err := startACP(ctx, h, dir, nil)
	if err != nil {
		return nil
	}
	defer s.stop()
	return s.models
}

type limitWriter struct {
	b *strings.Builder
	n int
}

func (l *limitWriter) Write(p []byte) (int, error) {
	if l.b.Len() < l.n {
		l.b.Write(p)
	}
	return len(p), nil
}

// ---------------- the ACP registry ----------------

// RegistryURL lists ACP agents; agents that came out after knownHarnesses are found through it.
const RegistryURL = "https://cdn.agentclientprotocol.com/registry/v1/latest/registry.json"

func registryCachePath() string { return filepath.Join(config.Dir(), "desktop", "acp-registry.json") }

func readRegistryCache() []byte {
	b, _ := os.ReadFile(registryCachePath())
	return b
}

// RefreshRegistry downloads the ACP registry at most once a day and registers any agent from
// it that is installed. Run it in the background after startup.
func RefreshRegistry(ctx context.Context) {
	if st, err := os.Stat(registryCachePath()); err == nil && time.Since(st.ModTime()) < 24*time.Hour {
		return
	}
	req, err := http.NewRequestWithContext(ctx, "GET", RegistryURL, nil)
	if err != nil {
		return
	}
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode != 200 || len(registrySpecs(b)) == 0 {
		return
	}
	_ = os.MkdirAll(filepath.Dir(registryCachePath()), 0o755)
	_ = os.WriteFile(registryCachePath(), b, 0o644)
	DiscoverHarnesses()
}

// registrySpecs reads the registry: each agent shipped as a program becomes a spec looked up
// by that program's name, with the arguments that start its ACP mode. Agents only run
// through npx or uvx aren't installed programs and are skipped.
func registrySpecs(raw []byte) []spec {
	var r struct {
		Agents []struct {
			ID           string `json:"id"`
			Name         string `json:"name"`
			Distribution struct {
				Binary map[string]struct {
					Cmd  string            `json:"cmd"`
					Args []string          `json:"args"`
					Env  map[string]string `json:"env"`
				} `json:"binary"`
			} `json:"distribution"`
		} `json:"agents"`
	}
	if json.Unmarshal(raw, &r) != nil {
		return nil
	}
	var out []spec
	for _, a := range r.Agents {
		if a.ID == "" {
			continue
		}
		seen := map[string]bool{}
		var bins []string
		var args []string
		var env map[string]string
		for _, b := range a.Distribution.Binary {
			n := path.Base(strings.ReplaceAll(b.Cmd, `\`, "/"))
			n = strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(n, ".exe"), ".cmd"), ".par")
			if n == "" || n == "." || seen[n] {
				continue
			}
			seen[n] = true
			bins = append(bins, n)
			args, env = b.Args, b.Env
		}
		if len(bins) == 0 {
			continue
		}
		var keep []string
		for _, a := range args {
			if a != "--uid=" {
				keep = append(keep, a)
			}
		}
		out = append(out, spec{id: a.ID, name: a.Name, kind: KindACP, bins: bins, args: keep, env: env})
	}
	return out
}
