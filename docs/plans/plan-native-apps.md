# Argus Desktop: native apps + AI control plan

Drafted 2026-12-09 against v0.33.2; revised the same day after an independent review (see `plan-native-apps-review.md`). The **Revisions after review** section overrides anything above it that it contradicts.

## Where it stands
- Argus Desktop = Wails (Go + WebKitGTK webview). Desktop mode = fullscreen frameless webview drawing wallpaper/rail/glass windows (os.js, appwin.js, launcher.js). Every "window" is HTML inside one webview.
- Native app running today only inside isolated distro instances: bwrap rootfs + Xvfb + Openbox + xdotool, frames streamed as JPEG (term_desktop.go, desk_fast.go). The host ("This Computer") is hard-rejected for computer use (termDesktopRejectHost).
- Host already has read-only eyes: internal/screen (AT-SPI tree on Linux, UIA on Windows, AX on macOS, hyprctl/swaymsg window probe, grim/portal screenshots). tiling_linux.go already drives Hyprland/sway via IPC.
- Core gap: a webview can't contain real native windows, so Arch apps can't live "inside" the Argus desktop as it is built.

## The move: Argus becomes the session, a compositor owns the pixels
Native apps stay real Wayland/X windows; Argus becomes the wallpaper, rail, launcher and overlay layers around them, and the AI drives everything through compositor IPC + accessibility + virtual input.

### Phase 1: Argus session on Hyprland (weeks, not months)
- Ship /usr/share/wayland-sessions/argus.desktop in the Arch pkg: starts Hyprland with an Argus config, which execs argus-desktop --shell.
- --shell mode: instead of one fullscreen window, Argus opens layer-shell surfaces (gtk-layer-shell via cgo on the Wails GTK window, or a second small GTK process): background (wallpaper + desktop centre), top (rail), overlay (launcher, notifications, quick ask).
- Hyprland window rules give native windows the Argus look: rounding, blur, borders, gaps, animations matching glass.css tokens.
- Argus built-in apps (Chat, Files, Studio...) open as their own real windows (Wails multi-window or separate webview processes), so they tile/float beside Firefox, Blender, Steam.
- Rail workspaces map 1:1 to Hyprland workspaces (hyprctl dispatch workspace N; listen on socket2 for events).

### Phase 2: Native app catalogue + launching
- Index XDG .desktop files (/usr/share/applications, ~/.local/share/applications, flatpak exports), icons via icon theme, plus pacman -Qq / flatpak list for "installed".
- Launcher search gains Apps from the host. Launch via systemd-run --user --scope (or hyprctl dispatch exec) so every app has a cgroup Argus can track, focus and kill.
- Install/remove: "install obs" -> pacman/yay/flatpak with polkit prompt, always approval-gated.

### Phase 3: Control daemon "argusd" (the AI's hands, fast path first)
Tool surface for the agent, one API across backends:
- apps.list / apps.launch / apps.quit
- windows.list / focus / move / resize / tile / workspace (Hyprland IPC socket, sub-ms)
- ui.read (AT-SPI tree of a window, compact encoding already in internal/screen) and ui.act (AT-SPI Action/EditableText/Value: press button, set text, select menu) -> no screenshots, no pixel guessing
- input.* fallback: virtual keyboard/pointer (wlr protocols or ydotool/uinput, later libei via portal)
- screen.shot (grim/screencopy, per-window) + existing vision fallback (deskLook)
- app-specific fast lanes: CDP for Chromium/Electron (desk_cdp.go exists), D-Bus/MPRIS for media, CLI where an app has one
Order the agent tries: API/CLI -> AT-SPI semantic -> IPC -> vision+input. That's what makes it quick and smooth.
- Event stream (window opened/closed/focused, notifications) pushed to the agent so it reacts instead of polling.

### Phase 4: Safety tier for the host
- New "This Computer" permission tier, off by default; existing hard reject stays for anything not opted in.
- Per-app allow rules (reuse allowrules.go), Plan/Auto/Autopilot approvals, daily cap, visible "Argus is driving" indicator on the rail, instant Take over hotkey (reuse TermComputerUseTakeOver), audit log of every action.
- Destructive classes (delete, install, send, pay) always ask.

### Phase 5: Beyond Hyprland / beyond Arch
- Other Linux DEs: Argus runs windowed/overlay and uses the same argusd backends (AT-SPI + portal + KWin/GNOME scripting where possible).
- Windows (UIA + Win32/SendInput) and macOS (AX + CGEvent) backends behind the same tool API; internal/screen already has readers for both.
- Long-term option: own compositor (Smithay/Rust or wlroots) so Argus draws native window chrome itself. Only if Hyprland limits bite.

## First sprint (proposal)
1. argus.desktop session + Hyprland config + --shell flag with layer-shell rail and wallpaper.
2. XDG app index in launcher, launch via hyprctl exec.
3. argusd v0: windows.list/focus/launch + ui.read/ui.act on the host behind the new permission tier.

## Windows and macOS (discussed 2026-12-09)
Same 3 layers per OS: shell surfaces / window manager backend / control backend. Only Linux lets Argus own the compositor.
- Windows: optional shell replacement (Winlogon Shell key per user) or overlay on explorer. Rail = AppBar (SHAppBarMessage), wallpaper = bottom-most window. Window mgmt via Win32 SetWindowPos/EnumWindows, IVirtualDesktopManager, SetWinEventHook events. Theme via DwmSetWindowAttribute (corners, Mica, border colour). Control: UIA (uia_windows.go), SendInput, COM for Office, CDP for Edge/Electron. Refs: Seelen UI, GlazeWM, Komorebi.
- macOS: no shell replacement (SIP). Argus = overlay: desktop-level NSWindow wallpaper, NSPanel rail, Dock auto-hidden. Windows via AX (AXUIElement position/size/raise), AXObserver + NSWorkspace events. No public Spaces API: emulate workspaces by parking windows offscreen (AeroSpace approach). Borders drawn as overlays (JankyBorders). Control: AX (win_darwin.go), CGEvent, AppleScript/Shortcuts, ScreenCaptureKit. Needs Accessibility + Screen Recording permissions.

## Revisions after review (2026-12-09)
### Corrections
- Hyprland moved to Lua configs (0.55), dropped .conf (0.57), removed windowrulev2 (0.53). `tiling_linux.go` float/settile calls and the tilingCheck hint are broken on current Hyprland: patch first with a version-detect adapter.
- Talk to Hyprland over raw `.socket.sock` / `.socket2.sock`, not by exec'ing hyprctl (that's where the speed comes from). Start the session with `start-hyprland` + an Argus Lua config; rules use `hl.window_rule` / `hl.layer_rule`.
- Wails v2 is single-window. Wails v3 (stable 2026-10-26) has multi-window. gtk-layer-shell can't be bolted onto the v2 window (needs setup before first map). Decide: v3 migration vs a small `argus-layers` GTK3/WebKit helper (one window per layer).
- `internal/screen` only reads; `ui.act` (AT-SPI DoAction, UIA Invoke, AXPress) is new work. `allowrules.go` is command-prefix rules; per-app host rules need a new model.
- AT-SPI is patchy: Chromium/Electron need `--force-renderer-accessibility`/`ACCESSIBILITY_ENABLED=1`, GTK4 thinner, Steam/Blender/games nearly empty, Wayland coordinates unreliable. Vision+input is a main path, not a rare fallback.
- Input: wlr virtual keyboard/pointer first. ydotool only as last resort (uinput access, layout bugs). libei via portal isn't in Hyprland's portal yet; use it on GNOME/KDE.
- Windows: IVirtualDesktopManager can't move other processes' windows; switching desktops needs undocumented per-build interfaces, so emulate workspaces by hiding windows (Komorebi/GlazeWM). DwmSetWindowAttribute works cross-process on Win11 but must be re-applied and skips elevated windows. Shell replacement loses taskbar/notifications/virtual desktops: optional kiosk mode only.
- macOS: add Electron `AXManualAccessibility`, macOS 15 repeated Screen Recording prompts, TCC reset when the app signature changes.

### Additions
- Approaches: Argus Lua module inside Hyprland (event hooks, argus-glass layout, runtime "Argus is driving" border); live per-window capture thumbnails in the HTML desktop; hidden AI scratch workspace the user watches live; nested headless compositor for untrusted apps instead of Xvfb; XTest fast path for Xwayland windows; argusd exposed as an MCP server; numbered-element approach from desk_cdp.go for every app; semantic macro record/replay; sway as a stable fallback backend.
- Control: clipboard, Argus as notification daemon, Firefox WebDriver BiDi, LibreOffice UNO, terminal remote-control sockets, system settings via CLIs, per-cgroup freeze/kill, undo journal.
- Robustness: each part its own systemd user unit under uwsm (Argus crash leaves a working desktop); fallback keybinds; separate wallpaper process; Safe Mode session entry; user's own Hyprland config untouched as escape hatch; pin Hyprland and detect version for syntax; CI with headless Hyprland on pinned + latest plus a per-app capability matrix; clear permission-failure messages; dead-man switch that pauses on any user input; never type into password fields; versioned config rollback; guarded user overrides; import env at startup to avoid portal races; append-only audit log.

### Revised sprint 1
1. Patch `tiling_linux.go` for Lua-era Hyprland (version-detect adapter) and fix the tilingCheck hint. Ship as a patch.
2. Spike Wails v3 migration vs `argus-layers` helper; decide within 3 days.
3. argus.desktop session via start-hyprland + uwsm, Argus Lua config, fallback keybinds, Safe Mode entry.
4. argusd v0 over raw Hyprland sockets + AT-SPI DoAction, behind the new host tier, with headless-Hyprland CI from day one.
