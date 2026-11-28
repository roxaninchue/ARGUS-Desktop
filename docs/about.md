# About Argus Desktop

## What Argus Desktop is
Argus Desktop is a free AI assistant for Windows, macOS, and Linux (Go + Wails) made by Blazeinchue. It acts directly on your computer — running commands, reading and editing files, managing git repos, browsing, remembering what matters about you, and coordinating a team of bots and background agents. It is one of three Argus apps that share one Argus account: **Argus Desktop** (Windows/macOS/Linux), **Argus CLI** (terminal), and **Argus for Android** (phone).

## Feature map

### Bots & Team (`Bots` tab, `/bots`, `/team`)
- **Persistent team of bots** led by **Argus (Lead)**, with full Argus Mobile parity.
- **Create custom bots** in the Bots tab (`+ New bot`): start Blank, pick from Specialist or Demo team templates (Coder, Researcher, Writer, Designer, Planner, Tutor, Nova, Atlas, Echo, Vega), or describe the bot you want.
- **Customize every bot**: name, role/label, portfolio, full `SOUL.md` instructions, friendly BotOrb silhouette (Blob, Square, Drop, Pebble, Cloud, Leaf) and colour, reporting line (`Teams` hierarchy view vs `Agents` flat list), effort level (`low` / `medium` / `high` / `xhigh`), and mode (`personal` / `teammate`).
- **Dedicated live threads**: each bot has its own persistent chat thread (`~/.argus/desktop/bots/<id>/thread.json`) and soul (`SOUL.md`), stored alongside `~/.argus/desktop/bots.json`.

### Background Agents & Specialists
- Inside any chat, Argus can dispatch independent **background agents** (`dispatch_agent`, `message_agent`, `cancel_agent`, `list_agents`) to handle long or parallel tasks while you keep talking.
- Argus can also coordinate **Specialists** (`dispatch_specialist`, `apply_specialist`) for parallel code, design, or research work.

### Chat, Quotes & Writing Tools
- **One continuous conversation** with topics, markdown, code blocks, diagrams, and live tool-step folding.
- **Quote / Reply**: quote any reply or highlighted snippet directly into the composer's integrated quote band and jump back to the original message.
- **Text highlight bar**: highlight text in a reply or the composer for quick **Copy**, **Cut**, **Select all**, **Quote**, **Explain**, **Rewrite**, and **Translate**.
- **Model Picker & Effort**: choose **Auto** (Argus Cloud picks the best model) or pick any live model from the gateway with signal bars, search, capability filters, and reasoning effort control.

### Inbuilt File Manager, Terminal & Isolated Linux Environments
- **Inbuilt File Manager (`/files`)**: browse folders, inspect code/images, and view live Git diffs right inside Argus.
- **Real PTY Terminal (`/terminal`)**: interactive host shell (`This PC`) with checkpoints & one-click rollback (zero approval popups), plus downloadable isolated Linux instances (**Alpine**, **Ubuntu**, **Debian**, **Fedora**, **Arch**) pre-equipped with Python, Go, Git, Node, lifecycle states (`Running`, `Idle`, `Frozen`), and unique virtual desktops.
- **Workspace Selector & Isolated Computer Use**: switch Argus's active workspace above the chat composer (`This Computer` or any Linux instance) and watch live when Argus controls an isolated distro's virtual desktop (with **Take over**, **Stop**, and instance switcher controls).
- **Design (`/design`)**: live preview of HTML/CSS/SVG/Three.js mockups and dev servers with version history and phone QR preview.

### Memory, Skills, Connectors & MCP
- **Shared Memory & Skills**: SQLite (`~/.argus/argus.db`) and `SKILL.md` skills (`~/.argus/skills`) shared automatically between Argus Desktop and Argus CLI.
- **Connectors & MCP**: one-click account connectors (Google, GitHub, etc.) and local/remote MCP servers (`~/.argus/mcp.json`).
- **ArgusRouter**: local OpenAI-compatible AI gateway (`http://127.0.0.1:20128/v1`) with web dashboard (`/dashboard`).
- **Argus Link**: direct encrypted phone ↔ PC pairing via QR code (`Phone` view) so Argus Android and Argus Desktop can work together.

## Privacy & Live State
- Chats, bots, memory, and connector tokens stay on your computer (`~/.argus/`). Private chat saves nothing and learns nothing.
- For live state (currently active bots, connected accounts, MCP servers, models, and PC hardware), Argus calls `about_argus`.
