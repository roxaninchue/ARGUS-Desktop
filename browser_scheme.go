package main

import (
	"os"
	"strings"
)

// browserColorScheme is the colour scheme pages in Argus's browser are told the user prefers (Finn, 12 Dec 2026:
// Hark loaded black in Argus's browser and grey-and-white in his Chrome). The engine had followed the app's dark
// theme, so every site that honours prefers-color-scheme turned dark. Pages now load light, as a browser does by
// default, unless ARGUS_BROWSER_SCHEME is "dark" or "auto" (follow the system).
func browserColorScheme() string {
	switch v := strings.ToLower(strings.TrimSpace(os.Getenv("ARGUS_BROWSER_SCHEME"))); v {
	case "dark", "auto":
		return v
	}
	return "light"
}
