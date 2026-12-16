// Plain words for what the agent is doing (v0.4.6).
// STEPS.describe(name, args) turns a tool call into a short phrase ("Reading package.json",
// "Running the tests") with no commands, paths or JSON. It is a small deterministic table:
// no model calls. STEPS.detail(name, args) is the exact command or tool call, shown only
// inside an expanded step. STEPS.plainStatus(line) cleans the backend's progress lines.
// Runs in the browser (window.STEPS) and under node (module.exports) for ci/steps.test.js.
(function (root) {
  "use strict";
  const MAX = 60;
  const clip = (t, n = MAX) => { t = String(t || "").replace(/\s+/g, " ").trim(); return t.length > n ? t.slice(0, n - 1) + "…" : t; };
  const unq = s => String(s || "").replace(/^(['"])([\s\S]*)\1$/, "$2");
  const isFlag = s => /^-/.test(s) || /^\/[A-Za-z?]$/.test(s);
  // A path as a person would say it: the last part, or "your home folder" / "the project folder".
  function place(p, kind) {
    p = unq(String(p || "").trim()).replace(/[\\/]+$/, "");
    if (!p || p === "." || p === "./") return kind === "folder" ? "the project folder" : "";
    if (p === "~" || p === "$HOME" || p === "%USERPROFILE%") return "your home folder";
    if (p === "..") return "the parent folder";
    if (p === "/") return "the whole disk";
    if (/[*?]/.test(p)) {
      const ext = (p.match(/\*\.([A-Za-z0-9]+)$/) || [])[1];
      return ext ? `the .${ext} files` : "matching files";
    }
    const b = p.split(/[\\/]/).filter(Boolean).pop() || p;
    return b.length > 40 ? b.slice(0, 39) + "…" : b;
  }
  const host = u => { try { return new URL(/^[a-z]+:\/\//i.test(u) ? u : "https://" + u).host.replace(/^www\./, ""); } catch (e) { return ""; } };
  const words = s => String(s || "").replace(/[_-]+/g, " ").trim();
  const cap = s => s ? s[0].toUpperCase() + s.slice(1) : s;

  // ---------- shell ----------
  // Split a command line into words, keeping quoted strings together.
  function tokens(s) {
    const out = []; let cur = "", q = "", has = false;
    for (let i = 0; i < s.length; i++) {
      const c = s[i];
      if (q) { if (c === q) q = ""; else cur += c; continue; }
      if (c === "'" || c === '"') { q = c; has = true; continue; }
      if (/\s/.test(c)) { if (cur || has) out.push(cur); cur = ""; has = false; continue; }
      cur += c;
    }
    if (cur || has) out.push(cur);
    return out;
  }
  // Split on ; && || | and newlines (outside quotes). Each part knows if it came after a pipe.
  function segments(cmd) {
    const out = []; let cur = "", q = "", piped = false;
    const push = next => { if (cur.trim()) out.push({ text: cur.trim(), piped }); cur = ""; piped = next; };
    for (let i = 0; i < cmd.length; i++) {
      const c = cmd[i], n = cmd[i + 1];
      if (q) { cur += c; if (c === q) q = ""; continue; }
      if (c === "'" || c === '"') { q = c; cur += c; continue; }
      if ((c === "&" && n === "&") || (c === "|" && n === "|")) { push(false); i++; continue; }
      if (c === "|") { push(true); continue; }
      if (c === ";" || c === "\n") { push(false); continue; }
      if (c === "&" && n !== ">" && cmd[i - 1] !== ">") { push(false); continue; }
      cur += c;
    }
    push(false);
    return out;
  }
  const INSTALL_SUB = { npm: /^(i|install|ci|add)$/, pnpm: /^(i|install|add)$/, yarn: /^(install|add)?$/, bun: /^(i|install|add)$/, pip: /^install$/, pip3: /^install$/, uv: /^(add|sync|pip)$/, poetry: /^(install|add)$/, cargo: /^(add|fetch)$/, go: /^(get|mod)$/, composer: /^(install|require)$/, bundle: /^(install)?$/, gem: /^install$/, pipenv: /^install$/, conda: /^install$/, deno: /^(add|install)$/ };
  const SYS_PKG = { apt: /^install$/, "apt-get": /^install$/, dnf: /^install$/, yum: /^install$/, pacman: /^-S/, yay: /^-S/, paru: /^-S/, brew: /^install$/, winget: /^install$/, choco: /^install$/, scoop: /^install$/, snap: /^install$/, flatpak: /^install$/, zypper: /^(in|install)$/, apk: /^add$/ };
  const TESTERS = /^(pytest|jest|vitest|mocha|rspec|phpunit|tox|nox|ava|karma|playwright|cypress)$/;
  const READERS = /^(cat|less|more|head|tail|bat|batcat|nl|type|get-content|gc|xxd|hexdump|strings|od)$/;
  const LISTERS = /^(ls|ll|la|dir|tree|exa|eza|get-childitem|gci)$/;
  const FINDERS = /^(find|fd|fdfind|locate)$/;
  const SEARCHERS = /^(grep|egrep|fgrep|rg|ag|ack|findstr|select-string|sls|git-grep)$/;
  const FILTERS = /^(grep|egrep|rg|head|tail|sort|uniq|wc|awk|sed|cut|tr|jq|less|more|column|xargs|tee|cat|findstr|select-string|sls|nl|fold|fmt)$/;
  const QUIET = /^(echo|printf|true|false|:|sleep|clear|cls|pwd|whoami|set|export|source|\.|exit|read|wait|date|unset|alias|write-host|write-output)$/;

  // One part of a command → { p: priority, t: phrase, k: kind, x: target }.
  function part(seg) {
    let text = seg.text;
    // Output redirected into a file: "echo x > notes.md" is writing that file.
    let redirect = "";
    const rm = text.match(/(?:^|[^0-9&>])>>?\s*("[^"]+"|'[^']+'|[^\s;&|<>]+)/);
    if (rm && !/^\/dev\/null$/.test(unq(rm[1])) && !/^&\d$/.test(rm[1])) redirect = unq(rm[1]);
    text = text.replace(/\d?>>?\s*&?\s*("[^"]+"|'[^']+'|[^\s;&|<>]+)/g, " ").replace(/<<-?\s*['"]?\w+['"]?/g, " ").replace(/<\s*\S+/g, " ");
    let w = tokens(text);
    // Drop wrappers and VAR=value prefixes.
    while (w.length && (/^[A-Za-z_][A-Za-z0-9_]*=/.test(w[0]) || /^(sudo|doas|time|nohup|env|command|exec|nice|caffeinate|stdbuf|timeout|npx|pnpx|bunx|uvx|call|start-process|&)$/i.test(w[0]))) {
      if (/^timeout$/i.test(w[0]) && w[1] && /^\d/.test(w[1])) w.shift();
      w.shift();
    }
    if (!w.length) return { p: 0, t: "", k: "quiet" };
    let c = w[0].split(/[\\/]/).pop().toLowerCase().replace(/\.(exe|cmd|bat|ps1)$/, "");
    const a = w.slice(1);
    const pos = a.filter(x => !isFlag(x));
    const sub = (pos[0] || "").toLowerCase();
    const R = (p, t, k, x) => ({ p, t, k: k || "run", x: x || "" });
    if (c === "python3" || c === "py") c = "python";
    if (c === "pip3") c = "pip";

    // Writing into a file wins over what produced the text.
    if (redirect && (QUIET.test(c) || c === "cat" || c === "jq" || c === "sed" || c === "awk")) return R(5, "Writing " + place(redirect), "write", place(redirect));
    if (QUIET.test(c)) return R(0, "", "quiet");
    if (c === "cd" || c === "pushd" || c === "popd" || c === "set-location") return R(0.5, "Opening " + place(pos[0] || "~", "folder"), "cd");

    // Installs.
    if (SYS_PKG[c] && a.some(x => SYS_PKG[c].test(x))) {
      const pk = pos.filter(x => !SYS_PKG[c].test(x) && !/^(install|-S\w*)$/.test(x));
      return R(9, pk.length === 1 ? "Installing " + place(pk[0]) : "Installing dependencies", "install");
    }
    if (c === "python" && a[0] === "-m" && /^pip$/.test(a[1] || "") && /install/.test(a[2] || "")) return R(9, "Installing dependencies", "install");
    if (INSTALL_SUB[c] && (INSTALL_SUB[c].test(sub) || (c === "yarn" && !pos.length))) {
      if (c === "go" && sub === "mod" && !/^(download|tidy)$/.test(pos[1] || "")) return R(3, "Checking Go modules");
      if (c === "go" && sub === "mod" && pos[1] === "tidy") return R(6, "Tidying Go modules");
      return R(9, "Installing dependencies", "install");
    }
    if ((c === "go" || c === "cargo") && sub === "install") return R(9, "Installing " + place((pos[1] || "a tool").replace(/@.*$/, "")), "install");
    if (c === "pipx" && sub === "install") return R(9, "Installing " + place(pos[1] || "a tool"), "install");

    // Tests, builds, linters, scripts.
    const pkgRun = /^(npm|pnpm|yarn|bun)$/.test(c);
    const script = pkgRun ? (sub === "run" || sub === "run-script" ? (pos[1] || "") : sub) : "";
    if (pkgRun && /^(t|test|tests|test:.*|e2e|spec)$/.test(script)) return R(8, "Running the tests", "test");
    if ((c === "go" || c === "cargo" || c === "dotnet" || c === "deno" || c === "bun" || c === "mix" || c === "swift") && sub === "test") return R(8, "Running the tests", "test");
    if (c === "python" && a[0] === "-m" && /^(pytest|unittest|tox|nose2)$/.test(a[1] || "")) return R(8, "Running the tests", "test");
    if (TESTERS.test(c) || (c === "make" && /^(test|check|tests)$/.test(sub)) || ((c === "gradle" || c === "gradlew" || c === "mvn") && /^(test|check)$/.test(sub))) return R(8, "Running the tests", "test");
    if (c === "docker" && (sub === "build" || (sub === "buildx" && pos[1] === "build"))) return R(7, "Building a Docker image", "build");
    if (pkgRun && /^(build|build:.*|compile|dist|bundle|package)$/.test(script)) return R(7, "Building the project", "build");
    if (((c === "go" || c === "cargo" || c === "dotnet" || c === "wails" || c === "swift" || c === "zig") && sub === "build") || c === "tsc" || c === "webpack" || c === "esbuild" || c === "rollup" || c === "cmake" || c === "ninja" || c === "msbuild" || c === "javac" || c === "gcc" || c === "g++" || c === "clang" || c === "rustc" ||
      (c === "make" && (!sub || /^(all|build|release|install)$/.test(sub))) || ((c === "vite" || c === "next" || c === "nuxt" || c === "astro") && sub === "build") || ((c === "gradle" || c === "gradlew" || c === "mvn") && /^(build|assemble|package|compile|install)$/.test(sub)))
      return R(7, "Building the project", "build");
    if (/^(eslint|ruff|flake8|pylint|golangci-lint|staticcheck|shellcheck|stylelint|mypy|biome)$/.test(c) || (c === "go" && sub === "vet") || (c === "cargo" && sub === "clippy") || (pkgRun && /^(lint|lint:.*|typecheck|check)$/.test(script))) return R(6, "Checking the code for problems", "lint");
    if (/^(prettier|gofmt|goimports|black|rustfmt|isort|clang-format)$/.test(c) || (c === "go" && sub === "fmt") || (c === "cargo" && sub === "fmt") || (pkgRun && /^(format|fmt)$/.test(script))) return R(6, "Formatting the code", "format");
    if ((pkgRun && /^(dev|start|serve|preview|watch)$/.test(script)) || ((c === "vite" || c === "next" || c === "nuxt" || c === "astro") && (!sub || /^(dev|start|preview)$/.test(sub))) || (c === "wails" && sub === "dev") || (c === "python" && a[0] === "-m" && a[1] === "http.server") || (c === "php" && a[0] === "-S") || (c === "rails" && /^(s|server)$/.test(sub)))
      return R(6, "Starting the dev server", "serve");
    if (pkgRun && script && sub === "run") return R(6, `Running the ${words(script.split(":")[0])} script`);
    if (pkgRun && /^(outdated|ls|list|audit|why)$/.test(sub)) return R(3, "Checking the dependencies");
    if (c === "make" && sub) return R(6, `Running the ${words(sub)} task`);
    if (c === "just" || c === "task") return R(6, sub ? `Running the ${words(sub)} task` : "Running a task");

    // Version / presence checks.
    if (a.length === 1 && /^(--version|-v|-V|version)$/.test(a[0])) return R(2, `Checking the ${c} version`, "check");
    if (/^(which|where|whereis|type|get-command|gcm)$/.test(c) && pos[0] && c !== "type") return R(2, `Checking ${place(pos[0])} is installed`, "check");

    // Running programs and scripts.
    if (c === "go" && sub === "run") return R(6, "Running " + (pos[1] && pos[1] !== "." ? place(pos[1]) : "the program"));
    if (c === "cargo" && sub === "run") return R(6, "Running the program");
    if (/^(python|node|deno|bun|ruby|perl|php|bash|sh|zsh|pwsh|powershell|lua|java|tsx|ts-node|osascript)$/.test(c)) {
      if (a.some(x => /^(-c|-e|--eval|-command|-Command|-p)$/.test(x)) || !pos.length || (c === "deno" && sub === "eval")) return R(4, "Running a quick script");
      const f = c === "deno" && sub === "run" ? pos[1] : pos[0];
      return R(6, "Running " + place(f));
    }
    if (/^\.{0,2}\//.test(w[0]) && !/\s/.test(w[0])) return R(6, "Running " + place(w[0]));

    // Git.
    if (c === "git" || c === "gh") {
      let g = a.slice(); while (g.length && (isFlag(g[0]) || /^(-C|-c)$/.test(g[0]))) { if (/^(-C|-c)$/.test(g[0])) g.shift(); g.shift(); }
      const s = (g[0] || "").toLowerCase();
      if (c === "gh") {
        if (s === "pr") return R(5, /^(create|merge)$/.test(g[1] || "") ? (g[1] === "merge" ? "Merging a pull request" : "Opening a pull request") : "Checking pull requests");
        if (s === "issue") return R(5, g[1] === "create" ? "Opening an issue" : "Checking issues");
        if (s === "run" || s === "workflow") return R(4, "Checking the CI runs");
        if (s === "repo" && g[1] === "clone") return R(7, "Cloning " + place(g[2] || "a repository"));
        return R(4, "Checking GitHub");
      }
      const G = { status: [3, "Checking git status"], diff: [3, "Checking what changed"], log: [3, "Checking git history"], show: [3, "Checking git history"], blame: [3, "Checking git history"], shortlog: [3, "Checking git history"], reflog: [3, "Checking git history"],
        add: [5, "Staging changes"], commit: [6, "Committing changes"], push: [6, "Pushing changes"], pull: [6, "Pulling the latest changes"], fetch: [5, "Fetching the latest changes"],
        checkout: [5, "Switching branches"], switch: [5, "Switching branches"], branch: [3, "Checking branches"], merge: [6, "Merging changes"], rebase: [6, "Rebasing changes"], stash: [5, "Stashing changes"],
        reset: [6, "Resetting changes"], restore: [6, "Restoring files"], tag: [4, "Tagging a release"], remote: [3, "Checking git remotes"], init: [6, "Setting up git"], grep: [4, "Searching the code"], "rev-parse": [2, "Checking git status"], "ls-files": [2, "Looking through tracked files"], config: [2, "Checking git settings"], "cherry-pick": [6, "Applying a commit"], rm: [6, "Removing files from git"], mv: [6, "Moving files in git"] };
      if (s === "clone") { const u = g.filter(x => !isFlag(x))[1] || ""; return R(7, "Cloning " + (place(u.replace(/\.git$/, "")) || "a repository")); }
      if (s === "grep") { const term = g.slice(1).filter(x => !isFlag(x))[0]; if (term) return R(4, `Searching the code for "${clip(term, 30)}"`, "search"); }
      if (s === "checkout" && g.includes("-b")) return R(5, "Creating a branch");
      if (s === "branch" && g.length > 1 && !g.slice(1).every(isFlag)) return R(5, "Creating a branch");
      return G[s] ? R(G[s][0], G[s][1], "git") : R(3, "Using git", "git");
    }

    // Reading, listing, searching.
    if (READERS.test(c)) {
      const f = pos.filter(x => !/^\d+$/.test(x));
      if (!f.length) return seg.piped ? R(0.2, "", "filter") : R(2, "Reading a file", "read");
      return R(seg.piped ? 0.2 : 3, "Reading " + place(f[0]), "read", place(f[0]));
    }
    if (LISTERS.test(c)) { const d = pos.filter(x => !/^\d+$/.test(x))[0]; return R(2, "Looking through " + place(d, "folder"), "list", place(d, "folder")); }
    if (FINDERS.test(c)) {
      const nm = (a[a.indexOf("-name") + 1] || a[a.indexOf("-iname") + 1] || "");
      if (c === "locate" && pos[0]) return R(3, `Looking for "${clip(pos[0], 30)}"`, "list");
      if ((a.includes("-name") || a.includes("-iname")) && nm) return R(3, `Looking for ${place(nm)} in ${place(pos[0], "folder")}`, "list");
      return R(2, "Looking through " + place(pos[0], "folder"), "list", place(pos[0], "folder"));
    }
    if (SEARCHERS.test(c)) {
      if (seg.piped) return R(0.2, "", "filter");
      const ix = a.findIndex(x => /^(-e|--regexp|-pattern)$/i.test(x));
      const term = ix >= 0 ? a[ix + 1] : pos[0];
      return term ? R(4, `Searching for "${clip(term, 30)}"`, "search", clip(term, 30)) : R(3, "Searching the files", "search");
    }
    if (seg.piped && FILTERS.test(c)) return R(0.2, "", "filter");
    if (c === "wc") return R(3, "Counting lines in " + (place(pos[0]) || "a file"), "read");
    if (c === "du") return R(3, "Checking folder sizes", "check");
    if (c === "df" || c === "get-psdrive") return R(3, "Checking disk space", "check");
    if (c === "free" || c === "vm_stat") return R(3, "Checking memory use", "check");
    if (/^(uname|lsb_release|systeminfo|neofetch|fastfetch|hostnamectl|sw_vers|ver|lscpu|lspci|lsusb|nvidia-smi|sysctl)$/.test(c)) return R(3, "Checking your computer", "check");
    if (/^(ps|top|htop|btop|pgrep|tasklist|get-process|lsof|ss|netstat)$/.test(c)) return R(3, /^(lsof|ss|netstat)$/.test(c) ? "Checking open ports" : "Checking running programs", "check");
    if (/^(kill|pkill|killall|taskkill|stop-process)$/.test(c)) return R(5, "Stopping a program");
    if (c === "jq" && pos[1]) return R(3, "Reading " + place(pos[1]), "read");
    if (c === "stat" || c === "file") return R(2, "Checking " + (place(pos[0]) || "a file"), "read");

    // Changing files.
    if ((c === "sed" && a.some(x => /^-i/.test(x))) || (c === "perl" && a.some(x => /^-p?i/.test(x)))) return R(5, "Editing " + (place(pos[pos.length - 1]) || "a file"), "edit");
    if (c === "mkdir" || c === "md" || c === "new-item") return R(5, "Creating " + (place(pos[0]) || "a folder"), "edit");
    if (c === "touch") return R(5, "Creating " + (place(pos[0]) || "a file"), "edit");
    if (/^(trash|trash-put|gio)$/.test(c) && (c !== "gio" || pos[0] === "trash")) { const f = c === "gio" ? pos.slice(1) : pos; return R(5, "Moving " + (f.length > 1 ? f.length + " files" : place(f[0]) || "files") + " to the Trash", "edit"); }
    if (/^(rm|del|erase|rmdir|rd|remove-item|unlink)$/.test(c)) return R(5, "Deleting " + (pos.length > 1 ? pos.length + " files" : place(pos[0]) || "files"), "edit");
    if (c === "mv" || c === "move" || c === "ren" || c === "rename" || c === "move-item") return R(5, (pos.length === 2 && place(pos[1]) !== "the project folder" && !/[\\/]$/.test(pos[1]) && place(pos[0]) !== place(pos[1]) && !pos[1].includes("/") ? "Renaming " : "Moving ") + (place(pos[0]) || "files"), "edit");
    if (c === "cp" || c === "copy" || c === "xcopy" || c === "robocopy" || c === "rsync" || c === "copy-item") return R(5, "Copying " + (place(pos[0]) || "files"), "edit");
    if (c === "ln") return R(4, "Linking " + (place(pos[0]) || "a file"), "edit");
    if (c === "chmod" || c === "chown" || c === "icacls") return R(4, "Changing permissions on " + (place(pos[pos.length - 1]) || "a file"), "edit");
    if (c === "tee" && pos[0]) return R(5, "Writing " + place(pos[0]), "write");
    if (c === "unzip" || (c === "7z" && sub === "x") || c === "expand-archive" || (c === "tar" && a.some(x => /^-?[a-z]*x/.test(x)))) return R(5, "Unpacking " + (place(pos.find(x => /\.(zip|tar|gz|tgz|xz|7z|bz2|zst)$/.test(x))) || "an archive"), "edit");
    if (c === "zip" || (c === "tar" && a.some(x => /^-?[a-z]*c/.test(x))) || c === "compress-archive") return R(5, "Packing files into an archive", "edit");
    if (redirect) return R(5, "Writing " + place(redirect), "write");

    // Network.
    if (/^(curl|wget|http|https|xh|invoke-webrequest|iwr|invoke-restmethod|irm)$/.test(c)) {
      const u = a.find(x => /^https?:\/\//i.test(x)) || pos.find(x => /\.[a-z]{2,}(\/|$|:)/i.test(x) || /^localhost/.test(x)) || "";
      const hh = host(u);
      const dl = a.some(x => /^(-o|-O|--output|--remote-name|-outfile)$/i.test(x)) || c === "wget";
      return R(5, (dl ? "Downloading from " : "Fetching ") + (hh || "a web page"), "fetch", hh);
    }
    if (c === "ping" || c === "traceroute" || c === "tracert" || c === "test-connection") return R(4, "Checking the connection to " + (host(pos[0]) || pos[0] || "the internet"), "check");
    if (/^(nslookup|dig|host)$/.test(c)) return R(3, "Looking up " + (pos[0] || "an address"), "check");
    if (c === "ssh" || c === "mosh") return R(5, "Connecting to " + ((pos[0] || "").split("@").pop() || "a server"));
    if (c === "scp" || c === "sftp") return R(5, "Copying files to a server", "edit");

    // Containers and services.
    if (c === "docker" || c === "podman" || c === "docker-compose") {
      const s = c === "docker-compose" ? "compose" : sub, s2 = c === "docker-compose" ? sub : (pos[1] || "");
      if (s === "compose") return R(6, s2 === "up" ? "Starting the containers" : s2 === "down" ? "Stopping the containers" : s2 === "logs" ? "Checking container logs" : s2 === "ps" ? "Checking Docker containers" : s2 === "build" ? "Building the containers" : "Managing the containers");
      const D = { ps: "Checking Docker containers", images: "Checking Docker images", run: "Starting a container", start: "Starting a container", stop: "Stopping a container", rm: "Removing a container", logs: "Checking container logs", exec: "Running a command in a container", pull: "Downloading a Docker image", push: "Uploading a Docker image", inspect: "Checking a container", info: "Checking Docker", version: "Checking Docker" };
      return R(5, D[s] || "Using Docker");
    }
    if (c === "systemctl" || c === "service" || c === "launchctl" || c === "sc") {
      const act = c === "service" ? pos[1] : sub, svc = c === "service" ? pos[0] : pos[1];
      const GER = { start: "Starting", stop: "Stopping", restart: "Restarting", reload: "Reloading", enable: "Enabling", disable: "Disabling" };
      if (GER[act]) return R(5, `${GER[act]} ${place(svc) || "a service"}`);
      return R(3, "Checking " + (place(svc) || "a service"), "check");
    }
    if (c === "journalctl" || c === "dmesg" || c === "get-eventlog" || c === "get-winevent") return R(3, "Reading the system logs", "read");
    if (/^(open|xdg-open|start|explorer|invoke-item|ii)$/.test(c)) return R(4, "Opening " + (host(pos[0]) && /^https?:/.test(pos[0] || "") ? host(pos[0]) : place(pos[0]) || "it"), "open");
    if (c === "code" || c === "cursor" || c === "subl" || c === "vim" || c === "nvim" || c === "nano") return R(4, "Opening " + (place(pos[0], "folder") || "the editor"), "open");
    if (c === "ffmpeg" || c === "magick" || c === "convert") return R(5, "Converting media");
    if (c === "sqlite3" || c === "psql" || c === "mysql") return R(5, "Querying the database");
    if (c === "kubectl" || c === "helm") return R(5, "Checking the cluster");
    if (c === "terraform") return R(5, sub === "apply" ? "Applying infrastructure changes" : "Checking infrastructure");
    if (c === "env" || c === "printenv" || c === "get-childitem env:") return R(1, "Checking environment settings", "check");
    if (c === "history") return R(1, "Checking recent commands", "check");
    if (c === "crontab" || c === "schtasks") return R(4, "Checking scheduled tasks", "check");
    if (c === "ollama") return R(5, sub === "pull" ? "Downloading a model" : sub === "run" ? "Running a local model" : "Checking local models");
    return R(1, "", "other");
  }

  // The whole command line → one phrase for its main intent.
  function describeShell(cmd) {
    cmd = String(cmd || "").replace(/\r/g, "");
    // Heredoc bodies are file contents, not commands.
    cmd = cmd.replace(/<<-?\s*(['"]?)(\w+)\1[^\n]*\n[\s\S]*?\n\s*\2\s*(\n|$)/g, (m) => m.split("\n")[0] + "\n");
    cmd = cmd.replace(/\\\n/g, " ").replace(/^\s*(\$|>|PS [^>]*>)\s*/, "");
    const segs = segments(cmd).map(part);
    if (!segs.length) return "Running a command";
    let best = segs[0];
    segs.forEach(s => { if (s.p > best.p) best = s; });
    if (!best.t || best.p < 0.5) {
      const cd = segs.find(s => s.k === "cd");
      return cd && segs.length === 1 ? cd.t : "Running a command";
    }
    // Several reads or listings: "Reading a.md and b.md", "Reading a.md and 2 more files".
    if (best.k === "read" || best.k === "list") {
      const same = segs.filter(s => s.k === best.k && s.p === best.p && s.x);
      const names = [...new Set(same.map(s => s.x))];
      if (names.length === 2) return clip((best.k === "read" ? "Reading " : "Looking through ") + names[0] + " and " + names[1]);
      if (names.length > 2) return clip((best.k === "read" ? "Reading " : "Looking through ") + names[0] + ` and ${names.length - 1} more ${best.k === "read" ? "files" : "folders"}`);
    }
    return clip(best.t);
  }

  // ---------- every tool ----------
  const CONN = {
    gmail_search: "Searching your email", gmail_read: "Reading an email", gmail_draft: "Drafting an email", gmail_send: "Sending an email",
    gcal_events: "Checking your calendar", gcal_create: "Adding a calendar event", drive_search: "Searching your Google Drive", drive_read: "Reading a Drive file", gcontacts_search: "Looking up a contact",
    github_my_repos: "Checking your GitHub repos", github_my_prs: "Checking your pull requests", github_issues: "Checking GitHub issues", github_read: "Reading a GitHub issue", github_create_issue: "Opening a GitHub issue", github_comment: "Commenting on GitHub", github_notifications: "Checking GitHub notifications", github_search_repos: "Searching GitHub",
    notion_search: "Searching Notion", notion_read: "Reading a Notion page", notion_append: "Adding to a Notion page", notion_create_page: "Creating a Notion page",
    slack_channels: "Checking your Slack channels", slack_read: "Reading Slack", slack_post: "Posting to Slack",
    spotify_now_playing: "Checking what's playing", spotify_play: "Playing music on Spotify", spotify_control: "Controlling Spotify", spotify_search: "Searching Spotify",
    suggest_connector: "Suggesting an account to connect",
    read_screen: "Reading your screen", see_screen: "Looking at your screen", notify: "Sending a notification", screenshot: "Taking a screenshot",
    click: "Clicking on screen", type_text: "Typing", press_key: "Pressing a key", scroll: "Scrolling", move_mouse: "Moving the mouse", focus_window: "Switching windows", list_windows: "Checking open windows",
    remember: "Saving that to memory", forget: "Updating memory", schedule: "Setting up a schedule", use_skill: "Following a saved skill", write_skill: "Saving a skill", system_info: "Checking your computer",
    job_log: "Checking a background job", job_input: "Sending input to a background job", job_stop: "Stopping a background job"
  };
  const isPlain = s => !!s && typeof s === "string" && s.length <= 70 && !/[{}<>$|;`\\=]|&&|\s--?\w|~\/|\/\w+\/|\bhttps?:|^\W/.test(s) && /^[A-Z]/i.test(s.trim());

  function parseArgs(args) {
    if (args && typeof args === "object") return args;
    try { const o = JSON.parse(args || "{}"); return o && typeof o === "object" ? o : {}; } catch (e) { return {}; }
  }

  // A job's number from a call's arguments (Go maps job_id, shell_id … to id; the rest is for older calls).
  function jobN(a) {
    for (const k of ["id", "job_id", "shell_id", "bash_id", "pid"]) {
      const m = /\d+/.exec(String(a[k] ?? ""));
      if (m) return +m[0];
    }
    return 0;
  }

  // Connected-account calls (app_tools, app_run, app_connect) as a service a person knows: { id, name } for the
  // row's logo and label ("Gmail"), or null for any other tool. Rows never show "app run" or "app tools".
  const APP_PREFIX = [["gmail", "gmail", "Gmail"], ["gcal", "calendar", "Google Calendar"], ["calendar", "calendar", "Google Calendar"],
    ["drive", "drive", "Google Drive"], ["gcontacts", "contacts", "Google Contacts"], ["contacts", "contacts", "Google Contacts"],
    ["youtube", "youtube", "YouTube"], ["classroom", "classroom", "Google Classroom"], ["github", "github", "GitHub"],
    ["notion", "notion", "Notion"], ["slack", "slack", "Slack"], ["spotify", "spotify", "Spotify"], ["linear", "linear", "Linear"]];
  const APP_ID = { google: ["google", "Google"], gmail: ["gmail", "Gmail"], calendar: ["calendar", "Google Calendar"], drive: ["drive", "Google Drive"],
    contacts: ["contacts", "Google Contacts"], classroom: ["classroom", "Google Classroom"], youtube: ["youtube", "YouTube"], github: ["github", "GitHub"],
    notion: ["notion", "Notion"], slack: ["slack", "Slack"], spotify: ["spotify", "Spotify"], linear: ["linear", "Linear"] };
  function appOf(tool) {
    const t = String(tool || "").toLowerCase().replace(/^app_/, "").replace(/^mcp__?/, "");
    for (const [p, id, n] of APP_PREFIX) if (t === p || t.startsWith(p + "_") || t.startsWith(p + "__")) return { id, name: n };
    return null;
  }
  // kindIcon is the Lucide glyph a plain step row carries in its icon column, so every row lines up the way an
  // app row does with its logo: what kind of work it was, at a glance.
  function kindIcon(name, args) {
    const n = String(name || "");
    if (/^(run_shell|shell|bash|run_command|terminal|exec)$/.test(n)) {
      const c = String(parseArgs(args).command || "");
      if (/^\s*git\b/.test(c)) return "git-branch";
      if (/\b(sqlite3|psql|mysql)\b/.test(c)) return "server";
      return "square-terminal";
    }
    if (/^(file_read|read_file|view)$/.test(n)) return "file";
    if (/^(file_write|write_file|create_file|file_edit|edit_file|str_replace)$/.test(n)) return "pencil";
    if (/^(file_delete|file_trash)$/.test(n)) return "trash-2";
    if (/^(file_list|file_inventory|file_move|file_undo)$/.test(n)) return "folder";
    if (/^(file_search|grep|search_files|find_files)$/.test(n)) return "folder-search";
    if (/^(web_search|web_fetch|fetch|browse|browser|open_url)/.test(n)) return "globe";
    if (/^(recall|remember|forget|memory)/.test(n)) return "brain";
    if (n === "argus_docs") return "book-open";
    if (/^job_/.test(n)) return "list-checks";
    if (/^(agent|agent_start|hand_to_cli|team)/.test(n)) return "bot";
    if (/^ask_user$/.test(n)) return "message-circle";
    if (n === "plan") return "list-checks"; // the loop's plan (internal/loopplan)
    if (/^(find_tools|connector_tools|app_tools)$/.test(n)) return "blocks";
    return "wrench";
  }

  function appInfo(name, args) {
    if (!/^app_(tools|run|connect)$/.test(name || "")) return null;
    const a = parseArgs(args);
    if (name === "app_run") return appOf(a.name) || (a.name ? { id: "", name: cap(words(String(a.name).split(/_/)[0])) } : { id: "", name: "Your apps" });
    const id = String(a.app || a.connector || a.id || "").toLowerCase().replace(/^(mcp:|app:)/, "");
    if (!id) return { id: "", name: "Your apps" };
    const k = APP_ID[id];
    return k ? { id: k[0], name: k[1] } : { id: "", name: cap(words(id)) };
  }
  // The plain line under an app row's logo: the model's own summary when it wrote one, a known phrase for the
  // tool, else the tool's words ("Gmail" + "list labels" → "Working in Gmail: list labels").
  function appLine(name, args) {
    const a = parseArgs(args), info = appInfo(name, args) || { name: "your apps" };
    const sum = String(a.summary || "").split("\n")[0].trim();
    if (isPlain(sum)) return clip(cap(sum));
    if (name === "app_tools") return info.name === "Your apps" ? "Checking what your connected apps can do" : `Checking what ${info.name} can do`;
    if (name === "app_connect") return info.name === "Your apps" ? "Asking you to connect an app" : `Asking you to connect ${info.name}`;
    const tool = String(a.name || "").replace(/^app_/, "");
    if (CONN[tool]) return CONN[tool];
    const rest = words(tool.replace(/^[a-z0-9]+_/i, ""));
    return rest ? clip(`Working in ${info.name}: ${rest}`) : `Working in ${info.name}`;
  }

  // An account call that stopped because the sign-in expired or isn't there yet: an expected state the user
  // fixes with one tap, so its row reads "Needs reconnect" in a calm tone, never a red "Failed".
  const needsSignIn = r => /connection has expired|isn't connected, is turned off or has expired|needs? (to )?(re)?connect/i.test(String(r || ""));
  // The logo file (icons/<file>.svg) for an app row, and whether it is a single dark mark the dark theme lifts.
  const APP_LOGO = { gmail: "gmail", calendar: "gcalendar", drive: "gdrive", youtube: "youtube", slack: "slack-color", spotify: "spotify-color",
    linear: "linear", google: "google", contacts: "gcontacts", classroom: "gclassroom", github: "github", notion: "notion" };
  // Linear's mark is near-black like GitHub's and Notion's, so the dark theme lifts it too (it vanished on the dark ground).
  const appLogo = id => APP_LOGO[id] ? { file: APP_LOGO[id], mono: id === "github" || id === "notion" || id === "linear" } : null;

  function describe(name, args) {
    const a = parseArgs(args);
    const v = k => String(a[k] ?? "").split("\n")[0].trim();
    const file = () => place(v("path") || v("file") || v("filename")) || "a file";
    const summary = isPlain(v("summary")) ? clip(cap(v("summary"))) : "";
    let s = "";
    switch (name) {
      case "run_shell": case "shell": case "bash": case "run_command": case "terminal": case "exec":
        s = describeShell(a.command || a.cmd || a.script || "");
        if (a.background && /^Running (?!the tests|a command)/.test(s)) s = s.replace(/^Running /, "Starting ");
        if (s === "Running a command" && summary) s = summary;
        else if (s === "Running a command" && a.background) s = "Starting a background job";
        return s;
      // 0.35.0: the pure chat's job tools name the job ("Reading job 2's output").
      case "job_log": { const n = jobN(a); return n ? `Reading job ${n}'s output` : "Checking this chat's jobs"; }
      case "job_input": { const n = jobN(a); return n ? `Sending input to job ${n}` : CONN.job_input; }
      case "job_stop": { const n = jobN(a); return n ? `Stopping job ${n}` : CONN.job_stop; }
      case "file_read": return "Reading " + file();
      case "file_edit": return "Editing " + file();
      case "file_write": return "Writing " + file();
      case "file_delete": return "Moving " + file() + " to the Trash"; // 0.26.3: to the Trash, never "Deleted"
      case "file_trash": { const n = Array.isArray(a.paths) ? a.paths.length : 0; return "Moving " + (n === 1 ? place(a.paths[0]) || "a file" : n ? n + " files" : "files") + " to the Trash"; }
      case "file_move": { const n = Array.isArray(a.moves) ? a.moves.length : 0; return "Moving " + (n === 1 ? "a file" : n ? n + " files" : "files"); }
      case "file_undo": return "Putting files back";
      case "file_inventory": return "Checking every file in " + place(v("path"), "folder");
      case "file_plan": return "Checking the plan's numbers";
      case "file_list": return "Looking through " + place(v("path"), "folder");
      case "file_search": { const t = v("pattern") || v("query"); return t ? clip(`Searching the files for "${clip(t, 30)}"`) : "Searching the files"; }
      case "ask_bot": return v("bot") ? `Handing it to ${clip(v("bot"), 24)}` : "Handing it to a bot";
      case "create_bot": return v("name") ? `Adding ${clip(v("name"), 24)} to your team` : "Adding a bot to your team";
      case "team_list": return "Checking your team";
      case "ask_user": return "Asking you a question";
      // Unreleased (pure_loop.go): the loop's plan, named for what moved in it.
      case "plan": { const act = String(v("action") || "").toLowerCase(); const st = String(v("state") || "").toLowerCase(); const k = +a.step || 0;
        if (act === "set") { const n = Array.isArray(a.steps) ? a.steps.length : 0; return n ? `Planning ${n} step${n === 1 ? "" : "s"}` : "Planning"; }
        if (act === "step") return k ? `Step ${k} ${st === "done" ? "done" : st === "failed" ? "didn't work" : st === "skipped" ? "skipped" : "started"}` : "Updating the plan";
        if (act === "detour") return v("what") ? clip(`Side task: ${clip(v("what"), 40)}`) : "Taking a side task";
        if (act === "back") return "Back to the plan";
        if (act === "check") return "Checking it's done";
        return "Updating the plan"; }
      case "web_search": return v("query") ? clip(`Searching the web for "${clip(v("query"), 36)}"`) : "Searching the web";
      case "fetch_page": return "Reading " + (host(v("url")) || "a web page");
      // 0.38.0: the pure chat's memory tools.
      // The app's own guide (pure_manual.go): named for what it is, never "Using argus docs".
      case "argus_docs": return v("page") ? clip(`Reading the guide: ${clip(v("page"), 36)}`) : v("query") ? clip(`Searching the guide for "${clip(v("query"), 30)}"`) : "Opening the guide";
      case "recall": return v("query") ? clip(`Searching memory for "${clip(v("query"), 36)}"`) : "Checking your memory";
      case "remember": return "Saving to memory";
      case "forget": return "Deleting from memory";
      // 0.39.0: the pure chat's browser tools ("Opening example.com in the browser", "Clicking [4] in the browser").
      case "browser_open": return "Opening " + (host(v("url")) || "a page") + " in the browser";
      case "browser_read": return "Reading the browser's page";
      case "browser_click": { const n = +(/\d+/.exec(String(a.ref ?? "")) || [0])[0]; return n ? `Clicking [${n}] in the browser` : "Clicking in the browser"; }
      case "browser_type": { if (/\{\{\s*secret:/.test(v("text"))) return "Typing a saved secret in the browser"; const n = +(/\d+/.exec(String(a.ref ?? "")) || [0])[0]; return (n ? `Typing into [${n}]` : "Typing") + " in the browser"; }
      case "browser_screenshot": return "Looking at the browser's page";
      case "browser_api": { const u = v("url"); if (!u) return "Checking the page's requests"; const m = (v("method") || "GET").toUpperCase(); return m === "GET" || m === "HEAD" ? "Reading " + clip(u, 40) + " from the page's site" : clip(`Sending ${m} ${clip(u, 36)}`); }
      case "browser_close": return "Closing the browser tab";
      case "attach_file": { const ps = Array.isArray(a.paths) ? a.paths : []; const p = v("path") || ps[0] || ""; const n = (v("path") ? 1 : 0) + ps.length; return n > 1 ? `Attaching ${n} files` : "Attaching " + (place(p) || "a file"); } // reply_files.go
      case "browser_media": return Array.isArray(a.save) && a.save.length ? "Saving pictures from the browser's page" : "Listing the browser's pictures"; // browser_media.go
      // Unreleased (pure_browser_gestures.go, pure_browser_tabs.go, pure_views.go close_view).
      case "browser_swipe": { const d = String(v("direction") || "").toLowerCase(); const n = +(/\d+/.exec(String(a.ref ?? "")) || [0])[0]; return "Swiping" + (/^(up|down|left|right)$/.test(d) ? " " + d : "") + (n ? ` on [${n}]` : "") + " in the browser"; }
      case "browser_watch": { const sec = Math.round(+a.seconds || 20); return `Watching the browser's page for ${Math.min(Math.max(sec, 2), 120)}s`; }
      case "browser_tabs": return String(v("action")).toLowerCase() === "close" ? (Array.isArray(a.ids) && a.ids.length > 1 ? `Closing ${a.ids.length} browser tabs` : "Closing a browser tab") : String(v("action")).toLowerCase() === "profiles" ? "Checking the browser's profiles" : /^(forget|delete|remove)_?profile$|^forget$/.test(String(v("action")).toLowerCase()) ? `Deleting browser profile ${String(v("profile") || v("name") || "").trim() || "(unnamed)"}` : "Checking the browser's tabs";
      case "close_view": return "Closing " + (v("view") ? clip(String(v("view")).replace(/^./, c => c.toUpperCase()), 24) : "an app");
      case "http_request": return "Calling " + (host(v("url")) || "a web service");
      // 0.40.0: secure forms.
      case "request_secret": return v("title") ? clip(`Asking for your ${clip(v("title"), 36)}`) : "Asking for a secret";
      case "list_secrets": return "Checking your saved secrets";
      case "update_secret": return "Updating a saved secret";
      case "remove_secret": return "Deleting a saved secret";
      case "phone_ask": return v("task") ? clip(`Asking your phone: ${clip(v("task"), 40)}`) : "Asking your phone";
      case "download_file": return "Downloading from " + (host(v("url")) || "the web");
      case "open_url": { const t = v("target") || v("url"); return "Opening " + (/^https?:/.test(t) ? host(t) : place(t) || "a page"); }
      case "git": return describeShell("git " + (v("args") || v("command") || "status"));
      case "run_code": {
        const lang = v("language").toLowerCase();
        const L = { python: "Python", py: "Python", python3: "Python", node: "JavaScript", nodejs: "JavaScript", javascript: "JavaScript", js: "JavaScript", typescript: "TypeScript", ts: "TypeScript", bash: "shell", sh: "shell", shell: "shell", powershell: "PowerShell", pwsh: "PowerShell", go: "Go", golang: "Go" };
        return summary || `Running a ${L[lang] || "quick"} script`;
      }
      case "update_argus": return "Checking for an Argus update";
      case "install_tool": { // 0.36.0: "Installing ripgrep", "Installing requests and rich", "Installing 3 packages"
        const p = v("name").split(/\s+/).filter(Boolean).map(x => clip(x, 40));
        return "Installing " + (p.length === 1 ? p[0] : p.length === 2 ? p[0] + " and " + p[1] : p.length ? p.length + " packages" : "a tool");
      }
      case "connector_tools": { const g = v("group").replace(/^mcp:/, ""); return g ? `Getting ${cap(words(g))} ready` : "Getting your accounts ready"; }
    }
    if (appInfo(name, args)) return appLine(name, args);
    if (CONN[name]) return CONN[name];
    // MCP tools are mcp__<server>__<tool> (v0.8.1; mcp_<server>_<tool> before): "Using Linear: list issues".
    const m = /^mcp__([a-z0-9-]+)__(.+)$/i.exec(name || "") || /^mcp_([a-z0-9]+)_(.+)$/i.exec(name || "");
    if (m) return summary || clip(`Using ${cap(words(m[1]))}: ${words(m[2])}`);
    return summary || (name ? clip("Using " + words(name)) : "Working on it");
  }

  // The exact call, for the expanded row (mono). Shell: the command itself.
  function detail(name, args) {
    const a = parseArgs(args);
    if (/^(run_shell|shell|bash|run_command|terminal|exec)$/.test(name || "")) return String(a.command || a.cmd || a.script || "");
    if (name === "git") return "git " + String(a.args || a.command || "");
    if (name === "run_code") return String(a.code || "");
    // Unreleased (the owner, 7 Dec 2026): a write shows the code it wrote, line by line, not one line of escaped JSON.
    const pick = keys => { for (const k of keys) if (typeof a[k] === "string") return a[k]; return null; };
    const path = pick(["path", "file_path", "filePath", "filepath", "file", "filename", "target_file"]) || "";
    if (/^(file_write|write_file|create_file)$/.test(name || "")) {
      const body = pick(["content", "contents", "text", "file_text", "fileText", "body", "data", "code", "new_content"]);
      if (body !== null) return (path ? path + "\n\n" : "") + numbered(body);
    }
    if (/^(file_edit|edit_file|str_replace)$/.test(name || "")) {
      const was = pick(["old_text", "old_str", "old_string", "oldText", "oldStr", "oldString", "search", "find", "original", "old"]);
      const now = pick(["new_text", "new_str", "new_string", "newText", "newStr", "newString", "replace", "replacement", "updated", "new"]);
      if (now !== null) return (path ? path + "\n\n" : "") + (was !== null ? String(was).split("\n").map(l => "- " + l).join("\n") + "\n" : "") + String(now).split("\n").map(l => "+ " + l).join("\n");
    }
    let body = "";
    try { body = typeof args === "string" ? JSON.stringify(JSON.parse(args || "{}"), null, 2) : JSON.stringify(a, null, 2); } catch (e) { body = String(args || ""); }
    return `${name} ${body === "{}" ? "" : body}`.trim();
  }
  function numbered(text) {
    const lines = String(text).replace(/\n$/, "").split("\n");
    const w = String(lines.length).length;
    return lines.map((l, i) => String(i + 1).padStart(w, " ") + "  " + l).join("\n");
  }
  const detailLabel = name => /^(run_shell|shell|bash|run_command|terminal|exec|git)$/.test(name || "") ? "Command" : name === "run_code" ? "Code" : /^(file_write|write_file|create_file)$/.test(name || "") ? "Code written" : /^(file_edit|edit_file|str_replace)$/.test(name || "") ? "Change" : "Tool call";

  // Backend progress lines ("Running: cat x", "git log", "pip install y") → plain words, or
  // "" to keep the current phrase. Lines already in plain words pass through.
  function plainStatus(line) {
    const t = String(line || "").split("\n")[0].trim();
    if (!t) return "";
    let m;
    if ((m = /^Running:\s*([\s\S]*)$/.exec(t))) return describeShell(m[1]);
    if ((m = /^Job \d+ started:\s*([\s\S]*)$/.exec(t))) { const d = describeShell(m[1]); return d === "Running a command" ? "Starting a background job" : d.replace(/^Running /, "Starting "); }
    if (/^git\s/.test(t)) return describeShell(t);
    if (/^(pip|npm) install\b/.test(t)) return "Installing dependencies";
    if (/^Creating a Python venv/.test(t)) return "Setting up Python";
    if (/^Running (Python|Node)$/.test(t)) return t === "Running Python" ? "Running a Python script" : "Running a JavaScript script";
    if ((m = /^Searching:\s*(.*)$/.exec(t))) return m[1] ? clip(`Searching the web for "${clip(m[1], 36)}"`) : "Searching the web";
    if ((m = /^(Reading|Downloading|GET|POST|PUT|PATCH|DELETE|HEAD)\s+(https?:\/\/\S+)/.exec(t))) return (m[1] === "Reading" ? "Reading " : m[1] === "Downloading" ? "Downloading from " : "Calling ") + host(m[2]);
    if ((m = /^(Wrote|Edited)\s+(.+)$/.exec(t))) return (m[1] === "Wrote" ? "Writing " : "Editing ") + place(m[2]);
    if (/^Installing\s/.test(t)) return clip(t);
    return isPlain(t) ? clip(t) : "";
  }

  // "Worked · 6 steps · 14s"
  function workedLine(n, secs) {
    const parts = ["Worked", `${n} step${n === 1 ? "" : "s"}`];
    // Under a second says nothing worth reading ("<1s"), so it is left off.
    if (secs != null && isFinite(secs) && secs >= 1) parts.push(secs >= 60 ? `${Math.floor(secs / 60)}m ${Math.round(secs % 60)}s` : `${Math.round(secs)}s`);
    return parts.join(" · ");
  }

  // Antigravity-style finished rows (0.21.0): the live phrase in the past tense, the verb quiet and what it
  // touched in ink. "Reading vite.config.ts" → Analyzed + vite.config.ts #L1-40; "Running the tests" → Ran the tests.
  const PAST = [["Reading", "Analyzed"], ["Running", "Ran"], ["Searching", "Searched"], ["Editing", "Edited"], ["Writing", "Wrote"],
    ["Looking through", "Looked through"], ["Calling", "Called"], ["Opening", "Opened"], ["Installing", "Installed"], ["Downloading", "Downloaded"],
    ["Checking", "Checked"], ["Starting", "Started"], ["Using", "Used"], ["Asking", "Asked"], ["Getting", "Got"], ["Deleting", "Deleted"],
    ["Setting up", "Set up"], ["Stopping", "Stopped"], ["Sending", "Sent"], ["Building", "Built"], ["Testing", "Tested"], ["Fetching", "Fetched"],
    ["Listing", "Listed"], ["Making", "Made"], ["Creating", "Created"], ["Cloning", "Cloned"], ["Pushing", "Pushed"], ["Pulling", "Pulled"],
    ["Committing", "Committed"], ["Comparing", "Compared"], ["Finding", "Found"], ["Moving", "Moved"], ["Copying", "Copied"], ["Saving", "Saved"], ["Removing", "Removed"], ["Attaching", "Attached"],
    ["Querying", "Queried"], ["Counting", "Counted"], ["Scanning", "Scanned"], ["Clicking", "Clicked"], ["Typing", "Typed"], ["Looking at", "Looked at"], ["Closing", "Closed"], ["Swiping", "Swiped"], ["Watching", "Watched"]];
  const SHELL = /^(run_shell|shell|bash|run_command|terminal|exec|git|run_code)$/;
  // "Reading x" → { verb: "Analyzed", rest: "x" }; a phrase with no known verb stays whole in rest.
  function past(phrase) {
    const t = String(phrase || "").trim();
    for (const [a, b] of PAST) if (t === a || t.startsWith(a + " ")) return { verb: b, rest: t.slice(a.length).trim() };
    return { verb: "", rest: t };
  }
  // The line range a file_read result showed ("   1  …" … "  40  …") as "#L1-40", or "".
  function lines(result) {
    const nums = String(result || "").split("\n").map(l => /^\s*(\d+)  /.exec(l)).filter(Boolean).map(m => +m[1]);
    return nums.length ? `#L${nums[0]}-${nums[nums.length - 1]}` : "";
  }
  // One finished row: { verb, obj, file, range, shell } for app.js to draw.
  function row(name, args, result) {
    // Gemini-style app rows: the service's logo and name head the row, the plain line sits under it, unchanged
    // once done (it already says what was done).
    const app = appInfo(name, args);
    if (app) return { verb: "", obj: appLine(name, args), file: false, range: "", shell: false, app };
    const p = past(describe(name, args));
    const shell = SHELL.test(name || "");
    // 0.35.0: job rows read in the past tense with the job's number: "Read job 2's output", "Sent input to job 2",
    // "Stopped job 2". A command that went on as a job reads "Started the dev server · job 2" or "Started job 3".
    if (/^job_(log|input|stop)$/.test(name || "")) {
      const n = jobN(parseArgs(args));
      if (name === "job_log") return n ? { verb: "Read", obj: `job ${n}'s output`, file: false, range: "", shell: false } : { verb: "Checked", obj: "this chat's jobs", file: false, range: "", shell: false };
      if (name === "job_input") return { verb: "Sent", obj: n ? `input to job ${n}` : "input to a job", file: false, range: "", shell: false };
      if (/had already/.test(String(result || ""))) return { verb: "Found", obj: n ? `job ${n} already ended` : "the job already ended", file: false, range: "", shell: false };
      return { verb: "Stopped", obj: n ? `job ${n}` : "a job", file: false, range: "", shell: false };
    }
    // 0.38.0: memory rows say what happened to the line: "Saved to memory · [12]", "Saved to memory · [13] · supersedes
    // [7]", "Confirmed memory · [12]", "Merged into memory · [12]", "Deleted 2 lines from memory",
    // "Searched memory for "home"".
    if (name === "remember") {
      const r = String(result || "");
      let m;
      if ((m = /^Saved memory (\d+)\b[\s\S]*Superseded memory (\d+)/.exec(r))) return { verb: "Saved", obj: "to memory", file: false, range: `[${m[1]}] · supersedes [${m[2]}]`, shell: false };
      if ((m = /^Confirmed memory (\d+)/.exec(r))) return { verb: "Confirmed", obj: "memory", file: false, range: `[${m[1]}]`, shell: false };
      if ((m = /^Merged into memory (\d+)/.exec(r))) return { verb: "Merged", obj: "into memory", file: false, range: `[${m[1]}]`, shell: false };
      m = /^Saved memory (\d+)/.exec(r);
      return { verb: "Saved", obj: "to memory", file: false, range: m ? `[${m[1]}]` : "", shell: false };
    }
    if (name === "forget") {
      const n = +((/^Deleted (\d+) line/.exec(String(result || "")) || [])[1] || 0);
      return { verb: "Deleted", obj: n === 1 ? "1 line from memory" : n ? `${n} lines from memory` : "lines from memory", file: false, range: "", shell: false };
    }
    // Browser profiles: a profile the call didn't delete (the user said no, tabs still open, no such profile) never
    // reads "Deleted".
    if (name === "browser_tabs" && p.verb === "Deleted" && /^Not deleted: /.test(String(result || ""))) return { verb: /the user said no/.test(String(result)) ? "Kept" : "Didn't delete", obj: p.rest, file: false, range: "", shell: false };
    // 0.36.0: an install that ran and failed reads "Couldn't install ripgrep", never "Installed".
    if (name === "install_tool" && /^.+ wasn't installed: /.test(String(result || ""))) return { verb: "Couldn't install", obj: p.rest, file: false, range: "", shell: false };
    const started = shell && /^Job (\d+) started: /.exec(String(result || ""));
    if (started) {
      const desc = describe(name, args);
      if (/^Starting /.test(desc)) return { verb: "Started", obj: desc.slice(9), file: false, range: "job " + started[1], shell: true };
      return { verb: "Started", obj: "job " + started[1], file: false, range: "", shell: true };
    }
    if (name === "file_read" || name === "file_edit" || name === "file_write") {
      const a = parseArgs(args), f = String(a.path || a.file || "").split(/[\\/]/).pop() || p.rest;
      return { verb: name === "file_read" ? "Analyzed" : p.verb, obj: f, file: true, range: name === "file_read" ? lines(result) : "", shell: false };
    }
    return { verb: p.verb || (shell ? "Ran" : ""), obj: p.verb ? p.rest : p.rest.replace(/^./, c => p.verb || !shell ? c : c.toLowerCase()), file: false, range: "", shell };
  }
  // 0.33.1: a step that never ran ("Not run: …" from Go) reads as what didn't happen, never in the past tense of
  // what did: "Writing hello.txt" → { verb: "Didn't", obj: "write hello.txt" }. Before, a declined `echo hi >
  // hello.txt` showed "Wrote hello.txt" under its own "Declined" card.
  const BASE = { "Reading": "read", "Running": "run", "Searching": "search", "Editing": "edit", "Writing": "write",
    "Looking through": "look through", "Calling": "call", "Opening": "open", "Installing": "install", "Downloading": "download",
    "Checking": "check", "Starting": "start", "Using": "use", "Asking": "ask", "Getting": "get", "Deleting": "delete",
    "Setting up": "set up", "Stopping": "stop", "Sending": "send", "Building": "build", "Testing": "test", "Fetching": "fetch",
    "Listing": "list", "Making": "make", "Creating": "create", "Cloning": "clone", "Pushing": "push", "Pulling": "pull",
    "Committing": "commit", "Comparing": "compare", "Finding": "find", "Moving": "move", "Copying": "copy", "Saving": "save", "Removing": "remove", "Attaching": "attach",
    "Clicking": "click", "Typing": "type", "Looking at": "look at", "Closing": "close" };
  function notDone(name, args) {
    const t = String(describe(name, args) || "").trim();
    for (const k of Object.keys(BASE).sort((a, b) => b.length - a.length)) {
      if (t === k || t.startsWith(k + " ")) return { verb: "Didn't", obj: (BASE[k] + " " + t.slice(k.length).trim()).trim(), shell: SHELL.test(name || "") };
    }
    const shell = SHELL.test(name || "");
    return { verb: shell ? "Didn't run" : "Didn't", obj: t ? t.replace(/^./, c => c.toLowerCase()) : (shell ? "the command" : "use " + name), shell };
  }
  // Why a step didn't run, from Go's "Not run: …" result, as the one word or two its row shows.
  function notRunWhy(result) {
    const r = String(result || "");
    if (/declined (a command|a file change|input to a job|code|an install|a page on this network|a memory change|a browser action) earlier in this turn/i.test(r)) return "Skipped after your no";
    if (/^Not (clicked|typed): no element \[\d+\]/.test(r)) return "No such element";
    if (/^Not called: .*(sends a [\w-]+ header|no DevTools|isn't the page's site)/.test(r)) return "Page only";
    if (/^Not taken: /.test(r)) return "No pictures";
    if (/private chat/.test(r)) return "Private chat";
    if (/^Not removed: (nothing in memory matches|there is no memory|memory has no )/.test(r)) return "No match";
    if (/^Not saved: it holds what looks like/.test(r)) return "Sensitive";
    if (/^Not saved: it (reads as instructions|describes the task)/.test(r)) return "Not kept";
    if (/^Not saved: memory \d+ \(\w+\) says otherwise/.test(r)) return "Conflict";
    if (/^Not saved: (memory \d+ was already superseded|there is no memory)/.test(r)) return "No such line";
    if (/^Not saved: the line is \d+ characters/.test(r)) return "Too long";
    if (/^Not saved: memory holds \d+ current lines/.test(r)) return "Memory full";
    if (/^Not saved: expires /.test(r)) return "Bad date";
    if (/^No job \d+ in this chat/.test(r)) return "No such job";
    if (/^Not attached: .*: there is no such file/.test(r)) return "No such file"; // reply_files.go
    if (/^Not attached: .*: it is .*over the .* limit/.test(r)) return "Too big";
    if (/^Not attached: .*: it is a folder/.test(r)) return "A folder";
    if (/^Not attached: .*: it holds keys or passwords/.test(r)) return "Declined";
    if (/shell operator/.test(r)) return "Shell operator";
    if (/isn't installed on this computer|isn't on this computer|no package manager was found/i.test(r)) return "Not on this computer";
    if (/isn't a package (name|manager)/.test(r)) return "Unknown package";
    if (/^Not sent: job \d+ (exited|was stopped)/.test(r)) return "Job ended";
    if (/matches \d+ earlier calls? this turn/i.test(r)) return "Loop guard";
    if (/old_text not found/i.test(r)) return "No match";
    if (/old_text matches \d+ places/i.test(r)) return "Several matches";
    if (/declined|did NOT approve/i.test(r)) return "Declined";
    if (/turn was stopped/i.test(r)) return "Stopped";
    if (/Plan mode/i.test(r)) return "Plan mode";
    if (/in any mode/i.test(r)) return "Blocked";
    if (/no tool called/i.test(r)) return "Not available";
    return "Not run";
  }
  // 0.34.0: a write that wrote nothing says "Not written: …" (Plan mode, declined, no match).
  // 0.35.0: input that wasn't sent says "Not sent: …", and an id this chat doesn't have "No job 7 in this chat.".
  // 0.36.0: an install that didn't happen says "Not installed: …".
  // 0.37.0/0.38.0: "Not fetched: …", "Not searched: …", and memory's "Not saved: …" / "Not removed: …".
  // 0.39.0: the browser's "Not opened: …", "Not read: …", "Not clicked: …", "Not typed: …", "Not taken: …",
  // "Not called: …" and "Not closed: …". Dec 2026: attach_file's "Not attached: …".
  const notRun = result => /^Not (run|written|sent|installed|fetched|searched|saved|removed|opened|read|clicked|typed|taken|called|closed|attached):/.test(String(result || "").trim()) || /^No job \d+ in this chat\.$/.test(String(result || "").trim()) || /did NOT approve/.test(String(result || ""));

  // 0.34.0: the loop guard's quiet row, from Go's "loopguard" event { name, count, sim, ran }:
  // "Loop guard · near-identical calls ×5 (file_read)" over "Argument similarity ~89%. Not run."
  function loopGuard(d) {
    d = d || {};
    const sim = Math.round(+d.sim || 0);
    return {
      title: `Loop guard · near-identical calls ×${+d.count || 0} (${d.name || "tool"})`,
      // Unreleased (9 Dec 2026): a poll of a running job waited for it to change first ({ waited: seconds }).
      sub: `Argument similarity ${sim >= 100 ? "" : "~"}${sim}%. ${d.waited ? `Waited ${clock(+d.waited)} for the job, then ran.` : d.ran ? "Ran; result noted as a repeat." : "Not run."}`,
    };
  }

  // "Worked for 14s" / "Worked for 2m" / "Worked for 2m 5s".
  function workedFor(secs) {
    if (secs == null || !isFinite(secs) || secs < 1) return "Worked";
    const s = Math.round(secs);
    return "Worked for " + (s < 60 ? s + "s" : Math.floor(s / 60) + "m" + (s % 60 ? " " + (s % 60) + "s" : ""));
  }
  const clock = secs => { const s = Math.max(0, Math.round(secs)); return s < 60 ? s + "s" : Math.floor(s / 60) + "m " + (s % 60) + "s"; };

  // Benchmark 2026-12-15 #17: a code block in the reply that only repeats a step's call (the browser_watch arguments
  // as JSON, the whole Python script it then ran) is plumbing. echoOf(code, steps) gives the index of the step it
  // repeats, or -1. steps: [{ name, args }]. A block repeats a step when it is that step's call written out (a
  // {"name": …, "arguments": …} envelope, or the same keys and values as its arguments), or when its text is in one
  // of the step's string arguments (the script, the command) or holds most of one.
  function echoOf(code, steps) {
    const norm = x => String(x == null ? "" : x).replace(/\s+/g, " ").trim();
    const c = norm(code);
    if (!c || !steps || !steps.length) return -1;
    let obj = null;
    if (/^[{[]/.test(c)) { try { obj = JSON.parse(code); } catch (e) { obj = null; } }
    const strs = (v, out) => {
      if (typeof v === "string") out.push(norm(v));
      else if (v && typeof v === "object") for (const k in v) strs(v[k], out);
      return out;
    };
    const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);
    for (let i = steps.length - 1; i >= 0; i--) {
      const st = steps[i], a = parseArgs(st.args);
      if (obj && typeof obj === "object" && !Array.isArray(obj)) {
        const nm = obj.name || obj.tool || obj.function || (obj.function && obj.function.name);
        if (nm && nm === st.name) return i;
        const keys = Object.keys(obj);
        if (keys.length && keys.every(k => k in a && same(obj[k], a[k]))) return i;
        const inner = obj.arguments || obj.args || obj.parameters || obj.input;
        if (inner && typeof inner === "object" && Object.keys(inner).length && Object.keys(inner).every(k => k in a && same(inner[k], a[k]))) return i;
      }
      if (c.length < 24) continue;
      for (const v of strs(a, [])) {
        if (v.length < 24) continue;
        if (v.includes(c) || (c.includes(v) && v.length >= 0.6 * c.length)) return i;
      }
    }
    return -1;
  }

  const api = { echoOf, kindIcon, appInfo, appLine, appLogo, needsSignIn, jobN, describe, describeShell, detail, detailLabel, plainStatus, workedLine, isPlain, place, past, row, lines, workedFor, clock, notDone, notRunWhy, notRun, loopGuard };
  root.STEPS = api;
  if (typeof module === "object" && module.exports) module.exports = api;
})(typeof window !== "undefined" ? window : globalThis);
