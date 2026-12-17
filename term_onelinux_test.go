package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Linux computers are Debian only: the catalog offers This PC and Debian, a request for another distro is told
// so, the base images of retired distros are removed at start while instances made from them stay, and a bot
// saved with a retired distro is given Debian.
func TestOnlyDebianIsOffered(t *testing.T) {
	if len(termDistroSpecs) != 1 || termDistroSpecs[0].ID != termDefaultDistro || termDefaultDistro != "debian" {
		t.Fatalf("specs: %+v", termDistroSpecs)
	}
	d := termDistroSpecs[0]
	if !strings.Contains(d.DesktopAppsCmd, "chromium") || !strings.Contains(d.DevSetupCmd, "apt-get") {
		t.Fatalf("debian spec: %+v", d)
	}
	ids := []string{}
	for _, c := range termDistroCatalog() {
		ids = append(ids, c.ID)
	}
	if strings.Join(ids, ",") != "host,debian" {
		t.Fatalf("catalog: %v", ids)
	}
	for _, id := range termRetiredDistros {
		if termFindDistroSpec(id) != nil {
			t.Fatalf("%s still offered", id)
		}
		if m := termOnlyDebianMsg(id); !strings.Contains(m, "Debian") || !strings.Contains(m, id) {
			t.Fatalf("message for %s: %s", id, m)
		}
	}
	if k := (&App{}).BotKits(); len(k.Distros) != 1 || k.Distros[0] != "debian" {
		t.Fatalf("bot distros: %v", k.Distros)
	}
}

func TestRetiredBasesArePrunedInstancesKept(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	for _, id := range append([]string{termDefaultDistro}, termRetiredDistros...) {
		if err := os.MkdirAll(filepath.Join(termDistroDir(id), "etc"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Arch's image ships read-only directories; removal must still work.
	_ = os.WriteFile(filepath.Join(termDistroDir("arch"), "etc", "os-release"), []byte("ID=arch\n"), 0o644)
	_ = os.Chmod(filepath.Join(termDistroDir("arch"), "etc"), 0o555)
	inst := filepath.Join(termInstanceRootfs("alpine-3"), "root")
	if err := os.MkdirAll(inst, 0o755); err != nil {
		t.Fatal(err)
	}
	termPruneRetiredBases()
	for _, id := range termRetiredDistros {
		if _, err := os.Stat(termDistroDir(id)); !os.IsNotExist(err) {
			t.Errorf("%s base still there (%v)", id, err)
		}
	}
	if _, err := os.Stat(termDistroDir(termDefaultDistro)); err != nil {
		t.Errorf("debian base removed: %v", err)
	}
	if _, err := os.Stat(inst); err != nil {
		t.Errorf("an instance made from a retired distro was removed: %v", err)
	}
	termPruneRetiredBases() // nothing left to do is fine
}

func TestCreateWithRetiredDistroIsRefused(t *testing.T) {
	if termIsolator() == "" {
		t.Skip("no bubblewrap")
	}
	t.Setenv("ARGUS_HOME", t.TempDir())
	r := (&App{}).TermInstanceCreate("fedora", "")
	if r.OK || !strings.Contains(r.Error, "Debian") {
		t.Fatalf("create fedora: %+v", r)
	}
}
