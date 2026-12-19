# Modes and approvals
Plan or Build, and how much Argus may do without asking.

## Work mode: Plan or Build
- Plan: read and scout only. Tools that change things are left out and any other call is refused. The answer is a plan. /plan or Ctrl+Tab.
- Build: every tool. /build or Ctrl+Tab.

## Approval: Ask, Auto, Full access
- Ask (the default): every command asks first. /ask
- Auto: read-only commands run; the rest show a confirm card. /auto (Shift+Tab toggles)
- Full access (autopilot): commands run without asking. A blocklist of catastrophic actions still stays blocked, questions get an automatic "decide yourself" reply, and the run is bounded by a step and time budget (default 150 steps, 45 minutes) and the daily spend cap. /full

## Shortcuts
- Ctrl+Tab: Plan / Build while typing.
- Shift+Tab: approval mode while typing.
- Ctrl+Shift+M: voice input (local Whisper).
- Ctrl+Space: the launcher (apps, settings, chats).
- Ctrl+1 … Ctrl+0: switch workspace.
The keys can be changed in Settings.
