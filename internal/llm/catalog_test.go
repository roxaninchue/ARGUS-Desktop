package llm

import (
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
)

// The owner, 2026-12-04: argus-packet failed the tools eval (27/39), so it is chat only.
func TestArgusPacketIsChatOnly(t *testing.T) {
	if CanUseTools(config.ArgusID, "argus-packet") {
		t.Fatal("argus-packet should not get tool turns")
	}
	if !CanUseTools(config.ArgusID, "argus-auto") {
		t.Fatal("argus-auto keeps tool turns")
	}
}
