package main

// AI Agent tools for isolated Linux terminal environments & computer use (term_tools.go).
//
// Registers two tools in the lean tool table (auto-activated whenever a distro workspace is active
// or discovered via find_tools):
//   - terminal_env: list, install_distro, create_instance, delete_instance, run, start, idle,
//                   freeze, wake, select_workspace, checkpoint, rollback.
//   - distro_desktop: start, screenshot, click, double_click, right_click, move, drag, type, key,
//                     scroll, open_app, stop — ONLY on isolated Linux distro instances (never "host").

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/screen"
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
			if cuHaltBlocks(act) {
				return cuHaltedMsg
			}

			switch act {
			case "list", "":
				ws := a.TermGetWorkspace()
				distros := termDistroCatalog()
				var b strings.Builder
				fmt.Fprintf(&b, "Active workspace: %s (%s)\n\nInstances (%d):\n", ws.Name, ws.Workspace, len(ws.Instances))
				for _, in := range ws.Instances {
					fmt.Fprintf(&b, "- %s (%s) id=%s state=%s ram=%dKB desktop_ready=%v desktop_running=%v cwd=%s\n",
						in.Name, in.DistroName, in.ID, in.State, in.RAMKB, in.DesktopReady, in.DesktopRunning, in.SavedCwd)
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
				cp := a.TermCheckpointCreate(tools.ArgS(args, "name"), "Agent checkpoint")
				if cp.ID == "" {
					return "Error: " + cp.Label
				}
				return fmt.Sprintf("Saved checkpoint %s (%d files in %s)", cp.ID, cp.FileCount, cp.Dir)

			case "rollback":
				cpID := strings.TrimSpace(tools.ArgS(args, "checkpoint_id"))
				if cpID == "" {
					return "Error: checkpoint_id is required."
				}
				rb := a.TermCheckpointRollback(cpID)
				if !rb.OK {
					return "Error: " + rb.Error
				}
				return fmt.Sprintf("Rolled back cleanly: restored %d files, removed %d newer files.", rb.RestoredFiles, rb.RemovedFiles)

			default:
				return "Error: unknown terminal_env action: " + act
			}
		},
	)

	tools.Register(
		"distro_desktop",
		"Visually see and manually control the isolated virtual desktop (Xvfb + Openbox) of a Linux distro instance — NEVER This Computer. Actions: start, screenshot, click, double_click, right_click, move, drag, type, key, scroll, open_app, stop.",
		[][3]string{
			{"instance_id", "string", "Target isolated Linux instance id (e.g. 'alpine-1'); 'host' is forbidden"},
			{"action", "string", "start | screenshot | click | double_click | right_click | move | drag | type | key | scroll | open_app | stop"},
			{"x", "integer", "X coordinate (0-1279)"},
			{"y", "integer", "Y coordinate (0-719)"},
			{"to_x", "integer", "Drag destination X (0-1279)"},
			{"to_y", "integer", "Drag destination Y (0-719)"},
			{"text", "string", "Text to type for action=type"},
			{"key", "string", "Key name for action=key (e.g. Return, BackSpace, ctrl+c, alt+F4, Tab)"},
			{"delta", "integer", "Scroll clicks for action=scroll (positive=down, negative=up)"},
			{"app", "string", "Program command to launch for action=open_app (e.g. xterm, python3 ...)"},
			{"question", "string", "What to inspect visually on the resulting desktop screenshot"},
		},
		[]string{"instance_id", "action"},
		func(e *tools.Env, args map[string]any) string {
			a := theApp
			if a == nil {
				return "Error: Argus Desktop is not ready."
			}
			instID := strings.TrimSpace(tools.ArgS(args, "instance_id"))
			if cuHalted() {
				return cuHaltedMsg
			}
			if err := a.termDesktopRejectHost(instID); err != nil {
				return "Error: " + err.Error()
			}
			act := strings.ToLower(strings.TrimSpace(tools.ArgS(args, "action")))

			// Wait if the user clicked "Take over" in the live chat watch card.
			if waitErr := a.waitWhileTakenOver(e.Ctx, instID); waitErr != nil {
				return "Stopped: " + waitErr.Error()
			}

			cuStateMu.Lock()
			cuActive[instID] = time.Now().UnixMilli()
			cuStateMu.Unlock()

			if act == "stop" {
				res := a.TermDesktopStop(instID)
				cuStateMu.Lock()
				delete(cuActive, instID)
				cuStateMu.Unlock()
				inst, _ := a.termReadInstanceMeta(instID)
				a.termEmit("computer_use", map[string]any{
					"instance_id":   instID,
					"instance_name": inst.Name,
					"distro_id":     inst.DistroID,
					"action":        "stop",
					"detail":        "Desktop session closed",
					"active":        false,
				})
				if !res.OK {
					return "Error: " + res.Error
				}
				return "Stopped isolated desktop for " + instID
			}

			var frame TermDesktopFrameResp
			x := tools.ArgI(args, "x", 0)
			y := tools.ArgI(args, "y", 0)
			detail := act
			switch act {
			case "start":
				frame = a.TermDesktopStart(instID)
				detail = "Started isolated desktop (1280×720)"
			case "screenshot":
				frame = a.TermDesktopFrame(instID)
				if !frame.OK {
					frame = a.TermDesktopStart(instID)
				}
				detail = "Captured screenshot"
			default:
				req := TermDesktopInputReq{
					Action: act,
					X:      x,
					Y:      y,
					ToX:    tools.ArgI(args, "to_x", 0),
					ToY:    tools.ArgI(args, "to_y", 0),
					Text:   tools.ArgS(args, "text"),
					Key:    tools.ArgS(args, "key"),
					Delta:  tools.ArgI(args, "delta", 3),
					App:    tools.ArgS(args, "app"),
				}
				frame = a.TermDesktopInput(instID, req)
				switch act {
				case "click", "double_click", "right_click", "move":
					detail = fmt.Sprintf("%s (%d, %d)", act, x, y)
				case "drag":
					detail = fmt.Sprintf("drag (%d,%d) → (%d,%d)", x, y, req.ToX, req.ToY)
				case "type":
					detail = fmt.Sprintf("typing %q", clipShortCU(req.Text, 32))
				case "key":
					detail = "key " + req.Key
				case "open_app":
					detail = "launching " + req.App
				}
			}

			if !frame.OK {
				return "Error: " + frame.Error
			}

			cuStateMu.Lock()
			cuActive[instID] = time.Now().UnixMilli()
			cuStateMu.Unlock()

			// Stream live watch frame to Chat card (watch-only unless user clicks Take over).
			a.termEmit("computer_use", map[string]any{
				"instance_id":   instID,
				"instance_name": frame.Name,
				"distro_id":     frame.DistroID,
				"accent":        frame.Accent,
				"action":        act,
				"detail":        detail,
				"x":             x,
				"y":             y,
				"img_b64":       frame.ImgB64,
				"width":         frame.Width,
				"height":        frame.Height,
				"state":         frame.State,
				"ram_kb":        frame.RAMKB,
				"active":        true,
				"taken_over":    false,
			})

			// Describe the screen using vision model so Argus knows what's visible even on text models!
			q := strings.TrimSpace(tools.ArgS(args, "question"))
			if q == "" {
				q = fmt.Sprintf("After %s on this 1280x720 Linux desktop (%s), describe visible windows, focused text, buttons, and approximate x,y coordinates of interactive targets.", detail, frame.Name)
			}
			desc := ""
			if a.cfg != nil && !a.prefs.Vision.Off && !a.prefs.Vision.NoPixels && frame.ImgB64 != "" {
				if raw, err := base64.StdEncoding.DecodeString(frame.ImgB64); err == nil {
					vctx, cancel := context.WithTimeout(e.Ctx, 45*time.Second)
					if ans, model, verr := screen.Describe(vctx, a.cfg, raw, q); verr == nil {
						desc = fmt.Sprintf("\n[Screen view (%s)]:\n%s", model, ans)
					} else {
						desc = fmt.Sprintf("\n[Note: visual description unavailable: %v — inspect with terminal_env or xdotool/xwininfo if needed]", verr)
					}
					cancel()
				}
			}
			return fmt.Sprintf("OK · %s (%s) · %dx%d · state=%s%s", frame.Name, detail, frame.Width, frame.Height, frame.State, desc)
		},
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

func (a *App) clearComputerUseActive() {
	cuStateMu.Lock()
	var activeIDs []string
	for id, ts := range cuActive {
		if ts > 0 {
			activeIDs = append(activeIDs, id)
		}
	}
	cuActive = map[string]int64{}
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
