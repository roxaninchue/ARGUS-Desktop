package main

// Isolated Per-Instance Visual Desktop & Computer Use (term_desktop.go).
//
// SECURITY / ISOLATION BOUNDARY:
//   - Only downloaded Linux distro instances ("debian-1", "debian-2", etc.) can run a visual desktop
//     or accept computer-use mouse/keyboard actions.
//   - "host" ("This Computer") is ALWAYS hard-rejected by every desktop & computer-use endpoint.
//   - Each instance launches its own Xvfb (:31..:98, 1280x720x24, -fbdir /tmp) + Openbox + tint2 +
//     lxterminal/pcmanfm/mousepad inside its own isolated bwrap namespace with a private /tmp directory.
//
// PERFORMANCE & RELIABILITY:
//   - Frame capture reads Xvfb's memory-mapped /tmp/Xvfb_screen0 XWD framebuffer directly in Go (~3ms,
//     zero subprocess spawn, hash-deduplicated), falling back to scrot only if Xvfb_screen0 is absent.
//   - Mouse/keyboard input flows through one persistent `xdotool -` stdin pipe per desktop (<2ms FIFO).
//   - GUI apps launched via `open_app` go through `/tmp/.argus_launch` inside the persistent desktop
//     container so they remain alive after the trigger returns.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"image"
	"image/jpeg"
	"io"
	"math/bits"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	termDesktopW          = 1280
	termDesktopH          = 720
	termDesktopStampFile  = ".argus_desktop_v2_ok"
	termDesktopLaunchFifo = ".argus_launch"
	termDesktopStreamTick = 80 * time.Millisecond
	termDesktopNudgeWait  = 25 * time.Millisecond
	// v0.23.1: the stream backs off while the screen is still: 80 ms while it changes, 250 ms after ~1 s
	// without a change, 1 s after ~6 s. Any input (nudge) or change snaps it back to 80 ms.
	termDesktopStreamMid  = 250 * time.Millisecond
	termDesktopStreamSlow = 1000 * time.Millisecond
	termDesktopStreamQ    = 70 // stream JPEG quality; screenshots for the agent stay at 78
	termDesktopShotQ      = 78
	termDesktopStatsEvery = 3 * time.Second
)

type TermDesktopFrameResp struct {
	OK         bool   `json:"ok"`
	InstanceID string `json:"instance_id"`
	Name       string `json:"name,omitempty"`
	DistroID   string `json:"distro_id,omitempty"`
	Accent     string `json:"accent,omitempty"`
	ImgB64     string `json:"img_b64,omitempty"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	State      string `json:"state"` // running | idle | frozen | stopped
	RAMKB      int64  `json:"ram_kb"`
	TakenOver  bool   `json:"taken_over"`
	Changed    bool   `json:"changed,omitempty"`
	Error      string `json:"error,omitempty"`
}

type TermDesktopInputReq struct {
	Action  string `json:"action"` // click | double_click | right_click | mousedown | mouseup | move | drag | type | key | scroll | open_app | screenshot
	X       int    `json:"x,omitempty"`
	Y       int    `json:"y,omitempty"`
	ToX     int    `json:"to_x,omitempty"`
	ToY     int    `json:"to_y,omitempty"`
	Text    string `json:"text,omitempty"`
	Key     string `json:"key,omitempty"`
	Delta   int    `json:"delta,omitempty"`
	App     string `json:"app,omitempty"`
	NoFrame bool   `json:"no_frame,omitempty"`
}

// Computer-use control state per instance (watch-only by default, Take over pauses Argus cleanly).
var (
	cuStateMu sync.Mutex
	cuTaken   = map[string]bool{}
	cuWaitCh  = map[string]chan struct{}{}
	cuActive  = map[string]int64{} // instanceID -> last computer-use timestamp ms
)

func (a *App) termDesktopBusy(instanceID string) bool {
	cuStateMu.Lock()
	defer cuStateMu.Unlock()
	if cuTaken[instanceID] {
		return true
	}
	if ts := cuActive[instanceID]; ts > 0 && time.Since(time.UnixMilli(ts)) < 60*time.Second {
		return true
	}
	return false
}

func (a *App) termDesktopRejectHost(instanceID string) error {
	// This Computer is refused first, whatever the OS, so the reason never reads as "install bwrap".
	if strings.TrimSpace(instanceID) == "" || instanceID == "host" {
		return fmt.Errorf("computer use and virtual desktop control are only permitted on isolated Linux distro instances, never on This Computer")
	}
	if termIsolator() == "" {
		return fmt.Errorf("%s", termNoIsolatorMsg())
	}
	if _, ok := a.termReadInstanceMeta(instanceID); !ok {
		return fmt.Errorf("Linux distro instance not found: %s", instanceID)
	}
	return nil
}

// termEnsureDesktopStack installs Xvfb + Openbox + tint2 + lxterminal + pcmanfm + mousepad + xdotool if missing.
func (a *App) termEnsureDesktopStack(ctx context.Context, inst TermInstance) error {
	rf := termInstanceRootfs(inst.ID)
	if _, err := os.Stat(filepath.Join(rf, termDesktopStampFile)); err == nil {
		return nil
	}
	spec := termFindDistroSpec(inst.DistroID)
	if spec == nil || spec.DesktopSetupCmd == "" {
		return fmt.Errorf("%s has no desktop: only Debian computers do. Make a new computer (it will be Debian) for a desktop", inst.Name)
	}
	busy := func() {
		a.termEmitBoot(inst.ID, "packages", 10, "Waiting for the Python, Go, Git and Node install to finish")
	}
	out, code, err := termRunPkg(ctx, rf, termInstanceTmp(inst.ID), inst.ID, spec.DesktopSetupCmd, busy)
	if err != nil || code != 0 {
		return fmt.Errorf("failed installing visual desktop packages (%d): %s", code, strings.TrimSpace(out))
	}
	_ = os.WriteFile(filepath.Join(rf, termDesktopStampFile), []byte(time.Now().Format(time.RFC3339)), 0o644)
	// 0.24.3: the browser comes with the desktop (desk_fast.go), so open_url never waits on an install.
	// A failed app install never fails the desktop; open_url tries again when it needs the browser.
	a.termEmitBoot(inst.ID, "packages", 35, "Adding a web browser (first time only)")
	_ = a.deskEnsureApps(ctx, inst)
	return nil
}

func termDistroBgHex(accent string) string {
	switch strings.ToUpper(accent) {
	case "#3ECF8E":
		return "#142E24"
	case "#60A5FA":
		return "#15253C"
	case "#C084FC":
		return "#261B3A"
	case "#F59E0B":
		return "#2E2313"
	case "#EC4899":
		return "#301827"
	case "#22D3EE":
		return "#132B34"
	default:
		return "#172030"
	}
}

func termPickFreeDisplay() string {
	// Avoid collisions with host Xwayland/X11 and any running instance desktop (including abstract Unix sockets in /proc/net/unix).
	used := map[string]bool{}
	mgr := getTermMgr()
	mgr.mu.Lock()
	for _, dp := range mgr.desktops {
		if dp != nil && dp.display != "" {
			used[dp.display] = true
		}
	}
	mgr.mu.Unlock()
	procUnix, _ := os.ReadFile("/proc/net/unix")
	procStr := string(procUnix)
	for n := 31; n < 99; n++ {
		d := fmt.Sprintf(":%d", n)
		if used[d] {
			continue
		}
		sock := fmt.Sprintf("/tmp/.X11-unix/X%d", n)
		if _, err := os.Stat(sock); err == nil {
			continue
		}
		if strings.Contains(procStr, sock) {
			continue
		}
		return d
	}
	return ":42"
}

func termDesktopDisplay(instanceID string) string {
	mgr := getTermMgr()
	mgr.mu.Lock()
	defer mgr.mu.Unlock()
	if dp := mgr.desktops[instanceID]; dp != nil && dp.display != "" {
		return dp.display
	}
	return ":31"
}

// ---------- Openbox, tint2 & LXTerminal Configuration ----------

// termWriteDesktopConfigs writes the Openbox, tint2 and lxterminal configs. It reports whether rc.xml changed,
// so a desktop that is already up can be told to reload it (v0.24.1: older desktops had no title-button bindings).
func termWriteDesktopConfigs(rf string, inst TermInstance) bool {
	cfgRoot := filepath.Join(rf, "root", ".config")
	obDir := filepath.Join(cfgRoot, "openbox")
	t2Dir := filepath.Join(cfgRoot, "tint2")
	lxDir := filepath.Join(cfgRoot, "lxterminal")
	_ = os.MkdirAll(obDir, 0o755)
	_ = os.MkdirAll(t2Dir, 0o755)
	_ = os.MkdirAll(lxDir, 0o755)

	// Openbox config: clean single desktop, click-to-focus, Alt+Tab, Alt+F4, resize/close controls.
	rcXML := `<?xml version="1.0" encoding="UTF-8"?>
<openbox_config xmlns="http://openbox.org/3.4/rc">
  <resistance><strength>8</strength><screen_edge_strength>16</screen_edge_strength></resistance>
  <focus>
    <focusNew>yes</focusNew>
    <followMouse>no</followMouse>
    <raiseOnFocus>yes</raiseOnFocus>
  </focus>
  <placement>
    <policy>Smart</policy>
    <center>yes</center>
    <monitor>Primary</monitor>
  </placement>
  <theme>
    <name>Onyx</name>
    <titleLayout>LIMC</titleLayout>
    <keepBorder>yes</keepBorder>
    <animateIconify>no</animateIconify>
  </theme>
  <desktops>
    <number>1</number>
    <firstdesk>1</firstdesk>
    <popupTime>0</popupTime>
  </desktops>
  <resize>
    <drawContents>yes</drawContents>
    <popupShow>Nonpixel</popupShow>
  </resize>
  <margins>
    <top>0</top><bottom>36</bottom><left>0</left><right>0</right>
  </margins>
  <keyboard>
    <keybind key="A-F4"><action name="Close"/></keybind>
    <keybind key="A-Tab"><action name="NextWindow"/></keybind>
  </keyboard>
  <mouse>
    <context name="Frame">
      <mousebind button="A-Left" action="Drag"><action name="Move"/></mousebind>
      <mousebind button="A-Right" action="Drag"><action name="Resize"/></mousebind>
    </context>
    <context name="Titlebar">
      <mousebind button="Left" action="Drag"><action name="Move"/></mousebind>
      <mousebind button="Left" action="DoubleClick"><action name="ToggleMaximize"/></mousebind>
      <mousebind button="Left" action="Press"><action name="Focus"/><action name="Raise"/></mousebind>
    </context>
    <!-- v0.24.1: title buttons and borders had no bindings, so X, maximize and minimize did nothing. -->
    <context name="Close">
      <mousebind button="Left" action="Press"><action name="Focus"/><action name="Raise"/></mousebind>
      <mousebind button="Left" action="Click"><action name="Close"/></mousebind>
    </context>
    <context name="Maximize">
      <mousebind button="Left" action="Press"><action name="Focus"/><action name="Raise"/></mousebind>
      <mousebind button="Left" action="Click"><action name="ToggleMaximize"/></mousebind>
    </context>
    <context name="Iconify">
      <mousebind button="Left" action="Press"><action name="Focus"/><action name="Raise"/></mousebind>
      <mousebind button="Left" action="Click"><action name="Iconify"/></mousebind>
    </context>
    <context name="Top"><mousebind button="Left" action="Drag"><action name="Resize"><edge>top</edge></action></mousebind></context>
    <context name="Bottom"><mousebind button="Left" action="Drag"><action name="Resize"><edge>bottom</edge></action></mousebind></context>
    <context name="Left"><mousebind button="Left" action="Drag"><action name="Resize"><edge>left</edge></action></mousebind></context>
    <context name="Right"><mousebind button="Left" action="Drag"><action name="Resize"><edge>right</edge></action></mousebind></context>
    <context name="TLCorner"><mousebind button="Left" action="Drag"><action name="Resize"/></mousebind></context>
    <context name="TRCorner"><mousebind button="Left" action="Drag"><action name="Resize"/></mousebind></context>
    <context name="BLCorner"><mousebind button="Left" action="Drag"><action name="Resize"/></mousebind></context>
    <context name="BRCorner"><mousebind button="Left" action="Drag"><action name="Resize"/></mousebind></context>
    <context name="Client">
      <mousebind button="Left" action="Press"><action name="Focus"/><action name="Raise"/></mousebind>
      <mousebind button="Middle" action="Press"><action name="Focus"/><action name="Raise"/></mousebind>
      <mousebind button="Right" action="Press"><action name="Focus"/><action name="Raise"/></mousebind>
    </context>
    <context name="Root">
      <mousebind button="Right" action="Press"><action name="ShowMenu"><menu>root-menu</menu></action></mousebind>
    </context>
  </mouse>
  <menu><file>menu.xml</file></menu>
</openbox_config>
`
	menuXML := `<?xml version="1.0" encoding="UTF-8"?>
<openbox_menu xmlns="http://openbox.org/3.4/menu">
  <menu id="root-menu" label="Argus Linux Desktop">
    <item label="Terminal">
      <action name="Execute"><command>lxterminal</command></action>
    </item>
    <item label="File Manager">
      <action name="Execute"><command>pcmanfm /root</command></action>
    </item>
    <item label="Text Editor">
      <action name="Execute"><command>mousepad</command></action>
    </item>
    <item label="XTerm">
      <action name="Execute"><command>xterm</command></action>
    </item>
    <separator/>
    <item label="Reconfigure WM">
      <action name="Reconfigure"/>
    </item>
  </menu>
</openbox_menu>
`
	accent := inst.Accent
	if accent == "" {
		accent = "#3ECF8E"
	}
	tint2RC := fmt.Sprintf(`# Argus tint2 panel
rounded = 0
border_width = 1
background_color = #0D1016 96
border_color = #262B36 100

rounded = 6
border_width = 1
background_color = #1B212C 100
border_color = %s 70

rounded = 6
border_width = 1
background_color = #141820 85
border_color = #242A36 80

panel_items = TC
panel_size = 100%% 34
panel_margin = 0 0
panel_padding = 8 4 6
panel_background_id = 1
wm_menu = 1
panel_dock = 0
panel_position = bottom center horizontal
panel_layer = top
strut_policy = follow_size
autohide = 0

taskbar_mode = single_desktop
taskbar_padding = 4 2 6
taskbar_background_id = 0
taskbar_active_background_id = 0
taskbar_name = 0

task_icon = 1
task_text = 1
task_centered = 0
task_maximum_size = 210 26
task_padding = 8 3 6
task_font = DejaVu Sans 9
task_font_color = #9CA3AF 100
task_active_font_color = #F3F4F6 100
task_background_id = 3
task_active_background_id = 2
mouse_left = toggle_iconify
mouse_middle = close

time1_format = %%H:%%M
time1_font = DejaVu Sans Mono 9
clock_font_color = #D1D5DB 100
clock_padding = 10 2
clock_background_id = 0
`, accent)

	lxConf := `[general]
fontname=DejaVu Sans Mono 11
selchars=-A-Za-z0-9,./?%&#:_
scrollback=4000
bgcolor=#0B0E14
fgcolor=#E8EBF2
palette_preset=VGA
disallow_bold=false
cursor_blinks=true
cursor_underline=false
`
	rcPath := filepath.Join(obDir, "rc.xml")
	prev, _ := os.ReadFile(rcPath)
	rcChanged := string(prev) != rcXML
	_ = os.WriteFile(rcPath, []byte(rcXML), 0o644)
	_ = os.WriteFile(filepath.Join(obDir, "menu.xml"), []byte(menuXML), 0o644)
	_ = os.WriteFile(filepath.Join(t2Dir, "tint2rc"), []byte(tint2RC), 0o644)
	_ = os.WriteFile(filepath.Join(lxDir, "lxterminal.conf"), []byte(lxConf), 0o644)
	return rcChanged
}

// termDesktopStartLocks serialises TermDesktopStart per instance. Before v0.24.1 the pane, the floating preview,
// a quick-app click and the agent could each start the same desktop at once: two Xvfb servers, one orphaned,
// and the pane waiting on a start whose frame it never got.
var termDesktopStartLocks sync.Map // instanceID -> *sync.Mutex

func termDesktopStartLock(instanceID string) *sync.Mutex {
	m, _ := termDesktopStartLocks.LoadOrStore(instanceID, &sync.Mutex{})
	return m.(*sync.Mutex)
}

// termEmitBoot tells the views how far a desktop start has got, for the loading screen.
// step: packages | display | desktop | ready | failed; pct is a rough 0-100.
func (a *App) termEmitBoot(instanceID, step string, pct int, msg string) {
	a.termEmit("desktop_boot", map[string]any{"instance_id": instanceID, "step": step, "pct": pct, "msg": msg})
}

// ---------- Pure-Go XWD Framebuffer Decoder & Hash Deduplication ----------

type xwdHeader struct {
	width        int
	height       int
	byteOrder    uint32
	bpp          int
	bytesPerLine int
	redMask      uint32
	greenMask    uint32
	blueMask     uint32
	pixOff       int
}

func termParseXWDHeader(raw []byte) (xwdHeader, error) {
	if len(raw) < 100 {
		return xwdHeader{}, fmt.Errorf("xwd buffer too short (%d bytes)", len(raw))
	}
	headerSize := binary.BigEndian.Uint32(raw[0:4])
	version := binary.BigEndian.Uint32(raw[4:8])
	if version != 7 || headerSize < 100 {
		return xwdHeader{}, fmt.Errorf("unsupported xwd header (version=%d size=%d)", version, headerSize)
	}
	width := int(binary.BigEndian.Uint32(raw[16:20]))
	height := int(binary.BigEndian.Uint32(raw[20:24]))
	byteOrder := binary.BigEndian.Uint32(raw[28:32])
	bpp := int(binary.BigEndian.Uint32(raw[44:48]))
	bytesPerLine := int(binary.BigEndian.Uint32(raw[48:52]))
	redMask := binary.BigEndian.Uint32(raw[56:60])
	greenMask := binary.BigEndian.Uint32(raw[60:64])
	blueMask := binary.BigEndian.Uint32(raw[64:68])
	ncolors := binary.BigEndian.Uint32(raw[76:80])

	pixOff := int(headerSize) + int(ncolors)*12
	if width <= 0 || height <= 0 || (bpp != 32 && bpp != 24) {
		return xwdHeader{}, fmt.Errorf("unsupported xwd geometry %dx%d bpp=%d", width, height, bpp)
	}
	minStride := width * (bpp / 8)
	if bytesPerLine < minStride {
		return xwdHeader{}, fmt.Errorf("invalid xwd stride %d < %d", bytesPerLine, minStride)
	}
	if pixOff+height*bytesPerLine > len(raw) {
		return xwdHeader{}, fmt.Errorf("truncated xwd pixels (%d < %d)", len(raw), pixOff+height*bytesPerLine)
	}
	if redMask == 0 && greenMask == 0 && blueMask == 0 {
		redMask = 0x00ff0000
		greenMask = 0x0000ff00
		blueMask = 0x000000ff
	}
	return xwdHeader{
		width:        width,
		height:       height,
		byteOrder:    byteOrder,
		bpp:          bpp,
		bytesPerLine: bytesPerLine,
		redMask:      redMask,
		greenMask:    greenMask,
		blueMask:     blueMask,
		pixOff:       pixOff,
	}, nil
}

func termHashXWD(raw []byte, h xwdHeader) (uint64, bool) {
	// Sample one pixel word every 16 bytes for sub-millisecond change detection.
	// v0.23.1: FNV-1a inlined over the sampled words (was hash.Hash Write per 4 bytes: ~230k interface calls).
	const prime = 1099511628211
	hv := uint64(14695981039346656037)
	end := h.pixOff + h.height*h.bytesPerLine
	pix := raw[h.pixOff:end]
	if len(pix) < 4 {
		return hv, false
	}
	first := binary.LittleEndian.Uint32(pix[0:4])
	nonUniform := false
	for i := 0; i+4 <= len(pix); i += 16 {
		w := binary.LittleEndian.Uint32(pix[i : i+4])
		if w != first {
			nonUniform = true
		}
		hv ^= uint64(w)
		hv *= prime
	}
	return hv, nonUniform
}

// termDecodeXWDToRGBA decodes standard X11 XWD v7 framebuffer dumps (from Xvfb -fbdir) into RGBA.
func termDecodeXWDToRGBA(raw []byte) (*image.RGBA, uint64, error) {
	return termDecodeXWDInto(raw, nil)
}

// termDecodeXWDInto decodes into dst when it has the right size (v0.23.1: reused per desktop), else a new image.
func termDecodeXWDInto(raw []byte, dst *image.RGBA) (*image.RGBA, uint64, error) {
	h, err := termParseXWDHeader(raw)
	if err != nil {
		return nil, 0, err
	}
	hash, _ := termHashXWD(raw, h)
	img := dst
	if img == nil || img.Rect.Dx() != h.width || img.Rect.Dy() != h.height {
		img = image.NewRGBA(image.Rect(0, 0, h.width, h.height))
	}

	// Fast path: standard Xvfb LSBFirst 32-bpp BGRA/BGRX (`red=0xff0000, green=0xff00, blue=0xff`).
	if h.bpp == 32 && h.byteOrder == 0 && h.redMask == 0x00ff0000 && h.greenMask == 0x0000ff00 && h.blueMask == 0x000000ff {
		for y := 0; y < h.height; y++ {
			src := raw[h.pixOff+y*h.bytesPerLine:]
			dst := img.Pix[y*img.Stride:]
			for x := 0; x < h.width; x++ {
				si := x * 4
				di := x * 4
				dst[di] = src[si+2]
				dst[di+1] = src[si+1]
				dst[di+2] = src[si]
				dst[di+3] = 255
			}
		}
		return img, hash, nil
	}

	rShift := bits.TrailingZeros32(h.redMask)
	gShift := bits.TrailingZeros32(h.greenMask)
	bShift := bits.TrailingZeros32(h.blueMask)
	step := h.bpp / 8

	for y := 0; y < h.height; y++ {
		src := raw[h.pixOff+y*h.bytesPerLine:]
		dst := img.Pix[y*img.Stride:]
		for x := 0; x < h.width; x++ {
			si := x * step
			var pix uint32
			if step == 4 {
				if h.byteOrder == 0 {
					pix = binary.LittleEndian.Uint32(src[si : si+4])
				} else {
					pix = binary.BigEndian.Uint32(src[si : si+4])
				}
			} else {
				if h.byteOrder == 0 {
					pix = uint32(src[si]) | uint32(src[si+1])<<8 | uint32(src[si+2])<<16
				} else {
					pix = uint32(src[si])<<16 | uint32(src[si+1])<<8 | uint32(src[si+2])
				}
			}
			di := x * 4
			dst[di] = byte((pix & h.redMask) >> rShift)
			dst[di+1] = byte((pix & h.greenMask) >> gShift)
			dst[di+2] = byte((pix & h.blueMask) >> bShift)
			dst[di+3] = 255
		}
	}
	return img, hash, nil
}

func termEncodeXWDToJPEG(raw []byte, quality int) ([]byte, uint64, error) {
	if quality <= 0 || quality > 100 {
		quality = 78
	}
	img, hash, err := termDecodeXWDToRGBA(raw)
	if err != nil {
		return nil, 0, err
	}
	return termJPEG(img, hash, quality)
}

func termJPEG(img *image.RGBA, hash uint64, quality int) ([]byte, uint64, error) {
	var buf bytes.Buffer
	buf.Grow(160 * 1024)
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, 0, err
	}
	return buf.Bytes(), hash, nil
}

// termReadFB reads Xvfb's framebuffer file into dp's reusable buffer (v0.23.1; was os.ReadFile, a fresh
// ~3.7 MB allocation every tick, ~46 MB/s of garbage at 12.5 fps).
func termReadFB(dp *termDesktopProc, path string) ([]byte, error) {
	if termBoxOn() {
		// macOS: the framebuffer is in the Linux box; one reader per desktop sends it only when it changed.
		if dp == nil {
			return termTmpReadFile(path)
		}
		if dp.boxFB == nil {
			return termTmpReadFile(path)
		}
		return dp.boxFB.read(path)
	}
	if dp == nil {
		return os.ReadFile(path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	n := int(st.Size())
	if cap(dp.fbBuf) < n {
		dp.fbBuf = make([]byte, n)
	}
	buf := dp.fbBuf[:n]
	m, err := io.ReadFull(f, buf)
	if err != nil && err != io.ErrUnexpectedEOF {
		return nil, err
	}
	return buf[:m], nil
}

func termCaptureDesktopJPEG(dp *termDesktopProc, rf, tmpDir, instanceID string, forceEncode bool) ([]byte, uint64, bool, error) {
	return termCaptureDesktopJPEGQ(dp, rf, tmpDir, instanceID, forceEncode, termDesktopShotQ)
}

func termCaptureDesktopJPEGQ(dp *termDesktopProc, rf, tmpDir, instanceID string, forceEncode bool, quality int) ([]byte, uint64, bool, error) {
	fbPath := filepath.Join(tmpDir, "Xvfb_screen0")
	if dp != nil {
		dp.capMu.Lock()
		defer dp.capMu.Unlock()
	}
	if raw, err := termReadFB(dp, fbPath); err == nil && len(raw) >= 100 {
		if hdr, herr := termParseXWDHeader(raw); herr == nil {
			hash, _ := termHashXWD(raw, hdr)
			if dp != nil {
				dp.frameMu.Lock()
				cachedHash := dp.lastHash
				cachedJPEG := dp.lastJPEG
				dp.frameMu.Unlock()
				if !forceEncode && len(cachedJPEG) > 0 && hash == cachedHash {
					return cachedJPEG, hash, false, nil
				}
			}
			var dst *image.RGBA
			if dp != nil {
				dst = dp.rgba
			}
			img, _, derr := termDecodeXWDInto(raw, dst)
			if derr != nil {
				return nil, 0, false, derr
			}
			if dp != nil {
				dp.rgba = img
			}
			jpg, _, jerr := termJPEG(img, hash, quality)
			if jerr == nil && len(jpg) > 0 {
				changed := true
				if dp != nil {
					dp.frameMu.Lock()
					changed = hash != dp.lastHash || len(dp.lastJPEG) == 0
					dp.lastHash = hash
					dp.lastJPEG = jpg
					dp.frameMu.Unlock()
				}
				return jpg, hash, changed, nil
			}
		}
	}

	// Fallback to scrot only if Xvfb_screen0 is missing/unreadable.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, code, err := termRunDesktopCmd(ctx, rf, tmpDir, instanceID, fmt.Sprintf("scrot -o -q %d /tmp/.argus_frame.jpg", quality))
	if err != nil || code != 0 {
		return nil, 0, false, fmt.Errorf("capture failed: %s", strings.TrimSpace(out))
	}
	jpg, err := termTmpReadFile(filepath.Join(tmpDir, ".argus_frame.jpg"))
	if err != nil || len(jpg) == 0 {
		return nil, 0, false, fmt.Errorf("no desktop frame captured")
	}
	return jpg, 0, true, nil
}

// ---------- Persistent xdotool Input Pipe & Launcher FIFO ----------

func termEnsureInputPipeLocked(dp *termDesktopProc, rf, tmpDir, instanceID string) error {
	if dp.inputCmd != nil && dp.inputCmd.ProcessState == nil && dp.inputStdin != nil {
		select {
		case <-dp.inputDone:
		default:
			return nil
		}
	}
	if dp.inputStdin != nil {
		_ = dp.inputStdin.Close()
		dp.inputStdin = nil
	}
	if dp.inputCmd != nil {
		termKillProcessTreeHard(dp.inputCmd)
		termWaitDone(dp.inputDone, 300*time.Millisecond)
		dp.inputCmd = nil
		dp.inputPID = 0
	}

	xdoBin := "/usr/bin/xdotool"
	if _, err := os.Stat(filepath.Join(rf, "usr/bin/xdotool")); err != nil {
		if _, err2 := os.Stat(filepath.Join(rf, "bin/xdotool")); err2 == nil {
			xdoBin = "/bin/xdotool"
		}
	}
	args := append(termBwrapBaseArgs(rf, tmpDir, instanceID),
		"--die-with-parent",
		"--setenv", "DISPLAY", dp.display,
		xdoBin, "-",
	)
	cmd := termSandboxCommand(nil, false, args...)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return err
	}
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	dp.inputCmd = cmd
	dp.inputPID = cmd.Process.Pid
	dp.inputStdin = stdin
	dp.inputDone = done
	return nil
}

func termSendXdoLines(dp *termDesktopProc, rf, tmpDir, instanceID string, lines ...string) error {
	if dp == nil || len(lines) == 0 {
		return fmt.Errorf("desktop input unavailable")
	}
	payload := strings.Join(lines, "\n") + "\n"
	dp.inputMu.Lock()
	defer dp.inputMu.Unlock()

	for attempt := 0; attempt < 2; attempt++ {
		if err := termEnsureInputPipeLocked(dp, rf, tmpDir, instanceID); err != nil {
			if attempt == 1 {
				return err
			}
			continue
		}
		if _, err := io.WriteString(dp.inputStdin, payload); err == nil {
			return nil
		}
		// Force clean restart on broken pipe and retry once.
		_ = dp.inputStdin.Close()
		dp.inputStdin = nil
		if dp.inputCmd != nil {
			termKillProcessTreeHard(dp.inputCmd)
			termWaitDone(dp.inputDone, 300*time.Millisecond)
			dp.inputCmd = nil
			dp.inputPID = 0
		}
	}
	return fmt.Errorf("failed writing desktop input")
}

func termEscapeXdoText(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return s
}

func termSanitizeXdoKey(k string) string {
	k = strings.TrimSpace(k)
	if k == "" {
		return "Return"
	}
	var out strings.Builder
	for _, r := range k {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '+' || r == '_' || r == '-' {
			out.WriteRune(r)
		}
	}
	if out.Len() == 0 {
		return "Return"
	}
	return out.String()
}

func termLaunchDesktopApp(rf, tmpDir, instanceID, app string) error {
	app = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(app, "\n", " "), "\r", " "))
	if app == "" {
		app = "lxterminal"
	}
	fifoPath := filepath.Join(tmpDir, termDesktopLaunchFifo)
	if termBoxOn() {
		// macOS: the FIFO is in the Linux box.
		for i := 0; i < 3; i++ {
			if termTmpWriteFIFO(fifoPath, app) == nil {
				return nil
			}
			time.Sleep(150 * time.Millisecond)
		}
	}
	for i := 0; i < 10 && !termBoxOn(); i++ {
		f, err := os.OpenFile(fifoPath, os.O_WRONLY|syscall.O_NONBLOCK, 0)
		if err == nil {
			_, werr := io.WriteString(f, app+"\n")
			_ = f.Close()
			if werr == nil {
				return nil
			}
		}
		time.Sleep(80 * time.Millisecond)
	}
	// Fallback only if FIFO is missing.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, err := termRunDesktopCmd(ctx, rf, tmpDir, instanceID, fmt.Sprintf("nohup %s </dev/null >/dev/null 2>&1 &", app))
	return err
}

func termNudgeDesktopStream(dp *termDesktopProc) {
	if dp == nil || dp.nudgeCh == nil {
		return
	}
	select {
	case dp.nudgeCh <- struct{}{}:
	default:
	}
}

// ---------- Lifecycle: Start, Stream & Stop ----------

func (a *App) TermDesktopStart(instanceID string) TermDesktopFrameResp {
	if err := a.termDesktopRejectHost(instanceID); err != nil {
		return TermDesktopFrameResp{OK: false, InstanceID: instanceID, Error: err.Error()}
	}
	inst, _ := a.termReadInstanceMeta(instanceID)
	if inst.State == "idle" {
		_ = a.termWakeInstance(instanceID)
	}
	a.termTouchInstance(instanceID)

	lk := termDesktopStartLock(instanceID)
	lk.Lock()
	defer lk.Unlock()

	mgr := getTermMgr()
	mgr.mu.Lock()
	dp := mgr.desktops[instanceID]
	alreadyUp := dp != nil && dp.xvfbPID > 0 && dp.xvfbCmd != nil && dp.xvfbCmd.ProcessState == nil &&
		dp.wmPID > 0 && dp.wmCmd != nil && dp.wmCmd.ProcessState == nil
	mgr.mu.Unlock()
	if alreadyUp {
		if termWriteDesktopConfigs(termInstanceRootfs(instanceID), inst) {
			_ = termLaunchDesktopApp(termInstanceRootfs(instanceID), termInstanceTmp(instanceID), instanceID, "openbox --reconfigure")
		}
		return a.TermDesktopFrame(instanceID)
	}
	if dp != nil {
		_ = a.TermDesktopStop(instanceID)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute) // may wait for the dev tools install first (term_pkglock.go)
	defer cancel()
	if _, err := os.Stat(filepath.Join(termInstanceRootfs(instanceID), termDesktopStampFile)); err != nil {
		a.termEmitBoot(instanceID, "packages", 10, "Installing the desktop (first time only)")
	}
	if err := a.termEnsureDesktopStack(ctx, inst); err != nil {
		a.termEmitBoot(instanceID, "failed", 0, err.Error())
		return TermDesktopFrameResp{OK: false, InstanceID: instanceID, Error: err.Error()}
	}

	rf := termInstanceRootfs(instanceID)
	tmpDir := termInstanceTmp(instanceID)
	termTmpPrep(tmpDir, ".X11-unix", "Xvfb_screen0", termDesktopLaunchFifo)

	a.termEmitBoot(instanceID, "display", 45, "Starting the display")
	disp := termPickFreeDisplay()
	dispNum := strings.TrimPrefix(disp, ":")
	termTmpRemoveAll(filepath.Join(tmpDir, ".X"+dispNum+"-lock"))

	// Launch Xvfb with -fbdir /tmp inside the instance's isolated bwrap namespace for zero-subprocess frame reads.
	xArgs := append(termBwrapBaseArgs(rf, tmpDir, instanceID),
		"--die-with-parent",
		"--setenv", "DISPLAY", disp,
		"/usr/bin/Xvfb", disp, "-screen", "0", fmt.Sprintf("%dx%dx24", termDesktopW, termDesktopH), "-fbdir", "/tmp", "-ac", "-nolisten", "tcp",
	)
	xvfbCmd := termSandboxCommand(nil, false, xArgs...)
	var xErr bytes.Buffer
	xvfbCmd.Stderr = &xErr
	if err := xvfbCmd.Start(); err != nil {
		a.termEmitBoot(instanceID, "failed", 0, "")
		return TermDesktopFrameResp{OK: false, InstanceID: instanceID, Error: "Xvfb failed to start: " + err.Error()}
	}
	xvfbDone := make(chan struct{})
	go func() {
		_ = xvfbCmd.Wait()
		close(xvfbDone)
	}()

	// Wait up to 10s for the private X socket inside <instance>/tmp/.X11-unix/X<N>.
	xSock := filepath.Join(tmpDir, ".X11-unix", "X"+dispNum)
	ready := false
	for i := 0; i < 100; i++ {
		if err := termTmpStat(xSock); err == nil {
			ready = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !ready {
		termKillProcessTreeHard(xvfbCmd)
		termWaitDone(xvfbDone, 500*time.Millisecond)
		msg := strings.TrimSpace(xErr.String())
		if msg != "" {
			msg = ": " + msg
		}
		a.termEmitBoot(instanceID, "failed", 0, "The display didn't start")
		return TermDesktopFrameResp{OK: false, InstanceID: instanceID, Error: "Timed out waiting for isolated Xvfb display " + disp + msg}
	}

	a.termEmitBoot(instanceID, "desktop", 70, "Opening the desktop")
	termWriteDesktopConfigs(rf, inst)
	bgHex := termDistroBgHex(inst.Accent)
	cleanName := strings.ReplaceAll(inst.Name, "'", "")
	sh := termDistroShell(rf)

	// Persistent desktop container: D-Bus, /tmp/.argus_launch FIFO reader, Openbox, tint2 panel, and welcome terminal.
	welcomeCmd := fmt.Sprintf(
		"sed -i 's/^tty:x:[0-9]*:/tty:x:0:/' /etc/group 2>/dev/null || true; "+
			"if command -v dbus-launch >/dev/null 2>&1; then eval \"$(dbus-launch --sh-syntax 2>/dev/null)\" || true; fi; "+
			"rm -f /tmp/%s; mkfifo /tmp/%s; exec 3<>/tmp/%s; "+
			"(while IFS= read -r __cmd <&3; do [ -n \"$__cmd\" ] && sh -c \"$__cmd\" </dev/null >/dev/null 2>&1 & done) & "+
			"openbox --sm-disable & WM_PID=$!; sleep 0.35; "+
			"xsetroot -solid '%s' 2>/dev/null || true; "+
			"if command -v tint2 >/dev/null 2>&1; then tint2 >/dev/null 2>&1 & fi; "+
			"if command -v lxterminal >/dev/null 2>&1; then "+
			"lxterminal --geometry=96x24 --title='%s' -e %s -c 'printf \"\\033[1;32m%s\\033[0m — Isolated Linux Desktop\\nUse the Quick Apps bar or type commands freely.\\n\\n\"; exec %s' >/dev/null 2>&1 & "+
			"else "+
			"xterm -title '%s' -bg '#0B0E14' -fg '#E8EBF2' -fa 'DejaVu Sans Mono' -fs 11 -geometry 96x26+80+60 -e %s -c 'printf \"\\033[1;32m%s\\033[0m — Isolated Linux Desktop\\n\\n\"; exec %s' >/dev/null 2>&1 & "+
			"fi; wait \"$WM_PID\"",
		termDesktopLaunchFifo, termDesktopLaunchFifo, termDesktopLaunchFifo,
		bgHex,
		cleanName, sh, cleanName, sh,
		cleanName, sh, cleanName, sh,
	)
	wmArgs := append(termBwrapBaseArgs(rf, tmpDir, instanceID),
		"--die-with-parent",
		"--setenv", "DISPLAY", disp,
		"--setenv", "XDG_CONFIG_HOME", "/root/.config",
		"--chdir", "/root",
		sh, "-c", welcomeCmd,
	)
	wmCmd := termSandboxCommand(nil, false, wmArgs...)
	if err := wmCmd.Start(); err != nil {
		termKillProcessTreeHard(xvfbCmd)
		termWaitDone(xvfbDone, 500*time.Millisecond)
		a.termEmitBoot(instanceID, "failed", 0, "")
		return TermDesktopFrameResp{OK: false, InstanceID: instanceID, Error: "Openbox desktop failed to start: " + err.Error()}
	}
	wmDone := make(chan struct{})
	go func() {
		_ = wmCmd.Wait()
		close(wmDone)
	}()

	proc := &termDesktopProc{
		display:    disp,
		xvfbCmd:    xvfbCmd,
		wmCmd:      wmCmd,
		xvfbPID:    xvfbCmd.Process.Pid,
		wmPID:      wmCmd.Process.Pid,
		xvfbDone:   xvfbDone,
		wmDone:     wmDone,
		streamSubs: map[string]bool{},
		nudgeCh:    make(chan struct{}, 1),
	}
	if termBoxOn() {
		proc.boxFB = &termBoxFB{}
	}

	mgr.mu.Lock()
	mgr.desktops[instanceID] = proc
	mgr.mu.Unlock()

	// Wait until /tmp/Xvfb_screen0 & /tmp/.argus_launch exist and initial WM + panel + welcome terminal have mapped (~1.1s).
	fbPath := filepath.Join(tmpDir, "Xvfb_screen0")
	fifoPath := filepath.Join(tmpDir, termDesktopLaunchFifo)
	bootStart := time.Now()
	for i := 0; i < 50; i++ {
		if time.Since(bootStart) < 1150*time.Millisecond {
			time.Sleep(100 * time.Millisecond)
			continue
		}
		fbErr := termTmpStat(fbPath)
		fifoErr := termTmpStat(fifoPath)
		if fbErr == nil && fifoErr == nil {
			if raw, rerr := termReadFB(termBoxBootReader(proc), fbPath); rerr == nil {
				if hdr, herr := termParseXWDHeader(raw); herr == nil {
					if _, nonUni := termHashXWD(raw, hdr); nonUni {
						break
					}
				}
			}
		}
		time.Sleep(100 * time.Millisecond)
	}

	// Pre-warm persistent `xdotool -` pipe so the first user click/keystroke has zero cold lag.
	proc.inputMu.Lock()
	_ = termEnsureInputPipeLocked(proc, rf, tmpDir, instanceID)
	proc.inputMu.Unlock()

	mgr.instMu.Lock()
	inst.State = "running"
	inst.DesktopReady = true
	inst.DesktopRunning = true
	inst.LastActiveAt = time.Now().UnixMilli()
	_ = a.termWriteInstanceMeta(inst)
	mgr.instMu.Unlock()
	a.termEmit("term_instances", a.TermInstances())

	fr := a.TermDesktopFrame(instanceID)
	if fr.OK {
		a.termEmitBoot(instanceID, "ready", 100, "")
	} else {
		a.termEmitBoot(instanceID, "failed", 0, fr.Error)
	}
	return fr
}

func termWaitDone(done <-chan struct{}, timeout time.Duration) bool {
	if done == nil {
		return true
	}
	select {
	case <-done:
		return true
	case <-time.After(timeout):
		return false
	}
}

func (a *App) TermDesktopStop(instanceID string) TermActionResp {
	mgr := getTermMgr()
	mgr.mu.Lock()
	dp := mgr.desktops[instanceID]
	delete(mgr.desktops, instanceID)
	mgr.mu.Unlock()
	if dp != nil {
		dp.streamMu.Lock()
		if dp.streamStop != nil {
			close(dp.streamStop)
			dp.streamStop = nil
		}
		dp.streamSubs = map[string]bool{}
		dp.streamMu.Unlock()
		if dp.boxFB != nil {
			dp.capMu.Lock()
			dp.boxFB.close()
			dp.capMu.Unlock()
		}

		dp.inputMu.Lock()
		if dp.inputStdin != nil {
			_ = dp.inputStdin.Close()
			dp.inputStdin = nil
		}
		if dp.inputCmd != nil {
			termKillProcessTreeHard(dp.inputCmd)
			termWaitDone(dp.inputDone, 400*time.Millisecond)
			dp.inputCmd = nil
			dp.inputPID = 0
		}
		dp.inputMu.Unlock()

		if dp.wmCmd != nil {
			termKillProcessTreeHard(dp.wmCmd)
			termWaitDone(dp.wmDone, 500*time.Millisecond)
		}
		if dp.xvfbCmd != nil {
			termKillPTYProcess(dp.xvfbCmd)
			termWaitDone(dp.xvfbDone, 500*time.Millisecond)
		}
	}
	tmpDir := termInstanceTmp(instanceID)
	termTmpRemove(filepath.Join(tmpDir, termDesktopLaunchFifo))
	termTmpRemove(filepath.Join(tmpDir, "Xvfb_screen0"))

	if inst, ok := a.termReadInstanceMeta(instanceID); ok {
		mgr.instMu.Lock()
		inst.DesktopRunning = false
		_ = a.termWriteInstanceMeta(inst)
		mgr.instMu.Unlock()
		a.termEmit("term_instances", a.TermInstances())
	}
	return TermActionResp{OK: true, Msg: "Stopped desktop"}
}

// TermDesktopStream starts or stops pushing changed desktop_frame Wails events for one subscriber.
// When zero subscribers remain, the goroutine exits immediately (0% idle CPU).
func (a *App) TermDesktopStream(instanceID, subID string, enable bool) TermActionResp {
	if err := a.termDesktopRejectHost(instanceID); err != nil {
		return TermActionResp{OK: false, Error: err.Error()}
	}
	if strings.TrimSpace(subID) == "" {
		subID = "default"
	}
	mgr := getTermMgr()
	mgr.mu.Lock()
	dp := mgr.desktops[instanceID]
	mgr.mu.Unlock()
	if dp == nil || dp.xvfbPID <= 0 {
		return TermActionResp{OK: false, Error: "Desktop not started yet"}
	}

	dp.streamMu.Lock()
	if dp.streamSubs == nil {
		dp.streamSubs = map[string]bool{}
	}
	if enable {
		dp.streamSubs[subID] = true
		// A new viewer needs the current picture even when the screen hasn't changed (v0.24.1: a pane that
		// subscribed to a running stream waited for the next change, e.g. until a quick app was opened).
		dp.forceNext.Store(true)
		if dp.streamStop == nil {
			stopCh := make(chan struct{})
			dp.streamStop = stopCh
			go a.runDesktopStreamLoop(instanceID, dp, stopCh)
		}
		dp.streamMu.Unlock()
		termNudgeDesktopStream(dp)
		return TermActionResp{OK: true, Msg: "Stream enabled"}
	}

	delete(dp.streamSubs, subID)
	if len(dp.streamSubs) == 0 && dp.streamStop != nil {
		close(dp.streamStop)
		dp.streamStop = nil
	}
	dp.streamMu.Unlock()
	return TermActionResp{OK: true, Msg: "Stream stopped"}
}

// termDesktopStats returns the desktop's RAM and the instance meta, re-read at most every termDesktopStatsEvery
// (v0.23.1: was a meta.json read plus three /proc tree walks on every emitted frame).
func (a *App) termDesktopStats(instanceID string, dp *termDesktopProc) (TermInstance, int64, bool) {
	dp.statMu.Lock()
	defer dp.statMu.Unlock()
	if dp.metaInst.ID == "" || time.Since(dp.metaAt) >= termDesktopStatsEvery {
		inst, ok := a.termReadInstanceMeta(instanceID)
		if !ok {
			return TermInstance{}, 0, false
		}
		dp.metaInst, dp.metaAt = inst, time.Now()
	}
	if time.Since(dp.ramAt) >= termDesktopStatsEvery {
		dp.ramKB = termProcessTreeRSSKB(dp.xvfbPID) + termProcessTreeRSSKB(dp.wmPID) + termProcessTreeRSSKB(dp.inputPID)
		dp.ramAt = time.Now()
	}
	return dp.metaInst, dp.ramKB, true
}

// termNextStreamWait is the adaptive stream period: fast while the screen changes, slower the longer it is still.
func termNextStreamWait(still int) time.Duration {
	switch {
	case still >= 75: // ~6 s still at the mid rate
		return termDesktopStreamSlow
	case still >= 12: // ~1 s still at the fast rate
		return termDesktopStreamMid
	default:
		return termDesktopStreamTick
	}
}

func (a *App) runDesktopStreamLoop(instanceID string, dp *termDesktopProc, stopCh <-chan struct{}) {
	rf := termInstanceRootfs(instanceID)
	tmpDir := termInstanceTmp(instanceID)
	emitFrame := func(force bool) bool {
		if dp.paused || dp.xvfbCmd == nil || dp.xvfbCmd.ProcessState != nil {
			return false
		}
		jpg, _, changed, err := termCaptureDesktopJPEGQ(dp, rf, tmpDir, instanceID, force, termDesktopStreamQ)
		if err != nil || len(jpg) == 0 || (!force && !changed) {
			return false
		}
		inst, ramKB, ok := a.termDesktopStats(instanceID, dp)
		if !ok {
			return false
		}
		cuStateMu.Lock()
		taken := cuTaken[instanceID]
		cuStateMu.Unlock()
		a.termEmit("desktop_frame", TermDesktopFrameResp{
			OK:         true,
			InstanceID: instanceID,
			Name:       inst.Name,
			DistroID:   inst.DistroID,
			Accent:     inst.Accent,
			ImgB64:     base64.StdEncoding.EncodeToString(jpg),
			Width:      termDesktopW,
			Height:     termDesktopH,
			State:      inst.State,
			RAMKB:      ramKB,
			TakenOver:  taken,
			Changed:    true,
		})
		return true
	}

	dp.forceNext.Store(false)
	emitFrame(true)
	still := 0
	timer := time.NewTimer(termDesktopStreamTick)
	defer timer.Stop()
	for {
		select {
		case <-stopCh:
			return
		case <-dp.nudgeCh:
			// Brief coalesce so click/keystroke renders before Xvfb flush read.
			select {
			case <-stopCh:
				return
			case <-time.After(termDesktopNudgeWait):
			}
			emitFrame(dp.forceNext.Swap(false))
			still = 0
		case <-timer.C:
			if emitFrame(false) {
				still = 0
			} else {
				still++
			}
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(termNextStreamWait(still))
	}
}

func termRunDesktopCmd(ctx context.Context, rf, tmpDir, instanceID, shellCmd string) (string, int, error) {
	disp := termDesktopDisplay(instanceID)
	args := append(termBwrapBaseArgs(rf, tmpDir, instanceID),
		"--setenv", "DISPLAY", disp,
		"--chdir", "/root",
		termDistroShell(rf), "-c", shellCmd,
	)
	cmd := termSandboxCommand(ctx, false, args...)
	if termBoxOn() {
		termKillTree(cmd) // a timeout must reach the processes in the box
	}
	out, err := cmd.CombinedOutput()
	code := 0
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
	} else if err != nil {
		code = 1
	}
	return string(out), code, err
}

func (a *App) TermDesktopFrame(instanceID string) TermDesktopFrameResp {
	if err := a.termDesktopRejectHost(instanceID); err != nil {
		return TermDesktopFrameResp{OK: false, InstanceID: instanceID, Error: err.Error()}
	}
	inst, _ := a.termReadInstanceMeta(instanceID)
	cuStateMu.Lock()
	taken := cuTaken[instanceID]
	cuStateMu.Unlock()

	if inst.State == "frozen" {
		if raw, err := os.ReadFile(filepath.Join(termInstanceFrozen(instanceID), "last_frame.jpg")); err == nil && len(raw) > 0 {
			return TermDesktopFrameResp{
				OK:         true,
				InstanceID: instanceID,
				Name:       inst.Name,
				DistroID:   inst.DistroID,
				Accent:     inst.Accent,
				ImgB64:     base64.StdEncoding.EncodeToString(raw),
				Width:      termDesktopW,
				Height:     termDesktopH,
				State:      "frozen",
				RAMKB:      0,
				TakenOver:  taken,
			}
		}
		return TermDesktopFrameResp{OK: false, InstanceID: instanceID, Name: inst.Name, DistroID: inst.DistroID, Accent: inst.Accent, State: "frozen", Error: "Instance is frozen (0 MB RAM). Resume it to view live desktop."}
	}

	mgr := getTermMgr()
	mgr.mu.Lock()
	dp := mgr.desktops[instanceID]
	up := dp != nil && dp.xvfbPID > 0 && dp.xvfbCmd != nil && dp.xvfbCmd.ProcessState == nil
	paused := dp != nil && dp.paused
	var ramKB int64
	if dp != nil {
		ramKB += termProcessTreeRSSKB(dp.xvfbPID) + termProcessTreeRSSKB(dp.wmPID) + termProcessTreeRSSKB(dp.inputPID)
	}
	mgr.mu.Unlock()

	if !up {
		return TermDesktopFrameResp{OK: false, InstanceID: instanceID, Name: inst.Name, DistroID: inst.DistroID, Accent: inst.Accent, State: inst.State, TakenOver: taken, Error: "Desktop is not started yet."}
	}
	if paused {
		_ = a.termWakeInstance(instanceID)
	}

	rf := termInstanceRootfs(instanceID)
	tmpDir := termInstanceTmp(instanceID)
	raw, _, changed, err := termCaptureDesktopJPEG(dp, rf, tmpDir, instanceID, true)
	if err != nil || len(raw) == 0 {
		msg := "No desktop frame captured"
		if err != nil {
			msg = err.Error()
		}
		return TermDesktopFrameResp{OK: false, InstanceID: instanceID, Name: inst.Name, State: inst.State, Error: msg}
	}
	return TermDesktopFrameResp{
		OK:         true,
		InstanceID: instanceID,
		Name:       inst.Name,
		DistroID:   inst.DistroID,
		Accent:     inst.Accent,
		ImgB64:     base64.StdEncoding.EncodeToString(raw),
		Width:      termDesktopW,
		Height:     termDesktopH,
		State:      inst.State,
		RAMKB:      ramKB,
		TakenOver:  taken,
		Changed:    changed,
	}
}

func termShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func (a *App) TermDesktopInput(instanceID string, req TermDesktopInputReq) TermDesktopFrameResp {
	if err := a.termDesktopRejectHost(instanceID); err != nil {
		return TermDesktopFrameResp{OK: false, InstanceID: instanceID, Error: err.Error()}
	}
	inst, _ := a.termReadInstanceMeta(instanceID)
	if inst.State == "idle" || inst.State == "frozen" {
		_ = a.termWakeInstance(instanceID)
	}
	a.termTouchInstance(instanceID)

	mgr := getTermMgr()
	mgr.mu.Lock()
	dp := mgr.desktops[instanceID]
	up := dp != nil && dp.xvfbPID > 0 && dp.xvfbCmd != nil && dp.xvfbCmd.ProcessState == nil
	mgr.mu.Unlock()
	if !up {
		startResp := a.TermDesktopStart(instanceID)
		if !startResp.OK {
			return startResp
		}
		mgr.mu.Lock()
		dp = mgr.desktops[instanceID]
		mgr.mu.Unlock()
	}

	clampX := func(x int) int {
		if x < 0 {
			return 0
		}
		if x >= termDesktopW {
			return termDesktopW - 1
		}
		return x
	}
	clampY := func(y int) int {
		if y < 0 {
			return 0
		}
		if y >= termDesktopH {
			return termDesktopH - 1
		}
		return y
	}

	rf := termInstanceRootfs(instanceID)
	tmpDir := termInstanceTmp(instanceID)
	act := strings.ToLower(strings.TrimSpace(req.Action))
	var xdoLines []string
	var err error
	waitAfter := 35 * time.Millisecond

	switch act {
	case "click":
		xdoLines = []string{fmt.Sprintf("mousemove %d %d click 1", clampX(req.X), clampY(req.Y))}
	case "double_click":
		xdoLines = []string{fmt.Sprintf("mousemove %d %d click --repeat 2 --delay 70 1", clampX(req.X), clampY(req.Y))}
	case "right_click":
		xdoLines = []string{fmt.Sprintf("mousemove %d %d click 3", clampX(req.X), clampY(req.Y))}
	case "mousedown":
		xdoLines = []string{fmt.Sprintf("mousemove %d %d mousedown 1", clampX(req.X), clampY(req.Y))}
		waitAfter = 15 * time.Millisecond
	case "mouseup":
		xdoLines = []string{fmt.Sprintf("mousemove %d %d mouseup 1", clampX(req.X), clampY(req.Y))}
		waitAfter = 25 * time.Millisecond
	case "move":
		xdoLines = []string{fmt.Sprintf("mousemove %d %d", clampX(req.X), clampY(req.Y))}
		waitAfter = 10 * time.Millisecond
	case "drag":
		xdoLines = []string{
			fmt.Sprintf("mousemove %d %d mousedown 1", clampX(req.X), clampY(req.Y)),
			fmt.Sprintf("mousemove --sync %d %d mouseup 1", clampX(req.ToX), clampY(req.ToY)),
		}
		waitAfter = 80 * time.Millisecond
	case "type":
		norm := strings.ReplaceAll(req.Text, "\r\n", "\n")
		parts := strings.Split(norm, "\n")
		for idx, part := range parts {
			if part != "" {
				xdoLines = append(xdoLines, fmt.Sprintf(`type --delay 0 -- "%s"`, termEscapeXdoText(part)))
			}
			if idx < len(parts)-1 {
				xdoLines = append(xdoLines, "key Return")
			}
		}
	case "key":
		xdoLines = []string{fmt.Sprintf("key -- %s", termSanitizeXdoKey(req.Key))}
	case "scroll":
		btn := 5
		cnt := req.Delta
		if cnt < 0 {
			btn = 4
			cnt = -cnt
		}
		if cnt == 0 {
			cnt = 3
		}
		if cnt > 20 {
			cnt = 20
		}
		if req.X > 0 || req.Y > 0 {
			xdoLines = []string{fmt.Sprintf("mousemove %d %d click --repeat %d %d", clampX(req.X), clampY(req.Y), cnt, btn)}
		} else {
			xdoLines = []string{fmt.Sprintf("click --repeat %d %d", cnt, btn)}
		}
	case "focus":
		// Bring a window to the front and give it the keyboard (Text: the window's exact title).
		t := "^" + regexp.QuoteMeta(req.Text) + "$"
		xdoLines = []string{fmt.Sprintf(`search --limit 1 --name "%s" windowactivate --sync windowraise`, termEscapeXdoText(t))}
		waitAfter = 120 * time.Millisecond
	case "open_app":
		if err = termLaunchDesktopApp(rf, tmpDir, instanceID, req.App); err != nil {
			return TermDesktopFrameResp{OK: false, InstanceID: instanceID, Error: err.Error()}
		}
		waitAfter = 350 * time.Millisecond
	case "screenshot", "":
		waitAfter = 0
	default:
		return TermDesktopFrameResp{OK: false, InstanceID: instanceID, Error: "Unknown desktop action: " + req.Action}
	}

	if len(xdoLines) > 0 {
		if err = termSendXdoLines(dp, rf, tmpDir, instanceID, xdoLines...); err != nil {
			return TermDesktopFrameResp{OK: false, InstanceID: instanceID, Error: err.Error()}
		}
	}
	termNudgeDesktopStream(dp)

	if req.NoFrame {
		cuStateMu.Lock()
		taken := cuTaken[instanceID]
		cuStateMu.Unlock()
		return TermDesktopFrameResp{
			OK:         true,
			InstanceID: instanceID,
			Name:       inst.Name,
			DistroID:   inst.DistroID,
			Accent:     inst.Accent,
			Width:      termDesktopW,
			Height:     termDesktopH,
			State:      inst.State,
			TakenOver:  taken,
		}
	}
	if waitAfter > 0 {
		time.Sleep(waitAfter)
	}
	return a.TermDesktopFrame(instanceID)
}

func (a *App) TermComputerUseTakeOver(instanceID string, takeOver bool) TermActionResp {
	if err := a.termDesktopRejectHost(instanceID); err != nil {
		return TermActionResp{OK: false, Error: err.Error()}
	}
	cuStateMu.Lock()
	cuTaken[instanceID] = takeOver
	if takeOver {
		if _, ok := cuWaitCh[instanceID]; !ok {
			cuWaitCh[instanceID] = make(chan struct{})
		}
	} else {
		if ch, ok := cuWaitCh[instanceID]; ok {
			close(ch)
			delete(cuWaitCh, instanceID)
		}
	}
	cuStateMu.Unlock()

	frame := a.TermDesktopFrame(instanceID)
	inst, _ := a.termReadInstanceMeta(instanceID)
	a.termEmit("computer_use", map[string]any{
		"instance_id":   instanceID,
		"instance_name": inst.Name,
		"distro_id":     inst.DistroID,
		"accent":        inst.Accent,
		"action":        ternary(takeOver, "takeover", "resume"),
		"detail":        ternary(takeOver, "User took over control", "Handed control back to "+cuDriverName(inst)),
		"img_b64":       frame.ImgB64,
		"width":         termDesktopW,
		"height":        termDesktopH,
		"state":         inst.State,
		"ram_kb":        frame.RAMKB,
		"active":        true,
		"taken_over":    takeOver,
	})
	return TermActionResp{OK: true, Msg: ternary(takeOver, "You now have control", "Control handed back to "+cuDriverName(inst))}
}

func (a *App) TermComputerUseStop(instanceID string) TermActionResp {
	// 0.25.1: Stop on a bot's computer stops that bot (its run and queue) and halts only that computer
	// until it gets a new message; Argus's chat and other bots carry on.
	inst0, _ := a.termReadInstanceMeta(instanceID)
	if inst0.Owner != "" {
		cuHaltInstance(instanceID)
	} else {
		cuHaltSet() // custop.go: no run (foreground, background or resumed) acts on the desktop until the next message
	}
	cuStateMu.Lock()
	cuTaken[instanceID] = false
	if ch, ok := cuWaitCh[instanceID]; ok {
		close(ch)
		delete(cuWaitCh, instanceID)
	}
	delete(cuActive, instanceID)
	cuStateMu.Unlock()

	if inst0.Owner != "" {
		a.BotStop(inst0.Owner)
	} else if a != nil {
		a.Stop()
	}
	inst, _ := a.termReadInstanceMeta(instanceID)
	a.termEmit("computer_use", map[string]any{
		"instance_id":   instanceID,
		"instance_name": inst.Name,
		"action":        "stopped",
		"detail":        "Computer use stopped by user",
		"active":        false,
		"taken_over":    false,
	})
	return TermActionResp{OK: true, Msg: "Stopped computer use"}
}

func ternary(cond bool, a, b string) string {
	if cond {
		return a
	}
	return b
}

// cuDriverName: who drives this computer when you hand it back (a bot's own computer: the bot).
func cuDriverName(inst TermInstance) string {
	if inst.OwnerName != "" {
		return inst.OwnerName
	}
	return brand.NAME
}
