// Background Tasks' pure rules (rails.js Overview card, app.js Jobs page; Go side jobs_dismiss_app.go).
// Node-testable: ci/jobs-remove.test.js.
// Unreleased (Finn, 12 Dec 2026): a row's × removes the job (a running one is stopped first), and Clear removes every
// job that has ended. A row being removed is hidden at once; it comes back only if the app says it couldn't be
// removed (a running job that didn't stop), so no running job is ever left without a row.
(function (root) {
  // job_log's list line: "Job 2 [running 4m12s] pnpm dev" / "Job 3 [exited 0] make build".
  const LINE = /^Job (\d+) \[([^\]]+)\] (.*)$/;

  function parse(l) {
    const m = LINE.exec(String(l || "").trim());
    if (!m) return null;
    return { id: +m[1], state: m[2], cmd: m[3], running: /^running\b/.test(m[2]), finished: /^exited\b/.test(m[2]) };
  }
  const jobId = l => { const j = parse(l); return j ? j.id : 0; };
  const isFinished = l => { const j = parse(l); return !!(j && j.finished); };
  const isRunning = l => { const j = parse(l); return !!(j && j.running); };

  // A small store of what is being removed (pending) and what is gone (removed), so a poll that was already on its
  // way when a row was removed can't bring it back. Job numbers aren't reused while the app runs.
  function Removals() {
    const pending = new Set(), gone = new Set();
    return {
      pending, gone,
      // The rows to show: lines minus what is gone or being removed.
      visible(lines) { return (lines || []).filter(l => { const id = jobId(l); return !(id && (pending.has(id) || gone.has(id))); }); },
      start(id) { pending.add(id); },
      // r is App.JobDismiss's answer ({removed, stopped, error}); a failed call (no answer) puts the row back.
      settle(id, r) {
        pending.delete(id);
        if (r && r.removed) { gone.add(id); return true; }
        if (r && /^No job \d+/.test(r.error || "")) { gone.add(id); return true; } // already gone on the Go side
        return false;
      },
      // Clear: hide every finished row now; the call takes them on the Go side.
      startClear(lines) { const ids = (lines || []).filter(isFinished).map(jobId).filter(Boolean); ids.forEach(id => pending.add(id)); return ids; },
      settleClear(ids, ok) { ids.forEach(id => { pending.delete(id); if (ok) gone.add(id); }); },
    };
  }

  // Remove one job: hide its row, call the app, and put the row back when it wasn't removed. Returns the answer.
  async function removeJob(api, store, id, redraw) {
    if (!id || !api || typeof api.JobDismiss !== "function") return { removed: false, error: "Removing isn't available." };
    store.start(id);
    redraw && redraw();
    let r;
    try { r = await api.JobDismiss(id); } catch (e) { r = { removed: false, error: String((e && e.message) || e) }; }
    store.settle(id, r);
    redraw && redraw();
    return r || { removed: false };
  }

  // Clear every finished job. Returns how many the app removed (0 on failure, and the rows come back).
  async function clearFinished(api, store, lines, redraw) {
    if (!api || typeof api.JobsClear !== "function") return 0;
    const ids = store.startClear(lines);
    if (!ids.length) return 0;
    redraw && redraw();
    let n = 0, ok = true;
    try { n = await api.JobsClear(); } catch (e) { ok = false; }
    store.settleClear(ids, ok);
    redraw && redraw();
    return n || 0;
  }

  const api = { parse, jobId, isFinished, isRunning, Removals, removeJob, clearFinished };
  if (typeof module !== "undefined" && module.exports) module.exports = api;
  else root.ArgusJobsLogic = api;
})(typeof window !== "undefined" ? window : this);
