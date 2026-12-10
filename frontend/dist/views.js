// /views: every page that used to sit in the sidebar (Memory, Jobs, Schedule, Accounts,
// Doctor, Settings…) plus Design and ArgusRouter, in one picker. Nothing is deleted: the
// direct commands (/memory, /jobs, /design, /router…) and show() still work.
const ArgusViews = (() => {
  const badge = sel => () => { const e = $(sel); return e ? e.textContent.trim() : ""; };
  const LIST = [
    { id: "bots", name: "Bots", icon: "bot", desc: "Your bot team: custom SOULs, friendly orbs and dedicated chats", open: () => show("bots") },
    { id: "files", name: "Files", icon: "folder", desc: "Inbuilt file manager: browse, preview, rename and attach", open: () => show("files") },
    { id: "browser", name: "Browser", icon: "globe", desc: "Built-in browser Argus can use: watch it live, take over any time", open: () => show("browser") },
    { id: "terminal", name: "Terminal", icon: "terminal", desc: "Real shell, downloadable Linux distros, checkpoints and rollback", open: () => show("terminal") },
    { id: "memory", name: "Memory", icon: "brain", desc: "What Argus remembers: graph and timeline", open: () => show("memory") },
    { id: "jobs", name: "Jobs", icon: "sliders", desc: "Background jobs and their logs", open: () => show("jobs"), badge: badge("#jobCount") },
    { id: "schedule", name: "Schedule", icon: "clock", desc: "Timed jobs and reminders", open: () => show("schedule") },
    { id: "accounts", name: "Accounts", icon: "key", desc: "Connections, logins, API keys, MCP", open: () => show("accounts"), badge: badge("#connCount") },
    { id: "doctor", name: "Doctor", icon: "chart", desc: "Check this PC, models and tools", open: () => show("doctor") },
    { id: "settings", name: "Settings", icon: "sliders", desc: "Behaviour, appearance, memory, skills", open: () => show("settings"), badge: badge("#updCount") },
    { id: "design", name: "Design", icon: "palette", desc: "Live preview, artboards, 3D", open: () => show("design") },
    { id: "archive", name: "Archive", icon: "book", desc: "Chats from before one mind (read-only)", open: () => show("archive") },
    { id: "learn", name: "Learn", icon: "book", desc: "Flashcards with spaced repetition (tutor skill)", open: () => show("learn") },
    { id: "phone", name: "Phone", icon: "phone", desc: "Argus Link: pair Argus for Android with this PC", open: () => show("phone") },
    { id: "skills", name: "Skills", icon: "book", desc: "Bundled and learned skills", open: () => show("settings", "skills") },
    { id: "usage", name: "Usage", icon: "chart", desc: "Tokens and cost per model", open: () => show("settings", "usage") },
  ];
  const find = id => LIST.find(v => v.id === id);
  // Ids open_view (view_app.go) sends that aren't rows of their own: router is the models and keys page.
  const ALIAS = { router: () => show("settings", "providers") };
  const label = id => { const v = find(id); return v ? v.name : id === "work" ? "Chat" : id; };

  // Rows for the composer picker (app.js openMenu): icon, name, description, badge.
  const items = () => LIST.map(v => {
    const b = v.badge ? v.badge() : "";
    // 0.40: fall back to the Lucide glyph by name, so a view never shows an empty icon (Terminal did).
    const g = IC[v.icon] || (window.Lucide && Lucide.has(v.icon) ? Lucide.inner(v.icon) : "");
    if (typeof CIC !== "undefined" && g) CIC["v_" + v.icon] = g;
    return { name: v.name, icon: "v_" + v.icon, desc: v.desc + (b ? " · " + b : ""), run: () => v.open() };
  });

  // Open the picker in the composer (switching back to the chat first when needed).
  function picker(q) {
    const go = () => openMenu("sub", items(), "Views", { q: q || "" });
    if (view !== "work" && view !== "design") { show("work"); setTimeout(go, 0); } else go();
  }

  // Argus opened a view itself (open_view tool).
  if (window.runtime) on("view:open", id => {
    if (id === "chat" || id === "work") { show("work"); return; }
    const v = find(id); if (v) { v.open(); return; }
    if (ALIAS[id]) ALIAS[id]();
  });

  COMMANDS.splice(1, 0,
    { name: "views", desc: "Every page: Bots, Files, Memory, Jobs, Schedule, Accounts, Doctor, Settings…", sub: async () => items() },
    { name: "bots", desc: "Open your bot team and dedicated bot chats", run: () => show("bots") },
    { name: "team", desc: "Open your bot team (same as /bots)", run: () => show("bots") },
    { name: "files", desc: "Open the inbuilt file manager", run: () => show("files") },
    { name: "terminal", desc: "Open the real terminal with checkpoints, rollback and Linux distros", run: () => show("terminal") },
    { name: "term", desc: "Open the terminal (same as /terminal)", run: () => show("terminal") },
    { name: "browser", desc: "Open the built-in browser Argus can use", run: () => show("browser") });
  return { LIST, ALIAS, items, picker, label, find };
})();
window.ArgusViews = ArgusViews;
