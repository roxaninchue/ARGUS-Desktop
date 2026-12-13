package main

import (
	"os"
	"testing"
)

// The open panel tab keeps its whole name: with min-width 0 and a clipped label it shrank with a narrow column (6 px
// at 120 px wide) and its text could stay unpainted after the column widened, leaving the Overview tab an icon alone.
func TestPanelTabOpenLabelNeverSqueezed(t *testing.T) {
	b, err := os.ReadFile("frontend/dist/panels.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(b)
	if v := cssEffective(css, ".pg-tab.on", "min-width"); v != "max-content" {
		t.Fatalf("open tab min-width %q, want max-content", v)
	}
	if v := cssEffective(css, ".pg-tab.on span", "overflow"); v != "visible" {
		t.Fatalf("open tab label overflow %q, want visible", v)
	}
	if v := cssEffective(css, ".pg-col:not([data-place=\"float\"]) .pg-super:not([data-n=\"1\"]):not([data-n=\"2\"]) .pg-tab:not(.on) span", "display"); v != "none" {
		t.Fatalf("the other tabs still give way (3+ tabs show icons only): %q", v)
	}
}
