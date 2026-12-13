package main

// Files in replies (Dec 2026). Argus could show a picture in its reply (imgshow.go) but a PDF, a CSV or a zip it made
// stayed a path the user had to go and find, and a file inside the selected Linux instance wasn't reachable from the
// chat at all. attach_file puts any file in the reply as a card the user opens with one click (a picture is shown as
// a picture), by its path on the computer the chat works on:
//
//   - this computer: the path as file_read takes it (~, relative to the shell's folder, absolute).
//   - the selected Linux instance (env.Workspace): the path as the instance sees it. Its files are in its rootfs on
//     this computer and are read there, symlinks followed inside the instance only; its /tmp is the instance's own
//     tmp folder (in the Linux box on macOS) and is fetched through termTmpReadFile into a copy under Argus's
//     attachments, which a link leading out of that folder never reaches.
//
// The same rules as reading hold: a key or password file (tools.SecretPath) asks first, as file_read does, and is
// refused on a no; folders, empty files and anything that isn't a regular file are refused, and so is a file over
// maxReplyFile (showImage's 40 MB). Nothing about the file goes to the model but its name and size. The chat gets a
// line, [name · size](/argus/file/<key>/<name>), that md.js draws as a file card; the asset server serves only files
// registered here, by a random key, never by a path from the page.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

const (
	pureAttachName = "attach_file"
	replyFileRoute = "/argus/file/"
)

// pureAttachOn sends attach_file in the pure chat.
var pureAttachOn = true

var replyFiles = struct {
	sync.Mutex
	m map[string]replyFile // key → file
}{m: map[string]replyFile{}}

type replyFile struct {
	Path string // the file on this computer that is served and opened
	Name string
	Size int64
}

func isPureAttach(name string) bool { return name == pureAttachName || name == pureShowScreenName }

func pureAttachTool() llm.Tool {
	return pureTool(pureAttachName, "Attach files to this reply: each becomes a card the user opens with one click (a picture is shown). Paths are on the computer this chat works on, the user's or the selected Linux instance. Returns the lines that show them.",
		map[string]any{"path": str("File path (~, relative to the working folder, or absolute)"),
			"paths": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Several files, in place of path"}})
}

// pureAttachTools is attach_file and show_screen (pure_showscreen.go) when they are on (pure_tools.go).
func pureAttachTools() []llm.Tool {
	if !pureAttachOn {
		return nil
	}
	return []llm.Tool{pureAttachTool(), pureShowScreenTool()}
}

// replySrc is where a path leads: the file on this computer to serve, or the instance's /tmp file to fetch.
type replySrc struct {
	Shown string // the path as the user and the model know it
	Host  string // the file on this computer ("" when it is fetched from the instance's /tmp)
	Tmp   string // the file in the instance's tmp folder (on the Mac, in the Linux box)
	TmpIn string // that tmp folder
}

// replyResolve maps a path from the model to the file it names, on this computer or in the selected instance.
func replyResolve(env *tools.Env, raw string) (replySrc, error) {
	p := strings.TrimSpace(raw)
	if strings.HasPrefix(strings.ToLower(p), "file://") {
		if u, err := url.Parse(p); err == nil {
			p = u.Path
		}
	}
	if p == "" {
		return replySrc{}, errors.New("the call had no path")
	}
	if strings.ContainsRune(p, 0) {
		return replySrc{}, errors.New("the path has a NUL byte")
	}
	if env != nil && env.Workspace != nil {
		if root, cwd := env.Workspace(); strings.TrimSpace(root) != "" {
			root = filepath.Clean(root)
			if cwd == "" || !strings.HasPrefix(cwd, "/") {
				cwd = "/root"
			}
			vp := strings.ReplaceAll(p, `\`, "/")
			switch {
			case vp == "~" || strings.HasPrefix(vp, "~/"):
				vp = "/root" + vp[1:]
			case !strings.HasPrefix(vp, "/"):
				vp = path.Join(cwd, vp)
			}
			vp = path.Clean(vp)
			if vp == "/tmp" || strings.HasPrefix(vp, "/tmp/") {
				tmp := filepath.Join(filepath.Dir(root), "tmp") // termInstanceTmp: beside the rootfs
				return replySrc{Shown: vp, Tmp: filepath.Join(tmp, filepath.FromSlash(strings.TrimPrefix(vp, "/tmp"))), TmpIn: tmp}, nil
			}
			host, ok := env.LocalPath(vp)
			if !ok || !replyWithin(root, filepath.Clean(host)) {
				return replySrc{}, fmt.Errorf("%s is outside the instance", vp)
			}
			return replySrc{Shown: vp, Host: host}, nil
		}
	}
	host, ok := env.LocalPath(p)
	if !ok {
		host = fmExpandPath(p)
	}
	return replySrc{Shown: host, Host: filepath.Clean(host)}, nil
}

// replyWithin is true when p is root or under it (no symlinks resolved; the callers resolve them first).
func replyWithin(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// replyTmpRead fetches a file from the instance's /tmp: on the Mac through the Linux box, here from the folder, and
// only when it doesn't lead out of that folder.
var replyTmpRead = func(src replySrc) ([]byte, error) {
	if !termBoxOn() {
		real, err := filepath.EvalSymlinks(src.Tmp)
		if err != nil {
			return nil, err
		}
		in, err := filepath.EvalSymlinks(src.TmpIn)
		if err != nil || !replyWithin(in, real) {
			return nil, errors.New("it is a link that leads out of the instance")
		}
		st, err := os.Stat(real)
		if err != nil {
			return nil, err
		}
		if err := replyCheck(st); err != nil {
			return nil, err
		}
		return os.ReadFile(real)
	}
	if err := termTmpStat(src.Tmp); err != nil {
		return nil, err
	}
	return termTmpReadFile(src.Tmp)
}

// replyCheck refuses what can't be a card: a folder, a device or pipe, an empty file, one over maxReplyFile.
func replyCheck(st os.FileInfo) error {
	switch {
	case st.IsDir():
		return errors.New("it is a folder: attach the files in it (" + pureListName + " lists them)")
	case !st.Mode().IsRegular():
		return errors.New("it isn't a regular file")
	case st.Size() == 0:
		return errors.New("it is empty")
	case st.Size() > maxReplyFile:
		return fmt.Errorf("it is %s, over the %s limit for a file in a reply", humanSize(st.Size()), humanSize(maxReplyFile))
	}
	return nil
}

// replyAttach registers one file and returns the line that shows it in the reply.
func replyAttach(env *tools.Env, raw string) (string, error) {
	src, err := replyResolve(env, raw)
	if err != nil {
		return "", err
	}
	if tools.SecretPath(src.Shown) || (src.Host != "" && tools.SecretPath(src.Host)) {
		if env == nil || !env.Ask("Attach a key or password file?", src.Shown) {
			return "", errors.New("it holds keys or passwords and the user didn't approve attaching it")
		}
	}
	name := filepath.Base(filepath.FromSlash(src.Shown))
	host := src.Host
	var size int64
	if host == "" { // the instance's /tmp: a copy under Argus's attachments
		data, err := replyTmpRead(src)
		if err != nil {
			return "", replyErr(err)
		}
		if int64(len(data)) > maxReplyFile {
			return "", fmt.Errorf("it is %s, over the %s limit for a file in a reply", humanSize(int64(len(data))), humanSize(maxReplyFile))
		}
		if len(data) == 0 {
			return "", errors.New("it is empty")
		}
		dir := filepath.Join(attachDir("reply-files"), randKey())
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", err
		}
		host = filepath.Join(dir, name)
		if err := os.WriteFile(host, data, 0o600); err != nil {
			return "", err
		}
		size = int64(len(data))
	} else {
		st, err := os.Stat(host)
		if err != nil {
			return "", replyErr(err)
		}
		if err := replyCheck(st); err != nil {
			return "", err
		}
		size = st.Size()
	}
	if isImageFile(host) {
		return showImage(host)
	}
	key := randKey()
	replyFiles.Lock()
	replyFiles.m[key] = replyFile{Path: host, Name: name, Size: size}
	replyFiles.Unlock()
	label := strings.NewReplacer("[", "(", "]", ")", "\n", " ").Replace(name)
	return "[" + label + " · " + humanSize(size) + "](" + replyFileRoute + key + "/" + url.PathEscape(name) + ")", nil
}

func replyErr(err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("there is no such file")
	}
	if errors.Is(err, os.ErrPermission) {
		return errors.New("it can't be read (permission denied)")
	}
	return err
}

func randKey() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// pureAttachRun attaches the files a call names. Every answer is a fact: the lines to show, and why any wasn't.
func (a *App) pureAttachRun(ctx context.Context, s *session, c llm.ToolCall) string {
	if c.Function.Name == pureShowScreenName {
		return a.pureShowScreenRun(ctx, s, c)
	}
	m := map[string]any{}
	if err := json.Unmarshal([]byte(c.Function.Arguments), &m); err != nil {
		return "Not run: the arguments weren't valid JSON."
	}
	paths := pathList(m)
	if p, _ := m["path"].(string); strings.TrimSpace(p) != "" {
		paths = append([]string{strings.TrimSpace(p)}, paths...)
	}
	if len(paths) == 0 {
		return "Not run: the call had no path. " + pureAttachName + " takes {\"path\": \"…\"} or {\"paths\": [\"…\"]}."
	}
	var lines, nots []string
	if len(paths) > maxAttach {
		nots = append(nots, fmt.Sprintf("Only the first %d of %d files were attached.", maxAttach, len(paths)))
		paths = paths[:maxAttach]
	}
	env := *a.tenv(s)
	env.Ctx = ctx
	for _, p := range paths {
		if ctx.Err() != nil {
			return "Not run: the turn was stopped."
		}
		line, err := replyAttach(&env, p)
		if err != nil {
			nots = append(nots, "Not attached: "+p+": "+err.Error()+".")
			continue
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return strings.Join(nots, "\n")
	}
	out := fmt.Sprintf("Attached %s. Put these lines on their own in the reply and the user sees each as a card they can open:\n%s", mediaCount(len(lines), "file"), strings.Join(lines, "\n"))
	if len(nots) > 0 {
		out += "\n" + strings.Join(nots, "\n")
	}
	return out
}

// replyFileOf is the registered file behind /argus/file/<key>/… (ok false for anything else).
func replyFileOf(href string) (replyFile, bool) {
	u, err := url.Parse(href)
	if err != nil || !strings.HasPrefix(u.Path, replyFileRoute) {
		return replyFile{}, false
	}
	key, _, _ := strings.Cut(strings.TrimPrefix(u.Path, replyFileRoute), "/")
	if len(key) != 16 {
		return replyFile{}, false
	}
	replyFiles.Lock()
	f, ok := replyFiles.m[key]
	replyFiles.Unlock()
	return f, ok
}

// replyFileHandler serves registered files (a download, never a page that runs) and hands everything else to next.
func replyFileHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, replyFileRoute) {
			next.ServeHTTP(w, r)
			return
		}
		f, ok := replyFileOf(r.URL.Path)
		if !ok {
			http.NotFound(w, r)
			return
		}
		ct := mime.TypeByExtension(strings.ToLower(filepath.Ext(f.Name)))
		if ct == "" {
			ct = "application/octet-stream"
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFile(w, r, f.Path)
	})
}

// replyOpenHook replaces opening a file with its app in tests.
var replyOpenHook func(p string) error

// OpenReplyFile opens a file card from a reply with this computer's app for it ("" = opened, else why not).
func (a *App) OpenReplyFile(href string) string {
	f, ok := replyFileOf(href)
	if !ok {
		return "That file is no longer available here (cards last until " + brand.NAME + " restarts)."
	}
	if replyOpenHook != nil {
		if err := replyOpenHook(f.Path); err != nil {
			return err.Error()
		}
		return ""
	}
	if err := a.FMOpen(f.Path); err != nil {
		return err.Error()
	}
	return ""
}

// RevealReplyFile shows a file card's file in the system's file manager.
func (a *App) RevealReplyFile(href string) string {
	f, ok := replyFileOf(href)
	if !ok {
		return "That file is no longer available here (cards last until " + brand.NAME + " restarts)."
	}
	a.RevealFile(f.Path)
	return ""
}
