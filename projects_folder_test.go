package main

import "testing"

// Unreleased (the owner, 9 Dec 2026: "exiting a project chat still has me in the same project folder in normal chat").
func TestLeavingProjectRestoresChatFolder(t *testing.T) {
	a := testApp(t)
	a.pv = &preview{}
	chat, proj := t.TempDir(), t.TempDir()
	a.SetFolder(chat)
	p, err := a.CreateProject(proj, "Proj")
	if err != nil {
		t.Fatal(err)
	}
	if a.prefs.Folder != proj {
		t.Fatalf("in the project the folder is %q, want %q", a.prefs.Folder, proj)
	}
	back := a.OpenProject("")
	if a.prefs.Folder != chat || back.Folder != chat {
		t.Fatalf("after leaving the project the folder is %q (returned %q), want %q", a.prefs.Folder, back.Folder, chat)
	}
	// Project to project keeps the normal chat's folder; leaving from the second still goes back to it.
	a.OpenProject(p.ID)
	other := t.TempDir()
	q, _ := a.CreateProject(other, "Other")
	a.OpenProject(q.ID)
	if a.OpenProject(""); a.prefs.Folder != chat {
		t.Fatalf("after two projects the folder is %q, want %q", a.prefs.Folder, chat)
	}
	// General to General changes nothing.
	a.SetFolder(proj)
	if a.OpenProject(""); a.prefs.Folder != proj {
		t.Fatalf("General to General moved the folder to %q", a.prefs.Folder)
	}
}
