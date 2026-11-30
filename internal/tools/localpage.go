package tools

// 0.26.2 (bake sale test, 2026-11-30): Argus called fetch_page on the page it had just written
// (/home/…/index.html). fetch_page put "https://" in front of the path, asked the web for it and
// got "Forbidden". A path, file:// URL or ~ path is now read from disk.

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var winDriveRe = regexp.MustCompile(`^[A-Za-z]:[\\/]`)

// localPageTarget reports whether u names a local file rather than a web page, and its path.
func localPageTarget(e *Env, u string) (string, bool) {
	u = strings.TrimSpace(u)
	switch {
	case strings.HasPrefix(strings.ToLower(u), "file://"):
		p := u[len("file://"):]
		if dec, err := url.PathUnescape(p); err == nil {
			p = dec
		}
		if winDriveRe.MatchString(strings.TrimPrefix(p, "/")) {
			p = strings.TrimPrefix(p, "/")
		}
		return localAbs(e, p), true
	case strings.HasPrefix(u, "/"), strings.HasPrefix(u, "~/"), u == "~", strings.HasPrefix(u, "./"), strings.HasPrefix(u, "../"),
		strings.HasPrefix(u, `.\`), winDriveRe.MatchString(u):
		return localAbs(e, u), true
	}
	// A bare relative name ("index.html", "site/about.html") that exists in the folder.
	if !strings.Contains(u, "://") && e != nil && e.Root != "" {
		p := localAbs(e, u)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, true
		}
	}
	return "", false
}

func localAbs(e *Env, p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		h, _ := os.UserHomeDir()
		p = filepath.Join(h, p[1:])
	}
	if !filepath.IsAbs(p) && e != nil && e.Root != "" {
		p = filepath.Join(e.Root, p)
	}
	return filepath.Clean(p)
}

// readLocalPage reads a local file the way fetch_page reads a web page.
func readLocalPage(e *Env, p string, mx int) string {
	st, err := os.Stat(p)
	if err != nil {
		return "Error: " + p + " is a local path, not a web address, and it doesn't exist. Use file_list or file_read for local files."
	}
	if st.IsDir() {
		return "Error: " + p + " is a local folder. Use file_list for folders and file_read for files."
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return "Error: " + err.Error()
	}
	e.status("Reading " + filepath.Base(p))
	t := string(b)
	head := strings.ToLower(t[:min(len(t), 2000)])
	if strings.Contains(head, "<html") || strings.Contains(head, "<!doctype") {
		t = htmlText(t)
	}
	if mx <= 0 {
		mx = 12000
	}
	if len(t) > mx {
		t = t[:mx] + "\n…[cut]"
	}
	return fmt.Sprintf("LOCAL FILE · %s (read from disk; this shows its text, not how it looks; open_view design shows the page)\n\n%s", p, t)
}
