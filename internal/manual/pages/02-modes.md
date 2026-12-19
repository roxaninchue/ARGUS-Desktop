# Modes and approvals
Plan or Build, and how much Argus may do without asking.

## Work mode: Plan or Build
- Plan: read and scout only. Tools that change things are left out and any other call is refused. The answer is a plan. /plan or Ctrl+Tab.
- Build: every tool. /build or Ctrl+Tab.

## Approval: Ask, Auto, Full access
- Ask (the default): every command asks first. /ask
- Auto: read-only commands run; the rest show a confirm card. /auto (Shift+Tab toggles)
- The mode chip under the message box shows the approval with its own icon: a hand for Ask, a shield for Auto, a bolt for Full access.
- Full access (autopilot): commands run without asking. A blocklist of catastrophic actions still stays blocked, questions get an automatic "decide yourself" reply, and the run is bounded by a step and time budget (default 150 steps, 45 minutes) and the daily spend cap. /full

## Shortcuts
- Ctrl+Tab: Plan / Build while typing.
- Shift+Tab: approval mode while typing (Ask and Auto only).
- Ctrl+Shift+A or Alt+A, if turned on in Settings › Behaviour › Modes: cycles Ask, Auto and Full access. Off by default.
- Shift+Enter in the message box: opens the larger message editor (lists, code, Tidy) with a new line. Enter sends.
- Ctrl+Shift+M: voice input (local Whisper), in the chat and in the Browser.
- Ctrl+Space: the launcher (apps, settings, chats).
- Ctrl+1 … Ctrl+0: switch workspace.
The keys can be changed in Settings.
