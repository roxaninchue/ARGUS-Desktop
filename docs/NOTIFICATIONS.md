# Notifications

How Argus Desktop decides to tell the user something, and how each OS shows it.

## When and where (notify_route.go)

Every event goes through `App.send`, which asks `notifyRoute` with the window as it is now:

| The user is… | Answer / approval / failure for chat X | Job, notify tool, suggestion |
|---|---|---|
| in Argus, focused, looking at X | nothing (it's on screen) | in-app toast |
| in Argus, another chat, bot or view | in-app toast + system notification | in-app toast (+ system notification when it belongs to a chat that isn't on screen) |
| in Argus, Desktop mode | the shell's toast (osnotify.js) | the shell's toast |
| not in Argus: another app in front, minimised, hidden to the tray | system notification | system notification |
| any, "Send a test" | system notification | |

The window state: `sh.visible` (shown or hidden to the tray, kept by shell.go), focus and page visibility from the
frontend (`SetFocused`, app.js), minimised from the runtime, and the view and bot thread on screen (`SetScreen`,
app.js `reportScreen`, bots.js). The same kind + chat + title + body within 10 s shows once (not "Send a test"
or an approval / question: each of those always goes out).

Settings: *Show notifications* off stops system notifications only; the in-app toast is part of the window. *When a
chat or background job finishes* off stops system notifications for finished answers and jobs; approvals,
questions and failures still notify.

## Events that notify

- A turn ended in a chat the user isn't looking at (`afterTurn`; at least 3 s long). A turn that ended on an error
  says "Argus couldn't finish" with the reason.
- A Cloud / background final lands (`bgrun.Notifier`, per chat via `Seen`).
- A background agent finished in a chat that isn't open (`agentElsewhere`).
- An approval card or question waits: main chat (`pureChoiceWith`, `ask`), background agents (`askAgentCtx`,
  `agentQuestion`), bots (`botAsk`, `botQuestion`) via `needsYou`.
- A bot finished a task or routine (`botAfterRun`) or used its notify tool (`botNotify`).
- A background job ran 30 s or more (`jobDone`; a bot's opens its thread, one started from a chat that chat).
- Media downloads, the notify tool, proactive suggestions, scheduled jobs (`jobNotify`, its own process).

Private chats never put their words in a notification.

## Per OS

- **Windows**: Wails' WinRT toast with a COM activator (clicks reach `notificationClicked`). Argus names its
  AppUserModelID "Argus" (notify_windows.go) before Wails registers it. The command fallback (PowerShell) uses that ID
  when registered, else PowerShell's, and carries the same click payload.
- **macOS**: UNUserNotificationCenter through Wails; needs the bundle identifier (Info.plist) and a sealed bundle
  (CI signs it ad-hoc). Permission is asked on the first notification. Fallbacks: terminal-notifier (clicks open
  Argus), osascript (no click-through).
- **Linux**: org.freedesktop.Notifications over D-Bus through Wails (needs a running notification daemon); fallback
  notify-send or dunstify (no click-through).

Clicks: the window comes forward (out of the tray or the orb) and opens the chat, the bot thread, or the suggestion.
