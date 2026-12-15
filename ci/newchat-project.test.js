// /new inside a project stays in the project (Finn, 15 Dec 2026). Run: node ci/newchat-project.test.js (jsdom on NODE_PATH).
//  - In a project, Chats.newChat() asks Go for a new project chat (NewProjectChat) and opens it; it never leaves the
//    project (OneChat.toMain) or starts a Chat-mode chat (NewMainChat).
//  - With no project open, it is still Chat mode's New chat.
//  - The /new command is wired to newChat and says what it does in a project.
const fs = require("fs"), path = require("path");
const { JSDOM, VirtualConsole } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");
let fails = 0, total = 0;
const ok = (c, m) => { total++; if (!c) { fails++; console.log("FAIL " + m); } else console.log("ok   " + m); };

function load(project) {
  const dom = new JSDOM(`<!doctype html><body><textarea id="input"></textarea></body>`, {
    url: "http://argus.test/", runScripts: "dangerously", virtualConsole: new VirtualConsole(),
  });
  const w = dom.window, calls = [];
  w.go = { main: { App: new Proxy({}, { get: (_, k) => async (...a) => {
    calls.push(k);
    if (k === "NewProjectChat") return "20261215-092000-ab12";
    if (k === "NewMainChat" || k === "MainChats") return { sections: [], cur: 0 };
    return null;
  } }) } };
  w.S = { project: project ? { id: "p1", name: "Argus-Desktop" } : null, prefs: {} };
  w.eval("var S = window.S;");
  w.openChat = async id => calls.push("openChat:" + id);
  w.leaveTurn = () => calls.push("leaveTurn");
  w.OneChat = { toMain: async () => calls.push("toMain"), openMain: async () => calls.push("openMain") };
  w.esc = s => String(s ?? "");
  w.eval(fs.readFileSync(path.join(dist, "chats.js"), "utf8") + "\nwindow.Chats = Chats;");
  return { w, calls };
}

(async () => {
  {
    const { w, calls } = load(true);
    await w.Chats.newChat();
    ok(calls.includes("NewProjectChat"), "in a project, /new asks for a new project chat");
    ok(calls.includes("openChat:20261215-092000-ab12"), "and opens it");
    ok(!calls.includes("toMain"), "it never leaves the project");
    ok(!calls.includes("NewMainChat"), "it never starts a Chat-mode chat");
    ok(w.S.project && w.S.project.id === "p1", "the project stays open");
  }
  {
    const { w, calls } = load(false);
    await w.Chats.newChat();
    ok(calls.includes("NewMainChat"), "with no project, /new is Chat mode's New chat");
    ok(!calls.includes("NewProjectChat"), "and makes no project chat");
  }
  const app = fs.readFileSync(path.join(dist, "app.js"), "utf8");
  ok(/\{ name: "new", desc: "[^"]*project[^"]*", run: \(\) => newChat\(\) \}/.test(app), "/new runs newChat and names the project case");
  console.log(`${total - fails}/${total} passed`);
  process.exit(fails ? 1 : 0);
})();
