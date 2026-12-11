// The in-app viewer's pure rules (frontend/dist/viewer-logic.js). Plain node: node ci/viewer-logic.test.js
const assert = require("assert");
const L = require("../frontend/dist/viewer-logic.js");
let n = 0, fails = 0;
const t = (name, fn) => { n++; try { fn(); console.log("ok   " + name); } catch (e) { fails++; console.log("FAIL " + name + "\n  " + (e && e.message)); } };

t("csv: quotes, escaped quotes, CRLF, embedded newlines, BOM", () => {
  const r = L.parseCSV('\uFEFFname,note\r\n"Smith, J","said ""hi""\nthen left"\r\nx,\n', ",");
  assert.deepStrictEqual(r.rows, [["name", "note"], ["Smith, J", 'said "hi"\nthen left'], ["x", ""]]);
  assert.strictEqual(r.cols, 2); assert.strictEqual(r.truncated, false);
});
t("csv: ragged rows report the widest, no trailing empty row, lone CR ends a row", () => {
  const r = L.parseCSV("a\nb,c,d\re", ",");
  assert.deepStrictEqual(r.rows, [["a"], ["b", "c", "d"], ["e"]]); assert.strictEqual(r.cols, 3);
  assert.deepStrictEqual(L.parseCSV("", ",").rows, []); assert.deepStrictEqual(L.parseCSV(null, ",").rows, []);
});
t("csv: max rows truncates and says so", () => {
  const r = L.parseCSV("1\n2\n3\n4\n", ",", 2);
  assert.deepStrictEqual(r.rows, [["1"], ["2"]]); assert.strictEqual(r.truncated, true);
  assert.strictEqual(L.parseCSV("1\n2\n", ",", 2).truncated, false);
});
t("csv: a quote mid-cell is literal", () => {
  assert.deepStrictEqual(L.parseCSV('ab"c,d', ",").rows, [['ab"c', "d"]]);
});
t("csv: delimiter sniffing", () => {
  assert.strictEqual(L.sniffDelim("a,b,c\n1,2,3", "csv"), ",");
  assert.strictEqual(L.sniffDelim("a;b;c\n1;2;3", "csv"), ";");
  assert.strictEqual(L.sniffDelim("a\tb\n1\t2", "csv"), "\t");
  assert.strictEqual(L.sniffDelim("a,b", "tsv"), "\t");
  assert.strictEqual(L.sniffDelim("single", "csv"), ",");
});
t("hex dump: offsets, bytes, printable ASCII", () => {
  const d = L.hexDump("48656c6c6f00ff7e" + "41".repeat(10));
  assert.strictEqual(d.length, 2);
  assert.deepStrictEqual(d[0], { off: "00000000", hex: "48 65 6c 6c 6f 00 ff 7e 41 41 41 41 41 41 41 41", ascii: "Hello..~AAAAAAAA" });
  assert.deepStrictEqual(d[1], { off: "00000010", hex: "41 41", ascii: "AA" });
  assert.deepStrictEqual(L.hexDump(""), []); assert.deepStrictEqual(L.hexDump("abc"), [{ off: "00000000", hex: "ab", ascii: "." }]);
});
t("languages by name", () => {
  const cases = { "main.go": "go", "App.TSX": "typescript", "x.py": "python", "Dockerfile": "dockerfile", "dockerfile.dev": "dockerfile",
    "Makefile": "makefile", "a/b/CMakeLists.txt": "cmake", ".zshrc": "bash", "go.mod": "go", "s.yml": "yaml", "c.h": "c",
    "notes.txt": "", "README": "", "x.unknownext": "", ".gitignore": "", "": "", "page.vue": "xml", "q.sql": "sql" };
  for (const [k, v] of Object.entries(cases)) assert.strictEqual(L.langOf(k), v, k);
});
t("byte sizes", () => {
  assert.strictEqual(L.fmtBytes(0), "0 B"); assert.strictEqual(L.fmtBytes(1023), "1023 B"); assert.strictEqual(L.fmtBytes(1024), "1 KB");
  assert.strictEqual(L.fmtBytes(1536), "1.5 KB"); assert.strictEqual(L.fmtBytes(10 * 1024 * 1024), "10 MB"); assert.strictEqual(L.fmtBytes(250 * 1024), "250 KB");
  assert.strictEqual(L.fmtBytes(5 * 1024 ** 4), "5 TB"); assert.strictEqual(L.fmtBytes("x"), "0 B");
});
t("json: values and where an error is", () => {
  assert.deepStrictEqual(L.parseJSON('\uFEFF{"a":[1,true,null]}'), { ok: true, value: { a: [1, true, null] } });
  const e = L.parseJSON('{\n  "a": 1,\n  "b": }');
  assert.strictEqual(e.ok, false); assert.strictEqual(e.line, 3); assert.strictEqual(e.col, 8); assert.ok(e.error.length > 0);
  const cases = { '[1,2]': -1, '[1,2,]': 5, '{"a" 1}': 5, '"\\x"': 2, '"ab': 3, "tru": 0, "01": 1, "": 0, "  [ ] x": 6, '{"a":"\\u12G4"}': 6, '-': 0, '1.': 1 };
  for (const [k, v] of Object.entries(cases)) assert.strictEqual(L.jsonErrorAt(k), v, JSON.stringify(k));
});
t("zoom steps", () => {
  assert.strictEqual(L.nextZoom(1, 1), 1.25); assert.strictEqual(L.nextZoom(1, -1), 0.75); assert.strictEqual(L.nextZoom(0.8, 1), 1);
  assert.strictEqual(L.nextZoom(8, 1), 8); assert.strictEqual(L.nextZoom(0.1, -1), 0.1); assert.strictEqual(L.nextZoom(0.4, -1), 0.33);
});
t("neighbours in a folder (no wrap)", () => {
  const l = ["/a", "/b", "/c"];
  assert.strictEqual(L.neighbor(l, "/b", 1), "/c"); assert.strictEqual(L.neighbor(l, "/b", -1), "/a");
  assert.strictEqual(L.neighbor(l, "/c", 1), ""); assert.strictEqual(L.neighbor(l, "/a", -1), ""); assert.strictEqual(L.neighbor(l, "/z", 1), ""); assert.strictEqual(L.neighbor(null, "/a", 1), "");
});
t("archive rows", () => {
  assert.deepStrictEqual(L.archiveRows([{ name: "docs/", dir: true }, { name: "docs/a/b.txt", size: 5, mod: "x" }, { name: "top" }]), [
    { name: "docs/", base: "docs", depth: 0, dir: true, size: 0, mod: "" },
    { name: "docs/a/b.txt", base: "b.txt", depth: 2, dir: false, size: 5, mod: "x" },
    { name: "top", base: "top", depth: 0, dir: false, size: 0, mod: "" }]);
});
t("find every match, case-insensitive, non-overlapping, capped", () => {
  assert.deepStrictEqual(L.findAll("Abc abc ABC", "abc"), [[0, 3], [4, 7], [8, 11]]);
  assert.deepStrictEqual(L.findAll("aaaa", "aa"), [[0, 2], [2, 4]]);
  assert.deepStrictEqual(L.findAll("abc", ""), []); assert.strictEqual(L.findAll("x".repeat(100), "x", 7).length, 7);
});
t("column names", () => {
  assert.deepStrictEqual([0, 25, 26, 27, 51, 52, 701, 702].map(L.colName), ["A", "Z", "AA", "AB", "AZ", "BA", "ZZ", "AAA"]);
});
t("kind labels", () => {
  assert.strictEqual(L.kindLabel("doc", "xlsx"), "Excel workbook"); assert.strictEqual(L.kindLabel("doc", "pptx"), "PowerPoint deck");
  assert.strictEqual(L.kindLabel("text", "go"), "GO source"); assert.strictEqual(L.kindLabel("text", "txt"), "Text");
  assert.strictEqual(L.kindLabel("archive", "zip"), "Archive"); assert.strictEqual(L.kindLabel("weird", ""), "File");
});
console.log(`\n${n - fails}/${n} passed`);
process.exit(fails ? 1 : 0);
