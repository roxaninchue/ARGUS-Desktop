# Review checklist: Gmail connect run (2026-12-15)

Found in the screen recording of a Gmail connect run, plus the wider sweep of the app. Each box is ticked in the
commit that lands its fix on main, with that commit's hash beside it.

- [x] 1. Tool rows read like plumbing ("Used app tools"): app calls draw as the service with its real logo, Gemini-style, still expandable. `78885de`
- [x] 2. A lapsed sign-in showed a red "Failed": it reads "Needs reconnect" in a calm tone. `78885de`
- [x] 3. Token counts and "2 tool calls · 1.0s" shown under plain replies: moved behind Settings › Show steps. `4bcddf8`
- [x] 4. Full-width grey "Working on it" bar: the live step row is the progress; the pill is plain text when it shows. `4bcddf8`
- [x] 5. After Reconnect, Argus repeated "expired" with no call: the expired note says it can change and to call again. `e0bb400`
- [x] 6. No auto-resume after connecting: the request carries on by itself once the account shows connected. `e0bb400`
- [x] 7. The email brief was useless: unread count, what needs attention grouped by urgency, local times, one next step. gmail_search carries the unread count, local times and flags and ends on the brief guide; gateway Gmail reads get the same guide. `958bb66`
- [x] 8. Over-talking on the first reply. The tool voice says the reply after tool work is the result and at most one next-step offer, no recap, no list of extras. Check it in the next recording. `455aa51`
- [x] 9. Dangling "there's a Reconnect button on screen" after the card is dismissed: every card note says it can be dismissed and not to point at it. `1ded0db`
- [x] 10. Stock greeting "Ready for your command": kept. It is the hello approved in the 13 Dec voice review (docs/PURE-MODELS.md).
- [x] 11. "hi" took 10.8 s: a bare hello is now sent no tools (the tool list was most of its 12k tokens). Time it again in the next recording. `588920d`
- [x] 12. Heavy turns: 12k input tokens and 14.6 s; the mail fetch took 2 calls and 11 s. Measured: the tool list is 46 tools, ~7,300 tokens of the 12k (find_tools on would make it ~4,700); each trace step now carries system, history and tool tokens, and TestPureToolListBudget caps the list. Mail is one call: gmail_search returns the brief's data, reads run four at a time, app_run names read tools to run directly. `958bb66` `3509444` `4c7ab4e`
- [x] 13. Toasts collide with the header icons (bell, search): both stacks start 12px below the lowest thing the bar draws and the overview rail's header buttons. `7478750`
- [x] 14. Layout jumps when a card appears or is dismissed, and when the progress strip swaps. Cards grow in and shrink out over 200 ms (instant with Reduce motion); the strip's swap is a crossfade in one grid cell and measured no shift. `4e67624`
- [x] 15. Small-detail noise: red "Read" dots, "The start of this chat" label, crowded meta rows. Delivery dots had the diff counters' red class (own class now, shown only while sending); start label gone; no route dot without a name; actions on the newest answer, others on hover or focus. `e5f83e6`
- [x] 16. Logos: Google Classroom and Contacts fall back to the plain Google mark; check every logo at 1x and 2x. Own marks for both, Apps gallery uses each product's mark, Linear lifted on dark; all 66 checked at 1x/2x (ci/logos_shots.py). `a892d07`
- [x] 17. Only account calls got the new rows; every other step was still the old text row, repeats ("Used argus docs" ×5) stacked, and the plug sat 4.5px low. `f15f7fb`
