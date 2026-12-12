# ARGUS Desktop: OS shell plan

Goal: ARGUS opens and behaves like a desktop operating system. It stays the same Wails app, with no kernel or distro work. Everything it has today keeps working, and the shell is a new layer on top.

Design reference: `docs/design/mockups/desktop-*.png` (Zephium-style frosted border, left rail, earth wallpapers).

## 1. Boot to session
- First boot with no account: Google, GitHub, email or code sign-in, exactly as now.
- Every later launch: user picker (`users.js`), then the desktop. Windows Hello and Touch ID lock stay.
- Power button on the rail: log out to the picker (`UsersSwitch` / `quitForSwitch`).

## 2. Full-screen shell window
- A new "Desktop mode" setting (on by default): the Wails window starts fullscreen and frameless on Windows, macOS and Linux (`WindowStartState: Fullscreen`, `Frameless: true`), so no OS title bar shows.
- Turning the mode off brings back today's windowed app.

## 3. Desktop layer (`os.js`, `os.css`)
- Wallpaper: the five earths from `looks/img/`, picked in Looks and saved per user. Light and dark come from the look.
- Frosted, translucent border around the whole screen, built on the tokens in `glass.css`.
- Desktop centre: ARGUS wordmark, live time and date, and status chips (current workspace, agent state, due today).

## 4. Rail (the taskbar)
- ARGUS mark: opens the launcher.
- Workspaces 1 to 9 and 0, with a dot on each one that has open windows. Switch with Ctrl/Super + number.
- Pinned apps: Chat, Terminal, Files, Browser and the + button. Running apps get an indicator.
- User badge (account menu) and power button.

## 5. Apps as windows
- Each app opens as a glass window over the wallpaper: Chat, Terminal, Files, Browser, Music, Video, Studio, Settings and the rest. Windows have a title bar with close, minimise and maximise, and can be dragged, resized and snapped to halves or quarters. A maximised window is solid: windows under it are hidden until they come in front (wm.js occlude).
- Existing views are mounted inside window bodies, not rewritten. Dock panes (`dock.js`) become windows.
- Chat is one app among the others. Chats are shared across workspaces, and a workspace only holds which windows are open on it and where they sit.

## 6. Launcher search
- The search pill finds three things:
  - apps;
  - features (settings pages and actions such as "change wallpaper" or "add account");
  - chats, by title and content.
- Enter opens the top result. With no match, it offers "Ask ARGUS", which starts a new chat with the query.
- Shortcut: Super/Ctrl + Space.

## 7. System pieces
- Notifications slide in at the top right (`notify.js`), with a history panel.
- Desktop widgets later: agents, due today, music now playing.

## Build order (push each step)
1. Desktop mode flag, fullscreen frameless window, wallpaper and border.
2. Rail with workspaces, apps, badge and power wired to the session.
3. Window manager, with Chat as the first windowed app.
4. Remaining apps as windows, and Dock panes folded in.
5. Launcher search.
6. Notifications and widgets.

## Open decisions
- Name for workspaces 1 to 0: computer-use already uses "workspace" (`computeruse.js`).
- Default earth: Night Lights (graphite), set in looks.js.
