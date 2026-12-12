# Memory, skills and notes
What Argus remembers and how it learns.

## Memory
Argus keeps memory in ~/.argus (shared with Argus CLI). In chat it can recall, remember and forget. Things you say about yourself win over things Argus inferred. /memory opens the memory graph, where you can see, change or delete entries. Private chats save nothing.

## Past chats
Argus can read your past chats: ask "what did we say about the rate limiter?" or "open yesterday's rocket chat". It lists them (title, date), searches their words, and reads one a page at a time. Private chats are never listed or read, and a private chat can't open the others.

## Skills
A skill is a SKILL.md file in ~/.argus/skills: steps for a kind of task. Argus matches skills to a request, can load one (load_skill) and can write a new one from work that went well (write_skill). /skills lists them.

## Notepads
On longer turns Argus keeps two notepads: one for the turn (the plan, steps, checks) and one for the session (a short summary). Lessons from them can become memories and skills in the background. Simple turns skip them.

## Review when idle
With "Review past conversations when idle" on (Learn settings), Argus reads older conversation in small chunks on your cheapest model when the computer is idle and on mains power, and files what matters into memory.
