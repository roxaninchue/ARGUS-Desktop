package main

// Tools for Argus Desktop features that previously had UI controls only:
//   - show_image: register a local image (png, jpg, gif, webp, svg) so it displays inline in chat
//   - home_board: inspect and manage the Life / Home board cards (home_app.go)
//   - design_tool: inspect formats/state/brand kit, create artboards, export PNG/PDF, restore versions (artboard_app.go, studio_app.go)
//   - project_tool: list, inspect, create, or switch Argus Projects (projects.go)

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/studio"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

func init() {
	tools.Register("show_image",
		"Register a local image file (png, jpg, gif, webp or svg) so it displays inline in chat and return its Markdown image line.",
		[][3]string{{"path", "string", "Path to the local image file"}},
		[]string{"path"},
		func(e *tools.Env, args map[string]any) string {
			p := tools.ArgPath(e, args, "path")
			if p == "" {
				return "Not run: the call had no path. show_image takes {\"path\": \"…\"}."
			}
			line, err := showImage(p)
			if err != nil {
				return "Error: " + err.Error()
			}
			shown := p
			if e != nil {
				shown = e.Shown(p)
			}
			return "Image registered for chat: " + line + "\nFile: " + shown
		})

	tools.Register("home_board",
		"Read or update the Life / Home board cards (list, add, remove, set_city, refresh).",
		[][3]string{
			{"action", "string", "list, add, remove, set_city or refresh"},
			{"text", "string", "Plain description of a card to add (e.g. weather in Lusaka, bitcoin price, tech news)"},
			{"id", "string", "Card id for remove, set_city or refresh"},
			{"city", "string", "City name for set_city"},
		},
		[]string{"action"},
		func(e *tools.Env, args map[string]any) string {
			a := theApp
			if a == nil {
				return "Error: Argus Desktop is not ready."
			}
			act := strings.ToLower(strings.TrimSpace(tools.ArgS(args, "action")))
			if act == "" {
				act = "list"
			}
			switch act {
			case "list":
				hv := a.HomeBoard()
				if len(hv.Widgets) == 0 {
					return "The Home board has no cards."
				}
				var b strings.Builder
				fmt.Fprintf(&b, "Home board (%d cards):\n", len(hv.Widgets))
				for _, w := range hv.Widgets {
					fmt.Fprintf(&b, "- [%s] %s (type=%s, size=%s)\n", w.ID, w.Title, w.Type, w.Size)
				}
				return strings.TrimRight(b.String(), "\n")
			case "add":
				txt := strings.TrimSpace(tools.ArgS(args, "text"))
				if txt == "" {
					return "Not run: the call had no text. home_board add takes {\"action\": \"add\", \"text\": \"…\"}."
				}
				w := a.HomeAdd(txt)
				if w.ID == "" {
					return "Error: couldn't create a Home board card from that text."
				}
				return fmt.Sprintf("Added Home card [%s]: %s (type=%s).", w.ID, w.Title, w.Type)
			case "remove", "delete":
				id := strings.TrimSpace(tools.ArgS(args, "id"))
				if id == "" {
					return "Not run: the call had no id. home_board remove takes {\"action\": \"remove\", \"id\": \"…\"}."
				}
				if _, ok := homeBoard().Get(id); !ok {
					return "No Home card with id " + id + "."
				}
				a.HomeRemove(id)
				return "Removed Home card " + id + "."
			case "set_city":
				id := strings.TrimSpace(tools.ArgS(args, "id"))
				city := strings.TrimSpace(tools.ArgS(args, "city"))
				if id == "" || city == "" {
					return "Not run: home_board set_city takes {\"action\": \"set_city\", \"id\": \"…\", \"city\": \"…\"}."
				}
				if _, ok := homeBoard().Get(id); !ok {
					return "No Home card with id " + id + "."
				}
				a.HomeSetCity(id, city)
				return fmt.Sprintf("Updated Home card %s city to %s.", id, city)
			case "refresh":
				id := strings.TrimSpace(tools.ArgS(args, "id"))
				if id == "" {
					return "Not run: the call had no id. home_board refresh takes {\"action\": \"refresh\", \"id\": \"…\"}."
				}
				d := a.HomeRefresh(id, "en-US")
				if d.Error != "" {
					return "Error refreshing card " + id + ": " + d.Error
				}
				if d.Headline != "" {
					return fmt.Sprintf("Refreshed card %s: %s", id, d.Headline)
				}
				if d.Value != "" {
					return fmt.Sprintf("Refreshed card %s: %s", id, d.Value)
				}
				return fmt.Sprintf("Refreshed card %s (%d lines).", id, len(d.Lines))
			default:
				return "Not run: unknown home_board action " + act + " (list, add, remove, set_city, refresh)."
			}
		})

	tools.Register("design_tool",
		"Inspect or manage Design Studio artboards, exports, versions and brand kit (status, formats, new, export, brand, set_brand, versions, restore).",
		[][3]string{
			{"action", "string", "status, formats, new, export, brand, set_brand, versions or restore"},
			{"format", "string", "Artboard format id for new (e.g. poster, slide, ig-post, a4)"},
			{"name", "string", "Design name for new, or brand name for set_brand"},
			{"kind", "string", "Export format for export: png or pdf"},
			{"version", "integer", "Version number for restore"},
			{"colors", "string", "Comma-separated hex accent colors for set_brand"},
			{"fonts", "string", "Comma-separated font names for set_brand"},
		},
		[]string{"action"},
		func(e *tools.Env, args map[string]any) string {
			a := theApp
			if a == nil {
				return "Error: Argus Desktop is not ready."
			}
			act := strings.ToLower(strings.TrimSpace(tools.ArgS(args, "action")))
			if act == "" {
				act = "status"
			}
			switch act {
			case "formats":
				var b strings.Builder
				b.WriteString("Design artboard formats:\n")
				for _, f := range studio.Formats {
					fmt.Fprintf(&b, "- %s: %s (%dx%d)\n", f.ID, f.Name, f.W, f.H)
				}
				return strings.TrimRight(b.String(), "\n")
			case "status":
				v := a.Design()
				var b strings.Builder
				fmt.Fprintf(&b, "Folder: %s\nTarget: %s %s\nVersions: %d (head %d)", v.Folder, v.Target.Kind, v.Target.Path, len(v.Versions), v.Head)
				if ab, ok := a.artboard(); ok {
					fmt.Fprintf(&b, "\nArtboard: %s (%dx%d)", ab.Name, ab.W, ab.H)
				}
				return b.String()
			case "versions":
				v := a.Design()
				if len(v.Versions) == 0 {
					return "No saved design versions."
				}
				var b strings.Builder
				for _, ver := range v.Versions {
					cur := ""
					if ver.N == v.Head {
						cur = " (current)"
					}
					fmt.Fprintf(&b, "v%d%s: %s (%s)\n", ver.N, cur, ver.Summary, ver.When)
				}
				return strings.TrimRight(b.String(), "\n")
			case "brand":
				bk := a.BrandKit()
				if bk.Name == "" && len(bk.Accents) == 0 && len(bk.Fonts) == 0 {
					return "No brand kit is configured."
				}
				return fmt.Sprintf("Brand: %s\nColors: %s\nFonts: %s", bk.Name, strings.Join(bk.Accents, ", "), strings.Join(bk.Fonts, ", "))
			case "set_brand":
				bk := a.BrandKit()
				if n := strings.TrimSpace(tools.ArgS(args, "name")); n != "" {
					bk.Name = n
				}
				if cs := strings.TrimSpace(tools.ArgS(args, "colors")); cs != "" {
					bk.Accents = splitCSVTrim(cs)
				}
				if fs := strings.TrimSpace(tools.ArgS(args, "fonts")); fs != "" {
					bk.Fonts = splitCSVTrim(fs)
				}
				saved := a.SetBrand(bk)
				return fmt.Sprintf("Brand kit updated: %s (colors: %s; fonts: %s).", saved.Name, strings.Join(saved.Accents, ", "), strings.Join(saved.Fonts, ", "))
			case "new":
				fmtID := strings.TrimSpace(tools.ArgS(args, "format"))
				name := strings.TrimSpace(tools.ArgS(args, "name"))
				v := a.NewDesign(fmtID, name)
				return fmt.Sprintf("Created design in %s (%s).", v.Folder, filepath.Join(v.Folder, v.Target.Path))
			case "export":
				kind := strings.ToLower(strings.TrimSpace(tools.ArgS(args, "kind")))
				if kind == "" {
					kind = "png"
				}
				if kind != "png" && kind != "pdf" {
					return "Not run: export kind takes \"png\" or \"pdf\"."
				}
				res := a.ExportDesign(kind)
				if res.Error != "" {
					return "Error: " + res.Error
				}
				return "Exported design to " + res.Path
			case "restore":
				n := tools.ArgI(args, "version", 0)
				if n <= 0 {
					return "Not run: restore takes a positive version number."
				}
				if msg := a.RestoreVersion(n); msg != "" {
					return "Error: " + msg
				}
				return fmt.Sprintf("Restored design version %d.", n)
			default:
				return "Not run: unknown design_tool action " + act + " (status, formats, new, export, brand, set_brand, versions, restore)."
			}
		})

	tools.Register("project_tool",
		"List, inspect, create or switch Argus Projects (list, info, create, open).",
		[][3]string{
			{"action", "string", "list, info, create or open"},
			{"id", "string", "Project id or name for info or open"},
			{"folder", "string", "Folder path for create"},
			{"name", "string", "Optional project name for create"},
		},
		[]string{"action"},
		func(e *tools.Env, args map[string]any) string {
			a := theApp
			if a == nil {
				return "Error: Argus Desktop is not ready."
			}
			act := strings.ToLower(strings.TrimSpace(tools.ArgS(args, "action")))
			if act == "" {
				act = "list"
			}
			switch act {
			case "list":
				ps := a.Projects()
				if len(ps) == 0 {
					return "No projects saved."
				}
				var b strings.Builder
				fmt.Fprintf(&b, "Projects (%d):\n", len(ps))
				for _, p := range ps {
					cur := ""
					if p.ID == a.prefs.Project {
						cur = " (active)"
					}
					fmt.Fprintf(&b, "- [%s] %s%s · %s\n", p.ID, p.Name, cur, p.Folder)
				}
				return strings.TrimRight(b.String(), "\n")
			case "info":
				q := strings.TrimSpace(tools.ArgS(args, "id"))
				pid := findProjectID(a.Projects(), q, a.prefs.Project)
				if pid == "" {
					return "No matching project found."
				}
				info := a.ProjectDetails(pid)
				var b strings.Builder
				fmt.Fprintf(&b, "Project: %s (id=%s)\nFolder: %s", info.Project.Name, info.Project.ID, info.Project.Folder)
				if info.Branch != "" {
					fmt.Fprintf(&b, "\nBranch: %s (%s)", info.Branch, info.Status)
				}
				if brief := a.ProjectBrief(pid); brief != "" {
					fmt.Fprintf(&b, "\nBrief: %s", clip1(brief, 240))
				}
				return b.String()
			case "create":
				folder := tools.ArgPath(e, args, "folder")
				if folder == "" {
					return "Not run: create takes a folder path."
				}
				if st, err := os.Stat(folder); err != nil || !st.IsDir() {
					return "Error: folder does not exist: " + folder
				}
				p, err := a.CreateProject(folder, tools.ArgS(args, "name"))
				if err != nil {
					return "Error: " + err.Error()
				}
				return fmt.Sprintf("Created and opened project %s (id=%s, folder=%s).", p.Name, p.ID, p.Folder)
			case "open":
				q := strings.TrimSpace(tools.ArgS(args, "id"))
				pid := findProjectID(a.Projects(), q, "")
				if pid == "" {
					return "No project matches " + q + "."
				}
				p := a.OpenProject(pid)
				return fmt.Sprintf("Opened project %s (id=%s, folder=%s).", p.Name, p.ID, p.Folder)
			default:
				return "Not run: unknown project_tool action " + act + " (list, info, create, open)."
			}
		})
}

func splitCSVTrim(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func findProjectID(ps []Project, q, fallback string) string {
	if q == "" {
		return fallback
	}
	for _, p := range ps {
		if p.ID == q || strings.EqualFold(p.Name, q) || strings.EqualFold(filepath.Base(p.Folder), q) {
			return p.ID
		}
	}
	return ""
}
