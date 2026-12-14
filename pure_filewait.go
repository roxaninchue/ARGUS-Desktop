package main

// Waiting for a file (Finn, 2026-12-14: "file_search and doc_read should return as soon as the file is ready, not
// after a fixed delay"). A model waiting for a file another program writes (a report a job exports, a PDF a converter
// prints, a log line a build adds) used to sleep a guessed number of seconds and then read: too early it read half a
// file or nothing, too late it wasted the difference. Now both tools take wait, in seconds:
//
//   - doc_read {path, wait}: waits until the document exists and is whole, then reads it at once. Whole means its size
//     and modification time held still for fileSettle, and, for a format that says where it ends, that the end is
//     there: a PDF's %%EOF, a .docx/.xlsx/.pptx's zip directory. A file that is already whole is read with no wait.
//   - file_search {pattern, path, glob, wait}: when nothing matches yet, searches again each time the files under the
//     folder change, and returns the first time something matches.
//
// Both look every fileLook, which is the delay between the file being ready and the read; the wait is only an upper
// bound, never a fixed delay. Stop ends a wait.

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/dockit"
)

const (
	fileWaitMax = 600 // seconds: the longest wait one call takes
	fileSettle  = 300 * time.Millisecond
)

// fileLook is how often a wait looks at the file (a variable for tests).
var fileLook = 100 * time.Millisecond

// fileWaitKeys are other agents' names for wait.
var fileWaitKeys = []string{"wait", "wait_s", "wait_seconds", "waitSeconds", "wait_for_seconds", "timeout", "timeout_s"}

// fileWaitOf is the call's wait (0 = none), at most fileWaitMax seconds.
func fileWaitOf(m map[string]any) time.Duration {
	n, ok := firstInt(m, fileWaitKeys)
	if !ok || n <= 0 {
		return 0
	}
	return time.Duration(min(n, fileWaitMax)) * time.Second
}

// fileSnap is what a look sees of a file.
type fileSnap struct {
	ok   bool
	size int64
	mod  time.Time
}

func snapFile(full string) fileSnap {
	st, err := os.Stat(full)
	if err != nil || st.IsDir() {
		return fileSnap{}
	}
	return fileSnap{ok: true, size: st.Size(), mod: st.ModTime()}
}

// docComplete says whether a document's bytes reach its end marker; true for a format that has none.
func docComplete(full string, k dockit.Kind) bool {
	f, err := os.Open(full)
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() == 0 {
		return false
	}
	var tailN int64
	var mark []byte
	switch k {
	case dockit.PDF:
		tailN, mark = 2048, []byte("%%EOF")
	case dockit.DOCX, dockit.XLSX, dockit.PPTX:
		tailN, mark = 66000, []byte("PK\x05\x06") // the zip's end-of-central-directory record
	default:
		return true
	}
	tailN = min(tailN, st.Size())
	buf := make([]byte, tailN)
	if _, err := f.ReadAt(buf, st.Size()-tailN); err != nil && err != io.EOF {
		return false
	}
	return bytes.Contains(buf, mark)
}

// waitDocReady waits up to d for full to exist and be whole (its size and time still for fileSettle, and its end
// marker there). It returns how long it waited and whether the file is ready; a ready file returns at once.
func waitDocReady(ctx context.Context, full string, k dockit.Kind, d time.Duration) (time.Duration, bool) {
	start := time.Now()
	var last fileSnap
	var stillSince time.Time
	for {
		cur := snapFile(full)
		now := time.Now()
		switch {
		case !cur.ok || cur.size == 0:
			stillSince = time.Time{}
		case cur != last:
			stillSince = now
		}
		last = cur
		if cur.ok && cur.size > 0 && !stillSince.IsZero() {
			// A file that was already there and whole when the wait began needs no settle time.
			settled := now.Sub(stillSince) >= fileSettle || (now.Sub(start) < fileLook && now.Sub(cur.mod) >= fileSettle)
			if settled && docComplete(full, k) {
				return time.Since(start), true
			}
		}
		if time.Since(start) >= d {
			return time.Since(start), false
		}
		if err := fileSleep(ctx, fileLook); err != nil {
			return time.Since(start), false
		}
	}
}

func fileSleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// treeStamp is a cheap fingerprint of the files under root (count, total size, newest change), so a search waiting
// for a match runs again only when something there changed. At most fileStampMax entries are looked at.
const fileStampMax = 20000

func treeStamp(root string) [3]int64 {
	var n, size, newest int64
	_ = filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if e.IsDir() && p != root && (strings.HasPrefix(e.Name(), ".") || e.Name() == "node_modules") {
			return filepath.SkipDir
		}
		n++
		if n > fileStampMax {
			return filepath.SkipAll
		}
		if info, err := e.Info(); err == nil {
			size += info.Size()
			if t := info.ModTime().UnixNano(); t > newest {
				newest = t
			}
		}
		return nil
	})
	return [3]int64{n, size, newest}
}

// searchFound is true for a file_search result that found something.
func searchFound(out string) bool {
	o := strings.TrimSpace(out)
	if o == "" {
		return false
	}
	l := strings.ToLower(o)
	return !(strings.HasPrefix(l, "no match") || strings.HasPrefix(l, "nothing") || strings.HasPrefix(l, "error") ||
		strings.HasPrefix(l, "not ") || strings.HasPrefix(l, "no files"))
}

// waitSearch runs search, and while it finds nothing and d hasn't passed, runs it again each time the files under
// root change. It returns the last result, how long it waited, and whether it matched.
func waitSearch(ctx context.Context, root string, d time.Duration, search func() string) (string, time.Duration, bool) {
	start := time.Now()
	out := search()
	if searchFound(out) || d <= 0 {
		return out, 0, searchFound(out)
	}
	stamp := treeStamp(root)
	for time.Since(start) < d {
		if err := fileSleep(ctx, fileLook); err != nil {
			return out, time.Since(start), false
		}
		if s := treeStamp(root); s != stamp {
			stamp = s
			out = search()
			if searchFound(out) {
				return out, time.Since(start), true
			}
		}
	}
	return out, time.Since(start), false
}
