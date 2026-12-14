package main

import (
	"context"
	"fmt"
	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"os"
	"path/filepath"
	"strings"
	"time"

	wr "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/connect"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// Connectors: the user's own accounts and MCP servers as agent tools.
// The UI calls these; the agent loop calls a.conn directly.

func (a *App) startConnectors() {
	a.conn = connect.New(filepath.Join(config.Dir(), "desktop"), connect.Keychain(), connect.Host{
		Emit:    func(ev string, d any) { wr.EventsEmit(a.ctx, ev, d) },
		OpenURL: func(u string) { wr.BrowserOpenURL(a.ctx, u) },
		Confirm: a.confirmAlways,
		Yolo:    func() bool { return a.approval() == "autopilot" }, // Autopilot runs Action tools; Write tools still ask
		Focus: func() {
			a.showWindow()
		},
		Dir:     func() string { return a.prefs.Folder },
		Version: version,
	})
	// MCP servers are shared with Argus CLI through ~/.argus/mcp.json (v0.8.1).
	if err := a.conn.SetMCPConfig(connect.MCPConfigPath(config.Dir())); err != nil {
		fmt.Fprintln(os.Stderr, "argus: mcp.json:", err)
	}
	// Launched by an argus:// link (Windows and Linux pass it as an argument).
	for _, arg := range os.Args[1:] {
		a.routeURL(arg)
	}
}

// routeURL handles an argus:// URL from the OS, a second launch or macOS.
func (a *App) routeURL(raw string) {
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(raw)), "argus://") || a.conn == nil {
		return
	}
	go func() {
		if !a.conn.HandleURL(raw) {
			wr.EventsEmit(a.ctx, "toast", map[string]string{"text": brand.NAME + " doesn't know the link " + raw, "kind": "error"})
		}
	}()
}

// Connectors is everything the Connectors page shows.
func (a *App) Connectors() connect.View { a.waitReady(); return a.conn.Views() }

func errText(err error) string {
	if err != nil {
		return err.Error()
	}
	return ""
}

// ConnectorSetField saves a client ID, client secret or token. "" means saved.
func (a *App) ConnectorSetField(id, key, value string) string {
	return errText(a.conn.SetField(id, key, value))
}

func (a *App) ConnectorConnect(id string) connect.ConnectResult { return a.conn.Connect(id) }
func (a *App) ConnectorCancel(id string)                        { a.conn.CancelConnect(id) }
func (a *App) ConnectorDisconnect(id string)                    { a.conn.Disconnect(id) }
func (a *App) ConnectorSetEnabled(id string, on bool) string {
	return errText(a.conn.SetEnabled(id, on))
}
func (a *App) ConnectorSetRedirect(id, mode string) string {
	return errText(a.conn.SetRedirect(id, mode))
}

// ConnectorToolMode sets ask / always / off for one tool. owner is a connector id or mcp:<server>.
func (a *App) ConnectorToolMode(owner, tool, mode string) string {
	return errText(a.conn.SetToolMode(owner, tool, mode))
}

// ConnectorGrant asks the provider for the extra permissions a tool needs.
func (a *App) ConnectorGrant(id, tool string) connect.ConnectResult {
	return a.conn.GrantScopes(id, tool)
}

// ConnectorPasteCallback finishes a sign-in from a redirect URL the user copied
// out of the browser (when the loopback port or argus:// can't be reached).
func (a *App) ConnectorPasteCallback(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(strings.ToLower(raw), "argus://") {
		if a.conn.HandleURL(raw) {
			return ""
		}
		return "That isn't an " + brand.NAME + " sign-in link."
	}
	_, msg, ok := a.conn.HandleCallback(raw)
	if ok {
		return ""
	}
	return msg
}

type MCPResult struct {
	Server connect.MCPView `json:"server"`
	Error  string          `json:"error,omitempty"`
}

func (a *App) MCPAdd(spec connect.MCPSpec) MCPResult {
	v, err := a.conn.AddMCP(spec)
	if err == nil && v.Error != "" {
		return MCPResult{Server: v, Error: v.Error}
	}
	return MCPResult{Server: v, Error: errText(err)}
}

func (a *App) MCPRefresh(id string) MCPResult {
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
	defer cancel()
	v, err := a.conn.RefreshMCP(ctx, id)
	return MCPResult{Server: v, Error: errText(err)}
}

func (a *App) MCPRemove(id string) string { return errText(a.conn.RemoveMCP(id)) }
func (a *App) MCPSetEnabled(id string, on bool) string {
	return errText(a.conn.SetMCPEnabled(id, on))
}

// noteHistory tells the connectors which tool groups a reopened chat had loaded.
func (a *App) noteHistory(h []llm.Message) {
	if a.conn == nil {
		return
	}
	a.conn.ResetLoaded()
	for _, m := range h {
		for _, tc := range m.ToolCalls {
			a.conn.NoteUsed(tc.Function.Name, tc.Function.Arguments)
		}
	}
}

// confirmAlways is the approval card with Allow once / Always allow / Don't allow.
func (a *App) confirmAlways(title, detail string, allowAlways bool) (bool, bool) {
	v := a.ask(title, detail, allowAlways)
	return v > 0, v == 2
}

// ask shows a confirm card and waits: 0 no, 1 yes, 2 always.
func (a *App) ask(title, detail string, allowAlways bool) int {
	return a.askWithin(title, detail, allowAlways, 0)
}

// confirmShown is a test hook: called with each card's id once it is pending (nil in the app).
var confirmShown func(id string)

// askWithin is ask with a limit (0 = wait as long as it takes). A card nobody answers by the limit
// counts as a no and emits confirm_expired {id} so the card leaves the screen (Argus_Loop.md
// Invariant 7: Full access's floor waits for a yes, but never forever).
func (a *App) askWithin(title, detail string, allowAlways bool, limit time.Duration) int {
	return a.askCard(title, detail, allowAlways, limit, "")
}

// askFloor is a Full access floor card (Argus_Loop.md Invariant 7): no "Always allow", it says why the floor asks
// (floor), and nobody answering by floorWait is a no.
func (a *App) askFloor(title, detail, floor string) int {
	return a.askCard(title, detail, false, floorWait, floor)
}

// askCard is askWithin with the floor's reason ("" = not a floor card).
func (a *App) askCard(title, detail string, allowAlways bool, limit time.Duration, floor string) int {
	id := newID()
	ch := make(chan int, 1)
	a.mu.Lock()
	a.pending[id] = ch
	a.mu.Unlock()
	payload := map[string]any{"id": id, "title": title, "detail": detail}
	if allowAlways {
		payload["always"] = true
	}
	if why := permReason(title, detail); why != "" { // v0.19.14: one line on why Argus asks
		payload["why"] = why
		payload["declined"] = permDeclined(title)
	}
	if floor != "" {
		payload["why"], payload["kind"], payload["floor"] = floorLine(floor), "floor", true
	}
	emit(a.ctx, "confirm", payload)
	a.needsYou(a.curID(), brand.NAME+" needs your OK", cardLine(title, detail))
	defer func() { a.mu.Lock(); delete(a.pending, id); a.mu.Unlock() }()
	if confirmShown != nil {
		confirmShown(id)
	}
	var expire <-chan time.Time
	if limit > 0 {
		t := time.NewTimer(limit)
		defer t.Stop()
		expire = t.C
	}
	select {
	case v := <-ch:
		return v
	case <-expire:
		emit(a.ctx, "confirm_expired", map[string]any{"id": id})
		return 0
	case <-a.ctx.Done():
		return 0
	}
}

// AnswerChoice is called by a confirm card: "once", "always" or "no".
func (a *App) AnswerChoice(id, choice string) {
	v := 0
	switch choice {
	case "once", "yes":
		v = 1
	case "always":
		v = 2
	}
	a.mu.Lock()
	ch := a.pending[id]
	a.mu.Unlock()
	if ch != nil {
		select {
		case ch <- v:
		default:
		}
	}
}

// ---------------- 0.34.0 apps from the gateway (internal/connect/hub.go) ----------------

func (a *App) refreshHub() {
	if a.conn == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	_ = a.conn.HubRefresh(ctx)
}

// HubApps is the Apps section of Accounts: every app the gateway offers, for the signed-in account.
func (a *App) HubApps() connect.HubView { a.waitReady(); return a.conn.HubView() }

// HubReload fetches the apps again ("" = fine).
func (a *App) HubReload() string {
	ctx, cancel := context.WithTimeout(a.ctx, 25*time.Second)
	defer cancel()
	return errText(a.conn.HubRefresh(ctx))
}

func (a *App) HubConnect(id string) connect.ConnectResult { return a.conn.HubConnect(id) }
func (a *App) HubCancel(id string)                        { a.conn.HubCancel(id) }
func (a *App) HubDisconnect(id string) string             { return errText(a.conn.HubDisconnect(id)) }
func (a *App) HubSetEnabled(id string, on bool) string    { return errText(a.conn.HubSetEnabled(id, on)) }
func (a *App) HubTest(id string) connect.HubTestResult    { return a.conn.HubTest(id) }

// HubSave stores a key and/or fields for an app and checks it.
func (a *App) HubSave(id, token string, fields map[string]string) connect.HubTestResult {
	return a.conn.HubSave(id, token, fields)
}

// HubToolMode sets ask / always / off for one app tool.
func (a *App) HubToolMode(id, tool, mode string) string {
	return errText(a.conn.HubToolMode(id, tool, mode))
}
