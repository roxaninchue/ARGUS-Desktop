//go:build windows

package main

// Windows toasts. Wails registers Argus under an AppUserModelID named after its executable ("Argus.exe") with a COM
// activator, so a click reaches notificationClicked. Left alone, the toast's header shows that file name (for the
// portable build "argus-desktop-v0.33.2-windows-amd64-portable.exe"); this names it Argus before Wails' own
// registration runs (it only fills values that are missing). The same ID lets command toasts (scheduled jobs)
// show as Argus too (internal/notify, {aumid}).

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/registry"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/notify"
)

func init() {
	if exe, err := os.Executable(); err == nil {
		notify.AppID = filepath.Base(exe)
	}
}

// prepareNativeNotify writes the toast's display name for this executable's AppUserModelID.
func prepareNativeNotify() {
	id := notify.AppID
	if id == "" {
		return
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Classes\AppUserModelId\`+id, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	if v, _, err := k.GetStringValue("DisplayName"); err != nil || v == "" || v == id {
		_ = k.SetStringValue("DisplayName", brand.NAME)
	}
}
