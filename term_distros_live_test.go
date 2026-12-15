//go:build live && linux

package main

// Every distro's desktop starts on a new instance while its dev tools are still installing in the background (the
// race that failed Ubuntu with apt's lock). Downloads each distro once into ARGUS_HOME. Needs bubblewrap and network:
//
//	ARGUS_HOME=/tmp/argus-distros ARGUS_DISTROS=alpine,ubuntu go test -tags live -run TestTermDistrosDesktopLive -v -timeout 90m .

import (
	"os"
	"strings"
	"testing"
)

func TestTermDistrosDesktopLive(t *testing.T) {
	if termIsolator() == "" {
		t.Skip("no bubblewrap")
	}
	ids := []string{}
	for _, s := range termDistroSpecs {
		ids = append(ids, s.ID)
	}
	if v := os.Getenv("ARGUS_DISTROS"); v != "" {
		ids = strings.Split(v, ",")
	}
	a := &App{}
	for _, id := range ids {
		t.Run(id, func(t *testing.T) {
			if r := a.TermDistroInstall(id); !r.OK {
				t.Fatalf("install: %s", r.Error)
			}
			r := a.TermInstanceCreate(id, id+"-desktop-check")
			if !r.OK {
				t.Fatalf("create: %s", r.Error)
			}
			defer a.TermInstanceDelete(r.Instance.ID)
			f := a.TermDesktopStart(r.Instance.ID)
			defer a.TermDesktopStop(r.Instance.ID)
			if !f.OK || f.Width == 0 {
				t.Fatalf("desktop: %s", f.Error)
			}
			t.Logf("%s desktop up: %dx%d", id, f.Width, f.Height)
		})
	}
}
