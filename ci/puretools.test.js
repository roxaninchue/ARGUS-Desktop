// Pure toolset step rows in Chat (run: node ci/puretools.test.js).
const S = require("../frontend/dist/steps.js");
let fails = 0;
const ok = (c, m) => { if (!c) { fails++; console.log("FAIL " + m); } else console.log("ok   " + m); };
const J = o => JSON.stringify(o);

const live = [
  ["browser", { action: "open", url: "https://example.com/docs" }, "Opening example.com"],
  ["browser", { action: "read" }, "Reading the web page"],
  ["browser", { action: "click", ref: 3 }, "Clicking on the web page"],
  ["browser", { action: "type", ref: 2, text: "hello" }, "Typing on the web page"],
  ["browser", { action: "screenshot" }, "Taking a browser screenshot"],
  ["clipboard", { action: "read" }, "Reading the clipboard"],
  ["clipboard", { action: "write", text: "hi" }, "Copying to the clipboard"],
  ["find_tools", { query: "weather" }, 'Looking for "weather" tools'],
  ["find_tools", { query: "" }, "Checking available tools"],
  ["memory_search", { query: "coffee" }, "Searching your memory"],
  ["memory_save", { text: "prefers tea" }, "Saving that to memory"],
  ["show_image", { path: "out/chart.png" }, "Showing chart.png"],
  ["get_weather", { place: "Lusaka" }, "Checking the weather in Lusaka"],
  ["home_board", { action: "add", text: "bitcoin" }, "Adding a Home board card"],
  ["design_tool", { action: "export", kind: "png" }, "Exporting the design"],
  ["project_tool", { action: "list" }, "Checking your projects"],
  ["open_view", { view: "design" }, "Opening Design"],
  ["search_chat", { query: "deploy" }, 'Searching earlier chats for "deploy"'],
  ["csv_report", { path: "sales.csv" }, "Analyzing sales.csv"],
  ["flashcards_add", { deck: "Bio" }, "Saving flashcards"],
  ["terminal_env", { action: "list" }, "Checking Linux workspaces"],
  ["music_play", { action: "play", query: "chill" }, "Playing chill"],
];
for (const [n, a, want] of live) {
  const got = S.describe(n, J(a));
  ok(got === want, `live ${n}: ${got} (want ${want})`);
}

const row = (n, a, r) => { const x = S.row(n, J(a), r); return (x.verb + " " + x.obj).trim(); };
const rows = [
  ["browser", { action: "open", url: "https://example.com" }, "OK", "Opened example.com"],
  ["clipboard", { action: "write", text: "hi" }, "Copied 2 characters to the clipboard.", "Copied to the clipboard"],
  ["find_tools", { query: "weather" }, "Enabled for this chat:\n- get_weather", 'Looked for "weather" tools'],
  ["home_board", { action: "add", text: "news" }, "Added Home card [1]", "Added a Home board card"],
  ["design_tool", { action: "export", kind: "png" }, "Exported design", "Exported the design"],
  ["show_image", { path: "plot.png" }, "Image registered", "Showed plot.png"],
];
for (const [n, a, r, want] of rows) {
  const got = row(n, a, r);
  ok(got === want, `row ${n}: ${got} (want ${want})`);
  ok(!/verify|should|must|do not|don't|\btry\b|instead/i.test(got), `no instruction words: ${got}`);
}

ok(S.notRun("Not run: private chat. Nothing from a private chat is saved."), "private chat is notRun");
ok(S.notRunWhy("Not run: private chat. Nothing from a private chat is saved.") === "Private chat", "why private chat");
ok(S.notRunWhy("Not run: the user declined an install earlier in this turn (install jq). No card was shown for this one.") === "Skipped after your no", "why skipped after decline");

const nd = S.notDone("clipboard", J({ action: "write", text: "x" }));
ok(nd.verb === "Didn't" && nd.obj === "copy to the clipboard", `notDone clipboard: ${nd.verb} ${nd.obj}`);

console.log(fails ? `${fails} failed` : "all passed");
process.exit(fails ? 1 : 0);
