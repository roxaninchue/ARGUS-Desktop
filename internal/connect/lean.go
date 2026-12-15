package connect

// The pure chat's connected accounts: app_tools lists the tools of everything the user connected, app_run runs one,
// and app_connect shows the user a card to connect what isn't connected yet. Three fixed tools instead of hundreds,
// the way argus-connect's lean MCP mode does.
//
// 0.34.0 sent app_tools and app_run for the gateway's apps only, so in the pure chat the accounts connected in
// Accounts (Google: Gmail, Calendar, Drive, Contacts, Classroom, YouTube; GitHub; Spotify; Notion; Slack) and the user's MCP
// servers were missing: asked for their email, the model had no tool for it even with Google connected, and with
// nothing connected it had no way to offer the Connect card. Every call still goes through the same gate as the
// old loop (Manager.Run, runHub): reading runs, anything else shows the approval card unless the user chose
// Always allow, and an expired or missing sign-in shows its Reconnect or Connect card.

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

const (
	AppToolsName   = "app_tools"
	AppRunName     = "app_run"
	AppConnectName = "app_connect"
)

// leanTool is one tool of a connected account as app_tools lists it.
type leanTool struct {
	app, appName, account string // app is the id app_tools filters by: a connector (google), mcp:<id>, or a gateway app
	group                 string // the connector's group (gmail, calendar…), also accepted as app
	name                  string // what app_run takes
	desc                  string
	schema                map[string]any
	reads                 bool
	public                bool // a gateway app that needs no account (not named as "connected")
	run                   func(ctx context.Context, a args) string
}

// leanConn is something the user can connect, as app_connect takes it.
type leanConn struct {
	id, name, key string   // key is what suggest takes (a connector id, or app:<id> for a gateway app)
	groups        []string // a connector's groups (gmail, calendar…), which app_connect also takes
}

func (c leanConn) is(id string) bool {
	if c.id == id || c.key == id {
		return true
	}
	for _, g := range c.groups {
		if g == id {
			return true
		}
	}
	return false
}

// builtinReady says whether a connector's tools can be offered: signed in and not turned off. An expired sign-in
// still counts, so a call shows its Reconnect card instead of the tool vanishing.
func (m *Manager) builtinReady(c *Connector) bool {
	return m.store.HasToken(c.ID) && !m.store.Conn(c.ID).Disabled
}

// leanTools is every tool the user can use now, in a fixed order: connectors (catalog order), MCP servers, then
// the gateway's apps. A gateway tool whose name a connector tool already uses is listed as app_<name>.
func (m *Manager) leanTools() []leanTool {
	if m == nil {
		return nil
	}
	var out []leanTool
	used := map[string]bool{}
	for _, c := range m.conns {
		if !m.builtinReady(c) {
			continue
		}
		st := m.store.Conn(c.ID)
		for _, n := range m.order {
			t := m.tools[n]
			if t == nil || t.Connector != c.ID || effMode(st.Modes[t.Name], t.Risk) == "off" {
				continue
			}
			name := t.Name
			out = append(out, leanTool{app: c.ID, appName: c.Name, account: st.Account, group: t.Group, name: name, desc: t.Desc,
				schema: toolDef(t.Name, t.Desc, t.Props, t.Required).Function.Parameters, reads: t.Risk == Read,
				run: func(ctx context.Context, a args) string { b, _ := json.Marshal(a); return m.Run(ctx, name, string(b)) }})
			used[name] = true
		}
	}
	for _, s := range m.store.MCPList() {
		if s.Disabled {
			continue
		}
		for _, t := range s.Tools {
			if mcpMode(s.Modes[t.Name]) == "off" {
				continue
			}
			name := mcpToolName(s.ID, t.Name)
			sch := t.Schema
			if sch == nil {
				sch = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			out = append(out, leanTool{app: "mcp:" + s.ID, appName: s.Name, name: name, desc: t.Description, schema: sch, reads: mcpRisk(t) == Read,
				run: func(ctx context.Context, a args) string { return m.runMCP(ctx, name, a) }})
			used[name] = true
		}
	}
	for _, a := range m.hubApps() {
		if !a.ready() {
			continue
		}
		for _, t := range a.Tools {
			if m.hubMode(a, t) == "off" {
				continue
			}
			name := t.Full
			if used[name] {
				name = hubPrefix + t.Full
			}
			full := hubPrefix + t.Full
			acct := a.account()
			if strings.HasPrefix(acct, "…") {
				acct = ""
			}
			out = append(out, leanTool{app: a.ID, appName: a.Name, account: acct, name: name, desc: t.Description, schema: m.hubSchema(t.Full), reads: t.ReadOnly, public: !a.needsKey(),
				run: func(ctx context.Context, x args) string { return m.runHub(ctx, full, x) }})
			used[name] = true
		}
	}
	return out
}

// leanConnectable is what app_connect can offer: connectors not signed in, turned off or expired, and gateway apps
// that aren't ready. A gateway app whose id a connector already has is offered as app:<id>.
func (m *Manager) leanConnectable() []leanConn {
	if m == nil {
		return nil
	}
	var out []leanConn
	ids := map[string]bool{}
	for _, c := range m.conns {
		ids[c.ID] = true
		st := m.store.Conn(c.ID)
		if !m.store.HasToken(c.ID) || st.Disabled || st.Expired {
			out = append(out, leanConn{id: c.ID, name: c.Name, key: c.ID, groups: c.Groups})
		}
	}
	for _, a := range m.hubApps() {
		if a.ready() {
			continue
		}
		id := a.ID
		if ids[id] {
			id = hubGroup(a.ID)
		}
		out = append(out, leanConn{id: id, name: a.Name, key: hubGroup(a.ID)})
	}
	return out
}

// AppTools is what the pure chat sends for connected accounts: app_tools and app_run when anything is connected,
// and app_connect when something could be. Nothing at all (signed out, no connectors) sends nothing.
func (m *Manager) AppTools() []llm.Tool {
	if m == nil {
		return nil
	}
	m.hubFresh(5 * time.Minute)
	var out []llm.Tool
	ts := m.leanTools()
	if apps := leanAppIDs(ts); len(apps) > 0 {
		run := "Run one tool of the user's connected accounts and apps by its name from app_tools, with its arguments."
		if q := leanQuick(ts); q != "" {
			run += " These read tools run directly, with no app_tools call first: " + q + "."
		}
		out = append(out,
			toolDef(AppToolsName, "List the tools of the user's connected accounts and apps, with each tool's arguments. Give an app id to see only its tools, or words to search by.",
				map[string]any{"app": str("App id, one of: " + strings.Join(apps, ", ")), "query": str("Words to search tool names and descriptions by")}, nil),
			toolDef(AppRunName, run,
				map[string]any{"name": str("Tool name from app_tools, e.g. gmail_search"), "arguments": map[string]any{"type": "object", "description": "The tool's arguments", "additionalProperties": true},
					"summary": str("One short line the user sees, in plain words, saying what this call does for them, e.g. Checking your unread mail")}, []string{"name"}))
	}
	if len(m.leanConnectable()) > 0 {
		// A fixed schema, no list of ids: the gateway alone offers about 70 apps, and a list that changes as the user
		// connects them would be sent every turn and break the provider's prompt cache. A wrong id gets the list back.
		out = append(out, toolDef(AppConnectName, "Show the user a card to connect an account or app the request needs that isn't connected, is turned off or has expired. Returns whether the card was shown.",
			map[string]any{"app": str("Account or app id, e.g. google (Gmail, Calendar, Drive, YouTube), github, notion, slack, spotify"), "reason": str("One short line: what it lets " + brand.NAME + " do here")}, []string{"app", "reason"}))
	}
	return out
}

// leanQuickMax caps how many read tools app_run names: enough for mail, calendar and files, short enough to cost
// little on every turn.
const leanQuickMax = 10

// leanQuick names the connected accounts' read tools with their arguments ("gmail_search(query, max)"), so a common
// read is one app_run instead of app_tools then app_run. The 2026-12-15 recording's mail fetch took two calls and 11 s
// (review item 12). Only signed-in accounts' read tools, in catalog order; gateway apps with no account are left to app_tools.
func leanQuick(ts []leanTool) string {
	var out []string
	for _, t := range ts {
		if !t.reads || t.public || len(out) == leanQuickMax {
			continue
		}
		var args []string
		if p, ok := t.schema["properties"].(map[string]any); ok {
			for k := range p {
				args = append(args, k)
			}
			sort.Strings(args)
		}
		out = append(out, t.name+"("+strings.Join(args, ", ")+")")
	}
	return strings.Join(out, ", ")
}

// leanAppIDs are the app ids of the tools, in order, once each.
func leanAppIDs(ts []leanTool) []string {
	var out []string
	seen := map[string]bool{}
	for _, t := range ts {
		if !seen[t.app] {
			seen[t.app] = true
			out = append(out, t.app)
		}
	}
	return out
}

// ReadyNames are the names of the user's own accounts the pure chat can use now (for its one system line), sorted.
// Gateway apps that need no account aren't the user's accounts and aren't named.
func (m *Manager) ReadyNames() []string {
	seen := map[string]bool{}
	var out []string
	for _, t := range m.leanTools() {
		if !t.public && !seen[t.appName] {
			seen[t.appName] = true
			out = append(out, t.appName)
		}
	}
	sort.Strings(out)
	return out
}

// IsAppTool says whether a name is one of the pure chat's account tools.
func IsAppTool(name string) bool {
	return name == AppToolsName || name == AppRunName || name == AppConnectName
}

// RunAppTool answers app_tools, app_run or app_connect.
func (m *Manager) RunAppTool(ctx context.Context, name, raw string) string {
	a := args{}
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &a); err != nil {
			return "Not run: the arguments weren't valid JSON."
		}
	}
	switch name {
	case AppToolsName:
		return m.listAppTools(a.s("app"), a.s("query"))
	case AppConnectName:
		return m.appConnect(firstArg(a, "app", "connector", "id"), a.s("reason"))
	}
	tool := strings.TrimSpace(a.s("name"))
	if tool == "" {
		return "Not run: name the tool to run (from app_tools)."
	}
	inner := args{}
	switch v := a["arguments"].(type) {
	case map[string]any:
		inner = v
	case string:
		if strings.TrimSpace(v) != "" && json.Unmarshal([]byte(v), &inner) != nil {
			return "Not run: arguments weren't a JSON object."
		}
	case nil:
		for k, x := range a { // arguments written beside name (summary is the row's line, not the tool's)
			if k != "name" && k != "summary" {
				inner[k] = x
			}
		}
	default:
		return "Not run: arguments must be a JSON object."
	}
	ts := m.leanTools()
	t, ok := findLean(ts, tool)
	if !ok {
		t, ok = findLean(ts, strings.TrimPrefix(tool, hubPrefix)) // app_github_list_repos, the old loop's name for a gateway tool
	}
	if ok {
		if !t.reads && InPlan(ctx) {
			return "Not run: the chat is in Plan mode, where nothing changes. " + t.name + " changes things in " + t.appName + "; reads still run."
		}
		return t.run(ctx, inner)
	}
	return "Not run: there is no app tool called " + tool + ". Call app_tools to see the tools of the connected accounts."
}

type planKey struct{}

// WithPlan marks a call made in Plan mode: app_run then refuses tools that change things (the old loop drops them).
func WithPlan(ctx context.Context) context.Context { return context.WithValue(ctx, planKey{}, true) }

// InPlan says whether ctx was marked by WithPlan.
func InPlan(ctx context.Context) bool { v, _ := ctx.Value(planKey{}).(bool); return v }

func findLean(ts []leanTool, name string) (leanTool, bool) {
	for _, t := range ts {
		if t.name == name {
			return t, true
		}
	}
	return leanTool{}, false
}

func firstArg(a args, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(a.s(k)); v != "" {
			return v
		}
	}
	return ""
}

// appConnect is app_connect: a card for something not connected, or the fact that it already is.
func (m *Manager) appConnect(id, reason string) string {
	id = strings.ToLower(strings.TrimSpace(id))
	if id == "" {
		return "Not run: name the account or app to connect."
	}
	for _, t := range m.leanTools() {
		if t.app == id || t.group == id || "app:"+t.app == id {
			if c := m.cat[t.app]; c != nil && m.store.Conn(c.ID).Expired {
				break // expired: offer Reconnect below
			}
			return t.appName + " is already connected: its tools are in " + AppToolsName + " (app " + t.app + ")."
		}
	}
	for _, c := range m.leanConnectable() {
		if c.is(id) {
			return m.suggest(args{"connector": c.key, "reason": reason})
		}
	}
	return "Not run: there is no account or app called " + id + " to connect. One of: " + strings.Join(connIDs(m.leanConnectable()), ", ") + "."
}

func connIDs(cs []leanConn) []string {
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		out = append(out, c.id)
	}
	return out
}

func (m *Manager) listAppTools(app, query string) string {
	app = strings.ToLower(strings.TrimSpace(app))
	q := strings.Fields(strings.ToLower(query))
	ts := m.leanTools()
	var b strings.Builder
	n := 0
	head := ""
	for _, t := range ts {
		if app != "" && t.app != app && t.group != app && "app:"+t.app != app {
			continue
		}
		hay := strings.ToLower(t.name + " " + t.desc + " " + t.appName + " " + t.group)
		match := true
		for _, w := range q {
			if !strings.Contains(hay, w) {
				match = false
				break
			}
		}
		if !match {
			continue
		}
		if head != t.app {
			who := ""
			if t.account != "" {
				who = " (" + t.account + ")"
			}
			fmt.Fprintf(&b, "%s%s:\n", t.appName, who)
			head = t.app
		}
		sch, _ := json.Marshal(t.schema["properties"])
		kind := "reads"
		if !t.reads {
			kind = "changes things, asks the user first"
		}
		fmt.Fprintf(&b, "- %s (%s): %s Arguments: %s\n", t.name, kind, clip(t.desc, 200), clip(string(sch), 600))
		n++
		if n >= 60 {
			b.WriteString("[more tools: narrow it with app or query]\n")
			return b.String()
		}
	}
	if n > 0 {
		return b.String()
	}
	if app != "" {
		for _, c := range m.leanConnectable() {
			if c.is(app) {
				return c.name + " isn't connected, is turned off or has expired. " + AppConnectName + " shows the user a card to connect it."
			}
		}
	}
	ids := leanAppIDs(ts)
	if len(ids) == 0 {
		return "Nothing is connected yet. " + AppConnectName + " shows the user a card to connect an account."
	}
	return "No tool matched. Connected: " + strings.Join(ids, ", ") + "."
}
