package main

// Real PTY Terminal, Multi-Instance Isolated Linux Environments & Resource Lifecycle (term_app.go).
//
// Features:
//   - Built-in Host Shell ("host"): spawns a real interactive PTY shell (bash/zsh) directly on the
//     user's PC with full access and ZERO approval prompts.
//   - Base Linux Distros (Alpine 3.21, Ubuntu 24.04 LTS, Debian 12 Bookworm, Fedora 45, Arch Linux):
//     each distro installs basic dev tools (python3, pip, go, git, curl, node, build tools) inside
//     its rootfs so every cloned instance starts dev-ready.
//   - Unique Isolated Instances (~/.argus/desktop/instances/<id>/):
//     each instance has its own rootfs/, private tmp/, unique accent color, isolated visual
//     Xvfb+Fluxbox desktop (term_desktop.go), and selectable Workspace routing for Argus.
//   - 3-Tier Resource Lifecycle: running -> idle (SIGSTOP background apps / ~0% CPU, low RAM,
//     instant wake) -> frozen (snapshot scrollback, cwd & desktop screenshot, stop all processes ->
//     0 MB RAM / 0% CPU, seamless thaw on resume).

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/lacksonkapapahue/argus-desktop/internal/hidecmd"
	"image"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	wailsrt "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
)

// ---------- Public Wails DTOs ----------

type TermDistro struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Version      string   `json:"version"`
	SizeMB       int      `json:"size_mb"`
	Desc         string   `json:"desc"`
	Hint         []string `json:"hint"`
	BuiltIn      bool     `json:"built_in"`
	Installed    bool     `json:"installed"`
	DevReady     bool     `json:"dev_ready"`
	DesktopReady bool     `json:"desktop_ready"`
	Available    bool     `json:"available"`
}

type TermInstance struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	DistroID       string `json:"distro_id"`
	DistroName     string `json:"distro_name"`
	State          string `json:"state"` // "running" | "idle" | "frozen" | "stopped"
	Accent         string `json:"accent"`
	RAMKB          int64  `json:"ram_kb"`
	DesktopReady   bool   `json:"desktop_ready"`
	DesktopRunning bool   `json:"desktop_running"`
	DevReady       bool   `json:"dev_ready"`
	CreatedAt      int64  `json:"created_at"`
	LastActiveAt   int64  `json:"last_active_at"`
	SavedCwd       string `json:"saved_cwd"`
	TabID          string `json:"tab_id,omitempty"`
	// 0.25.0: a bot's own computer (bots_run.go): which bot it belongs to.
	Owner      string `json:"owner,omitempty"`
	OwnerName  string `json:"owner_name,omitempty"`
	OwnerColor string `json:"owner_color,omitempty"`
}

type TermTab struct {
	ID         string `json:"id"`
	EnvID      string `json:"env_id"` // "host" or instance ID
	DistroID   string `json:"distro_id,omitempty"`
	EnvName    string `json:"env_name"`
	Shell      string `json:"shell"`
	Cwd        string `json:"cwd"`
	Alive      bool   `json:"alive"`
	InstanceID string `json:"instance_id,omitempty"`
	// 0.25.1: a bot's own computer: whose it is, so the tab wears its name and colour.
	Owner      string `json:"owner,omitempty"`
	OwnerName  string `json:"owner_name,omitempty"`
	OwnerColor string `json:"owner_color,omitempty"`
}

type TermSnapshotResp struct {
	TabID   string `json:"tab_id"`
	DataB64 string `json:"data_b64"`
	Alive   bool   `json:"alive"`
	Cwd     string `json:"cwd"`
	Seq     int64  `json:"seq"` // v0.23.1: byte count at the end of the snapshot; term_pty events carry the same counter
}

type TermCheckpoint struct {
	ID        string `json:"id"`
	Dir       string `json:"dir"`
	Label     string `json:"label"`
	Command   string `json:"command,omitempty"`
	Kind      string `json:"kind"` // "auto" | "manual" | "pre-rollback"
	CreatedAt int64  `json:"created_at"`
	FileCount int    `json:"file_count"`
	SizeBytes int64  `json:"size_bytes"`
	GitHead   string `json:"git_head,omitempty"`
	// Manifest: seen.txt in the checkpoint lists every file that was in the folder when it was taken, copied or
	// not (too big, over the size cap). Rollback only removes files that list doesn't have. Older checkpoints
	// have no manifest; rollback then removes only files changed after the checkpoint was taken.
	Manifest bool `json:"manifest,omitempty"`
	// NotSaved counts files that existed but were too big or past the cap to copy; rollback can't restore them.
	NotSaved int `json:"not_saved,omitempty"`
}

type TermRollbackResp struct {
	OK            bool `json:"ok"`
	RestoredFiles int  `json:"restored_files"`
	RemovedFiles  int  `json:"removed_files"`
	// KeptFiles are newer files rollback left in place because the safety checkpoint couldn't copy them, so
	// removing them could not be undone.
	KeptFiles int    `json:"kept_files,omitempty"`
	SafetyID  string `json:"safety_id,omitempty"`
	Error     string `json:"error,omitempty"`
}

type TermActionResp struct {
	OK    bool   `json:"ok"`
	Msg   string `json:"msg,omitempty"`
	Error string `json:"error,omitempty"`
}

type TermInstanceResp struct {
	OK       bool          `json:"ok"`
	Instance *TermInstance `json:"instance,omitempty"`
	Error    string        `json:"error,omitempty"`
}

type TermWorkspaceResp struct {
	Workspace string         `json:"workspace"` // "host" or instance ID
	Name      string         `json:"name"`
	Instance  *TermInstance  `json:"instance,omitempty"`
	Instances []TermInstance `json:"instances,omitempty"`
	// v0.23.1: the composer's target picker offers "New instance" straight from this list.
	Distros    []TermDistro `json:"distros,omitempty"`
	CanIsolate bool         `json:"can_isolate"`
	Folder     string       `json:"folder,omitempty"`
}

type TermInfoResp struct {
	User        string           `json:"user"`
	Host        string           `json:"host"`
	Shell       string           `json:"shell"`
	OS          string           `json:"os"`
	Arch        string           `json:"arch"`
	DefaultCwd  string           `json:"default_cwd"`
	Isolator    string           `json:"isolator"`
	Workspace   string           `json:"workspace"`
	Distros     []TermDistro     `json:"distros"`
	Instances   []TermInstance   `json:"instances"`
	Tabs        []TermTab        `json:"tabs"`
	Checkpoints []TermCheckpoint `json:"checkpoints"`
}

// ---------- Internal State ----------

const (
	termHistoryMax       = 128 * 1024
	termIdleThreshold    = 2 * time.Minute
	termFreezeThreshold  = 8 * time.Minute
	termWatchdogInterval = 15 * time.Second
	// v0.23.1: PTY output batching. One event per ~frame instead of per 4 KB read; a flood (cat of a big file)
	// is flushed early at termFlushMax so a single event never grows past it.
	termFlushEvery = 12 * time.Millisecond
	termFlushMax   = 64 * 1024
	termReadBuf    = 32 * 1024
	termTouchEvery = 10 * time.Second
)

var termInstanceAccents = []string{"#3ECF8E", "#60A5FA", "#C084FC", "#F59E0B", "#EC4899", "#22D3EE"}

type termSession struct {
	mu       sync.Mutex
	tab      TermTab
	cmd      *exec.Cmd
	ptmx     termPTY
	pid      int
	history  []byte
	lineBuf  []rune
	inEscSeq bool
	// 0.24.4: input is applied one call at a time, in order (a paste waiting on its checkpoint used to
	// let a later Enter reach the shell first), and a bracketed paste counts as one command line.
	inMu    sync.Mutex
	escBuf  []rune
	inPaste bool
	// v0.23.1: output is coalesced and sequenced. seq counts every byte the PTY ever produced; pending holds
	// bytes not yet emitted; one term_pty event per flush (at most every termFlushEvery) instead of one per read.
	seq        int64
	pending    []byte
	flushArmed bool
	lastTouch  time.Time
	lastWake   time.Time
}

type termDesktopProc struct {
	display    string // e.g. ":31"
	xvfbCmd    *exec.Cmd
	wmCmd      *exec.Cmd
	inputCmd   *exec.Cmd
	xvfbPID    int
	wmPID      int
	inputPID   int
	xvfbDone   chan struct{}
	wmDone     chan struct{}
	inputDone  chan struct{}
	inputStdin io.WriteCloser
	inputMu    sync.Mutex
	frameMu    sync.Mutex
	lastHash   uint64
	lastJPEG   []byte
	// v0.23.1: capture reuses one framebuffer read buffer and one RGBA image (each ~3.7 MB at 1280x720)
	// instead of allocating both on every 80 ms tick; capMu serialises the stream loop and TermDesktopFrame.
	capMu      sync.Mutex
	fbBuf      []byte
	rgba       *image.RGBA
	statMu     sync.Mutex
	ramKB      int64
	ramAt      time.Time
	metaInst   TermInstance
	metaAt     time.Time
	streamMu   sync.Mutex
	streamSubs map[string]bool
	streamStop chan struct{}
	nudgeCh    chan struct{}
	forceNext  atomic.Bool // the next nudge emits a frame even if the screen is unchanged (a new viewer)
	paused     bool
	boxFB      *termBoxFB // macOS: reads Xvfb's framebuffer out of the Linux box
}

type termManager struct {
	mu         sync.Mutex
	tabs       map[string]*termSession
	tabOrder   []string
	desktops   map[string]*termDesktopProc
	dlMu       sync.Mutex
	dlBusy     map[string]bool
	devMu      sync.Mutex
	devRuns    map[string]context.CancelFunc // rootfs dir -> its background dev tools install
	instMu     sync.Mutex
	watchdogOn atomic.Bool
}

var (
	termMgrOnce sync.Once
	termMgrInst *termManager
	termSeq     atomic.Int64
)

func getTermMgr() *termManager {
	termMgrOnce.Do(func() {
		termMgrInst = &termManager{
			tabs:     map[string]*termSession{},
			desktops: map[string]*termDesktopProc{},
			dlBusy:   map[string]bool{},
			devRuns:  map[string]context.CancelFunc{},
		}
	})
	return termMgrInst
}

func termNextID(prefix string) string {
	return fmt.Sprintf("%s-%d-%d", prefix, time.Now().UnixMilli(), termSeq.Add(1))
}

func termDesktopRoot() string { return filepath.Join(config.Dir(), "desktop") }

// termLinuxFS holds the Linux files (distros and instances). On macOS it is its own case-sensitive
// volume (term_box_volume_darwin.go); elsewhere it is the desktop folder itself.
func termLinuxFS() string {
	if runtime.GOOS != "darwin" {
		return termDesktopRoot()
	}
	d := filepath.Join(termDesktopRoot(), "linuxfs")
	termPrepareLinuxFS(d)
	return d
}
func termLinuxRoot() string          { return filepath.Join(termLinuxFS(), "linux") }
func termDistroDir(id string) string { return filepath.Join(termLinuxRoot(), id) }
func termInstancesRoot() string      { return filepath.Join(termLinuxFS(), "instances") }
func termInstanceDir(id string) string {
	return filepath.Join(termInstancesRoot(), id)
}
func termInstanceRootfs(id string) string { return filepath.Join(termInstanceDir(id), "rootfs") }
func termInstanceTmp(id string) string    { return filepath.Join(termInstanceDir(id), "tmp") }
func termInstanceFrozen(id string) string { return filepath.Join(termInstanceDir(id), "frozen") }
func termCheckpointsRoot() string         { return filepath.Join(termDesktopRoot(), "checkpoints") }

// termIsolator names what runs instances here: "bwrap" on Linux, "box" on macOS (bwrap inside a small
// Linux container, see term_box.go), "" where bots can't have a computer of their own.
func termIsolator() string {
	switch runtime.GOOS {
	case "linux":
		if _, err := exec.LookPath("bwrap"); err == nil {
			return "bwrap"
		}
	case "darwin":
		if termBoxRuntime() != "" {
			return "box"
		}
	}
	return ""
}

// termNoIsolatorMsg says why this computer can't run an isolated instance and what fixes it.
func termNoIsolatorMsg() string {
	switch runtime.GOOS {
	case "darwin":
		return termBoxNoRuntimeMsg
	case "linux":
		return "Isolated Linux instances need bubblewrap (bwrap). Install it with your package manager, then try again."
	}
	return "Isolated Linux instances aren't available on " + runtime.GOOS + " yet."
}

func termHostShell() string {
	if runtime.GOOS == "windows" {
		if p, err := exec.LookPath("pwsh"); err == nil {
			return p
		}
		if p, err := exec.LookPath("powershell"); err == nil {
			return p
		}
		return "cmd.exe"
	}
	if sh := os.Getenv("SHELL"); sh != "" {
		if _, err := os.Stat(sh); err == nil {
			return sh
		}
	}
	for _, cand := range []string{"/bin/bash", "/usr/bin/bash", "/bin/zsh", "/bin/sh"} {
		if _, err := os.Stat(cand); err == nil {
			return cand
		}
	}
	return "/bin/sh"
}

type termDistroSpec struct {
	ID              string
	Name            string
	Version         string
	SizeMB          int
	Desc            string
	Hint            []string
	URLAMD64        string
	URLARM64        string
	DevSetupCmd     string
	DesktopSetupCmd string
	// DesktopAppsCmd installs the apps a task usually needs (a web browser) with the desktop, so a task
	// never installs one in the terminal (0.24.3, desk_fast.go). Its failure never fails the desktop.
	DesktopAppsCmd string
}

var termDistroSpecs = []termDistroSpec{
	{
		ID:              "alpine",
		Name:            "Alpine Linux",
		Version:         "3.21",
		SizeMB:          4,
		Desc:            "Tiny, ultra-fast isolated Linux environment with apk, Python, Go, Git, Node & visual desktop.",
		Hint:            []string{"apk add <pkg>", "python3 · go · git · node"},
		URLAMD64:        "https://dl-cdn.alpinelinux.org/alpine/v3.21/releases/x86_64/alpine-minirootfs-3.21.3-x86_64.tar.gz",
		URLARM64:        "https://dl-cdn.alpinelinux.org/alpine/v3.21/releases/aarch64/alpine-minirootfs-3.21.3-aarch64.tar.gz",
		DevSetupCmd:     "apk update && apk add --no-cache bash python3 py3-pip go git curl wget build-base nodejs npm ca-certificates",
		DesktopSetupCmd: "apk update && (apk del dbus dbus-daemon-launch-helper 2>/dev/null || true) && apk add --no-cache xvfb openbox tint2 lxterminal pcmanfm mousepad xdotool xterm xsetroot font-dejavu && (apk add --no-cache adwaita-icon-theme 2>/dev/null || true)",
		DesktopAppsCmd:  "apk add --no-cache chromium || apk add --no-cache firefox",
	},
	{
		ID:              "ubuntu",
		Name:            "Ubuntu",
		Version:         "24.04 LTS",
		SizeMB:          29,
		Desc:            "Isolated Ubuntu Noble userland with apt, Python, Go, Git, Node & visual desktop.",
		Hint:            []string{"apt update && apt install -y <pkg>", "python3 · go · git · node"},
		URLAMD64:        "https://cdimage.ubuntu.com/ubuntu-base/releases/24.04/release/ubuntu-base-24.04.5-base-amd64.tar.gz",
		URLARM64:        "https://cdimage.ubuntu.com/ubuntu-base/releases/24.04/release/ubuntu-base-24.04.5-base-arm64.tar.gz",
		DevSetupCmd:     "apt-get -o APT::Sandbox::User=root update && DEBIAN_FRONTEND=noninteractive apt-get -o APT::Sandbox::User=root install -y --no-install-recommends ca-certificates curl git bash python3 python3-pip golang-go nodejs npm build-essential",
		DesktopSetupCmd: "apt-get -o APT::Sandbox::User=root update && DEBIAN_FRONTEND=noninteractive apt-get -o APT::Sandbox::User=root install -y --no-install-recommends xvfb openbox tint2 lxterminal pcmanfm mousepad xdotool xterm x11-xserver-utils fonts-dejavu-core",
		DesktopAppsCmd:  "DEBIAN_FRONTEND=noninteractive apt-get -o APT::Sandbox::User=root install -y --no-install-recommends falkon || (apt-get -o APT::Sandbox::User=root update && DEBIAN_FRONTEND=noninteractive apt-get -o APT::Sandbox::User=root install -y --no-install-recommends falkon) || DEBIAN_FRONTEND=noninteractive apt-get -o APT::Sandbox::User=root install -y --no-install-recommends epiphany-browser",
	},
	{
		ID:              "debian",
		Name:            "Debian",
		Version:         "12 Bookworm",
		SizeMB:          43,
		Desc:            "Rock-solid isolated Debian stable environment with apt, Python, Go, Git, Node & desktop.",
		Hint:            []string{"apt update && apt install -y <pkg>", "python3 · go · git · node"},
		URLAMD64:        "https://github.com/debuerreotype/docker-debian-artifacts/raw/dist-amd64/bookworm/slim/oci/blobs/rootfs.tar.gz",
		URLARM64:        "https://github.com/debuerreotype/docker-debian-artifacts/raw/dist-arm64v8/bookworm/slim/oci/blobs/rootfs.tar.gz",
		DevSetupCmd:     "apt-get -o APT::Sandbox::User=root update && DEBIAN_FRONTEND=noninteractive apt-get -o APT::Sandbox::User=root install -y --no-install-recommends ca-certificates curl git bash python3 python3-pip golang-go nodejs npm build-essential",
		DesktopSetupCmd: "apt-get -o APT::Sandbox::User=root update && DEBIAN_FRONTEND=noninteractive apt-get -o APT::Sandbox::User=root install -y --no-install-recommends xvfb openbox tint2 lxterminal pcmanfm mousepad xdotool xterm x11-xserver-utils fonts-dejavu-core",
		DesktopAppsCmd:  "DEBIAN_FRONTEND=noninteractive apt-get -o APT::Sandbox::User=root install -y --no-install-recommends chromium || (apt-get -o APT::Sandbox::User=root update && DEBIAN_FRONTEND=noninteractive apt-get -o APT::Sandbox::User=root install -y --no-install-recommends chromium) || DEBIAN_FRONTEND=noninteractive apt-get -o APT::Sandbox::User=root install -y --no-install-recommends firefox-esr",
	},
	{
		ID:              "fedora",
		Name:            "Fedora",
		Version:         "45",
		SizeMB:          70,
		Desc:            "Modern isolated Fedora Linux userland with dnf, Python, Go, Git, Node & desktop.",
		Hint:            []string{"dnf install -y <pkg>", "python3 · go · git · node"},
		URLAMD64:        "https://dl.fedoraproject.org/pub/fedora/linux/releases/45/Container/x86_64/images/Fedora-Container-Base-Generic-45-1.4.x86_64.oci.tar.xz",
		URLARM64:        "https://dl.fedoraproject.org/pub/fedora/linux/releases/45/Container/aarch64/images/Fedora-Container-Base-Generic-45-1.4.aarch64.oci.tar.xz",
		DevSetupCmd:     "dnf install -y python3 python3-pip golang git curl bash nodejs gcc make",
		DesktopSetupCmd: "dnf install -y xorg-x11-server-Xvfb openbox tint2 lxterminal pcmanfm mousepad xdotool xterm xsetroot dejavu-sans-fonts",
		DesktopAppsCmd:  "dnf install -y chromium || dnf install -y firefox",
	},
	{
		ID:              "arch",
		Name:            "Arch Linux",
		Version:         "Rolling",
		SizeMB:          150,
		Desc:            "Isolated rolling-release Arch Linux environment with pacman, Python, Go, Git, Node & desktop.",
		Hint:            []string{"pacman -Sy <pkg>", "python · go · git · node"},
		URLAMD64:        "https://geo.mirror.pkgbuild.com/iso/latest/archlinux-bootstrap-x86_64.tar.zst",
		URLARM64:        "http://os.archlinuxarm.org/os/ArchLinuxARM-aarch64-latest.tar.gz",
		DevSetupCmd:     "pacman -Sy --noconfirm --disable-sandbox python python-pip go git curl base-devel nodejs npm || pacman -Sy --noconfirm python python-pip go git curl base-devel nodejs npm",
		DesktopSetupCmd: "pacman -Sy --noconfirm --disable-sandbox xorg-server-xvfb openbox tint2 lxterminal pcmanfm mousepad xdotool xterm xorg-xsetroot ttf-dejavu || pacman -Sy --noconfirm xorg-server-xvfb openbox tint2 lxterminal pcmanfm mousepad xdotool xterm xorg-xsetroot ttf-dejavu",
		DesktopAppsCmd:  "pacman -S --noconfirm --needed --disable-sandbox chromium || pacman -S --noconfirm --needed chromium || pacman -S --noconfirm --needed firefox",
	},
}

func termFindDistroSpec(id string) *termDistroSpec {
	for i := range termDistroSpecs {
		if termDistroSpecs[i].ID == id {
			return &termDistroSpecs[i]
		}
	}
	return nil
}

func termDistroCatalog() []TermDistro {
	iso := termIsolator()
	out := []TermDistro{
		{
			ID:           "host",
			Name:         "This PC (Host Shell)",
			Version:      filepath.Base(termHostShell()),
			SizeMB:       0,
			Desc:         "Full direct shell on this computer — commands affect your PC immediately with zero approval prompts.",
			Hint:         []string{"Direct OS access", "Real interactive PTY", "Checkpoints & rollback"},
			BuiltIn:      true,
			Installed:    true,
			DevReady:     true,
			DesktopReady: false,
			Available:    true,
		},
	}
	for _, s := range termDistroSpecs {
		dir := termDistroDir(s.ID)
		_, okErr := os.Stat(filepath.Join(dir, ".argus_ok"))
		_, devErr := os.Stat(filepath.Join(dir, ".argus_dev_ok"))
		_, deskErr := os.Stat(filepath.Join(dir, ".argus_desktop_v2_ok"))
		out = append(out, TermDistro{
			ID:           s.ID,
			Name:         s.Name,
			Version:      s.Version,
			SizeMB:       s.SizeMB,
			Desc:         s.Desc,
			Hint:         s.Hint,
			BuiltIn:      false,
			Installed:    okErr == nil,
			DevReady:     devErr == nil,
			DesktopReady: deskErr == nil,
			Available:    iso != "" && (runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64"),
		})
	}
	return out
}

func (a *App) termDefaultCwd() string {
	if a != nil && a.prefs.Folder != "" {
		if st, err := os.Stat(a.prefs.Folder); err == nil && st.IsDir() {
			return a.prefs.Folder
		}
	}
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		return h
	}
	return "."
}

// termEmitHook lets tests watch terminal events (v0.23.1); nil in the app. It is read from PTY and browser
// goroutines that can outlive a test, so it is set and read atomically (setTermEmitHook, termEmitHookFn).
var termEmitHookP atomic.Pointer[func(name string, payload any)]

// setTermEmitHook installs f (nil removes it) and returns the hook it replaced.
func setTermEmitHook(f func(name string, payload any)) func(name string, payload any) {
	var old *func(name string, payload any)
	if f == nil {
		old = termEmitHookP.Swap(nil)
	} else {
		old = termEmitHookP.Swap(&f)
	}
	if old == nil {
		return nil
	}
	return *old
}

// termEmitHookFn is the installed hook, or nil.
func termEmitHookFn() func(name string, payload any) {
	if p := termEmitHookP.Load(); p != nil {
		return *p
	}
	return nil
}

func (a *App) termEmit(name string, payload any) {
	// 0.25.0: a bot's own computer: its desktop card belongs on the bot's thread, not the main chat.
	if name == "computer_use" {
		if m, ok := payload.(map[string]any); ok {
			if id, _ := m["instance_id"].(string); id != "" {
				if inst, ok := a.termReadInstanceMeta(id); ok && inst.Owner != "" {
					m["bot"], m["bot_name"] = inst.Owner, inst.OwnerName
				}
			}
		}
	}
	if h := termEmitHookFn(); h != nil {
		h(name, payload)
	}
	if a != nil && a.ctx != nil {
		wailsrt.EventsEmit(a.ctx, name, payload)
	}
}

func termDistroShell(rootfs string) string {
	for _, cand := range []string{"/bin/bash", "/usr/bin/bash", "/bin/sh", "/usr/bin/sh"} {
		if _, err := os.Stat(filepath.Join(rootfs, strings.TrimPrefix(cand, "/"))); err == nil {
			return cand
		}
	}
	return "/bin/sh"
}

// ---------- Lifecycle Watchdog & Helpers ----------

func (a *App) startTermWatchdog() {
	mgr := getTermMgr()
	if !mgr.watchdogOn.CompareAndSwap(false, true) {
		return
	}
	go func() {
		tk := time.NewTicker(termWatchdogInterval)
		defer tk.Stop()
		for {
			select {
			case <-tk.C:
				a.termWatchdogTick()
			}
		}
	}()
}

func (a *App) termWatchdogTick() {
	insts := a.TermInstances()
	now := time.Now()
	changed := false
	mgr := getTermMgr()

	for _, inst := range insts {
		// Never idle or freeze the workspace while computer-use is actively running on it or user took over.
		if a.termDesktopBusy(inst.ID) {
			continue
		}
		last := time.UnixMilli(inst.LastActiveAt)
		if inst.LastActiveAt == 0 {
			last = now
		}
		age := now.Sub(last)
		if inst.State == "running" && age >= termIdleThreshold {
			// Check if any foreground non-shell child is running inside PTY before idling.
			busy := false
			var boxCmd *exec.Cmd
			mgr.mu.Lock()
			if inst.TabID != "" {
				if ts, ok := mgr.tabs[inst.TabID]; ok && ts != nil {
					ts.mu.Lock()
					busy = ts.tab.Alive && termForegroundBusy(ts.ptmx, ts.pid)
					if ts.tab.Alive && termBoxOn() {
						boxCmd = ts.cmd
					}
					ts.mu.Unlock()
				}
			}
			mgr.mu.Unlock()
			if !busy && boxCmd != nil {
				busy = termBoxTabBusy(boxCmd) // macOS: the PTY only sees the container CLI
			}
			if !busy {
				if a.TermInstanceSetState(inst.ID, "idle").OK {
					changed = true
				}
			}
		} else if inst.State == "idle" && age >= termFreezeThreshold {
			if a.TermInstanceSetState(inst.ID, "frozen").OK {
				changed = true
			}
		}
	}
	if changed {
		a.termEmit("term_instances", a.TermInstances())
	}
	a.termBoxIdleTick()
}

func (a *App) termReadInstanceMeta(id string) (TermInstance, bool) {
	if id == "" || id == "host" || strings.Contains(id, "/") || strings.Contains(id, "..") {
		return TermInstance{}, false
	}
	b, err := os.ReadFile(filepath.Join(termInstanceDir(id), "meta.json"))
	if err != nil {
		return TermInstance{}, false
	}
	var inst TermInstance
	if json.Unmarshal(b, &inst) != nil || inst.ID == "" {
		return TermInstance{}, false
	}
	return inst, true
}

func (a *App) termWriteInstanceMeta(inst TermInstance) error {
	dir := termInstanceDir(inst.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(inst, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "meta.json"), b, 0o644)
}

func (a *App) termTouchInstance(id string) {
	if id == "" || id == "host" {
		return
	}
	mgr := getTermMgr()
	mgr.instMu.Lock()
	defer mgr.instMu.Unlock()
	inst, ok := a.termReadInstanceMeta(id)
	if !ok {
		return
	}
	inst.LastActiveAt = time.Now().UnixMilli()
	_ = a.termWriteInstanceMeta(inst)
}

func (a *App) termEnsureSeedInstance() {
	root := termInstancesRoot()
	ents, err := os.ReadDir(root)
	if err == nil {
		for _, e := range ents {
			if e.IsDir() {
				if _, ok := a.termReadInstanceMeta(e.Name()); ok {
					return
				}
			}
		}
	}
	// If base Alpine is already installed locally, seed a ready instance automatically.
	if _, err := os.Stat(filepath.Join(termDistroDir("alpine"), ".argus_ok")); err == nil {
		_, _ = a.termCreateInstanceLocked("alpine", "Alpine #1")
	}
}

// ---------- Instance Management & Workspace Routing ----------

func (a *App) TermInstances() []TermInstance {
	a.termEnsureSeedInstance()
	root := termInstancesRoot()
	ents, err := os.ReadDir(root)
	if err != nil {
		return []TermInstance{}
	}
	mgr := getTermMgr()
	out := make([]TermInstance, 0, len(ents))
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		inst, ok := a.termReadInstanceMeta(e.Name())
		if !ok {
			continue
		}
		rf := termInstanceRootfs(inst.ID)
		_, devErr := os.Stat(filepath.Join(rf, ".argus_dev_ok"))
		_, deskErr := os.Stat(filepath.Join(rf, ".argus_desktop_v2_ok"))
		inst.DevReady = devErr == nil
		inst.DesktopReady = deskErr == nil

		// Compute live state & RAM across PTY tab and Xvfb/Openbox desktop
		var ramKB int64
		var aliveTabID string
		var desktopLive bool
		mgr.mu.Lock()
		for _, id := range mgr.tabOrder {
			if ts, ok := mgr.tabs[id]; ok && ts != nil {
				ts.mu.Lock()
				if ts.tab.InstanceID == inst.ID && ts.tab.Alive {
					aliveTabID = ts.tab.ID
					ramKB += termProcessTreeRSSKB(ts.pid)
				}
				ts.mu.Unlock()
			}
		}
		if dp, ok := mgr.desktops[inst.ID]; ok && dp != nil {
			if dp.xvfbPID > 0 && dp.xvfbCmd != nil && dp.xvfbCmd.ProcessState == nil {
				desktopLive = true
				ramKB += termProcessTreeRSSKB(dp.xvfbPID)
			}
			if dp.wmPID > 0 && dp.wmCmd != nil && dp.wmCmd.ProcessState == nil {
				desktopLive = true
				ramKB += termProcessTreeRSSKB(dp.wmPID)
			}
			if dp.inputPID > 0 && dp.inputCmd != nil && dp.inputCmd.ProcessState == nil {
				ramKB += termProcessTreeRSSKB(dp.inputPID)
			}
		}
		mgr.mu.Unlock()

		inst.TabID = aliveTabID
		inst.DesktopRunning = desktopLive
		inst.RAMKB = ramKB
		if aliveTabID == "" && !desktopLive {
			if inst.State != "frozen" {
				inst.State = "stopped"
			}
			inst.RAMKB = 0
		} else if inst.State != "idle" {
			inst.State = "running"
		}
		out = append(out, inst)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt < out[j].CreatedAt })
	return out
}

func (a *App) TermInstanceCreate(distroID, name string) TermInstanceResp {
	if termIsolator() == "" {
		return TermInstanceResp{OK: false, Error: termNoIsolatorMsg()}
	}
	if termBoxOn() {
		if err := termBoxEnsure(context.Background()); err != nil {
			return TermInstanceResp{OK: false, Error: err.Error()}
		}
	}
	if distroID == "" || distroID == "host" {
		distroID = "alpine"
	}
	spec := termFindDistroSpec(distroID)
	if spec == nil {
		return TermInstanceResp{OK: false, Error: "Unknown distro: " + distroID}
	}

	// Ensure base distro + dev tools are installed first.
	baseDir := termDistroDir(distroID)
	if _, err := os.Stat(filepath.Join(baseDir, ".argus_ok")); err != nil {
		res := a.TermDistroInstall(distroID)
		if !res.OK {
			return TermInstanceResp{OK: false, Error: res.Error}
		}
	} else if _, err := os.Stat(filepath.Join(baseDir, ".argus_dev_ok")); err != nil {
		a.termDevSetupBg(distroID, "", baseDir, filepath.Join(baseDir, ".setup-tmp"), distroID, spec) // for later clones
	}

	mgr := getTermMgr()
	mgr.instMu.Lock()
	inst, err := a.termCreateInstanceLocked(distroID, name)
	mgr.instMu.Unlock()
	if err != nil {
		return TermInstanceResp{OK: false, Error: err.Error()}
	}
	if !inst.DevReady { // cloned before the base had its tools: this instance installs its own, in the background
		a.termDevSetupBg(distroID, inst.ID, termInstanceRootfs(inst.ID), termInstanceTmp(inst.ID), inst.ID, spec)
	}
	a.termEmit("term_instances", a.TermInstances())
	return TermInstanceResp{OK: true, Instance: &inst}
}

func (a *App) termCreateInstanceLocked(distroID, name string) (TermInstance, error) {
	spec := termFindDistroSpec(distroID)
	if spec == nil {
		return TermInstance{}, fmt.Errorf("unknown distro: %s", distroID)
	}
	baseDir := termDistroDir(distroID)
	if _, err := os.Stat(filepath.Join(baseDir, ".argus_ok")); err != nil {
		return TermInstance{}, fmt.Errorf("%s base rootfs not installed", spec.Name)
	}

	// Count existing instances for friendly default numbering and color selection.
	existingCount := 0
	if ents, err := os.ReadDir(termInstancesRoot()); err == nil {
		for _, e := range ents {
			if e.IsDir() {
				existingCount++
			}
		}
	}
	if strings.TrimSpace(name) == "" {
		short := strings.Split(spec.Name, " ")[0]
		name = fmt.Sprintf("%s #%d", short, existingCount+1)
	}
	id := fmt.Sprintf("%s-%d", distroID, termSeq.Add(1))
	instDir := termInstanceDir(id)
	rf := termInstanceRootfs(id)
	if err := os.MkdirAll(termInstanceTmp(id), 0o777); err != nil {
		return TermInstance{}, err
	}
	if err := os.MkdirAll(termInstanceFrozen(id), 0o755); err != nil {
		return TermInstance{}, err
	}

	// Clone base rootfs rapidly using reflink if available.
	cpCmd := hidecmd.Hide(exec.Command("cp", "-a", "--reflink=auto", baseDir, rf))
	if out, err := cpCmd.CombinedOutput(); err != nil {
		_ = termRemoveAll(instDir)
		return TermInstance{}, fmt.Errorf("clone rootfs failed: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	_ = os.MkdirAll(filepath.Join(rf, "root"), 0o755)
	_ = os.MkdirAll(filepath.Join(rf, "tmp"), 0o777)

	_, devErr := os.Stat(filepath.Join(rf, ".argus_dev_ok"))
	_, deskErr := os.Stat(filepath.Join(rf, ".argus_desktop_v2_ok"))
	now := time.Now().UnixMilli()
	inst := TermInstance{
		ID:           id,
		Name:         strings.TrimSpace(name),
		DistroID:     distroID,
		DistroName:   spec.Name,
		State:        "stopped",
		Accent:       termInstanceAccents[existingCount%len(termInstanceAccents)],
		DevReady:     devErr == nil,
		DesktopReady: deskErr == nil,
		CreatedAt:    now,
		LastActiveAt: now,
		SavedCwd:     "/root",
	}
	if err := a.termWriteInstanceMeta(inst); err != nil {
		_ = termRemoveAll(instDir)
		return TermInstance{}, err
	}
	return inst, nil
}

func (a *App) TermInstanceDelete(instanceID string) TermActionResp {
	if instanceID == "" || instanceID == "host" {
		return TermActionResp{OK: false, Error: "Cannot delete This PC host environment."}
	}
	// Stop any running PTY tabs for this instance.
	mgr := getTermMgr()
	var closeIDs []string
	mgr.mu.Lock()
	for _, id := range mgr.tabOrder {
		if ts, ok := mgr.tabs[id]; ok && ts != nil {
			ts.mu.Lock()
			if ts.tab.InstanceID == instanceID {
				closeIDs = append(closeIDs, id)
			}
			ts.mu.Unlock()
		}
	}
	mgr.mu.Unlock()
	for _, tid := range closeIDs {
		a.TermClose(tid)
	}
	a.TermDesktopStop(instanceID)

	termDevStop(termInstanceRootfs(instanceID))
	if err := termRemoveAll(termInstanceDir(instanceID)); err != nil {
		return TermActionResp{OK: false, Error: err.Error()}
	}
	if a != nil && a.prefs.Workspace == instanceID {
		a.TermSetWorkspace("host")
	}
	a.termEmit("term_instances", a.TermInstances())
	return TermActionResp{OK: true, Msg: "Deleted instance " + instanceID}
}

// TermInstanceSetState transitions an instance between "running", "idle" (~0% CPU paused processes),
// and "frozen" (snapshot state + scrollback + frame to disk, terminate all processes -> 0 MB RAM).
func (a *App) TermInstanceSetState(instanceID, targetState string) TermActionResp {
	inst, ok := a.termReadInstanceMeta(instanceID)
	if !ok {
		return TermActionResp{OK: false, Error: "Instance not found: " + instanceID}
	}
	mgr := getTermMgr()
	targetState = strings.ToLower(strings.TrimSpace(targetState))

	switch targetState {
	case "idle":
		// Pause desktop processes with SIGSTOP -> 0% CPU, keeps memory warm for instant SIGCONT wake.
		mgr.mu.Lock()
		dp := mgr.desktops[instanceID]
		if dp != nil {
			if dp.wmPID > 0 {
				termPauseTree(dp.wmPID)
			}
			if dp.inputPID > 0 {
				termPauseTree(dp.inputPID)
			}
			if dp.xvfbPID > 0 {
				termPauseTree(dp.xvfbPID)
			}
			termBoxSignalDesktop(dp, "STOP") // macOS: the processes themselves run in the Linux box
			dp.paused = true
		}
		mgr.mu.Unlock()

		mgr.instMu.Lock()
		inst.State = "idle"
		_ = a.termWriteInstanceMeta(inst)
		mgr.instMu.Unlock()
		a.termEmit("term_instances", a.TermInstances())
		return TermActionResp{OK: true, Msg: inst.Name + " is now idle"}

	case "frozen":
		// Save scrollback from active PTY tab + last desktop screenshot before killing processes -> 0 MB RAM!
		frozenDir := termInstanceFrozen(instanceID)
		_ = os.MkdirAll(frozenDir, 0o755)
		var scrollbackB64 string
		var tabIDToClose string
		var hadDesktop bool

		mgr.mu.Lock()
		for _, id := range mgr.tabOrder {
			if ts, ok := mgr.tabs[id]; ok && ts != nil {
				ts.mu.Lock()
				if ts.tab.InstanceID == instanceID {
					scrollbackB64 = base64.StdEncoding.EncodeToString(ts.history)
					tabIDToClose = id
				}
				ts.mu.Unlock()
				if tabIDToClose != "" {
					break
				}
			}
		}
		dp := mgr.desktops[instanceID]
		hadDesktop = dp != nil && dp.xvfbPID > 0
		mgr.mu.Unlock()

		if hadDesktop {
			// Wake briefly if paused so capture can read the latest visual state before freezing.
			if dp.paused {
				if dp.xvfbPID > 0 {
					termResumeTree(dp.xvfbPID)
				}
				if dp.wmPID > 0 {
					termResumeTree(dp.wmPID)
				}
				if dp.inputPID > 0 {
					termResumeTree(dp.inputPID)
				}
				termBoxSignalDesktop(dp, "CONT")
			}
			frame := a.TermDesktopFrame(instanceID)
			if frame.OK && frame.ImgB64 != "" {
				if raw, err := base64.StdEncoding.DecodeString(frame.ImgB64); err == nil {
					_ = os.WriteFile(filepath.Join(frozenDir, "last_frame.jpg"), raw, 0o644)
				}
			}
			a.TermDesktopStop(instanceID)
		}

		if scrollbackB64 != "" {
			_ = os.WriteFile(filepath.Join(frozenDir, "scrollback.b64"), []byte(scrollbackB64), 0o644)
		}
		if tabIDToClose != "" {
			// Close PTY backend process cleanly while leaving frozen scrollback saved.
			mgr.mu.Lock()
			ts := mgr.tabs[tabIDToClose]
			if ts != nil {
				ts.mu.Lock()
				cmd := ts.cmd
				ptmx := ts.ptmx
				ts.cmd = nil
				ts.ptmx = nil
				ts.pid = 0
				ts.tab.Alive = false
				ts.mu.Unlock()
				if ptmx != nil {
					_ = ptmx.Close()
				}
				termKillPTYProcess(cmd)
			}
			mgr.mu.Unlock()
			a.termEmit("term_exit", map[string]any{"tab_id": tabIDToClose, "exit_code": 0, "frozen": true})
		}

		_ = os.WriteFile(filepath.Join(frozenDir, "state.json"), []byte(fmt.Sprintf(`{"had_desktop":%v,"frozen_at":%d}`, hadDesktop, time.Now().UnixMilli())), 0o644)

		mgr.instMu.Lock()
		inst.State = "frozen"
		inst.DesktopRunning = false
		_ = a.termWriteInstanceMeta(inst)
		mgr.instMu.Unlock()
		a.termEmit("term_instances", a.TermInstances())
		return TermActionResp{OK: true, Msg: inst.Name + " frozen (0 MB RAM)"}

	case "running":
		res := a.termWakeInstance(instanceID)
		if res.OK {
			a.deskPrewarm(instanceID) // 0.24.3: started = its desktop starts too (desk_fast.go)
		}
		return res

	case "stopped", "stop":
		// v0.23.1: a real Stop: every shell tab and the desktop of this instance end, files stay. Opening a
		// terminal or the desktop starts it again.
		for _, ts := range a.termTabsFor(instanceID) {
			ts.mu.Lock()
			id := ts.tab.ID
			ts.mu.Unlock()
			a.TermClose(id)
		}
		a.TermDesktopStop(instanceID)
		mgr.instMu.Lock()
		if m, ok := a.termReadInstanceMeta(instanceID); ok {
			m.State = "stopped"
			m.DesktopRunning = false
			m.TabID = ""
			_ = a.termWriteInstanceMeta(m)
		}
		mgr.instMu.Unlock()
		a.termEmit("term_instances", a.TermInstances())
		return TermActionResp{OK: true, Msg: inst.Name + " stopped"}

	default:
		return TermActionResp{OK: false, Error: "Invalid state: " + targetState}
	}
}

func (a *App) termWakeInstance(instanceID string) TermActionResp {
	inst, ok := a.termReadInstanceMeta(instanceID)
	if !ok {
		return TermActionResp{OK: false, Error: "Instance not found: " + instanceID}
	}
	mgr := getTermMgr()
	if inst.State == "idle" {
		mgr.mu.Lock()
		if dp := mgr.desktops[instanceID]; dp != nil {
			if dp.xvfbPID > 0 {
				termResumeTree(dp.xvfbPID)
			}
			if dp.wmPID > 0 {
				termResumeTree(dp.wmPID)
			}
			if dp.inputPID > 0 {
				termResumeTree(dp.inputPID)
			}
			termBoxSignalDesktop(dp, "CONT")
			dp.paused = false
		}
		mgr.mu.Unlock()
	}

	// If freezing saved desktop state, optionally restart desktop if it was running.
	if inst.State == "frozen" {
		stateFile := filepath.Join(termInstanceFrozen(instanceID), "state.json")
		if b, err := os.ReadFile(stateFile); err == nil {
			var fs struct {
				HadDesktop bool `json:"had_desktop"`
			}
			if json.Unmarshal(b, &fs) == nil && fs.HadDesktop {
				_ = a.TermDesktopStart(instanceID)
			}
		}
	}

	mgr.instMu.Lock()
	inst.State = "running"
	inst.LastActiveAt = time.Now().UnixMilli()
	_ = a.termWriteInstanceMeta(inst)
	mgr.instMu.Unlock()
	a.termEmit("term_instances", a.TermInstances())
	return TermActionResp{OK: true, Msg: inst.Name + " is running"}
}

func (a *App) activeWorkspace() string {
	if a != nil && a.prefs.Workspace != "" && a.prefs.Workspace != "host" {
		if _, ok := a.termReadInstanceMeta(a.prefs.Workspace); ok {
			return a.prefs.Workspace
		}
	}
	return "host"
}

func (a *App) TermGetWorkspace() TermWorkspaceResp {
	ws := a.activeWorkspace()
	insts := a.TermInstances()
	resp := TermWorkspaceResp{
		Workspace:  ws,
		Name:       "This Computer",
		Instances:  insts,
		Distros:    termDistroCatalog(),
		CanIsolate: termIsolator() != "",
	}
	if a != nil {
		resp.Folder = a.prefs.Folder
	}
	if ws != "host" {
		for i := range insts {
			if insts[i].ID == ws {
				cp := insts[i]
				resp.Name = cp.Name
				resp.Instance = &cp
				break
			}
		}
	}
	return resp
}

func (a *App) TermSetWorkspace(workspaceID string) TermWorkspaceResp {
	if workspaceID == "" || workspaceID == "host" {
		workspaceID = "host"
	} else if _, ok := a.termReadInstanceMeta(workspaceID); !ok {
		workspaceID = "host"
	}
	if a != nil {
		a.setPrefs(func(pr *Prefs) { pr.Workspace = workspaceID })
	}
	resp := a.TermGetWorkspace()
	a.termEmit("workspace_changed", resp)
	a.deskPrewarm(workspaceID) // 0.24.3: its desktop is up before the first desktop action (desk_fast.go)
	return resp
}

// ---------- Container Command Runner for Instances & Dev Bootstrap ----------

func termBwrapBaseArgs(rootfs, tmpDir, hostname string) []string {
	args := []string{
		"--bind", rootfs, "/",
		"--bind", tmpDir, "/tmp",
		"--dev", "/dev",
		"--proc", "/proc",
		"--unshare-user",
		"--uid", "0",
		"--gid", "0",
		"--unshare-uts",
		"--hostname", hostname,
		"--clearenv",
		"--setenv", "HOME", "/root",
		"--setenv", "USER", "root",
		"--setenv", "LOGNAME", "root",
		"--setenv", "TERM", "xterm-256color",
		"--setenv", "COLORTERM", "truecolor",
		"--setenv", "LANG", "C.UTF-8",
		"--setenv", "PATH", "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
	}
	if termBoxOn() {
		// macOS: /tmp lives in the Linux box (Xvfb's framebuffer, X socket and FIFOs need a Linux filesystem).
		args[4] = termBoxTmpFor(tmpDir)
	}
	if _, err := os.Stat("/etc/resolv.conf"); err == nil {
		args = append(args, "--ro-bind", "/etc/resolv.conf", "/etc/resolv.conf")
	}
	return args
}

// termLiveCwd is the folder inside an instance's rootfs a command starts in: saved, or its nearest parent that still
// exists. The owner's screenshot (5 Dec 2026): an instance saved /root/.hermes/.hermes-clone-ofmGbi/tree, the clone was
// deleted, and every command failed in bwrap ("Can't chdir ... No such file or directory") before it ran; the model
// tried twelve cd variants. gone is the saved folder when it no longer exists, "" otherwise.
func termLiveCwd(rootfs, saved string) (cwd, gone string) {
	if saved == "" {
		return "/root", ""
	}
	p := path.Clean("/" + saved)
	for q := p; ; q = path.Dir(q) {
		if fi, err := os.Stat(filepath.Join(rootfs, filepath.FromSlash(q))); err == nil && fi.IsDir() {
			if q == p {
				return p, ""
			}
			return q, p
		}
		if q == "/" {
			return "/", p
		}
	}
}

func termRunInRootfs(ctx context.Context, rootfs, tmpDir, hostname, cwd, command string) (string, int, error) {
	if cwd == "" {
		cwd = "/root"
	}
	_ = os.MkdirAll(tmpDir, 0o777)
	_ = os.MkdirAll(filepath.Join(rootfs, "root"), 0o755)
	args := termBwrapBaseArgs(rootfs, tmpDir, hostname)
	args = append(args, "--die-with-parent", "--chdir", cwd, termDistroShell(rootfs), "-c", command)
	cmd := termSandboxCommand(ctx, false, args...)
	termKillTree(cmd)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	code := 0
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
	} else if err != nil {
		code = 1
	}
	return buf.String(), code, err
}

// termInstanceJobCmd (0.25.2) is a command line for this computer's shell that runs command inside the
// instance, in its saved folder, for a background job: a bot's server runs in its own computer, and
// job_log / job_stop and the Team view see it like any job. The instance shares this computer's network,
// so a server it starts on port 8080 is at http://localhost:8080 here.
func (a *App) termInstanceJobCmd(instanceID, command string) (string, error) {
	inst, ok := a.termReadInstanceMeta(instanceID)
	if !ok {
		return "", fmt.Errorf("instance not found: %s", instanceID)
	}
	if inst.State == "idle" || inst.State == "frozen" {
		_ = a.termWakeInstance(instanceID)
	}
	a.termTouchInstance(instanceID)
	rf := termInstanceRootfs(instanceID)
	tmp := termInstanceTmp(instanceID)
	_ = os.MkdirAll(tmp, 0o777)
	cwd, _ := termLiveCwd(rf, inst.SavedCwd)
	args := append(termBwrapBaseArgs(rf, tmp, instanceID), "--die-with-parent", "--chdir", cwd, termDistroShell(rf), "-c", command)
	quote := func(xs []string) string {
		q := make([]string, len(xs))
		for i, x := range xs {
			q[i] = "'" + strings.ReplaceAll(x, "'", `'"'"'`) + "'"
		}
		return strings.Join(q, " ")
	}
	if termBoxOn() {
		// macOS: the job runs in the Linux box. Stopping the job kills this shell's process group on the
		// Mac; the CLI's stdin then closes in the box, and the job there ends with it (termBoxJobArgs).
		// The loop holds stdin open until the job ends by itself.
		if err := termBoxEnsure(context.Background()); err != nil {
			return "", err
		}
		cli := quote(append([]string{termBoxRuntime()}, termBoxJobArgs(args)...))
		return `f=$(mktemp -u "${TMPDIR:-/tmp}/argusjob.XXXXXX"); ` +
			`(while [ ! -e "$f" ]; do sleep 1; done) | { ` + cli + `; rc=$?; : > "$f"; exit $rc; }; ` +
			`rc=$?; rm -f "$f"; exit $rc`, nil
	}
	return "exec " + quote(append([]string{"bwrap"}, args...)), nil
}

// termExecInstanceCommand executes a non-interactive shell command inside an isolated instance,
// waking it if idle/frozen and returning formatted output for run_shell / terminal_env.
func (a *App) termExecInstanceCommand(ctx context.Context, instanceID, command string, timeout time.Duration) (string, bool) {
	if instanceID == "" || instanceID == "host" {
		return "Error: not a Linux distro instance.", false
	}
	inst, ok := a.termReadInstanceMeta(instanceID)
	if !ok {
		return "Error: instance not found: " + instanceID, false
	}
	if inst.State == "idle" || inst.State == "frozen" {
		_ = a.termWakeInstance(instanceID)
	}
	a.termTouchInstance(instanceID)

	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Guarantee basic dev tools are present if running in an older base clone.
	rf := termInstanceRootfs(instanceID)
	if _, err := os.Stat(filepath.Join(rf, ".argus_dev_ok")); err != nil {
		// Installed in the background so the command runs now instead of waiting minutes on apt/apk.
		a.termDevSetupBg(inst.DistroID, instanceID, rf, termInstanceTmp(instanceID), instanceID, termFindDistroSpec(inst.DistroID))
	}

	cwd, gone := termLiveCwd(rf, inst.SavedCwd)
	if gone != "" { // the saved folder was deleted: run in the nearest folder that exists, and say so
		inst.SavedCwd = cwd
		_ = a.termWriteInstanceMeta(inst)
	}
	const mark = "__ARGUS_INST_CWD__"
	wrapped := command + "\n__ec=$?; printf '\\n" + mark + "%s\\n' \"$PWD\"; exit $__ec"
	out, code, err := termRunInRootfs(cctx, rf, termInstanceTmp(instanceID), instanceID, cwd, wrapped)
	if idx := strings.LastIndex(out, mark); idx >= 0 {
		line := out[idx+len(mark):]
		if nl := strings.IndexAny(line, "\r\n"); nl >= 0 {
			line = line[:nl]
		}
		newCwd := strings.TrimSpace(line)
		if newCwd != "" {
			inst.SavedCwd = newCwd
			_ = a.termWriteInstanceMeta(inst)
		}
		out = strings.TrimRight(out[:idx], "\r\n ")
	}

	// Mirror command + output into any open PTY tab for that instance so the user can watch!
	note := fmt.Sprintf("\r\n\x1b[36m[Argus] $ %s\x1b[0m\r\n%s", command, strings.ReplaceAll(out, "\n", "\r\n"))
	if !strings.HasSuffix(note, "\n") {
		note += "\r\n"
	}
	for _, ts := range a.termTabsFor(instanceID) {
		a.termWriteNote(ts, note)
	}

	if err != nil && code == 0 {
		code = 1
	}
	if gone != "" {
		out = fmt.Sprintf("[The folder %s no longer exists, so this ran in %s.]\n", gone, cwd) + out
	}
	return fmt.Sprintf("exit %d · instance %s (%s) · cwd %s\n%s", code, inst.Name, inst.DistroName, inst.SavedCwd, strings.TrimSpace(out)), true
}

// termTabsFor returns the live sessions of one instance ("" or "host" = the host tabs), in tab order.
func (a *App) termTabsFor(envID string) []*termSession {
	mgr := getTermMgr()
	mgr.mu.Lock()
	defer mgr.mu.Unlock()
	var out []*termSession
	for _, id := range mgr.tabOrder {
		ts := mgr.tabs[id]
		if ts == nil {
			continue
		}
		ts.mu.Lock()
		match := ts.tab.InstanceID == envID || ((envID == "" || envID == "host") && ts.tab.InstanceID == "")
		ts.mu.Unlock()
		if match {
			out = append(out, ts)
		}
	}
	return out
}

// ---------- Wails Bound Terminal PTY Methods ----------

func (a *App) TermInfo() TermInfoResp {
	a.startTermWatchdog()
	uName := "user"
	if u, err := user.Current(); err == nil && u.Username != "" {
		uName = u.Username
	}
	hName := "pc"
	if h, err := os.Hostname(); err == nil && h != "" {
		hName = h
	}
	insts := a.TermInstances()
	mgr := getTermMgr()
	mgr.mu.Lock()
	tabs := make([]TermTab, 0, len(mgr.tabOrder))
	for _, id := range mgr.tabOrder {
		if ts, ok := mgr.tabs[id]; ok {
			ts.mu.Lock()
			if ts.tab.EnvID == "host" && ts.tab.Alive {
				ts.tab.Cwd = termLiveHostCwd(ts.pid, ts.tab.Cwd)
			}
			tabs = append(tabs, ts.tab)
			ts.mu.Unlock()
		}
	}
	mgr.mu.Unlock()

	cwd := a.termDefaultCwd()
	if len(tabs) > 0 && tabs[0].EnvID == "host" {
		cwd = tabs[0].Cwd
	}

	return TermInfoResp{
		User:        uName,
		Host:        hName,
		Shell:       termHostShell(),
		OS:          runtime.GOOS,
		Arch:        runtime.GOARCH,
		DefaultCwd:  cwd,
		Isolator:    termIsolator(),
		Workspace:   a.activeWorkspace(),
		Distros:     termDistroCatalog(),
		Instances:   insts,
		Tabs:        tabs,
		Checkpoints: a.TermCheckpointList(cwd),
	}
}

// TermOpen spawns a real PTY interactive shell tab for "host" (This PC) or an isolated Linux instance/distro.
// For an instance it returns the instance's live tab when there is one (see TermOpenTab for a second tab).
func (a *App) TermOpen(envOrInstanceID, cwd string, cols, rows int) TermTab {
	return a.TermOpenTab(envOrInstanceID, cwd, cols, rows, false)
}

// TermOpenTab is TermOpen with fresh=true opening another shell even when the instance already has one
// (v0.23.1: several tabs per instance; each is its own bwrap shell on the same rootfs).
func (a *App) TermOpenTab(envOrInstanceID, cwd string, cols, rows int, fresh bool) TermTab {
	if envOrInstanceID == "" {
		envOrInstanceID = "host"
	}
	if cols < 20 {
		cols = 100
	}
	if rows < 5 {
		rows = 28
	}

	// Check if envOrInstanceID refers to an existing instance OR a distro ID.
	var inst *TermInstance
	if envOrInstanceID != "host" {
		if existing, ok := a.termReadInstanceMeta(envOrInstanceID); ok {
			inst = &existing
		} else if spec := termFindDistroSpec(envOrInstanceID); spec != nil {
			// Pick first existing instance for this distro, or create one automatically.
			for _, candidate := range a.TermInstances() {
				if candidate.DistroID == envOrInstanceID {
					cp := candidate
					inst = &cp
					break
				}
			}
			if inst == nil {
				res := a.TermInstanceCreate(envOrInstanceID, "")
				if res.OK && res.Instance != nil {
					inst = res.Instance
				}
			}
		}
	}

	// If reopening an instance that already has an open/frozen tab entry, reuse or clean replace it.
	mgr := getTermMgr()
	if inst != nil {
		if inst.State == "idle" || inst.State == "frozen" {
			_ = a.termWakeInstance(inst.ID)
		}
	}
	if inst != nil && !fresh {
		mgr.mu.Lock()
		for _, id := range mgr.tabOrder {
			if ts, ok := mgr.tabs[id]; ok && ts != nil {
				ts.mu.Lock()
				if ts.tab.InstanceID == inst.ID && ts.tab.Alive {
					tab := ts.tab
					ts.mu.Unlock()
					mgr.mu.Unlock()
					a.termTouchInstance(inst.ID)
					return tab
				}
				ts.mu.Unlock()
			}
		}
		mgr.mu.Unlock()
	}

	var cmd *exec.Cmd
	envName := "This PC"
	distroID := ""
	instanceID := ""
	shName := filepath.Base(termHostShell())
	tabCwd := cwd
	var preHistory []byte

	if envOrInstanceID == "host" || inst == nil {
		if envOrInstanceID != "host" && inst == nil {
			// Fallback to error tab if distro/instance couldn't be created.
			return TermTab{
				ID:      termNextID("term"),
				EnvID:   envOrInstanceID,
				EnvName: envOrInstanceID,
				Shell:   "sh",
				Alive:   false,
			}
		}
		if tabCwd == "" {
			tabCwd = a.termDefaultCwd()
		}
		if st, err := os.Stat(tabCwd); err != nil || !st.IsDir() {
			tabCwd = a.termDefaultCwd()
		}
		shPath := termHostShell()
		shName = filepath.Base(shPath)
		if shName == "bash" || shName == "zsh" || shName == "fish" {
			cmd = hidecmd.Hide(exec.Command(shPath, "-i"))
		} else {
			cmd = hidecmd.Hide(exec.Command(shPath))
		}
		cmd.Dir = tabCwd
		cmd.Env = append(os.Environ(),
			"TERM=xterm-256color",
			"COLORTERM=truecolor",
			"CLICOLOR=1",
		)
	} else {
		instanceID = inst.ID
		distroID = inst.DistroID
		envName = inst.Name
		rf := termInstanceRootfs(inst.ID)
		tmpDir := termInstanceTmp(inst.ID)
		_ = os.MkdirAll(filepath.Join(rf, "root"), 0o755)
		_ = os.MkdirAll(tmpDir, 0o777)

		tabCwd, _ = termLiveCwd(termInstanceRootfs(inst.ID), inst.SavedCwd)

		// Restore frozen scrollback banner if thawing from frozen state.
		sbPath := filepath.Join(termInstanceFrozen(inst.ID), "scrollback.b64")
		if b64, err := os.ReadFile(sbPath); err == nil && len(b64) > 0 {
			if dec, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b64))); err == nil {
				preHistory = append(dec, []byte("\r\n\x1b[36m[Argus] Resumed from frozen state\x1b[0m\r\n")...)
			}
			_ = os.Remove(sbPath)
		}

		inShell := termDistroShell(rf)
		shName = filepath.Base(inShell)
		ps1 := fmt.Sprintf("\\[\x1b[1;32m\\]root@%s\\[\x1b[0m\\]:\\[\x1b[1;34m\\]\\w\\[\x1b[0m\\]# ", inst.DistroID)

		args := termBwrapBaseArgs(rf, tmpDir, inst.ID)
		args = append(args,
			"--setenv", "DISPLAY", termDesktopDisplay(inst.ID),
			"--setenv", "PS1", ps1,
			"--chdir", tabCwd,
		)
		if shName == "bash" {
			args = append(args, inShell, "--norc", "-i")
		} else {
			args = append(args, inShell, "-i")
		}
		cmd = termSandboxCommand(nil, true, args...)
	}

	tab := TermTab{
		ID:         termNextID("term"),
		EnvID:      envOrInstanceID,
		DistroID:   distroID,
		EnvName:    envName,
		Shell:      shName,
		Cwd:        tabCwd,
		Alive:      false,
		InstanceID: instanceID,
	}
	if inst != nil && inst.Owner != "" {
		tab.Owner, tab.OwnerName, tab.OwnerColor = inst.Owner, inst.OwnerName, inst.OwnerColor
	}

	ts := &termSession{tab: tab, history: preHistory}
	ptmx, err := termStartPTY(cmd, cols, rows)
	if err != nil {
		errMsg := fmt.Sprintf("\r\n\x1b[31mFailed to start %s shell: %v\x1b[0m\r\n", envName, err)
		ts.history = append(ts.history, []byte(errMsg)...)
	} else {
		ts.cmd = cmd
		ts.ptmx = ptmx
		ts.pid = cmd.Process.Pid
		ts.tab.Alive = true
		go a.termReadLoop(ts)
	}

	mgr.mu.Lock()
	mgr.tabs[tab.ID] = ts
	mgr.tabOrder = append(mgr.tabOrder, tab.ID)
	mgr.mu.Unlock()

	if instanceID != "" {
		mgr.instMu.Lock()
		if m, ok := a.termReadInstanceMeta(instanceID); ok {
			m.State = "running"
			m.LastActiveAt = time.Now().UnixMilli()
			m.TabID = tab.ID
			_ = a.termWriteInstanceMeta(m)
		}
		mgr.instMu.Unlock()
		a.termEmit("term_instances", a.TermInstances())
	}

	return ts.tab
}

// termAppendOutputLocked records PTY output (history ring + pending batch) and arms one flush. ts.mu must be held.
func (a *App) termAppendOutputLocked(ts *termSession, chunk []byte) (flushNow bool) {
	ts.history = append(ts.history, chunk...)
	if len(ts.history) > termHistoryMax {
		// v0.23.1: copy the tail into a fresh slice so the ring does not keep the whole old backing array alive.
		ts.history = append([]byte(nil), ts.history[len(ts.history)-termHistoryMax:]...)
	}
	ts.seq += int64(len(chunk))
	ts.pending = append(ts.pending, chunk...)
	if len(ts.pending) >= termFlushMax {
		return true
	}
	if !ts.flushArmed {
		ts.flushArmed = true
		time.AfterFunc(termFlushEvery, func() { a.termFlush(ts) })
	}
	return false
}

// termFlush emits everything pending for a tab as one term_pty event tagged with the running byte count.
func (a *App) termFlush(ts *termSession) {
	ts.mu.Lock()
	ts.flushArmed = false
	if len(ts.pending) == 0 {
		ts.mu.Unlock()
		return
	}
	data := ts.pending
	ts.pending = nil
	seq := ts.seq
	tabID := ts.tab.ID
	instID := ts.tab.InstanceID
	touch := instID != "" && time.Since(ts.lastTouch) >= termTouchEvery
	if touch {
		ts.lastTouch = time.Now()
	}
	// Emit under ts.mu so two flushes of one tab can never reorder.
	a.termEmit("term_pty", map[string]any{
		"tab_id":   tabID,
		"data_b64": base64.StdEncoding.EncodeToString(data),
		"seq":      seq,
	})
	ts.mu.Unlock()
	if touch {
		a.termTouchInstance(instID) // v0.23.1: was a meta.json read+write on every 4 KB read
	}
}

// termWriteNote appends text that did not come from the PTY (Argus mirror lines, exit notices) and flushes it.
func (a *App) termWriteNote(ts *termSession, note string) {
	ts.mu.Lock()
	a.termAppendOutputLocked(ts, []byte(note))
	ts.mu.Unlock()
	a.termFlush(ts)
}

func (a *App) termReadLoop(ts *termSession) {
	buf := make([]byte, termReadBuf)
	for {
		ts.mu.Lock()
		ptmx := ts.ptmx
		ts.mu.Unlock()
		if ptmx == nil {
			break
		}
		n, err := ptmx.Read(buf)
		if n > 0 {
			ts.mu.Lock()
			now := a.termAppendOutputLocked(ts, buf[:n]) // appended by copy, buf is reused
			ts.mu.Unlock()
			if now {
				a.termFlush(ts)
			}
		}
		if err != nil {
			break
		}
	}
	a.termFlush(ts)

	exitCode := 0
	if ts.cmd != nil {
		if werr := ts.cmd.Wait(); werr != nil {
			if ee, ok := werr.(*exec.ExitError); ok {
				exitCode = ee.ExitCode()
			} else {
				exitCode = 1
			}
		}
	}

	ts.mu.Lock()
	if ts.ptmx != nil {
		_ = ts.ptmx.Close()
		ts.ptmx = nil
	}
	wasFrozen := !ts.tab.Alive && ts.pid == 0
	ts.tab.Alive = false
	tabID := ts.tab.ID
	instID := ts.tab.InstanceID
	ts.mu.Unlock()

	if !wasFrozen {
		a.termWriteNote(ts, fmt.Sprintf("\r\n\x1b[90m[Process exited with code %d]\x1b[0m\r\n", exitCode))
		a.termEmit("term_exit", map[string]any{
			"tab_id":    tabID,
			"exit_code": exitCode,
		})
		if instID != "" {
			a.termEmit("term_instances", a.TermInstances()) // v0.23.1: the picker shows "stopped" at once
		}
	}
}

func (a *App) TermSnapshot(tabID string) TermSnapshotResp {
	mgr := getTermMgr()
	mgr.mu.Lock()
	ts, ok := mgr.tabs[tabID]
	mgr.mu.Unlock()
	if !ok {
		return TermSnapshotResp{TabID: tabID}
	}
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.tab.EnvID == "host" && ts.tab.Alive {
		ts.tab.Cwd = termLiveHostCwd(ts.pid, ts.tab.Cwd)
	}
	return TermSnapshotResp{
		TabID:   tabID,
		DataB64: base64.StdEncoding.EncodeToString(ts.history),
		Alive:   ts.tab.Alive,
		Cwd:     ts.tab.Cwd,
		Seq:     ts.seq,
	}
}

func (a *App) TermInput(tabID, data string, autoCheckpoint bool) bool {
	if data == "" {
		return true
	}
	mgr := getTermMgr()
	mgr.mu.Lock()
	ts, ok := mgr.tabs[tabID]
	mgr.mu.Unlock()
	if !ok {
		return false
	}

	ts.inMu.Lock()
	defer ts.inMu.Unlock()

	ts.mu.Lock()
	instID := ts.tab.InstanceID
	alive := ts.tab.Alive
	// v0.23.1: keystrokes used to read and rewrite meta.json each time; now at most once per termTouchEvery.
	check := instID != "" && time.Since(ts.lastWake) >= termTouchEvery
	if check {
		ts.lastWake = time.Now()
		ts.lastTouch = ts.lastWake
	}
	ts.mu.Unlock()

	// Automatically wake an idle or frozen instance when the user types into it.
	if check {
		a.termTouchInstance(instID)
		if inst, ok := a.termReadInstanceMeta(instID); ok && (inst.State == "idle" || inst.State == "frozen") {
			_ = a.termWakeInstance(instID)
		}
	}

	ts.mu.Lock()
	ptmx := ts.ptmx
	alive = ts.tab.Alive
	pid := ts.pid
	envID := ts.tab.EnvID
	cwd := ts.tab.Cwd
	if envID == "host" && alive {
		cwd = termLiveHostCwd(pid, cwd)
		ts.tab.Cwd = cwd
	}
	busy := termForegroundBusy(ptmx, pid)

	var triggerCmd string
	if !busy {
		triggerCmd = termTrackInput(ts, data, autoCheckpoint)
		if instID != "" {
			triggerCmd = "" // checkpoints target host workspace folders
		}
	} else {
		ts.lineBuf = ts.lineBuf[:0]
	}
	ts.mu.Unlock()

	if !alive || ptmx == nil {
		return false
	}
	if triggerCmd != "" {
		lbl := triggerCmd
		if len(lbl) > 54 {
			lbl = lbl[:54] + "…"
		}
		_, _ = a.termCreateCheckpoint(cwd, "Before: "+lbl, triggerCmd, "auto")
	}

	_, err := ptmx.Write([]byte(data))
	return err == nil
}

func (a *App) TermResize(tabID string, cols, rows int) bool {
	mgr := getTermMgr()
	mgr.mu.Lock()
	ts, ok := mgr.tabs[tabID]
	mgr.mu.Unlock()
	if !ok {
		return false
	}
	ts.mu.Lock()
	ptmx := ts.ptmx
	ts.mu.Unlock()
	if ptmx == nil {
		return false
	}
	return termResizePTY(ptmx, cols, rows) == nil
}

func (a *App) TermClose(tabID string) bool {
	mgr := getTermMgr()
	mgr.mu.Lock()
	ts, ok := mgr.tabs[tabID]
	if ok {
		delete(mgr.tabs, tabID)
		for i, id := range mgr.tabOrder {
			if id == tabID {
				mgr.tabOrder = append(mgr.tabOrder[:i], mgr.tabOrder[i+1:]...)
				break
			}
		}
	}
	mgr.mu.Unlock()
	if ok && ts != nil {
		ts.mu.Lock()
		cmd := ts.cmd
		ptmx := ts.ptmx
		instID := ts.tab.InstanceID
		ts.tab.Alive = false
		ts.mu.Unlock()
		if ptmx != nil {
			_ = ptmx.Close()
		}
		termKillPTYProcess(cmd)
		if instID != "" {
			a.termEmit("term_instances", a.TermInstances())
		}
	}
	return ok
}

func (a *App) TermTabCwd(tabID string) string {
	mgr := getTermMgr()
	mgr.mu.Lock()
	ts, ok := mgr.tabs[tabID]
	mgr.mu.Unlock()
	if !ok {
		return a.termDefaultCwd()
	}
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.tab.EnvID == "host" && ts.tab.Alive {
		ts.tab.Cwd = termLiveHostCwd(ts.pid, ts.tab.Cwd)
	}
	return ts.tab.Cwd
}

// ---------- Downloadable Linux Distro Installer + Base Dev Tools ----------

func (a *App) TermDistroInstall(id string) TermActionResp {
	if termIsolator() == "" {
		return TermActionResp{OK: false, Error: termNoIsolatorMsg()}
	}
	if termBoxOn() {
		if err := termBoxEnsure(context.Background()); err != nil {
			return TermActionResp{OK: false, Error: err.Error()}
		}
	}
	spec := termFindDistroSpec(id)
	if spec == nil {
		return TermActionResp{OK: false, Error: "Unknown Linux environment: " + id}
	}

	url := spec.URLAMD64
	if runtime.GOARCH == "arm64" {
		url = spec.URLARM64
	}
	if url == "" {
		return TermActionResp{OK: false, Error: "No rootfs image available for " + runtime.GOARCH}
	}

	mgr := getTermMgr()
	mgr.dlMu.Lock()
	if mgr.dlBusy[id] {
		mgr.dlMu.Unlock()
		return TermActionResp{OK: false, Error: spec.Name + " is already downloading."}
	}
	mgr.dlBusy[id] = true
	mgr.dlMu.Unlock()
	defer func() {
		mgr.dlMu.Lock()
		delete(mgr.dlBusy, id)
		mgr.dlMu.Unlock()
	}()

	emitProg := func(status string, pct int, done bool, errStr string) {
		a.termEmit("term_dl", map[string]any{
			"id":      id,
			"status":  status,
			"percent": pct,
			"done":    done,
			"error":   errStr,
		})
	}

	// Starting every distro at once froze the app (Dec 2026): ten downloads and ten unpacks fought for the disk
	// and network together. Two run at a time; the rest wait their turn and say so.
	release, _ := termTakeSlot(context.Background(), termInstallSlots, func() {
		emitProg("Waiting for another download to finish…", 1, false, "")
	})
	defer release()

	emitProg("Downloading "+spec.Name+"…", 2, false, "")
	if err := os.MkdirAll(termLinuxRoot(), 0o755); err != nil {
		emitProg("", 0, true, err.Error())
		return TermActionResp{OK: false, Error: err.Error()}
	}

	tmpArchive := filepath.Join(termLinuxRoot(), id+".download")
	defer os.Remove(tmpArchive)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		emitProg("", 0, true, err.Error())
		return TermActionResp{OK: false, Error: err.Error()}
	}
	req.Header.Set("User-Agent", "Argus-Desktop/1.0")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		emitProg("", 0, true, err.Error())
		return TermActionResp{OK: false, Error: "Download failed: " + err.Error()}
	}
	defer resp.Body.Close()
	// A pinned point release that the mirror has since replaced (Ubuntu 24.04.2 → 24.04.5) 404s: take the newest file
	// of the same name in the same folder instead (Dec 2026).
	if resp.StatusCode == http.StatusNotFound {
		if alt := termNewestSibling(ctx, url); alt != "" && alt != url {
			resp.Body.Close()
			if r2, err2 := termGet(ctx, alt); err2 == nil {
				resp = r2
				defer resp.Body.Close()
			}
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := fmt.Sprintf("Download returned HTTP %d", resp.StatusCode)
		emitProg("", 0, true, msg)
		return TermActionResp{OK: false, Error: msg}
	}

	outF, err := os.Create(tmpArchive)
	if err != nil {
		emitProg("", 0, true, err.Error())
		return TermActionResp{OK: false, Error: err.Error()}
	}
	total := resp.ContentLength
	var downloaded int64
	buf := make([]byte, 32*1024)
	lastTick := time.Now()
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := outF.Write(buf[:n]); werr != nil {
				outF.Close()
				emitProg("", 0, true, werr.Error())
				return TermActionResp{OK: false, Error: werr.Error()}
			}
			downloaded += int64(n)
			if time.Since(lastTick) > 160*time.Millisecond {
				lastTick = time.Now()
				pct := 30
				if total > 0 {
					pct = int(float64(downloaded) / float64(total) * 58)
					if pct < 2 {
						pct = 2
					}
					if pct > 58 {
						pct = 58
					}
				}
				emitProg(fmt.Sprintf("Downloading %s (%.1f MB)…", spec.Name, float64(downloaded)/1048576), pct, false, "")
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			outF.Close()
			emitProg("", 0, true, rerr.Error())
			return TermActionResp{OK: false, Error: rerr.Error()}
		}
	}
	outF.Close()

	emitProg("Unpacking "+spec.Name+" rootfs…", 65, false, "")
	destDir := termDistroDir(id)
	_ = termRemoveAll(destDir)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		emitProg("", 0, true, err.Error())
		return TermActionResp{OK: false, Error: err.Error()}
	}

	var unpackErr error
	switch {
	case strings.HasSuffix(url, ".tar.gz"):
		unpackErr = termExtractTarGz(tmpArchive, destDir)
	case strings.HasSuffix(url, ".tar.zst") || strings.HasSuffix(url, ".tar.xz"):
		unpackErr = termExtractViaTar(tmpArchive, destDir)
	default:
		unpackErr = termExtractViaTar(tmpArchive, destDir)
	}
	if unpackErr != nil {
		_ = termRemoveAll(destDir)
		emitProg("", 0, true, unpackErr.Error())
		return TermActionResp{OK: false, Error: "Unpack failed: " + unpackErr.Error()}
	}

	// An OCI image layout (Fedora's container base) holds the rootfs as a layer: unpack it in place.
	if isOCI, oerr := termUnpackOCI(destDir); isOCI && oerr != nil {
		_ = termRemoveAll(destDir)
		emitProg("", 0, true, oerr.Error())
		return TermActionResp{OK: false, Error: "Unpack failed: " + oerr.Error()}
	}

	// Unwrap single top-level directory (e.g. root.x86_64/ in Arch bootstrap).
	if ents, err := os.ReadDir(destDir); err == nil && len(ents) == 1 && ents[0].IsDir() {
		sub := filepath.Join(destDir, ents[0].Name())
		if _, err := os.Stat(filepath.Join(sub, "etc")); err == nil {
			subEnts, _ := os.ReadDir(sub)
			for _, se := range subEnts {
				_ = os.Rename(filepath.Join(sub, se.Name()), filepath.Join(destDir, se.Name()))
			}
			_ = os.Remove(sub)
		}
	}

	_ = os.MkdirAll(filepath.Join(destDir, "root"), 0o755)
	_ = os.MkdirAll(filepath.Join(destDir, "tmp"), 0o777)
	_ = os.WriteFile(filepath.Join(destDir, ".argus_ok"), []byte(time.Now().Format(time.RFC3339)), 0o644)

	// The rootfs is usable now: open it straight away and add the dev tools (python3, go, git, node, build tools)
	// in the background. A terminal works meanwhile; the tools appear as they land.
	emitProg(spec.Name+" ready", 100, true, "")
	if spec.DevSetupCmd != "" {
		a.termDevSetupBg(id, "", destDir, filepath.Join(destDir, ".setup-tmp"), id, spec)
		return TermActionResp{OK: true, Msg: spec.Name + " is ready. Python, Go, Git and Node are installing in the background."}
	}
	return TermActionResp{OK: true, Msg: spec.Name + " is ready."}
}

// termDevSetupBg installs a distro's dev tools into rootfs on its own goroutine, once per rootfs at a time, and
// reports on "term_dev" ({id, instance_id, status, done, error}). The terminal stays usable throughout.
func (a *App) termDevSetupBg(distroID, instanceID, rootfs, tmpDir, runID string, spec *termDistroSpec) {
	if spec == nil || spec.DevSetupCmd == "" {
		return
	}
	if _, err := os.Stat(filepath.Join(rootfs, ".argus_dev_ok")); err == nil {
		return
	}
	mgr := getTermMgr()
	mgr.devMu.Lock()
	if _, busy := mgr.devRuns[rootfs]; busy {
		mgr.devMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	mgr.devRuns[rootfs] = cancel
	mgr.devMu.Unlock()

	emit := func(status string, done bool, errStr string) {
		a.termEmit("term_dev", map[string]any{"id": distroID, "instance_id": instanceID, "status": status, "done": done, "error": errStr})
	}
	emit("Installing Python, Go, Git and Node in the background…", false, "")
	go func() {
		defer func() {
			cancel()
			mgr.devMu.Lock()
			delete(mgr.devRuns, rootfs)
			mgr.devMu.Unlock()
		}()
		// Package installs run two at a time too: ten package managers at once starved the app.
		release, werr := termTakeSlot(ctx, termDevSlots, func() { emit("Waiting for another install to finish…", false, "") })
		if werr != nil {
			return // removed while waiting
		}
		defer release()
		ctx, stop := context.WithTimeout(ctx, 15*time.Minute)
		defer stop()
		_ = os.MkdirAll(tmpDir, 0o777)
		out, code, err := termRunPkg(ctx, rootfs, tmpDir, runID, termDevCmd(spec.DevSetupCmd, instanceID != ""), nil)
		if instanceID == "" {
			_ = termRemoveAll(tmpDir)
		}
		if ctx.Err() == context.Canceled {
			return // removed while installing
		}
		if err != nil || code != 0 {
			msg := strings.TrimSpace(out)
			if err != nil {
				msg = err.Error()
			}
			emit("", true, "Dev tools didn't install ("+termShortErr(msg)+"). The terminal works; they'll retry next time.")
			return
		}
		_ = os.WriteFile(filepath.Join(rootfs, ".argus_dev_ok"), []byte(time.Now().Format(time.RFC3339)), 0o644)
		if instanceID != "" {
			if inst, ok := a.termReadInstanceMeta(instanceID); ok {
				inst.DevReady = true
				_ = a.termWriteInstanceMeta(inst)
			}
		}
		emit("Python, Go, Git and Node ready", true, "")
		a.termEmit("term_instances", a.TermInstances())
	}()
}

// termInstallSlots and termDevSlots cap how many distro downloads and dev tools installs run at once.
var (
	termInstallSlots = make(chan struct{}, 2)
	termDevSlots     = make(chan struct{}, 2)
)

// termTakeSlot takes a place in slots, calling onWait once first when it has to wait for one. It returns the
// release func, or ctx's error when ctx ends while waiting.
func termTakeSlot(ctx context.Context, slots chan struct{}, onWait func()) (func(), error) {
	select {
	case slots <- struct{}{}:
	default:
		if onWait != nil {
			onWait()
		}
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			return func() {}, ctx.Err()
		}
	}
	var once sync.Once
	return func() { once.Do(func() { <-slots }) }, nil
}

// termDevCmd is the dev tools command for a run. An instance cloned while its base was still installing can
// carry that install's leftovers (an unfinished dpkg run, pacman's lock file), so its own run clears them first.
func termDevCmd(cmd string, clone bool) string {
	if !clone {
		return cmd
	}
	switch {
	case strings.Contains(cmd, "apt-get"):
		return "rm -f /var/lib/dpkg/lock /var/lib/dpkg/lock-frontend /var/lib/apt/lists/lock /var/cache/apt/archives/lock; dpkg --configure -a >/dev/null 2>&1; " + cmd
	case strings.Contains(cmd, "pacman"):
		return "rm -f /var/lib/pacman/db.lck; " + cmd
	case strings.Contains(cmd, "apk "):
		return "rm -f /lib/apk/db/lock; " + cmd
	}
	return cmd
}

// termDevStop cancels a background dev tools install into rootfs (before it is removed).
func termDevStop(rootfs string) {
	mgr := getTermMgr()
	mgr.devMu.Lock()
	if c, ok := mgr.devRuns[rootfs]; ok {
		c()
	}
	mgr.devMu.Unlock()
}

func (a *App) TermDistroEnsureDevTools(id string) TermActionResp {
	spec := termFindDistroSpec(id)
	if spec == nil {
		return TermActionResp{OK: false, Error: "Unknown distro: " + id}
	}
	dir := termDistroDir(id)
	if _, err := os.Stat(filepath.Join(dir, ".argus_ok")); err != nil {
		return TermActionResp{OK: false, Error: spec.Name + " is not installed."}
	}
	if _, err := os.Stat(filepath.Join(dir, ".argus_dev_ok")); err == nil {
		return TermActionResp{OK: true, Msg: "Dev tools already installed."}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	tmpDir := filepath.Join(dir, ".setup-tmp")
	defer os.RemoveAll(tmpDir)
	out, code, err := termRunPkg(ctx, dir, tmpDir, id, spec.DevSetupCmd, nil)
	if err != nil || code != 0 {
		return TermActionResp{OK: false, Error: fmt.Sprintf("Dev tools install failed (%d): %s", code, strings.TrimSpace(out))}
	}
	_ = os.WriteFile(filepath.Join(dir, ".argus_dev_ok"), []byte(time.Now().Format(time.RFC3339)), 0o644)
	return TermActionResp{OK: true, Msg: "Dev tools installed for " + spec.Name}
}

func (a *App) TermDistroUninstall(id string) TermActionResp {
	if id == "" || id == "host" {
		return TermActionResp{OK: false, Error: "Cannot remove built-in host shell."}
	}
	termDevStop(termDistroDir(id))
	if err := termRemoveAll(termDistroDir(id)); err != nil {
		return TermActionResp{OK: false, Error: err.Error()}
	}
	return TermActionResp{OK: true, Msg: "Removed " + id}
}

func termExtractTarGz(archivePath, destDir string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	cleanDest := filepath.Clean(destDir)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(filepath.Clean(hdr.Name), "/")
		if rel == "" || rel == "." || strings.HasPrefix(rel, "..") {
			continue
		}
		target := filepath.Join(cleanDest, rel)
		if !strings.HasPrefix(target, cleanDest+string(filepath.Separator)) && target != cleanDest {
			continue
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			_ = os.MkdirAll(target, 0o755)
		case tar.TypeReg, tar.TypeRegA:
			_ = os.MkdirAll(filepath.Dir(target), 0o755)
			mode := os.FileMode(hdr.Mode) & 0o777
			if mode == 0 {
				mode = 0o644
			}
			wf, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode|0o600)
			if err != nil {
				continue
			}
			_, _ = io.Copy(wf, tr)
			_ = wf.Close()
			_ = os.Chmod(target, mode)
		case tar.TypeSymlink:
			_ = os.MkdirAll(filepath.Dir(target), 0o755)
			_ = os.Remove(target)
			_ = os.Symlink(hdr.Linkname, target)
		case tar.TypeLink:
			linkTarget := filepath.Join(cleanDest, strings.TrimPrefix(filepath.Clean(hdr.Linkname), "/"))
			_ = os.MkdirAll(filepath.Dir(target), 0o755)
			_ = os.Remove(target)
			_ = os.Link(linkTarget, target)
		}
	}
	return nil
}

// termExtractViaTar unpacks .tar.xz / .tar.zst with the system tar. Some rootfs tarballs (Arch's bootstrap) hold
// read-only directories such as etc/ca-certificates/extracted/cadir (0555): unpacked as a normal user, tar made the
// directory read-only first and then could not write the files inside it ("Cannot create symlink: Permission
// denied"). GNU tar's --delay-directory-restore sets directory modes only at the end; afterwards every directory is
// made writable by its owner, so dnf/pacman inside the instance and Remove can change it.
func termExtractViaTar(archivePath, destDir string) error {
	args := []string{"--no-same-owner", "--no-same-permissions"}
	if termGNUTar() {
		args = append(args, "--delay-directory-restore")
	}
	args = append(args, "-xf", archivePath, "-C", destDir)
	cmd := hidecmd.Hide(exec.Command("tar", args...))
	out, err := cmd.CombinedOutput()
	termOwnerWritable(destDir)
	if err != nil {
		return fmt.Errorf("%v: %s", err, termShortErr(string(out)))
	}
	return nil
}

var termGNUTarOnce = sync.OnceValue(func() bool {
	out, err := hidecmd.Hide(exec.Command("tar", "--version")).Output()
	return err == nil && strings.Contains(string(out), "GNU tar")
})

func termGNUTar() bool { return termGNUTarOnce() }

// termRemoveAll removes a rootfs tree. Distro images ship read-only directories (Arch's root is 0555, its /dev
// too), and os.RemoveAll can't empty those: a failed install then left a half tree behind, and the next try
// failed on it ("Cannot create symlink to 'usr/bin': File exists"). It makes every directory writable first.
func termRemoveAll(p string) error {
	if err := os.RemoveAll(p); err == nil {
		return nil
	}
	termOwnerWritable(p)
	return os.RemoveAll(p)
}

// termOwnerWritable gives the owner write and search on every directory under root (never follows symlinks).
func termOwnerWritable(root string) {
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d == nil || !d.IsDir() {
			return nil
		}
		if info, ierr := d.Info(); ierr == nil && info.Mode().Perm()&0o700 != 0o700 {
			_ = os.Chmod(p, info.Mode().Perm()|0o700)
		}
		return nil
	})
}

// termShortErr keeps an unpack error readable: tar can print thousands of lines, and the install card showed them all.
func termShortErr(out string) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) > 3 {
		return strings.Join(lines[:3], "\n") + fmt.Sprintf("\n(and %d more lines)", len(lines)-3)
	}
	return strings.Join(lines, "\n")
}

// termUnpackOCI turns an unpacked OCI image layout (oci-layout, index.json, blobs/; Fedora ships its container base
// this way) into a plain rootfs in dir: it reads the first manifest and applies its layers in order, honouring
// whiteouts. It reports false when dir is not an OCI layout.
func termUnpackOCI(dir string) (bool, error) {
	if _, err := os.Stat(filepath.Join(dir, "oci-layout")); err != nil {
		return false, nil
	}
	blob := func(digest string) string {
		algo, hex, _ := strings.Cut(digest, ":")
		return filepath.Join(dir, "blobs", algo, hex)
	}
	var index struct {
		Manifests []struct {
			Digest string `json:"digest"`
		} `json:"manifests"`
	}
	raw, err := os.ReadFile(filepath.Join(dir, "index.json"))
	if err != nil {
		return true, err
	}
	if err := json.Unmarshal(raw, &index); err != nil || len(index.Manifests) == 0 {
		return true, fmt.Errorf("OCI image has no manifest")
	}
	var manifest struct {
		Layers []struct {
			MediaType string `json:"mediaType"`
			Digest    string `json:"digest"`
		} `json:"layers"`
	}
	if raw, err = os.ReadFile(blob(index.Manifests[0].Digest)); err != nil {
		return true, err
	}
	if err := json.Unmarshal(raw, &manifest); err != nil || len(manifest.Layers) == 0 {
		return true, fmt.Errorf("OCI manifest has no layers")
	}
	rootfs := filepath.Join(dir, ".oci-rootfs")
	_ = termRemoveAll(rootfs)
	if err := os.MkdirAll(rootfs, 0o755); err != nil {
		return true, err
	}
	for _, l := range manifest.Layers {
		var lerr error
		if strings.HasSuffix(l.MediaType, "+gzip") || strings.HasSuffix(l.MediaType, ".gzip") {
			lerr = termExtractTarGz(blob(l.Digest), rootfs)
		} else {
			lerr = termExtractViaTar(blob(l.Digest), rootfs)
		}
		if lerr != nil {
			return true, lerr
		}
		termApplyWhiteouts(rootfs)
	}
	// The layout's own files go; the rootfs takes their place.
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if e.Name() != ".oci-rootfs" {
			_ = os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
	ents, _ = os.ReadDir(rootfs)
	for _, e := range ents {
		if err := os.Rename(filepath.Join(rootfs, e.Name()), filepath.Join(dir, e.Name())); err != nil {
			return true, err
		}
	}
	return true, os.Remove(rootfs)
}

// termApplyWhiteouts removes what an OCI layer deleted: ".wh.name" hides name, ".wh..wh..opq" empties its directory
// of earlier layers' files. With one layer (Fedora) there are none; later layers of other images need it.
func termApplyWhiteouts(root string) {
	var marks []string
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && d != nil && strings.HasPrefix(d.Name(), ".wh.") {
			marks = append(marks, p)
		}
		return nil
	})
	for _, m := range marks {
		name := filepath.Base(m)
		if name == ".wh..wh..opq" {
			_ = os.Remove(m)
			continue
		}
		_ = os.RemoveAll(filepath.Join(filepath.Dir(m), strings.TrimPrefix(name, ".wh.")))
		_ = os.Remove(m)
	}
}

// ---------- Checkpoints & Rollback ----------

// termTrackInput follows what the user types well enough to know the command line Enter runs, and
// returns it when it should get a checkpoint first. Escape sequences (arrows, function keys) are
// skipped; text between a bracketed paste's ESC[200~ and ESC[201~ is part of the line, newlines
// included, since the shell only runs it on the Enter after the paste. Call with ts.mu held.
func termTrackInput(ts *termSession, data string, autoCheckpoint bool) string {
	trigger := ""
	for _, r := range data {
		switch {
		case r == '\x1b':
			ts.inEscSeq = true
			ts.escBuf = ts.escBuf[:0]
		case ts.inEscSeq:
			if len(ts.escBuf) < 16 {
				ts.escBuf = append(ts.escBuf, r)
			}
			if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || r == '~' {
				ts.inEscSeq = false
				switch string(ts.escBuf) {
				case "[200~":
					ts.inPaste = true
				case "[201~":
					ts.inPaste = false
				}
			}
		case ts.inPaste && (r == '\r' || r == '\n'):
			if len(ts.lineBuf) > 0 && len(ts.lineBuf) < 4096 {
				ts.lineBuf = append(ts.lineBuf, ';', ' ')
			}
		case r == '\r' || r == '\n':
			line := strings.TrimSpace(strings.TrimRight(strings.TrimSpace(string(ts.lineBuf)), ";"))
			ts.lineBuf = ts.lineBuf[:0]
			if autoCheckpoint && line != "" && termLooksMutating(line) {
				trigger = line
			}
		case r == '\x7f' || r == '\b':
			if len(ts.lineBuf) > 0 {
				ts.lineBuf = ts.lineBuf[:len(ts.lineBuf)-1]
			}
		case r == '\x03' || r == '\x15' || r == '\x04':
			ts.lineBuf = ts.lineBuf[:0]
			ts.inPaste = false
		case r == '\t':
			if len(ts.lineBuf) < 4096 {
				ts.lineBuf = append(ts.lineBuf, ' ')
			}
		case r >= 32 && r != 127:
			if len(ts.lineBuf) < 4096 {
				ts.lineBuf = append(ts.lineBuf, r)
			}
		}
	}
	return trigger
}

func termLooksMutating(cmd string) bool {
	low := " " + strings.ToLower(strings.TrimSpace(cmd)) + " "
	if strings.Contains(low, " >") || strings.Contains(low, ">>") || strings.Contains(low, "tee ") {
		return true
	}
	tokens := []string{
		" rm ", " mv ", " cp ", " mkdir ", " rmdir ", " touch ", " truncate ", " chmod ", " chown ",
		" ln ", " sed ", " perl ", " patch ", " dd ", " tar ", " unzip ", " zip ",
		" git checkout", " git reset", " git clean", " git apply", " git revert", " git rm", " git mv",
		" npm ", " pnpm ", " yarn ", " bun ", " pip ", " uv ", " cargo ", " go generate", " make ",
		" pacman ", " yay ", " apt ", " apk ", " dnf ",
	}
	for _, tk := range tokens {
		if strings.Contains(low, tk) {
			return true
		}
	}
	return false
}

var termSkipDirs = map[string]bool{
	".git": true, "node_modules": true, ".venv": true, "venv": true, "__pycache__": true,
	"target": true, "dist": true, "build": true, ".cache": true, ".argus": true, ".cargo": true,
	".local": true, ".npm": true, ".bun": true,
}

const (
	termMaxCheckpointFiles     = 4000
	termMaxCheckpointTotalSize = 64 * 1024 * 1024
	termMaxCheckpointsKept     = 40
	termMaxCheckpointsPerDir   = 5                 // Dec 2026: the newest five per folder
	termMaxCheckpointsBytes    = 512 * 1024 * 1024 // and half a gigabyte in all
)

func (a *App) TermCheckpointCreate(dirOrTab, label string) TermCheckpoint {
	dir := dirOrTab
	if strings.HasPrefix(dirOrTab, "term-") {
		dir = a.TermTabCwd(dirOrTab)
	}
	if dir == "" {
		dir = a.termDefaultCwd()
	}
	if label == "" {
		label = "Manual checkpoint"
	}
	cp, err := a.termCreateCheckpoint(dir, label, "", "manual")
	if err != nil {
		return TermCheckpoint{Label: "Error: " + err.Error()}
	}
	return cp
}

func (a *App) termCreateCheckpoint(dir, label, command, kind string) (TermCheckpoint, error) {
	cp, _, err := a.termSnapshot(dir, label, command, kind)
	return cp, err
}

// termMaxManifest bounds the list of files a checkpoint remembers. A folder with more than this is checkpointed
// without a manifest, and rolling back to it removes only files changed after it was taken.
const termMaxManifest = 200000

// termSnapshot copies dir into a new checkpoint and returns it with the set of files it copied (relative paths).
// Every regular file it walks past is listed in the manifest, whether or not it was copied, so a rollback never
// mistakes a file that was simply too big to copy for one created afterwards.
func (a *App) termSnapshot(dir, label, command, kind string) (TermCheckpoint, map[string]bool, error) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return TermCheckpoint{}, nil, err
	}
	if st, err := os.Stat(absDir); err != nil || !st.IsDir() {
		return TermCheckpoint{}, nil, fmt.Errorf("directory not found: %s", absDir)
	}

	id := termNextID("cp")
	cpDir := filepath.Join(termCheckpointsRoot(), id)
	snapDir := filepath.Join(cpDir, "files")
	if err := os.MkdirAll(snapDir, 0o755); err != nil {
		return TermCheckpoint{}, nil, err
	}

	var count, notSaved int
	var totalBytes int64
	copied := map[string]bool{}
	var seen []string
	manifestOK := true
	full := false
	homeDir, _ := os.UserHomeDir()
	shallowOnly := absDir == homeDir || absDir == "/"

	walkErr := filepath.WalkDir(absDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || path == absDir {
			return nil
		}
		rel, err := filepath.Rel(absDir, path)
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if termSkipDirs[name] || (shallowOnly && strings.HasPrefix(name, ".")) {
				return filepath.SkipDir
			}
			if shallowOnly && strings.Contains(rel, string(filepath.Separator)) {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}
		if manifestOK {
			if len(seen) >= termMaxManifest {
				manifestOK, seen = false, nil
			} else {
				seen = append(seen, rel)
			}
		}
		if full || info.Size() > 8*1024*1024 || count >= termMaxCheckpointFiles || totalBytes+info.Size() > termMaxCheckpointTotalSize {
			if count >= termMaxCheckpointFiles || totalBytes+info.Size() > termMaxCheckpointTotalSize {
				full = true
			}
			notSaved++
			if !manifestOK {
				return filepath.SkipAll // nothing left to copy or remember
			}
			return nil
		}
		dst := filepath.Join(snapDir, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			notSaved++
			return nil
		}
		if err := copyFileSimple(path, dst, info.Mode().Perm()); err == nil {
			count++
			totalBytes += info.Size()
			copied[rel] = true
		} else {
			notSaved++
		}
		return nil
	})
	if walkErr != nil {
		_ = termRemoveAll(cpDir)
		return TermCheckpoint{}, nil, walkErr
	}

	gitHead := ""
	if out, err := hidecmd.Hide(exec.Command("git", "-C", absDir, "rev-parse", "--short", "HEAD")).Output(); err == nil {
		gitHead = strings.TrimSpace(string(out))
	}

	cp := TermCheckpoint{
		ID:        id,
		Dir:       absDir,
		Label:     label,
		Command:   command,
		Kind:      kind,
		CreatedAt: time.Now().UnixMilli(),
		FileCount: count,
		SizeBytes: totalBytes,
		GitHead:   gitHead,
		NotSaved:  notSaved,
	}
	if manifestOK {
		if err := os.WriteFile(filepath.Join(cpDir, "seen.txt"), []byte(strings.Join(seen, "\n")), 0o644); err == nil {
			cp.Manifest = true
		}
	}
	metaBytes, _ := json.MarshalIndent(cp, "", "  ")
	if err := os.WriteFile(filepath.Join(cpDir, "meta.json"), metaBytes, 0o644); err != nil {
		_ = termRemoveAll(cpDir)
		return TermCheckpoint{}, nil, err
	}

	termPruneCheckpoints()
	a.termEmit("term_checkpoints", map[string]any{"dir": absDir})
	return cp, copied, nil
}

// termCheckpointID is a checkpoint id as termNextID makes them: one plain path element, so it can't name a
// folder outside the checkpoints root.
func termCheckpointID(id string) bool {
	return id != "" && id != "." && id != ".." && !strings.ContainsAny(id, `/\:`) && filepath.Base(id) == id
}

func (a *App) TermCheckpointList(dirOrTab string) []TermCheckpoint {
	filterDir := ""
	if strings.HasPrefix(dirOrTab, "term-") {
		filterDir = a.TermTabCwd(dirOrTab)
	} else if dirOrTab != "" {
		if abs, err := filepath.Abs(dirOrTab); err == nil {
			filterDir = abs
		}
	}
	root := termCheckpointsRoot()
	ents, err := os.ReadDir(root)
	if err != nil {
		return []TermCheckpoint{}
	}
	out := make([]TermCheckpoint, 0, len(ents))
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(root, e.Name(), "meta.json"))
		if err != nil {
			continue
		}
		var cp TermCheckpoint
		if json.Unmarshal(b, &cp) != nil || cp.ID == "" {
			continue
		}
		if filterDir != "" && cp.Dir != filterDir {
			continue
		}
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	return out
}

func (a *App) TermCheckpointRollback(id string) TermRollbackResp {
	if !termCheckpointID(id) {
		return TermRollbackResp{OK: false, Error: "Checkpoint not found: " + id}
	}
	cpDir := filepath.Join(termCheckpointsRoot(), id)
	metaBytes, err := os.ReadFile(filepath.Join(cpDir, "meta.json"))
	if err != nil {
		return TermRollbackResp{OK: false, Error: "Checkpoint not found: " + id}
	}
	var cp TermCheckpoint
	if err := json.Unmarshal(metaBytes, &cp); err != nil || cp.Dir == "" || !filepath.IsAbs(cp.Dir) {
		return TermRollbackResp{OK: false, Error: "Corrupted checkpoint metadata."}
	}
	var seen map[string]bool
	if cp.Manifest {
		b, err := os.ReadFile(filepath.Join(cpDir, "seen.txt"))
		if err != nil {
			return TermRollbackResp{OK: false, Error: "Corrupted checkpoint: its file list is missing."}
		}
		seen = map[string]bool{}
		for _, rel := range strings.Split(string(b), "\n") {
			if rel != "" {
				seen[rel] = true
			}
		}
	}

	// The safety checkpoint is what makes a rollback undoable. A newer file it couldn't copy (too big, over the
	// cap) is left in place rather than removed for good.
	safety, backed, serr := a.termSnapshot(cp.Dir, "Before rollback to: "+cp.Label, "", "pre-rollback")
	if serr != nil {
		backed = map[string]bool{}
	}

	snapDir := filepath.Join(cpDir, "files")
	snapFiles := map[string]bool{}
	var restored, removed, kept int

	_ = filepath.WalkDir(snapDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(snapDir, path)
		if err != nil {
			return nil
		}
		snapFiles[rel] = true
		dst := filepath.Join(cp.Dir, rel)
		_ = os.MkdirAll(filepath.Dir(dst), 0o755)
		mode := os.FileMode(0o644)
		if info, err := d.Info(); err == nil {
			mode = info.Mode().Perm()
		}
		if err := copyFileSimple(path, dst, mode); err == nil {
			restored++
		}
		return nil
	})

	homeDir, _ := os.UserHomeDir()
	shallowOnly := cp.Dir == homeDir || cp.Dir == "/"
	since := time.UnixMilli(cp.CreatedAt)
	var toRemove []string
	_ = filepath.WalkDir(cp.Dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || path == cp.Dir {
			return nil
		}
		rel, err := filepath.Rel(cp.Dir, path)
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if termSkipDirs[name] || (shallowOnly && strings.HasPrefix(name, ".")) {
				return filepath.SkipDir
			}
			if shallowOnly && strings.Contains(rel, string(filepath.Separator)) {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 || snapFiles[rel] {
			return nil
		}
		if !termRollbackRemoves(rel, d, seen, since) {
			return nil
		}
		if !backed[rel] {
			kept++
			return nil
		}
		toRemove = append(toRemove, path)
		return nil
	})
	for _, p := range toRemove {
		if os.Remove(p) == nil {
			removed++
		}
	}

	a.termEmit("term_checkpoints", map[string]any{"dir": cp.Dir})
	return TermRollbackResp{
		OK:            true,
		RestoredFiles: restored,
		RemovedFiles:  removed,
		KeptFiles:     kept,
		SafetyID:      safety.ID,
	}
}

// termRollbackRemoves: a file the checkpoint didn't copy goes only if it wasn't there when the checkpoint was
// taken. With a manifest that is exact; an older checkpoint without one removes only files modified after it.
func termRollbackRemoves(rel string, d os.DirEntry, seen map[string]bool, since time.Time) bool {
	if seen != nil {
		return !seen[rel]
	}
	info, err := d.Info()
	return err == nil && info.ModTime().After(since)
}

func (a *App) TermCheckpointDelete(id string) bool {
	if id == "" || strings.Contains(id, "/") || strings.Contains(id, "..") {
		return false
	}
	return termRemoveAll(filepath.Join(termCheckpointsRoot(), id)) == nil
}

// termPruneCheckpoints keeps the checkpoint folder small (Dec 2026: one machine had 924 MB of them):
// the newest termMaxCheckpointsPerDir per folder, at most termMaxCheckpointsKept in all, and no more than
// termMaxCheckpointsBytes together. Newest first always wins; the one just taken is never removed.
func termPruneCheckpoints() { termPruneCheckpointsKeep(termMaxCheckpointsPerDir) }

// termPruneCheckpointsKeep prunes with a per-folder limit and returns the bytes and checkpoints it freed.
func termPruneCheckpointsKeep(perDir int) (freed int64, removed int) {
	root := termCheckpointsRoot()
	ents, err := os.ReadDir(root)
	if err != nil {
		return 0, 0
	}
	type item struct {
		path, dir string
		at, size  int64
	}
	var all []item
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		p := filepath.Join(root, e.Name())
		b, err := os.ReadFile(filepath.Join(p, "meta.json"))
		if err != nil {
			continue
		}
		var cp TermCheckpoint
		if json.Unmarshal(b, &cp) == nil {
			all = append(all, item{path: p, dir: cp.Dir, at: cp.CreatedAt, size: cp.SizeBytes})
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].at > all[j].at })
	if perDir < 1 {
		perDir = 1
	}
	perCount := map[string]int{}
	var total int64
	kept := 0
	for i, it := range all {
		perCount[it.dir]++
		keep := i == 0 || (perCount[it.dir] <= perDir && kept < termMaxCheckpointsKept && total+it.size <= termMaxCheckpointsBytes)
		if keep {
			kept++
			total += it.size
			continue
		}
		if termRemoveAll(it.path) == nil {
			freed += it.size
			removed++
		}
	}
	return freed, removed
}

func copyFileSimple(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if mode == 0 {
		mode = 0o644
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode|0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	cerr := out.Close()
	if err != nil {
		return err
	}
	if cerr != nil {
		return cerr
	}
	_ = os.Chmod(dst, mode)
	return nil
}

func termGet(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Argus-Desktop/1.0")
	return http.DefaultClient.Do(req)
}

var termDigits = regexp.MustCompile(`\d+`)

// termNewestSibling reads the folder listing of a file URL that 404'd and returns the URL of the newest file whose
// name differs only in its numbers (ubuntu-base-24.04.2-base-arm64.tar.gz → ubuntu-base-24.04.5-base-arm64.tar.gz).
// "" when the folder has none or can't be read.
func termNewestSibling(ctx context.Context, fileURL string) string {
	i := strings.LastIndex(fileURL, "/")
	if i < 0 {
		return ""
	}
	dir, name := fileURL[:i+1], fileURL[i+1:]
	resp, err := termGet(ctx, dir)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return ""
	}
	return termPickNewest(name, string(body), dir)
}

// termPickNewest finds, in a folder listing, the newest file named like name with other numbers.
func termPickNewest(name, listing, dir string) string {
	parts := termDigits.Split(name, -1)
	for k, p := range parts {
		parts[k] = regexp.QuoteMeta(p)
	}
	re, err := regexp.Compile(strings.Join(parts, `\d+`))
	if err != nil {
		return ""
	}
	best := ""
	var bestNums []int
	seen := map[string]bool{}
	for _, m := range re.FindAllString(listing, -1) {
		if seen[m] {
			continue
		}
		seen[m] = true
		var nums []int
		for _, d := range termDigits.FindAllString(m, -1) {
			n, _ := strconv.Atoi(d)
			nums = append(nums, n)
		}
		if best == "" || termNumsLess(bestNums, nums) {
			best, bestNums = m, nums
		}
	}
	if best == "" {
		return ""
	}
	return dir + best
}

func termNumsLess(a, b []int) bool {
	for k := 0; k < len(a) && k < len(b); k++ {
		if a[k] != b[k] {
			return a[k] < b[k]
		}
	}
	return len(a) < len(b)
}
