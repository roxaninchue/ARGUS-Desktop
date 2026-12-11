//go:build !linux

package main

// Elsewhere a notification response is always a click: macOS and Windows report a dismissal separately or not at
// all. Linux: notify_click_linux.go.
func watchNotifyActions() {}

func notificationWasClicked() bool { return true }
