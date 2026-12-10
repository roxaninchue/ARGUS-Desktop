//go:build !darwin

package main

// termPrepareLinuxFS: only macOS needs a case-sensitive volume for the desktop folder.
func termPrepareLinuxFS(string) {}
