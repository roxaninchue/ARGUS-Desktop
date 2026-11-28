//go:build windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// v0.23.1: the This Computer terminal on Windows runs in a ConPTY (Windows 10 1809+), so PowerShell,
// cmd and full-screen programs get a real console with colours, line editing and resize. Before this it
// printed "interactive PTY requires unix".

type conPTY struct {
	hpc       windows.Handle
	in        *os.File // what we write: the shell's keyboard
	out       *os.File // what we read: the console's output
	proc      windows.Handle
	closeHPC  sync.Once
	closePipe sync.Once
}

func (c *conPTY) Read(p []byte) (int, error)  { return c.out.Read(p) }
func (c *conPTY) Write(p []byte) (int, error) { return c.in.Write(p) }

// closeConsole ends the pseudo console; its last output is flushed and the output pipe then reads EOF.
func (c *conPTY) closeConsole() { c.closeHPC.Do(func() { windows.ClosePseudoConsole(c.hpc) }) }

func (c *conPTY) Close() error {
	c.closeConsole()
	c.closePipe.Do(func() { _ = c.in.Close(); _ = c.out.Close() })
	return nil
}

func conSize(cols, rows int) windows.Coord {
	if cols < 20 {
		cols = 80
	}
	if rows < 5 {
		rows = 24
	}
	return windows.Coord{X: int16(cols), Y: int16(rows)}
}

func termStartPTY(cmd *exec.Cmd, cols, rows int) (termPTY, error) {
	if cmd == nil || cmd.Path == "" {
		return nil, errors.New("no shell to start")
	}
	if cmd.Err != nil {
		return nil, cmd.Err
	}
	if err := windows.NewLazySystemDLL("kernel32.dll").NewProc("CreatePseudoConsole").Find(); err != nil {
		return nil, errors.New("this version of Windows has no ConPTY (needs Windows 10 1809 or later)")
	}
	var ptyIn, inW, outR, ptyOut windows.Handle
	if err := windows.CreatePipe(&ptyIn, &inW, nil, 0); err != nil {
		return nil, err
	}
	if err := windows.CreatePipe(&outR, &ptyOut, nil, 0); err != nil {
		windows.CloseHandle(ptyIn)
		windows.CloseHandle(inW)
		return nil, err
	}
	closeAll := func(hs ...windows.Handle) {
		for _, h := range hs {
			if h != 0 {
				windows.CloseHandle(h)
			}
		}
	}
	var hpc windows.Handle
	if err := windows.CreatePseudoConsole(conSize(cols, rows), ptyIn, ptyOut, 0, &hpc); err != nil {
		closeAll(ptyIn, inW, outR, ptyOut)
		return nil, err
	}
	// The console holds its own copies now.
	closeAll(ptyIn, ptyOut)

	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		windows.ClosePseudoConsole(hpc)
		closeAll(inW, outR)
		return nil, err
	}
	defer attrs.Delete()
	// The attribute's value is the HPCON itself, not a pointer to it.
	if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, *(*unsafe.Pointer)(unsafe.Pointer(&hpc)), unsafe.Sizeof(hpc)); err != nil {
		windows.ClosePseudoConsole(hpc)
		closeAll(inW, outR)
		return nil, err
	}

	si := windows.StartupInfoEx{ProcThreadAttributeList: attrs.List()}
	si.Cb = uint32(unsafe.Sizeof(si))
	// No inherited std handles: the child must talk to the pseudo console, not to Argus's own handles.
	si.Flags = windows.STARTF_USESTDHANDLES

	args := cmd.Args
	if len(args) == 0 {
		args = []string{cmd.Path}
	}
	line := make([]string, len(args))
	for i, a := range args {
		line[i] = syscall.EscapeArg(a)
	}
	appName, err := windows.UTF16PtrFromString(cmd.Path)
	if err != nil {
		windows.ClosePseudoConsole(hpc)
		closeAll(inW, outR)
		return nil, err
	}
	cmdLine, err := windows.UTF16PtrFromString(strings.Join(line, " "))
	if err != nil {
		windows.ClosePseudoConsole(hpc)
		closeAll(inW, outR)
		return nil, err
	}
	var dir *uint16
	if cmd.Dir != "" {
		if dir, err = windows.UTF16PtrFromString(cmd.Dir); err != nil {
			windows.ClosePseudoConsole(hpc)
			closeAll(inW, outR)
			return nil, err
		}
	}
	var env *uint16
	if cmd.Env != nil {
		env = conEnvBlock(cmd.Env)
	}
	var pi windows.ProcessInformation
	flags := uint32(windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT)
	if err := windows.CreateProcess(appName, cmdLine, nil, nil, false, flags, env, dir, &si.StartupInfo, &pi); err != nil {
		windows.ClosePseudoConsole(hpc)
		closeAll(inW, outR)
		return nil, err
	}
	windows.CloseHandle(pi.Thread)

	proc, err := os.FindProcess(int(pi.ProcessId))
	if err != nil {
		windows.TerminateProcess(pi.Process, 1)
		windows.CloseHandle(pi.Process)
		windows.ClosePseudoConsole(hpc)
		closeAll(inW, outR)
		return nil, err
	}
	cmd.Process = proc // cmd.Wait and Process.Kill work as for a started command

	c := &conPTY{hpc: hpc, in: os.NewFile(uintptr(inW), "conpty-in"), out: os.NewFile(uintptr(outR), "conpty-out"), proc: pi.Process}
	// A ConPTY's output pipe never reads EOF while the console is open, even after the shell exits.
	// Close the console once the shell is gone, so the read loop ends and reports the exit code.
	go func() {
		windows.WaitForSingleObject(c.proc, windows.INFINITE)
		time.Sleep(150 * time.Millisecond) // let the last output reach the pipe
		c.closeConsole()
		windows.CloseHandle(c.proc)
	}()
	return c, nil
}

// conEnvBlock is env as CreateProcess wants it: sorted NAME=value strings, each NUL-ended, then a NUL.
func conEnvBlock(env []string) *uint16 {
	seen := map[string]int{}
	var kept []string
	for _, kv := range env {
		k := strings.ToUpper(strings.SplitN(kv, "=", 2)[0])
		if i, ok := seen[k]; ok && k != "" {
			kept[i] = kv // later wins, like exec.Cmd
			continue
		}
		seen[k] = len(kept)
		kept = append(kept, kv)
	}
	sort.SliceStable(kept, func(i, j int) bool { return strings.ToUpper(kept[i]) < strings.ToUpper(kept[j]) })
	var b []uint16
	for _, kv := range kept {
		if strings.IndexByte(kv, 0) >= 0 {
			continue
		}
		b = append(b, utf16.Encode([]rune(kv))...)
		b = append(b, 0)
	}
	b = append(b, 0)
	if len(b) == 1 {
		b = append(b, 0)
	}
	return &b[0]
}

func termResizePTY(p termPTY, cols, rows int) error {
	c, ok := p.(*conPTY)
	if !ok || c == nil {
		return nil
	}
	return windows.ResizePseudoConsole(c.hpc, conSize(cols, rows))
}

func termLiveHostCwd(pid int, fallback string) string { return fallback }

func termForegroundBusy(p termPTY, shellPID int) bool { return false }

func termKillPTYProcess(cmd *exec.Cmd) {
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func termKillProcessTreeHard(cmd *exec.Cmd) {
	termKillPTYProcess(cmd)
}

func termProcessTreeRSSKB(rootPID int) int64 { return 0 }

func termSignalProcessTree(rootPID int, sig syscall.Signal) {}

// v0.23.1: idle (pause) / resume of instance processes is Linux-only; no-ops here keep the Windows build green.
func termPauseTree(rootPID int)  {}
func termResumeTree(rootPID int) {}
