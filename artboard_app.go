package main

// v0.9.0 "design anything": scratch designs with a fixed artboard (no project folder
// needed) and export to PNG or PDF. The studio side is internal/studio/artboard.go.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/studio"
)

// designsDir holds scratch designs, one folder each.
// designsDir is where a new standalone design gets its folder when the user named none.
//
// 0.26.2 (bake sale test): it was the hidden ~/.argus/designs, so a page the user asked
// for landed somewhere they couldn't find in their file manager, without being asked. It is
// now a visible folder, ~/Documents/Argus-Designs (or ~/Argus-Designs with no Documents),
// set with ARGUS_DESIGNS. A portable install (ARGUS_HOME set) keeps it inside its home. The
// old folder is still read: designs there stay listed and keep their versions.
func designsDir() string {
	if d := os.Getenv(brand.UPPER + "_DESIGNS"); d != "" {
		return filepath.Clean(d)
	}
	if os.Getenv(brand.UPPER+"_HOME") != "" {
		return legacyDesignsDir()
	}
	h, _ := os.UserHomeDir()
	if st, err := os.Stat(filepath.Join(h, "Documents")); err == nil && st.IsDir() {
		return filepath.Join(h, "Documents", brand.NAME+"-Designs")
	}
	return filepath.Join(h, brand.NAME+"-Designs")
}

// legacyDesignsDir is where designs lived before 0.26.2.
func legacyDesignsDir() string { return filepath.Join(config.Dir(), "designs") }

// designRoots are the folders whose subfolders are each one standalone design.
func designRoots() []string {
	r := []string{designsDir()}
	if l := legacyDesignsDir(); l != r[0] {
		r = append(r, l)
	}
	return r
}

// designRootOf returns the designs root p sits under, if any.
func designRootOf(p string) (string, bool) {
	for _, root := range designRoots() {
		if rel, err := filepath.Rel(root, p); err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return root, true
		}
	}
	return "", false
}

// DesignFormats lists the artboards New design offers.
func (a *App) DesignFormats() []studio.Format { return studio.Formats }

// NewDesign makes a scratch design (~/.argus/designs/<name>/index.html) in a format,
// opens its folder as the current folder and previews it.
func (a *App) NewDesign(formatID, name string) DesignView {
	f, ok := studio.FormatByID(formatID)
	if !ok {
		f = studio.Formats[0]
	}
	if strings.TrimSpace(name) == "" {
		name = f.Name + " " + time.Now().Format("Jan 2 15.04")
	}
	base := studio.DesignSlug(name)
	dir := filepath.Join(designsDir(), base)
	for i := 2; ; i++ {
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			break
		}
		dir = filepath.Join(designsDir(), fmt.Sprintf("%s-%d", base, i))
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return a.Design()
	}
	a.pv.mu.Lock()
	brand := a.pv.state.Brand
	a.pv.mu.Unlock()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), studio.Template(f, name, brand), 0o644); err != nil {
		return a.Design()
	}
	// 0.26: a new design is its own entry in Designs, with its own chat (design_library.go).
	e := DesignEntry{ID: newID(), Name: strings.TrimSpace(name), Folder: dir, Path: "index.html", Files: []string{"index.html"}, Named: true, Created: time.Now(), Updated: time.Now()}
	e.Brief = "A new " + f.Name + " (" + fmt.Sprintf("%d×%d", f.W, f.H) + ") called " + strconv.Quote(e.Name) + ", started from the New design menu."
	libPut(e)
	a.OpenDesign(e.ID)
	// A new folder starts with no brand; carry the one the user had.
	if brand.Name != "" || len(brand.Accents) > 0 || len(brand.Fonts) > 0 {
		a.SetBrand(brand)
	}
	a.emitDesigns()
	return a.SetDesignTarget("file", "index.html")
}

// artboard is the previewed file's artboard, if it has one.
func (a *App) artboard() (studio.Format, bool) {
	a.pv.mu.Lock()
	t := a.pv.state.Target
	folder := a.pv.folder
	a.pv.mu.Unlock()
	if t.Kind != "file" || folder == "" || !strings.HasSuffix(strings.ToLower(t.Path), ".html") {
		return studio.Format{}, false
	}
	b, err := os.ReadFile(filepath.Join(folder, filepath.FromSlash(t.Path)))
	if err != nil {
		return studio.Format{}, false
	}
	if len(b) > 1<<20 {
		b = b[:1<<20]
	}
	return studio.ParseArtboard(b)
}

// ExportResult is where an export landed, or why it didn't.
type ExportResult struct {
	Path  string `json:"path,omitempty"`
	Error string `json:"error,omitempty"`
}

// ExportDesign renders the previewed artboard to <folder>/exports as "png" or "pdf".
func (a *App) ExportDesign(kind string) ExportResult {
	f, ok := a.artboard()
	if !ok {
		return ExportResult{Error: "Export works on designs with an artboard (New design). For web pages, use Ship."}
	}
	a.pv.mu.Lock()
	t, head, folder := a.pv.state.Target, a.pv.state.Head, a.pv.folder
	a.pv.mu.Unlock()
	name := strings.TrimSuffix(filepath.Base(t.Path), filepath.Ext(t.Path))
	if name == "index" {
		name = filepath.Base(folder)
	}
	stamp := time.Now().Format("150405")
	if head > 0 {
		stamp = fmt.Sprintf("v%02d", head)
	}
	out := filepath.Join(folder, "exports", fmt.Sprintf("%s-%s.%s", name, stamp, kind))
	parts := strings.Split(filepath.ToSlash(t.Path), "/")
	url := a.pv.base() + "/" + strings.Join(parts, "/")
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if err := studio.Export(ctx, url, f, kind, out); err != nil {
		return ExportResult{Error: "Couldn't export: " + err.Error()}
	}
	return ExportResult{Path: out}
}

// RevealFile shows a file in Explorer, Finder or the file manager.
func (a *App) RevealFile(p string) {
	var c *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		c = exec.Command("explorer", "/select,", p)
	case "darwin":
		c = exec.Command("open", "-R", p)
	default:
		c = exec.Command("xdg-open", filepath.Dir(p))
	}
	_ = c.Start()
}
