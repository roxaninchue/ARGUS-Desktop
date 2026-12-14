package tools

// codeDeletes: a script's delete calls, read with the script's imports resolved (B4, Push B review 2026-12-14).
//
// run_code's delete check matched call text (shutil.rmtree, fs.rmSync), so these ran in Full access with no card:
//
//	from shutil import rmtree as r; r('src')      __import__('shutil').rmtree('src')
//	const {rmSync: zap} = require('node:fs')      import {rm as r} from 'fs/promises'
//	import o "os"; o.RemoveAll("src")             Deno.removeSync, FileUtils.rm_rf, Directory.Delete, fs::remove_dir_all
//
// Each language gets a small resolver: its import statements (aliases, from-imports, destructuring, __import__,
// require, Go import aliases, Rust use) are read into a map from a local name to module.func, then every call in
// the code (with its strings and comments blanked) is resolved through that map and checked against the module's
// delete functions. A call whose name isn't bound to the module (a function of the script's own called rmtree, a
// list's .remove) isn't a delete. Languages whose delete calls can't be renamed by an import (Deno, Ruby, .NET,
// PowerShell, Perl/PHP builtins) are matched by their exact call names. It is still a reading of the text, not of
// what runs: getattr(shutil, 'rm' + 'tree') gets past it.

import (
	"regexp"
	"strings"
)

// deleteFuncs are each module's functions that delete files or folders.
var deleteFuncs = map[string]map[string]bool{
	"os":     set("remove", "unlink", "rmdir", "removedirs"),
	"shutil": set("rmtree"),
	"fs":     set("rm", "rmSync", "rmdir", "rmdirSync", "unlink", "unlinkSync", "remove", "removeSync", "emptyDir", "emptyDirSync"),
	"goos":   set("Remove", "RemoveAll"),
	"rustfs": set("remove_dir_all", "remove_file", "remove_dir"),
}

// moveFuncs delete when their target is the null device: shutil.move(f, '/dev/null'), os.rename(f, os.devnull).
var moveFuncs = map[string]map[string]bool{"shutil": set("move"), "os": set("rename", "replace")}

var (
	codeStrings = regexp.MustCompile(`(?s)"""(.*?)"""|'''(.*?)'''|"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'|` + "`(?:\\\\.|[^`\\\\])*`")
	codeComment = regexp.MustCompile(`(?m)(^|\s)(#|//)[^\n]*`)
	// a call: a dotted (or ::) name followed by ( — or, for Ruby, by a space and an argument.
	codeCall = regexp.MustCompile(`(^|[^\w.$:])((?:[A-Za-z_$][\w$]*(?:\.|::))*[A-Za-z_$][\w$]*)\s*\(`)

	pyImport     = regexp.MustCompile(`(?m)^[ \t]*import[ \t]+([\w., \t]+?)[ \t]*(?:#.*)?$`)
	pyFrom       = regexp.MustCompile(`(?m)^[ \t]*from[ \t]+([\w.]+)[ \t]+import[ \t]+(\([^)]*\)|[^\n#]+)`)
	pyDunder     = regexp.MustCompile(`(?:__import__|importlib\.import_module)\(\s*['"]([\w.]+)['"]\s*\)`)
	jsRequire    = regexp.MustCompile(`(?:require|(?:await\s+)?import)\(\s*['"](?:node:)?(fs|fs/promises|fs-extra)['"]\s*\)(\.promises)?`)
	jsImportFrom = regexp.MustCompile(`import\s+([^'";]+?)\s+from\s+['"](?:node:)?(fs|fs/promises|fs-extra)['"]`)
	jsBind       = regexp.MustCompile(`(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*=\s*([A-Za-z_$][\w$.]*)\s*(?:[;\n]|$)`)
	pyDunderSet  = regexp.MustCompile(`(?m)^[ \t]*([A-Za-z_]\w*)[ \t]*=[ \t]*(?:__import__|importlib\.import_module)\(\s*['"]([\w.]+)['"]\s*\)`)
	jsDestruct   = regexp.MustCompile(`(?:const|let|var)\s*\{([^}]*)\}\s*=\s*(?:await\s+)?([A-Za-z_$][\w$.]*)`)
	goImport     = regexp.MustCompile(`(?m)^\s*(?:import\s+)?([\w.]+\s+)?"os"\s*$`)
	rustUse      = regexp.MustCompile(`\buse\s+std::fs(?:::(\w+)(?:\s+as\s+(\w+))?|::\{([^}]*)\})?\s*;`)
	pyAssign     = regexp.MustCompile(`(?m)^[ \t]*([A-Za-z_]\w*)[ \t]*=[ \t]*([A-Za-z_][\w.]*)[ \t]*$`)

	// calls whose names an import can't change
	fixedDeletes = regexp.MustCompile(`\b(Deno\.(?:removeSync|remove))\s*\(|\b(FileUtils\.(?:rm_rf|rm_r|rm_f|rmtree|rm|remove_dir|remove_entry_secure|remove_entry|remove|rmdir))\b|(?:^|[^\w.])(File\.(?:delete|unlink)|Dir\.(?:delete|rmdir|unlink))\s*[(\s]|(?:\bSystem\.IO\.|\[System\.IO\.|\b)(Directory|File)\]?(?:\.|::)Delete\s*\(|\b(Remove-Item)\b|(?:^|[^\w.$>:])(unlink|rmdir)\s*[(\s$@]`)
	// Perl's File::Path deletes, once the code loads it
	perlPath   = regexp.MustCompile(`(?:^|[^\w.$>:])(remove_tree|rmtree)\s*\(`)
	pathMethod = regexp.MustCompile(`\.(unlink|rmdir)\s*\(`)
)

// blankCode is code with the text of its strings and comments blanked (quotes kept), so a name in a message or a
// comment isn't a call.
func blankCode(code string) string {
	s := codeStrings.ReplaceAllStringFunc(code, func(m string) string {
		q := m[:1]
		if strings.HasPrefix(m, `"""`) || strings.HasPrefix(m, `'''`) {
			q = m[:3]
		}
		return q + strings.Repeat(" ", max(0, len(m)-2*len(q))) + q
	})
	return codeComment.ReplaceAllStringFunc(s, func(m string) string { // same length: offsets stay valid
		return strings.Map(func(r rune) rune {
			if r == '\n' || r == ' ' || r == '\t' {
				return r
			}
			return ' '
		}, m)
	})
}

// codeBinds reads a script's imports into local name → module (os, shutil, fs, goos, rustfs) or module.func.
func codeBinds(code string) map[string]string {
	b := map[string]string{}
	py := strings.ReplaceAll(code, ";", "\n") // import shutil; shutil.rmtree(…) on one line (python -c)
	// Python: import a, b as c / from m import f, g as h / x = __import__('m') / x = importlib.import_module('m')
	for _, m := range pyImport.FindAllStringSubmatch(py, -1) {
		for _, part := range strings.Split(m[1], ",") {
			f := strings.Fields(part)
			switch {
			case len(f) == 3 && f[1] == "as":
				b[f[2]] = f[0]
			case len(f) == 1:
				top := strings.SplitN(f[0], ".", 2)[0]
				b[top] = top
			}
		}
	}
	for _, m := range pyFrom.FindAllStringSubmatch(py, -1) {
		mod := m[1]
		if mod == "pathlib" {
			continue // Path objects: their .unlink()/.rmdir() are read as methods
		}
		items := strings.Trim(m[2], "() \t\r\n")
		for _, part := range strings.Split(items, ",") {
			f := strings.Fields(part)
			switch {
			case len(f) == 1 && f[0] == "*":
				for fn := range deleteFuncs[mod] {
					b[fn] = mod + "." + fn
				}
			case len(f) == 1:
				b[f[0]] = mod + "." + f[0]
			case len(f) == 3 && f[1] == "as":
				b[f[2]] = mod + "." + f[0]
			}
		}
	}
	// Node: x = require('fs'), {a, b: c} = require('fs'), import x / * as x / {a as b} from 'fs'
	src := jsRequire.ReplaceAllString(code, "__fs__")
	for _, m := range jsImportFrom.FindAllStringSubmatch(code, -1) {
		spec := m[1]
		if i := strings.Index(spec, "{"); i >= 0 {
			j := strings.LastIndex(spec, "}")
			if j < i {
				j = len(spec)
			}
			for _, part := range strings.Split(spec[i+1:j], ",") {
				f := strings.Fields(part)
				switch {
				case len(f) == 1:
					b[f[0]] = "fs." + f[0]
				case len(f) == 3 && f[1] == "as":
					b[f[2]] = "fs." + f[0]
				}
			}
			spec = spec[:i]
		}
		spec = strings.Trim(strings.TrimSpace(spec), ",")
		if f := strings.Fields(spec); len(f) == 3 && f[0] == "*" && f[1] == "as" {
			b[f[2]] = "fs"
		} else if len(f) == 1 {
			b[f[0]] = "fs"
		}
	}
	for i := 0; i < 2; i++ { // twice: const fs = require('fs'); const p = fs.promises
		for _, m := range jsBind.FindAllStringSubmatch(src, -1) {
			if r := resolveJS(m[2], b); r == "fs" {
				b[m[1]] = "fs"
			}
		}
		for _, m := range jsDestruct.FindAllStringSubmatch(src, -1) {
			if resolveJS(m[2], b) != "fs" {
				continue
			}
			for _, part := range strings.Split(m[1], ",") {
				k, v, ok := strings.Cut(part, ":")
				k = strings.TrimSpace(k)
				if !ok {
					v = k
				}
				v = strings.TrimSpace(strings.SplitN(v, "=", 2)[0])
				if k == "promises" {
					b[v] = "fs"
				} else if k != "" {
					b[v] = "fs." + k
				}
			}
		}
	}
	// Go: import "os" / import o "os" / import ( o "os" ) / import . "os"
	if strings.Contains(code, "package ") || strings.Contains(code, "func ") {
		for _, m := range goImport.FindAllStringSubmatch(code, -1) {
			switch a := strings.TrimSpace(m[1]); a {
			case "", "os":
				b["os"] = "goos"
			case "_":
			case ".":
				for fn := range deleteFuncs["goos"] {
					b[fn] = "goos." + fn
				}
			default:
				b[a] = "goos"
			}
		}
	}
	// Rust: use std::fs; use std::fs::remove_file [as x]; use std::fs::{self, remove_file as x}
	for _, m := range rustUse.FindAllStringSubmatch(code, -1) {
		switch {
		case m[1] != "" && m[2] != "":
			b[m[2]] = "rustfs." + m[1]
		case m[1] != "":
			b[m[1]] = "rustfs." + m[1]
		case m[3] != "":
			for _, part := range strings.Split(m[3], ",") {
				f := strings.Fields(part)
				switch {
				case len(f) == 1 && f[0] != "self":
					b[f[0]] = "rustfs." + f[0]
				case len(f) == 3 && f[1] == "as":
					b[f[2]] = "rustfs." + f[0]
				}
			}
		}
	}
	for _, m := range pyDunderSet.FindAllStringSubmatch(py, -1) {
		b[m[1]] = m[2]
	}
	for _, m := range pyDunder.FindAllStringSubmatch(code, -1) { // __import__('shutil').rmtree(…)
		if _, ok := b[m[1]]; !ok {
			b[m[1]] = m[1]
		}
	}
	// Python: x = shutil.rmtree (one level of renaming)
	for _, m := range pyAssign.FindAllStringSubmatch(py, -1) {
		if r := resolveName(m[2], b); r != "" && strings.Contains(r, ".") {
			b[m[1]] = r
		}
	}
	return b
}

// resolveJS is a JS expression's module: fs for __fs__ (a require), a name bound to fs, or x.promises of either.
func resolveJS(expr string, b map[string]string) string {
	expr = strings.TrimSuffix(expr, ".promises")
	if expr == "__fs__" || b[expr] == "fs" {
		return "fs"
	}
	return ""
}

// resolveName is a dotted call name with its first part resolved through the imports: s.rmtree → shutil.rmtree,
// r → fs.rmSync, fsp.unlink → fs.unlink. "" when the first part isn't bound.
func resolveName(name string, b map[string]string) string {
	name = strings.ReplaceAll(name, ".promises.", ".")
	head, rest, dotted := strings.Cut(name, ".")
	if !dotted {
		head, rest, dotted = strings.Cut(name, "::")
	}
	m, ok := b[head]
	if !ok {
		return ""
	}
	if !dotted {
		return m
	}
	return m + "." + rest
}

// codeDeletes is the delete a script calls, as module.func ("" = none it can tell): see the top of this file.
func codeDeletes(code string) string {
	b := codeBinds(code)
	src := pyDunder.ReplaceAllString(code, "$1")
	src = jsRequire.ReplaceAllString(src, "__fs__")
	blank := blankCode(src)
	if strings.Contains(src, "__fs__") {
		b["__fs__"] = "fs"
	}
	for _, m := range codeCall.FindAllStringSubmatchIndex(blank, -1) {
		name := blank[m[4]:m[5]]
		r := resolveName(name, b)
		if r == "" {
			if strings.HasPrefix(name, "std::fs::") {
				r = "rustfs." + strings.TrimPrefix(name, "std::fs::")
			} else if strings.HasPrefix(name, "fs::") && rustUsesFs(code) {
				r = "rustfs." + strings.TrimPrefix(name, "fs::")
			} else {
				continue
			}
		}
		mod, fn, ok := lastDot(r)
		if !ok {
			continue
		}
		if deleteFuncs[mod][fn] {
			return pretty(mod, fn)
		}
		if moveFuncs[mod][fn] && toDevNull(src, m[1]) {
			return pretty(mod, fn)
		}
	}
	if m := pathMethod.FindStringSubmatch(blank); m != nil && (strings.Contains(code, "pathlib") || strings.Contains(code, "Path(")) {
		return "pathlib." + m[1]
	}
	if strings.Contains(code, "File::Path") {
		if m := perlPath.FindStringSubmatch(blank); m != nil {
			return m[1]
		}
	}
	if m := fixedDeletes.FindStringSubmatch(blank); m != nil {
		for _, g := range m[1:] {
			if g != "" {
				if g == "Directory" || g == "File" {
					return g + ".Delete"
				}
				return g
			}
		}
	}
	return ""
}

// rustUsesFs is whether Rust code brings std::fs into scope as fs.
func rustUsesFs(code string) bool {
	for _, m := range rustUse.FindAllStringSubmatch(code, -1) {
		if m[1] == "" && m[3] == "" || strings.Contains(m[3], "self") {
			return true
		}
	}
	return false
}

// lastDot splits a resolved name into its module and its function (fs.promises.rm is fs, rm).
func lastDot(r string) (mod, fn string, ok bool) {
	i := strings.LastIndex(r, ".")
	if i < 0 {
		return "", "", false
	}
	mod = r[:i]
	if j := strings.Index(mod, "."); j >= 0 {
		mod = mod[:j]
	}
	return mod, r[i+1:], true
}

func pretty(mod, fn string) string {
	switch mod {
	case "goos":
		return "os." + fn
	case "rustfs":
		return "fs::" + fn
	}
	return mod + "." + fn
}

// toDevNull is whether the call whose ( is at open sends its target to the null device.
func toDevNull(src string, open int) bool {
	end := strings.IndexByte(src[open:], ')')
	if end < 0 {
		end = len(src) - open
	}
	args := src[open : open+end]
	return strings.Contains(args, "/dev/null") || strings.Contains(args, "devnull") || strings.Contains(strings.ToLower(args), "nul'") || strings.Contains(strings.ToLower(args), `nul"`)
}

// FloorReasonCode is FloorReason for run_code: the code also goes through the import-resolving delete check
// (codeDeletes) and the call-text patterns on the code itself, strings included (a script's own text is code).
func FloorReasonCode(code string) string {
	if r := FloorReason(code); r != "" {
		return r
	}
	if codeDeletes(code) != "" || codeDelete.MatchString(code) || codeRemove.MatchString(code) {
		return "it permanently deletes files that may be yours"
	}
	// B1 parity: main read run_code's raw text for publishing too (print('git push') asked there).
	if publishes.MatchString(code) {
		return "it publishes outside this computer"
	}
	return ""
}
