package main

// Storage (Dec 2026): what Argus keeps on disk, and a safe way to give it back.
//
// One machine had 13 GB in ~/.argus/desktop, nearly all of it in stopped Linux instances nobody had
// opened for weeks, plus 924 MB of checkpoints. Doctor › Storage lists each instance with its size,
// state and last use, so the user can remove the ones they no longer need (a running one, This PC, or
// a bot's own computer is never offered), and trims checkpoints to the newest few per folder.
// Sizes come from one walk, cached for a minute, so opening the page twice costs one walk.

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

type StorageItem struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"` // "instance" | "checkpoints" | "chats" | "other"
	Bytes     int64  `json:"bytes"`
	Files     int    `json:"files"`
	State     string `json:"state,omitempty"`
	Distro    string `json:"distro,omitempty"`
	Owner     string `json:"owner,omitempty"`
	LastUsed  int64  `json:"last_used,omitempty"` // unix ms
	Removable bool   `json:"removable"`
	Why       string `json:"why,omitempty"` // why it can't be removed
}

type StorageReport struct {
	Root   string        `json:"root"`
	Total  int64         `json:"total"`
	Files  int           `json:"files"`
	Items  []StorageItem `json:"items"`
	Stale  int64         `json:"stale"` // bytes in stopped instances unused for 14 days or more
	TookMS int64         `json:"took_ms"`
	Error  string        `json:"error,omitempty"`
}

type StorageResp struct {
	OK      bool   `json:"ok"`
	Freed   int64  `json:"freed"`
	Removed int    `json:"removed"`
	Msg     string `json:"msg,omitempty"`
	Error   string `json:"error,omitempty"`
}

var storageCache struct {
	mu  sync.Mutex
	at  time.Time
	rep StorageReport
}

const storageStaleAfter = 14 * 24 * time.Hour

// storageWalk sums the bytes and files under p, and the newest modification time it saw.
func storageWalk(p string) (bytes int64, files int, newest time.Time) {
	_ = filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		bytes += info.Size()
		files++
		if t := info.ModTime(); t.After(newest) {
			newest = t
		}
		return nil
	})
	return
}

// StorageReport lists what Argus keeps on disk. fresh skips the one-minute cache.
func (a *App) StorageReport(fresh bool) StorageReport {
	storageCache.mu.Lock()
	defer storageCache.mu.Unlock()
	if !fresh && time.Since(storageCache.at) < time.Minute && storageCache.rep.Root != "" {
		return storageCache.rep
	}
	start := time.Now()
	rep := StorageReport{Root: termDesktopRoot(), Items: []StorageItem{}}
	insts := map[string]TermInstance{}
	for _, in := range a.TermInstances() {
		insts[in.ID] = in
	}
	if ents, err := os.ReadDir(termInstancesRoot()); err == nil {
		for _, e := range ents {
			if !e.IsDir() {
				continue
			}
			b, n, newest := storageWalk(filepath.Join(termInstancesRoot(), e.Name()))
			it := StorageItem{ID: e.Name(), Name: e.Name(), Kind: "instance", Bytes: b, Files: n, State: "stopped", Removable: true}
			if in, ok := insts[e.Name()]; ok {
				if in.Name != "" {
					it.Name = in.Name
				}
				it.State, it.Distro, it.Owner = in.State, in.DistroName, in.OwnerName
				if in.LastActiveAt > 0 {
					it.LastUsed = in.LastActiveAt
				}
			}
			if it.LastUsed == 0 && !newest.IsZero() {
				it.LastUsed = newest.UnixMilli()
			}
			switch {
			case it.State == "running" || it.State == "idle":
				it.Removable, it.Why = false, "Running now. Stop it first."
			case it.Owner != "":
				it.Removable, it.Why = false, "A bot's own computer. Remove it from the bot."
			case a != nil && a.prefs.Workspace == it.ID:
				it.Removable, it.Why = false, "Your current workspace."
			}
			if it.Removable && it.LastUsed > 0 && time.Since(time.UnixMilli(it.LastUsed)) >= storageStaleAfter {
				rep.Stale += it.Bytes
			}
			rep.Items = append(rep.Items, it)
		}
	}
	sort.Slice(rep.Items, func(i, j int) bool { return rep.Items[i].Bytes > rep.Items[j].Bytes })
	for _, x := range []struct{ id, name, kind, path string }{
		{"checkpoints", "Checkpoints", "checkpoints", termCheckpointsRoot()},
		{"chats", "Chats", "chats", filepath.Join(termDesktopRoot(), "chats")},
	} {
		b, n, newest := storageWalk(x.path)
		it := StorageItem{ID: x.id, Name: x.name, Kind: x.kind, Bytes: b, Files: n, Removable: x.kind == "checkpoints"}
		if !newest.IsZero() {
			it.LastUsed = newest.UnixMilli()
		}
		if x.kind == "chats" {
			it.Why = "Your conversations. Delete chats from the chat list."
		}
		rep.Items = append(rep.Items, it)
	}
	tb, tn, _ := storageWalk(termDesktopRoot())
	rep.Total, rep.Files = tb, tn
	var counted int64
	for _, it := range rep.Items {
		counted += it.Bytes
	}
	if other := tb - counted; other > 0 {
		rep.Items = append(rep.Items, StorageItem{ID: "other", Name: "Everything else", Kind: "other", Bytes: other, Why: "The Debian base image, caches and settings Argus needs."})
	}
	rep.TookMS = time.Since(start).Milliseconds()
	storageCache.rep, storageCache.at = rep, time.Now()
	return rep
}

// StorageRemoveInstance deletes a stopped instance the report offered as removable.
func (a *App) StorageRemoveInstance(id string) StorageResp {
	rep := a.StorageReport(true)
	for _, it := range rep.Items {
		if it.Kind != "instance" || it.ID != id {
			continue
		}
		if !it.Removable {
			return StorageResp{Error: it.Why}
		}
		r := a.TermInstanceDelete(id)
		storageCache.mu.Lock()
		storageCache.at = time.Time{}
		storageCache.mu.Unlock()
		if !r.OK {
			return StorageResp{Error: r.Error}
		}
		return StorageResp{OK: true, Freed: it.Bytes, Removed: 1, Msg: "Removed " + it.Name}
	}
	return StorageResp{Error: "No instance called " + id + "."}
}

// StoragePruneCheckpoints keeps the newest keep checkpoints per folder (default five).
func (a *App) StoragePruneCheckpoints(keep int) StorageResp {
	if keep <= 0 {
		keep = termMaxCheckpointsPerDir
	}
	freed, n := termPruneCheckpointsKeep(keep)
	storageCache.mu.Lock()
	storageCache.at = time.Time{}
	storageCache.mu.Unlock()
	return StorageResp{OK: true, Freed: freed, Removed: n}
}
