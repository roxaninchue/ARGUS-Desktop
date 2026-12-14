package main

// AI Agent tools for isolated Linux terminal environments & computer use (term_tools.go).
//
// Registers two tools in the lean tool table (auto-activated whenever a distro workspace is active
// or discovered via find_tools):
//   - terminal_env: list, install_distro, create_instance, delete_instance, run, start, idle,
//                   freeze, wake, select_workspace, checkpoint, rollback.
//   - distro_desktop: start, screenshot, open_url, actions, click, double_click, right_click, move, drag,
//                     type, key, scroll, open_app, stop — ONLY on isolated Linux distro instances (never
//                     "host"). How it stays fast (cheap window text, vision only when needed): desk_fast.go.
//   - distro_browser: the web as text with numbered elements over Chromium's DevTools (desk_cdp.go).

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

func init() {
	tools.Register(
		"terminal_env",
		"Manage and run commands across Argus's terminal environments and isolated Linux distro instances (Alpine, Ubuntu, Debian, Fedora, Arch). Actions: list, install_distro, create_instance, delete_instance, run, stop, idle, freeze, wake, select_workspace, checkpoint, rollback.",
		[][3]string{
			{"action", "string", "Action: list, install_distro, create_instance, delete_instance, run, stop, idle, freeze, wake, select_workspace, checkpoint, rollback"},
			{"distro", "string", "Distro id for install_distro / create_instance: alpine, ubuntu, debian, fedora, arch"},
			{"instance_id", "string", "Instance id (or 'host' for select_workspace)"},
			{"name", "string", "Optional friendly name when creating an instance"},
			{"command", "string", "Shell command for action=run"},
			{"checkpoint_id", "string", "Checkpoint id for action=rollback"},
		},
		[]string{"action"},
		func(e *tools.Env, args map[string]any) string {
			a := theApp
			if a == nil {
				return "Error: Argus Desktop is not ready."
			}
			act := strings.ToLower(strings.TrimSpace(tools.ArgS(args, "action")))
			distro := strings.TrimSpace(tools.ArgS(args, "distro"))
			instID := strings.TrimSpace(tools.ArgS(args, "instance_id"))
			name := strings.TrimSpace(tools.ArgS(args, "name"))
			cmd := strings.TrimSpace(tools.ArgS(args, "command"))
			if cuHaltBlocksFor(act, instID) {
				return cuHaltedMsg
			}

			switch act {
			case "list", "":
				ws := a.TermGetWorkspace()
				distros := termDistroCatalog()
				var b strings.Builder
				fmt.Fprintf(&b, "Active workspace: %s (%s)\n\nInstances (%d):\n", ws.Name, ws.Workspace, len(ws.Instances))
				for _, in := range ws.Instances {
					owner := ""
					if in.Owner != "" { // 0.25.0: a bot's own computer; leave it to the bot
						owner = " owner=bot:" + in.OwnerName + " (the bot's own computer; don't use it for your own work)"
					}
					fmt.Fprintf(&b, "- %s (%s) id=%s state=%s ram=%dKB desktop_ready=%v desktop_running=%v cwd=%s%s\n",
						in.Name, in.DistroName, in.ID, in.State, in.RAMKB, in.DesktopReady, in.DesktopRunning, in.SavedCwd, owner)
				}
				if len(ws.Instances) == 0 {
					b.WriteString("- None created yet.\n")
				}
				b.WriteString("\nDistros available:\n")
				for _, d := range distros {
					if d.BuiltIn {
						continue
					}
					fmt.Fprintf(&b, "- %s (%s): installed=%v dev_ready=%v desktop_ready=%v\n",
						d.Name, d.ID, d.Installed, d.DevReady, d.DesktopReady)
				}
				return b.String()

			case "install_distro":
				if distro == "" {
					return "Error: distro is required (alpine, ubuntu, debian, fedora, arch)."
				}
				res := a.TermDistroInstall(distro)
				if !res.OK {
					return "Error: " + res.Error
				}
				return res.Msg

			case "create_instance":
				if distro == "" {
					distro = "alpine"
				}
				res := a.TermInstanceCreate(distro, name)
				if !res.OK || res.Instance == nil {
					return "Error: " + res.Error
				}
				raw, _ := json.Marshal(res.Instance)
				return fmt.Sprintf("Created instance %s (id=%s, distro=%s). Use instance_id=%q for run or distro_desktop.\n%s",
					res.Instance.Name, res.Instance.ID, res.Instance.DistroName, res.Instance.ID, string(raw))

			case "delete_instance":
				if instID == "" {
					return "Error: instance_id is required."
				}
				if !termAgentConfirm(e, "Delete Linux instance "+instID+"?", "Its files and installed programs are removed for good.") {
					return "Refused: the user didn't approve deleting instance " + instID + "."
				}
				res := a.TermInstanceDelete(instID)
				if !res.OK {
					return "Error: " + res.Error
				}
				return res.Msg

			case "run":
				if instID == "" {
					instID = a.activeWorkspace()
				}
				if instID == "" || instID == "host" {
					return "Error: specify a Linux instance_id (or use run_shell for This Computer)."
				}
				if cmd == "" {
					return "Error: command is required for action=run."
				}
				out, ok := a.termExecInstanceCommand(e.Ctx, instID, cmd, 180*time.Second)
				if !ok {
					return "Error: " + out
				}
				return out

			case "idle", "freeze", "frozen", "wake", "running", "stop", "stopped":
				if instID == "" {
					instID = a.activeWorkspace()
				}
				if instID == "" || instID == "host" {
					return "Error: instance_id is required."
				}
				// v0.23.1: "freeze" used to be passed through as-is and always failed ("Invalid state: freeze").
				target := map[string]string{"wake": "running", "freeze": "frozen", "stop": "stopped"}[act]
				if target == "" {
					target = act
				}
				res := a.TermInstanceSetState(instID, target)
				if !res.OK {
					return "Error: " + res.Error
				}
				return res.Msg

			case "select_workspace":
				if instID == "" {
					instID = "host"
				}
				ws := a.TermSetWorkspace(instID)
				return fmt.Sprintf("Active workspace set to %s (%s).", ws.Name, ws.Workspace)

			case "checkpoint":
				// "name" is the checkpoint's label; it used to be passed as the folder, so a named checkpoint failed.
				label := name
				if label == "" {
					label = "Agent checkpoint"
				}
				cp := a.TermCheckpointCreate("", label)
				if cp.ID == "" {
					return "Error: " + cp.Label
				}
				return fmt.Sprintf("Saved checkpoint %s (%d files in %s)", cp.ID, cp.FileCount, cp.Dir)

			case "rollback":
				cpID := strings.TrimSpace(tools.ArgS(args, "checkpoint_id"))
				if cpID == "" {
					return "Error: checkpoint_id is required."
				}
				// Rollback overwrites and removes files in the user's folder: it asks first, like deleting does.
				if !termAgentConfirm(e, "Roll back files to a checkpoint?", termRollbackDetail(a, cpID)) {
					return "Refused: the user didn't approve rolling back to checkpoint " + cpID + "."
				}
				rb := a.TermCheckpointRollback(cpID)
				if !rb.OK {
					return "Error: " + rb.Error
				}
				msg := fmt.Sprintf("Rolled back: restored %d files, removed %d newer files.", rb.RestoredFiles, rb.RemovedFiles)
				if rb.KeptFiles > 0 {
					msg += fmt.Sprintf(" Left %d newer files in place (too big for the safety checkpoint, so removing them couldn't be undone).", rb.KeptFiles)
				}
				if rb.SafetyID != "" {
					msg += " Safety checkpoint: " + rb.SafetyID + "."
				}
				return msg

			default:
				return "Error: unknown terminal_env action: " + act
			}
		},
	)

	tools.Register(
		"distro_desktop",
		"See and control the isolated virtual desktop (Xvfb + Openbox, 1280x720) of a Linux distro instance — NEVER This Computer. Actions: start, screenshot, open_url, actions, click, double_click, right_click, move, drag, type, key, scroll, open_app, stop. "+
			"Every result lists the open windows (title, x,y, size, which has focus); the screen is only looked at on screenshot, when you pass question, or when it changed a lot. "+
			"To open a web page use open_url (one step, it opens the browser). To do several steps in one call (click a field, type, press Return) pass actions: one screenshot at the end.",
		[][3]string{
			{"instance_id", "string", "Target isolated Linux instance id (e.g. 'alpine-1'); 'host' is forbidden"},
			{"action", "string", "start | screenshot | open_url | actions | click | double_click | right_click | move | drag | type | key | scroll | open_app | stop"},
			{"url", "string", "Web address for action=open_url (e.g. github.com)"},
			{"actions", "array<object>", "Steps run in order with one screenshot at the end, each {action, x, y, to_x, to_y, text, key, delta, app, url, ms}: e.g. [{\"action\":\"click\",\"x\":640,\"y\":60},{\"action\":\"type\",\"text\":\"argus\"},{\"action\":\"key\",\"key\":\"Return\"}]. Also open_url and wait (ms). At most 20."},
			{"x", "integer", "X coordinate (0-1279)"},
			{"y", "integer", "Y coordinate (0-719)"},
			{"to_x", "integer", "Drag destination X (0-1279)"},
			{"to_y", "integer", "Drag destination Y (0-719)"},
			{"text", "string", "Text to type for action=type"},
			{"key", "string", "Key name for action=key (e.g. Return, BackSpace, ctrl+c, alt+F4, Tab)"},
			{"delta", "integer", "Scroll clicks for action=scroll (positive=down, negative=up)"},
			{"app", "string", "Program command to launch for action=open_app (e.g. xterm, python3 ...)"},
			{"question", "string", "What to look for on the screen after the action (makes a model look at it)"},
		},
		[]string{"instance_id"},
		deskTool, // desk_fast.go
	)
	tools.Register(
		"distro_browser",
		"Use the web inside an isolated Linux instance, fast: the page comes back as text with numbered elements, and you click or type by number (no screenshots, no guessing pixels). Prefer it to distro_desktop for any website. The user watches it live on the desktop card. "+
			"Actions: open (url), read (the page again; full=true for all of it), click (ref), type (ref, text, submit=true presses Enter; on a dropdown it picks the option), key (Enter, Tab, Escape, ArrowDown…), scroll (direction up/down/top/bottom, or ref), back, forward, reload, tabs (list; ref=N switches), screenshot (a picture, only when the text isn't enough). "+
			"If a page says BLOCKED, the site refused this browser: that is not proof it doesn't exist; find the official site for the user's country before saying anything isn't available.",
		[][3]string{
			{"instance_id", "string", "Target isolated Linux instance id (e.g. 'alpine-1'); 'host' is forbidden"},
			{"action", "string", "open | read | click | type | key | scroll | back | forward | reload | tabs | screenshot"},
			{"url", "string", "Web address for action=open (e.g. github.com)"},
			{"ref", "integer", "Element number from the page text, for click / type / scroll; tab number for tabs"},
			{"text", "string", "Text for action=type (replaces what's in the field), or the option to pick in a dropdown"},
			{"submit", "boolean", "With action=type: press Enter afterwards"},
			{"double", "boolean", "With action=click: double click"},
			{"key", "string", "Key for action=key: Enter, Tab, Escape, Backspace, Delete, ArrowUp/Down/Left/Right, PageUp/Down, Home, End, Space"},
			{"direction", "string", "For action=scroll: down (default), up, top, bottom"},
			{"full", "boolean", "Return the whole page (more elements and text) instead of what's around the screen"},
			{"question", "string", "Also take a picture and answer this about it (only when the text can't)"},
		},
		[]string{"instance_id"},
		webTool, // desk_cdp.go
	)
}

func (a *App) waitWhileTakenOver(ctx context.Context, instanceID string) error {
	for {
		cuStateMu.Lock()
		taken := cuTaken[instanceID]
		ch := cuWaitCh[instanceID]
		cuStateMu.Unlock()
		if !taken || ch == nil {
			return nil
		}
		inst, _ := a.termReadInstanceMeta(instanceID)
		frame := a.TermDesktopFrame(instanceID)
		a.termEmit("computer_use", map[string]any{
			"instance_id":   instanceID,
			"instance_name": inst.Name,
			"distro_id":     inst.DistroID,
			"accent":        inst.Accent,
			"action":        "paused",
			"detail":        "Paused — user took over control",
			"img_b64":       frame.ImgB64,
			"width":         termDesktopW,
			"height":        termDesktopH,
			"state":         inst.State,
			"ram_kb":        frame.RAMKB,
			"active":        true,
			"taken_over":    true,
		})
		if ctx == nil {
			ctx = context.Background()
		}
		select {
		case <-ch:
			continue
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// clearComputerUseActive: Argus's turn ended, so the desktops it was driving are done. A bot's own
// computer is left alone (0.25.1): its run ends on its own clock (clearBotComputerActive).
func (a *App) clearComputerUseActive() {
	a.clearComputerUseWhere(func(id string) bool { return !cuBotOwned(id) })
}

// clearBotComputerActive: the bot's run ended; its computer's live picture shows it's done.
func (a *App) clearBotComputerActive(botID string) {
	own := map[string]bool{}
	for _, in := range a.termOwnedBy(botID) {
		own[in] = true
	}
	a.clearComputerUseWhere(func(id string) bool { return own[id] })
}

func (a *App) clearComputerUseWhere(match func(string) bool) {
	cuStateMu.Lock()
	var cand []string
	for id, ts := range cuActive {
		if ts > 0 {
			cand = append(cand, id)
		}
	}
	cuStateMu.Unlock()
	var activeIDs []string
	for _, id := range cand {
		if match(id) {
			activeIDs = append(activeIDs, id)
		}
	}
	cuStateMu.Lock()
	for _, id := range activeIDs {
		delete(cuActive, id)
	}
	cuStateMu.Unlock()
	for _, id := range activeIDs {
		inst, _ := a.termReadInstanceMeta(id)
		frame := a.TermDesktopFrame(id)
		a.termEmit("computer_use", map[string]any{
			"instance_id":   id,
			"instance_name": inst.Name,
			"distro_id":     inst.DistroID,
			"accent":        inst.Accent,
			"action":        "done",
			"detail":        "Completed",
			"img_b64":       frame.ImgB64,
			"width":         termDesktopW,
			"height":        termDesktopH,
			"state":         inst.State,
			"ram_kb":        frame.RAMKB,
			"active":        false,
			"taken_over":    false,
		})
	}
}

func clipShortCU(s string, max int) string {
	s = strings.TrimSpace(strings.SplitN(s, "\n", 2)[0])
	if len(s) > max {
		return s[:max] + "…"
	}
	return s
}

func (a *App) workspaceExecOverride(ctx context.Context, cmd string, timeout time.Duration) (string, bool) {
	ws := a.activeWorkspace()
	if ws == "" || ws == "host" {
		return "", false
	}
	return a.termExecInstanceCommand(ctx, ws, cmd, timeout)
}

// workspaceFiles points the file tools at the selected instance (its rootfs on this computer and the
// folder its shell is in), so file_read / file_write / file_edit / file_list act where run_shell runs.
// "" when Argus works on this computer.
func (a *App) workspaceFiles() (string, string) {
	ws := a.activeWorkspace()
	if ws == "" || ws == "host" {
		return "", ""
	}
	inst, ok := a.termReadInstanceMeta(ws)
	if !ok {
		return "", ""
	}
	rf := termInstanceRootfs(ws)
	if st, err := os.Stat(rf); err != nil || !st.IsDir() {
		return "", ""
	}
	return rf, inst.SavedCwd
}

// termAgentConfirm asks the user before a terminal_env action that destroys data. No confirm hook means no one
// can approve, so the action is refused.
// Push B: it asks with the call's context (ConfirmIn), so Stop ends a background agent's wait on it.
func termAgentConfirm(e *tools.Env, title, detail string) bool {
	return e.ConfirmIn(title, detail)
}

// termRollbackDetail is the card text for an agent's rollback: which folder and which checkpoint.
func termRollbackDetail(a *App, id string) string {
	if termCheckpointID(id) {
		if b, err := os.ReadFile(filepath.Join(termCheckpointsRoot(), id, "meta.json")); err == nil {
			var cp TermCheckpoint
			if json.Unmarshal(b, &cp) == nil && cp.Dir != "" {
				return fmt.Sprintf("%s\nback to %q (%s). Files changed since are restored and newer files removed; a safety checkpoint is saved first.", cp.Dir, cp.Label, time.UnixMilli(cp.CreatedAt).Format("Jan 2 15:04"))
			}
		}
	}
	return "checkpoint " + id
}
