//go:build linux

package main

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"image/jpeg"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestTermDecodeXWDFrameAndJPEG(t *testing.T) {
	// Build a minimal valid 4x3 XWD v7 buffer with 1 XWDColor entry (12 bytes) and LSBFirst 32-bpp BGRX pixels.
	const w, h, ncolors = 4, 3, 1
	const hdrSize = 100
	stride := w * 4
	pixOff := hdrSize + ncolors*12
	buf := make([]byte, pixOff+h*stride)

	binary.BigEndian.PutUint32(buf[0:4], hdrSize)
	binary.BigEndian.PutUint32(buf[4:8], 7) // XWD_FILE_VERSION
	binary.BigEndian.PutUint32(buf[16:20], w)
	binary.BigEndian.PutUint32(buf[20:24], h)
	binary.BigEndian.PutUint32(buf[28:32], 0) // LSBFirst
	binary.BigEndian.PutUint32(buf[44:48], 32)
	binary.BigEndian.PutUint32(buf[48:52], uint32(stride))
	binary.BigEndian.PutUint32(buf[56:60], 0x00ff0000)
	binary.BigEndian.PutUint32(buf[60:64], 0x0000ff00)
	binary.BigEndian.PutUint32(buf[64:68], 0x000000ff)
	binary.BigEndian.PutUint32(buf[76:80], ncolors)

	// Pixel (0,0) = Red (#FF1122), Pixel (1,0) = Green (#11FF22).
	p0 := pixOff
	buf[p0+0], buf[p0+1], buf[p0+2] = 0x22, 0x11, 0xFF
	p1 := pixOff + 4
	buf[p1+0], buf[p1+1], buf[p1+2] = 0x22, 0xFF, 0x11

	rgba, hash, err := termDecodeXWDToRGBA(buf)
	if err != nil {
		t.Fatalf("termDecodeXWDToRGBA failed: %v", err)
	}
	if rgba.Bounds().Dx() != w || rgba.Bounds().Dy() != h || hash == 0 {
		t.Fatalf("unexpected RGBA geometry/hash: bounds=%v hash=%d", rgba.Bounds(), hash)
	}
	c0 := rgba.RGBAAt(0, 0)
	if c0.R != 0xFF || c0.G != 0x11 || c0.B != 0x22 {
		t.Fatalf("pixel (0,0) color mismatch: got %+v, want R=255 G=17 B=34", c0)
	}
	jpg, _, err := termEncodeXWDToJPEG(buf, 80)
	if err != nil || len(jpg) == 0 {
		t.Fatalf("termEncodeXWDToJPEG failed: %v", err)
	}
	dec, err := jpeg.Decode(bytes.NewReader(jpg))
	if err != nil || dec.Bounds().Dx() != w || dec.Bounds().Dy() != h {
		t.Fatalf("decoded JPEG mismatch: %v bounds=%v", err, dec.Bounds())
	}
}

func TestTermDesktopStopCleanNoOrphans(t *testing.T) {
	seedRootfs := termTestSeed("desktop/instances/alpine-1/rootfs")
	if _, err := os.Stat(seedRootfs); err != nil {
		seedRootfs = termTestSeed("desktop/linux/alpine") // a base rootfs with the desktop stack works too
	}
	if _, err := os.Stat(filepath.Join(seedRootfs, termDesktopStampFile)); err != nil {
		if _, err2 := os.Stat(filepath.Join(seedRootfs, ".argus_desktop_ok")); err2 != nil {
			t.Skip("pre-installed Alpine desktop rootfs not present in ~/.argus-local-test; skipping")
		}
	}
	if termIsolator() == "" {
		t.Skip("bwrap not available")
	}

	home := t.TempDir()
	t.Setenv("ARGUS_HOME", home)

	instID := "alpine-stop-test"
	instDir := termInstanceDir(instID)
	if err := os.MkdirAll(instDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := copyDirReflinkOrWalk(seedRootfs, termInstanceRootfs(instID)); err != nil {
		t.Fatalf("clone desktop rootfs failed: %v", err)
	}

	a := &App{}
	inst := TermInstance{
		ID:           instID,
		Name:         "Alpine Stop Test",
		DistroID:     "alpine",
		DistroName:   "Alpine Linux",
		State:        "running",
		Accent:       "#3ECF8E",
		DesktopReady: true,
		CreatedAt:    time.Now().UnixMilli(),
		LastActiveAt: time.Now().UnixMilli(),
	}
	if err := a.termWriteInstanceMeta(inst); err != nil {
		t.Fatalf("write instance meta failed: %v", err)
	}
	defer a.TermDesktopStop(instID)

	mgr := getTermMgr()

	for cycle := 0; cycle < 4; cycle++ {
		frame := a.TermDesktopStart(instID)
		if !frame.OK || frame.ImgB64 == "" || frame.Width != termDesktopW || frame.Height != termDesktopH {
			t.Fatalf("cycle %d: TermDesktopStart failed: %+v", cycle, frame)
		}

		if cycle%2 == 1 {
			// Exercise stopping a paused (SIGSTOP'd) desktop as well.
			if r := a.TermInstanceSetState(instID, "idle"); !r.OK {
				t.Fatalf("cycle %d: idle transition failed: %+v", cycle, r)
			}
		}

		if r := a.TermDesktopStream(instID, "test-sub", true); !r.OK {
			t.Fatalf("cycle %d: TermDesktopStream(enable) failed: %+v", cycle, r)
		}
		if r := a.TermDesktopStream(instID, "test-sub", false); !r.OK {
			t.Fatalf("cycle %d: TermDesktopStream(disable) failed: %+v", cycle, r)
		}

		// Verify open_app through persistent /tmp/.argus_launch stays non-erroring & fast XWD capture works.
		t0 := time.Now()
		frClick := a.TermDesktopInput(instID, TermDesktopInputReq{Action: "click", X: 300, Y: 240, NoFrame: true})
		if !frClick.OK {
			t.Fatalf("cycle %d: NoFrame click failed: %+v", cycle, frClick)
		}
		if elapsed := time.Since(t0); elapsed > 2*time.Second {
			t.Fatalf("cycle %d: persistent xdotool click took too long: %v", cycle, elapsed)
		}
		frType := a.TermDesktopInput(instID, TermDesktopInputReq{Action: "type", Text: "echo OK", NoFrame: true})
		if !frType.OK {
			t.Fatalf("cycle %d: NoFrame type failed: %+v", cycle, frType)
		}
		if _, err := os.Stat(filepath.Join(termInstanceTmp(instID), "Xvfb_screen0")); err == nil {
			tCap := time.Now()
			frLive := a.TermDesktopFrame(instID)
			if !frLive.OK || frLive.ImgB64 == "" {
				t.Fatalf("cycle %d: TermDesktopFrame failed: %+v", cycle, frLive)
			}
			if _, decErr := base64.StdEncoding.DecodeString(frLive.ImgB64); decErr != nil {
				t.Fatalf("cycle %d: invalid frame base64: %v", cycle, decErr)
			}
			if capElapsed := time.Since(tCap); capElapsed > 500*time.Millisecond {
				t.Fatalf("cycle %d: XWD frame capture exceeded 500ms: %v", cycle, capElapsed)
			}
		}

		mgr.mu.Lock()
		dp := mgr.desktops[instID]
		var trackedPIDs []int
		if dp != nil {
			trackedPIDs = append(trackedPIDs, termTreePIDs(dp.wmPID)...)
			trackedPIDs = append(trackedPIDs, termTreePIDs(dp.inputPID)...)
			trackedPIDs = append(trackedPIDs, termTreePIDs(dp.xvfbPID)...)
		}
		mgr.mu.Unlock()
		if len(trackedPIDs) < 2 {
			t.Fatalf("cycle %d: expected live wm + xvfb PIDs, got %v", cycle, trackedPIDs)
		}

		if r := a.TermDesktopStop(instID); !r.OK {
			t.Fatalf("cycle %d: TermDesktopStop failed: %+v", cycle, r)
		}

		deadline := time.Now().Add(2 * time.Second)
		for _, pid := range trackedPIDs {
			for time.Now().Before(deadline) {
				if err := syscall.Kill(pid, 0); err == syscall.ESRCH {
					break
				}
				time.Sleep(25 * time.Millisecond)
			}
			if err := syscall.Kill(pid, 0); err != syscall.ESRCH {
				t.Fatalf("cycle %d: process %d still alive after TermDesktopStop (err=%v)", cycle, pid, err)
			}
		}
	}
}
