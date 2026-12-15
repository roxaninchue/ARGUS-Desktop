# Checkpoint log

Newest first. One entry per session, experiment or decision. Write what went well, what went wrong and what we learned, with numbers, error bars and the commit it ran on. Failures stay in.

Template:

```
## YYYY-MM-DD: title
- Level: Type N
- Commit:
- What we did:
- What went well:
- What went wrong:
- Numbers (with intervals and noise band):
- Decision / next step:
```

---

## 2026-12-15: The map is drawn
- **Level:** Type 0. Launch is 2026-12-25.
- **What we did:** read six self-improving harness papers in full plus the counter-evidence; drew the levels from Type 0 to Type Ω; named the five walls; wrote the proof plan with rules fixed in advance.
- **What went well:** a clear order of work, and an edge no single-model harness has: Argus routes many models, so the system's ceiling can be the union of theirs.
- **What went wrong:** the first proof plan used 60 tasks, which can only see gains of about 11 points. Replaced by about 250 commit-replay tasks with three runs and a locked test.
- **What we learned:** published gains mostly came from weak seeds or one model's broken pairing; prompt-only edits regress; code-level guards win; evolvers can't predict regressions; reward hacking appears quickly; cost is the most reliable difference.
- **Decision / next step:** reach Type 0.5 before launch; run Experiment A (union ceiling) first after launch, then Experiment B.
