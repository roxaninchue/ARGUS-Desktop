package tools

import (
	"os"
	"path"
	"path/filepath"
	"strings"
)

// v0.23.1: when the user picks an isolated Linux instance as Argus's target, run_shell already runs there
// (ExecOverride). The file tools follow it too: a path is read in the instance's own file system, the way
// a command inside it sees it. "/etc/os-release" is the instance's, a relative path is under the folder the
// instance's shell is in, and "~" is /root. Symlinks inside the instance are followed inside it, so a link
// to "/bin/busybox" never reaches the host's /bin. Paths in tool results are shown as the instance sees them.

// wsRoot is the selected instance's root folder on this computer and its shell's folder inside it, or
// "" when Argus works on this computer.
func (e *Env) wsRoot() (string, string) {
	if e == nil || e.Workspace == nil {
		return "", ""
	}
	root, cwd := e.Workspace()
	if strings.TrimSpace(root) == "" {
		return "", ""
	}
	if cwd == "" || !strings.HasPrefix(cwd, "/") {
		cwd = "/root"
	}
	return filepath.Clean(root), cwd
}

// wsExpand maps p (as written inside the instance) to the file on this computer.
func wsExpand(root, cwd, p string) string {
	p = strings.TrimSpace(strings.ReplaceAll(p, `\`, "/"))
	hostRoot := filepath.ToSlash(root)
	// A path Argus got back earlier in host form (before results were mapped) stays where it is.
	if p == hostRoot || strings.HasPrefix(p, hostRoot+"/") {
		p = "/" + strings.TrimPrefix(strings.TrimPrefix(p, hostRoot), "/")
	}
	switch {
	case p == "":
		p = cwd
	case p == "~" || strings.HasPrefix(p, "~/"):
		p = "/root" + p[1:]
	case !strings.HasPrefix(p, "/"):
		p = path.Join(cwd, p)
	}
	return wsResolve(root, path.Clean(p))
}

// wsResolve walks p one part at a time under root, following symlinks inside root (an absolute
// target starts again at root, ".." never climbs above it). The last part may not exist yet.
func wsResolve(root, p string) string {
	parts := strings.Split(strings.TrimPrefix(p, "/"), "/")
	cur := "/"
	for hops := 0; len(parts) > 0; {
		name := parts[0]
		parts = parts[1:]
		if name == "" || name == "." {
			continue
		}
		if name == ".." {
			cur = path.Dir(cur)
			continue
		}
		next := path.Join(cur, name)
		host := filepath.Join(root, filepath.FromSlash(next))
		fi, err := os.Lstat(host)
		if err != nil || fi.Mode()&os.ModeSymlink == 0 {
			cur = next
			continue
		}
		if hops++; hops > 40 {
			cur = next
			break
		}
		target, err := os.Readlink(host)
		if err != nil {
			cur = next
			continue
		}
		target = filepath.ToSlash(target)
		if !strings.HasPrefix(target, "/") {
			target = path.Join(cur, target)
		}
		// Re-walk the link's target, then whatever was left of p.
		parts = append(strings.Split(strings.TrimPrefix(path.Clean(target), "/"), "/"), parts...)
		cur = "/"
	}
	return filepath.Join(root, filepath.FromSlash(cur))
}

// wsInside says whether a host path is in the selected instance: the instance is Argus's sandbox,
// so writing there needs no "outside this project" question.
func (e *Env) wsInside(p string) bool {
	root, _ := e.wsRoot()
	return root != "" && within(root, filepath.Clean(p))
}

// wsShow rewrites host paths of the instance in a tool result as the instance sees them.
func (e *Env) wsShow(out string) string {
	root, _ := e.wsRoot()
	if root == "" || out == "" {
		return out
	}
	out = strings.ReplaceAll(out, root+string(filepath.Separator), "/")
	return strings.ReplaceAll(out, root, "/")
}
