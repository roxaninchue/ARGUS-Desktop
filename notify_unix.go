//go:build !windows

package main

// prepareNativeNotify: nothing to register before native notifications start (macOS reads the bundle's Info.plist,
// Linux talks to org.freedesktop.Notifications directly). Windows: notify_windows.go.
func prepareNativeNotify() {}
