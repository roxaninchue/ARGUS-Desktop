# ARGUS Desktop design references

Mockups approved or chosen in review. Rendered from the frontend (CI mock) or a static page, not a live Wails window.

- `mockups/login-*`: the user picker. Click or Enter opens the user; the plus slides to an empty badge with the two add cards.
- `mockups/desktop-topbar*`: the desktop shell bar. Glass bar with a thin transparent border (style taken from zephium.app), workspaces 1-9 and 0 on the left, date and time in the middle, user badge and a power button (log out to the user picker) on the right. No battery, Wi-Fi or sound; the host OS has those.
- `../../frontend/dist/wallpapers/night-clouds.jpg`: the default wallpaper chosen in review.

The chat UI is now one application on the desktop, not the whole shell.

## Desktop shell, v2 (chosen 2026-12-09)
- `mockups/desktop-{aurora,graphite,dawn,wire,day}.png`: one per earth wallpaper from `frontend/dist/looks/img/`.
- Layout follows Zephium's window: a frosted, translucent glass border all round (blurred wallpaper, white tint, bright 1px rim) holding a left rail and an inner rounded desktop.
- Rail: ARGUS mark, workspaces 1-9 and 0 (dot = has windows), apps (Chat, Terminal, Files, Browser, add), user badge, power button (log out to the user picker).
- Desktop: search pill hanging from the top edge (searches apps, features and chats), settings at top right, ARGUS wordmark with time and date in the middle, status chips at the bottom.
- Replaces the floating top bar in `desktop-topbar*.png`.
