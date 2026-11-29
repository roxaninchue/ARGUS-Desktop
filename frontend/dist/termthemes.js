// Terminal colour themes (0.24.4). The user picks one in the terminal bar (palette button): Argus
// (follows the app's light or dark look), a well-known preset, or Custom, where every colour is theirs.
// Saved on this computer: argus.term.theme (the id) and argus.term.custom (the custom colours).
const TermThemes = (() => {
  const ANSI = ["black", "red", "green", "yellow", "blue", "magenta", "cyan", "white",
    "brightBlack", "brightRed", "brightGreen", "brightYellow", "brightBlue", "brightMagenta", "brightCyan", "brightWhite"];
  const mk = (name, dark, bg, fg, cursor, sel, a) => {
    const t = { name, dark, background: bg, foreground: fg, cursor, cursorAccent: bg, selectionBackground: sel };
    ANSI.forEach((k, i) => t[k] = a[i]);
    return t;
  };
  const P = {
    "argus-dark": mk("Argus Dark", true, "#090A0D", "#E8EBF2", "#FFFFFF", "rgba(255,255,255,0.22)",
      ["#181A20", "#F87171", "#3ECF8E", "#FACC15", "#60A5FA", "#C084FC", "#22D3EE", "#E5E7EB", "#6B7280", "#FCA5A5", "#86EFAC", "#FDE047", "#93C5FD", "#D8B4FE", "#67E8F9", "#FFFFFF"]),
    "argus-light": mk("Argus Light", false, "#F7F8FA", "#111114", "#111114", "rgba(17,17,20,0.16)",
      ["#111114", "#C0272D", "#0D744A", "#A16207", "#0D28FF", "#7C3AED", "#0E7490", "#E5E7EB", "#64646C", "#DC2626", "#16A34A", "#CA8A04", "#2563EB", "#9333EA", "#0891B2", "#FFFFFF"]),
    "tokyo-night": mk("Tokyo Night", true, "#1A1B26", "#C0CAF5", "#C0CAF5", "rgba(122,162,247,0.28)",
      ["#15161E", "#F7768E", "#9ECE6A", "#E0AF68", "#7AA2F7", "#BB9AF7", "#7DCFFF", "#A9B1D6", "#414868", "#F7768E", "#9ECE6A", "#E0AF68", "#7AA2F7", "#BB9AF7", "#7DCFFF", "#C0CAF5"]),
    "catppuccin-mocha": mk("Catppuccin Mocha", true, "#1E1E2E", "#CDD6F4", "#F5E0DC", "rgba(88,91,112,0.55)",
      ["#45475A", "#F38BA8", "#A6E3A1", "#F9E2AF", "#89B4FA", "#F5C2E7", "#94E2D5", "#BAC2DE", "#585B70", "#F38BA8", "#A6E3A1", "#F9E2AF", "#89B4FA", "#F5C2E7", "#94E2D5", "#A6ADC8"]),
    "catppuccin-latte": mk("Catppuccin Latte", false, "#EFF1F5", "#4C4F69", "#DC8A78", "rgba(172,176,190,0.45)",
      ["#5C5F77", "#D20F39", "#40A02B", "#DF8E1D", "#1E66F5", "#EA76CB", "#179299", "#ACB0BE", "#6C6F85", "#D20F39", "#40A02B", "#DF8E1D", "#1E66F5", "#EA76CB", "#179299", "#BCC0CC"]),
    "dracula": mk("Dracula", true, "#282A36", "#F8F8F2", "#F8F8F2", "rgba(68,71,90,0.85)",
      ["#21222C", "#FF5555", "#50FA7B", "#F1FA8C", "#BD93F9", "#FF79C6", "#8BE9FD", "#F8F8F2", "#6272A4", "#FF6E6E", "#69FF94", "#FFFFA5", "#D6ACFF", "#FF92DF", "#A4FFFF", "#FFFFFF"]),
    "gruvbox-dark": mk("Gruvbox Dark", true, "#282828", "#EBDBB2", "#EBDBB2", "rgba(102,92,84,0.6)",
      ["#282828", "#CC241D", "#98971A", "#D79921", "#458588", "#B16286", "#689D6A", "#A89984", "#928374", "#FB4934", "#B8BB26", "#FABD2F", "#83A598", "#D3869B", "#8EC07C", "#EBDBB2"]),
    "nord": mk("Nord", true, "#2E3440", "#D8DEE9", "#D8DEE9", "rgba(67,76,94,0.8)",
      ["#3B4252", "#BF616A", "#A3BE8C", "#EBCB8B", "#81A1C1", "#B48EAD", "#88C0D0", "#E5E9F0", "#4C566A", "#BF616A", "#A3BE8C", "#EBCB8B", "#81A1C1", "#B48EAD", "#8FBCBB", "#ECEFF4"]),
    "one-dark": mk("One Dark", true, "#282C34", "#ABB2BF", "#528BFF", "rgba(62,68,81,0.85)",
      ["#282C34", "#E06C75", "#98C379", "#E5C07B", "#61AFEF", "#C678DD", "#56B6C2", "#ABB2BF", "#5C6370", "#E06C75", "#98C379", "#E5C07B", "#61AFEF", "#C678DD", "#56B6C2", "#FFFFFF"]),
    "rose-pine": mk("Rosé Pine", true, "#191724", "#E0DEF4", "#524F67", "rgba(64,61,82,0.8)",
      ["#26233A", "#EB6F92", "#31748F", "#F6C177", "#9CCFD8", "#C4A7E7", "#EBBCBA", "#E0DEF4", "#6E6A86", "#EB6F92", "#31748F", "#F6C177", "#9CCFD8", "#C4A7E7", "#EBBCBA", "#E0DEF4"]),
    "solarized-dark": mk("Solarized Dark", true, "#002B36", "#93A1A1", "#93A1A1", "rgba(7,54,66,0.9)",
      ["#073642", "#DC322F", "#859900", "#B58900", "#268BD2", "#D33682", "#2AA198", "#EEE8D5", "#586E75", "#CB4B16", "#859900", "#B58900", "#268BD2", "#6C71C4", "#2AA198", "#FDF6E3"]),
    "solarized-light": mk("Solarized Light", false, "#FDF6E3", "#586E75", "#586E75", "rgba(147,161,161,0.35)",
      ["#073642", "#DC322F", "#859900", "#B58900", "#268BD2", "#D33682", "#2AA198", "#EEE8D5", "#002B36", "#CB4B16", "#586E75", "#657B83", "#839496", "#6C71C4", "#93A1A1", "#FDF6E3"]),
  };
  const KEY = "argus.term.theme", CKEY = "argus.term.custom";
  const get = k => { try { return localStorage.getItem(k); } catch (e) { return null; } };
  const put = (k, v) => { try { localStorage.setItem(k, v); } catch (e) {} };
  const appDark = () => document.documentElement.getAttribute("data-theme") === "dark";
  const HEX = /^#[0-9a-f]{6}$/i;

  let id = get(KEY) || "argus";
  if (id !== "argus" && id !== "custom" && !P[id]) id = "argus";
  let custom = null;
  try { custom = JSON.parse(get(CKEY) || "null"); } catch (e) { custom = null; }
  const subs = new Set();

  function customTheme() {
    const base = Object.assign({}, P[(custom && custom.base) || ""] || (appDark() ? P["argus-dark"] : P["argus-light"]));
    if (custom && custom.colors) for (const k in custom.colors) if (k in base && typeof custom.colors[k] === "string") base[k] = custom.colors[k];
    base.name = "Custom"; base.cursorAccent = base.background;
    base.dark = lum(base.background) < 0.45;
    return base;
  }
  function lum(hex) {
    const m = /^#?([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})/i.exec(hex || ""); if (!m) return 0;
    const [r, g, b] = m.slice(1).map(x => parseInt(x, 16) / 255);
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
  }
  function current() {
    if (id === "custom") return customTheme();
    if (id === "argus" || !P[id]) return appDark() ? P["argus-dark"] : P["argus-light"];
    return P[id];
  }
  // What xterm takes: the colours only.
  function xterm(t = current()) { const o = {}; for (const k in t) if (k !== "name" && k !== "dark") o[k] = t[k]; return o; }
  function set(next) { id = next; put(KEY, id); emit(); }
  function setCustom(colors, base) {
    custom = { base: base || (custom && custom.base) || "", colors: Object.assign({}, (custom && custom.colors) || {}, colors) };
    put(CKEY, JSON.stringify(custom)); id = "custom"; put(KEY, id); emit();
  }
  function resetCustom(base) { custom = { base: base || "", colors: {} }; put(CKEY, JSON.stringify(custom)); if (id === "custom") emit(); }
  function emit() { const t = current(); subs.forEach(f => { try { f(t); } catch (e) {} }); }
  function onChange(f) { subs.add(f); return () => subs.delete(f); }
  new MutationObserver(() => { if (id === "argus" || (id === "custom" && !(custom && custom.base))) emit(); })
    .observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme"] });

  // A colour for <input type=color> (which takes #rrggbb only).
  function toHex(c) {
    if (HEX.test(c || "")) return c;
    const m = /rgba?\(\s*(\d+)\s*,\s*(\d+)\s*,\s*(\d+)/i.exec(c || "");
    if (!m) return "#808080";
    return "#" + m.slice(1, 4).map(x => (+x).toString(16).padStart(2, "0")).join("");
  }
  const LABELS = { background: "Background", foreground: "Text", cursor: "Cursor", selectionBackground: "Selection",
    black: "Black", red: "Red", green: "Green", yellow: "Yellow", blue: "Blue", magenta: "Magenta", cyan: "Cyan", white: "White",
    brightBlack: "Bright black", brightRed: "Bright red", brightGreen: "Bright green", brightYellow: "Bright yellow",
    brightBlue: "Bright blue", brightMagenta: "Bright magenta", brightCyan: "Bright cyan", brightWhite: "Bright white" };
  const list = () => [{ id: "argus", name: "Argus", note: "Follows light and dark", t: appDark() ? P["argus-dark"] : P["argus-light"] }]
    .concat(Object.keys(P).filter(k => !k.startsWith("argus")).map(k => ({ id: k, name: P[k].name, t: P[k] })))
    .concat([{ id: "custom", name: "Custom", note: "Your own colours", t: customTheme() }]);

  return { get id() { return id; }, current, xterm, set, setCustom, resetCustom, onChange, list, presets: P, ANSI, LABELS, toHex, customTheme,
    get custom() { return custom; } };
})();
window.TermThemes = TermThemes;
