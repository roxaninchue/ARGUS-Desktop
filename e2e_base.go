//go:build e2e

package main

// Test builds only (go build -tags 'webkit2_41 e2e'): ARGUS_E2E_BASE points the Argus provider at another address of
// the same gateway, for an end-to-end run from a machine where the usual host can't be reached as itself. The key
// comes from ARGUS_API_KEY, as in every build. Release builds don't compile this file.

import (
	"os"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
)

func init() {
	if b := strings.TrimSpace(os.Getenv("ARGUS_E2E_BASE")); b != "" {
		if !strings.HasSuffix(b, "/") {
			b += "/"
		}
		config.SetBase(config.ArgusID, b)
	}
}
