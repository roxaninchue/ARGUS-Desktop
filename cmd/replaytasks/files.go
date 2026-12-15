package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"sort"
	"sync"
)

// mineToFiles runs mine and writes each task and skip to its file the moment it is judged, so a run that
// stops part way (a full disk, a killed shell) keeps what it found. With resume, what the files already hold
// is kept and those candidates are not judged again. At the end both files are rewritten newest first.
func mineToFiles(o mineOptions, out, skips string, resume bool) (Result, error) {
	var oldTasks []Task
	var oldSkips []Skip
	if resume {
		var err error
		if oldTasks, err = readJSONL[Task](out); err != nil {
			return Result{}, err
		}
		if skips != "" {
			if oldSkips, err = readJSONL[Skip](skips); err != nil {
				return Result{}, err
			}
		}
		o.Done = map[string]bool{}
		for _, t := range oldTasks {
			o.Done[t.FixSHA] = true
		}
		for _, s := range oldSkips {
			o.Done[s.SHA] = true
		}
	}
	tw, err := openAppend(out, resume)
	if err != nil {
		return Result{}, err
	}
	defer tw.Close()
	var sw *os.File
	if skips != "" {
		if sw, err = openAppend(skips, resume); err != nil {
			return Result{}, err
		}
		defer sw.Close()
	}
	var mu sync.Mutex
	var writeErr error
	o.Emit = func(t *Task, s *Skip) {
		mu.Lock()
		defer mu.Unlock()
		var line []byte
		f := tw
		if t != nil {
			line, _ = marshalLine(t)
		} else if sw != nil {
			line, _ = marshalLine(s)
			f = sw
		} else {
			return
		}
		if _, err := f.Write(line); err != nil && writeErr == nil {
			writeErr = err
		}
	}
	res, err := mine(o)
	if err != nil {
		return res, err
	}
	if writeErr != nil {
		return res, writeErr
	}
	if !o.Validate {
		// Nothing was emitted: selection only.
		return res, writeJSONL(out, res.Tasks)
	}
	order := map[string]int{}
	for i, sha := range res.Order {
		order[sha] = i
	}
	tasks := append(oldTasks, res.Tasks...)
	sort.SliceStable(tasks, func(i, j int) bool { return order[tasks[i].FixSHA] < order[tasks[j].FixSHA] })
	all := append(oldSkips, res.Skips...)
	sort.SliceStable(all, func(i, j int) bool { return order[all[i].SHA] < order[all[j].SHA] })
	res.Tasks, res.Skips = tasks, all
	res.SkipReasons = map[string]int{}
	for _, s := range all {
		res.SkipReasons[s.Reason]++
	}
	if err := writeJSONL(out, tasks); err != nil {
		return res, err
	}
	if skips != "" {
		if err := writeJSONL(skips, all); err != nil {
			return res, err
		}
	}
	return res, nil
}

func openAppend(file string, keep bool) (*os.File, error) {
	flags := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	if keep {
		flags = os.O_CREATE | os.O_WRONLY | os.O_APPEND
	}
	return os.OpenFile(file, flags, 0o644)
}

func marshalLine(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	err := enc.Encode(v)
	return b.Bytes(), err
}

// readJSONL reads one JSON object per line; a missing file is empty, and a last line cut short by a crash is
// dropped.
func readJSONL[T any](file string) ([]T, error) {
	f, err := os.Open(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []T
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		if len(bytes.TrimSpace(sc.Bytes())) == 0 {
			continue
		}
		var v T
		if err := json.Unmarshal(sc.Bytes(), &v); err != nil {
			continue
		}
		out = append(out, v)
	}
	return out, sc.Err()
}
