package tools

import "testing"

// B4 (Push B review, 2026-12-14): run_code deletes were matched by the call's text only (shutil.rmtree, fs.rmSync),
// so an alias, a from-import, __import__, destructuring or an import alias got past, and other languages' deletes
// weren't known at all. codeDeletes resolves each language's imports back to module.func before it checks the call.
func TestCodeDeletesResolvesImports(t *testing.T) {
	for code, want := range map[string]string{
		// Python
		"import shutil\nshutil.rmtree('src')":                                    "shutil.rmtree",
		"import shutil as s\ns.rmtree('x')":                                      "shutil.rmtree",
		"from shutil import rmtree\nrmtree('x')":                                 "shutil.rmtree",
		"from shutil import rmtree as r\nr('x')":                                 "shutil.rmtree",
		"from shutil import copy, rmtree as nuke\nnuke('x')":                     "shutil.rmtree",
		"from shutil import (\n    copy,\n    rmtree,\n)\nrmtree('x')":           "shutil.rmtree",
		"__import__('shutil').rmtree('x')":                                       "shutil.rmtree",
		"sh = __import__('shutil')\nsh.rmtree('x')":                              "shutil.rmtree",
		"import importlib\nm = importlib.import_module('shutil')\nm.rmtree('x')": "shutil.rmtree",
		"import os, shutil\nshutil.rmtree('x')":                                  "shutil.rmtree",
		"import os, shutil as sh\nsh.rmtree('x')":                                "shutil.rmtree",
		"import os\nfor f in os.listdir('.'):\n    os.remove(f)":                 "os.remove",
		"import os as o\no.unlink('a')":                                          "os.unlink",
		"from os import remove\nremove('a')":                                     "os.remove",
		"from os import rmdir as rd\nrd('d')":                                    "os.rmdir",
		"import os\nos.removedirs('a/b')":                                        "os.removedirs",
		"from os import *\nremove('a')":                                          "os.remove",
		"import shutil\nshutil.move('thesis.docx', '/dev/null')":                 "shutil.move",
		"import shutil, os\nshutil.move('a', os.devnull)":                        "shutil.move",
		"from pathlib import Path\nPath('a').unlink()":                           "pathlib.unlink",
		"from pathlib import Path\nfor p in Path('docs').rglob('*'): p.unlink()": "pathlib.unlink",
		"import pathlib\npathlib.Path('d').rmdir()":                              "pathlib.rmdir",
		"import os\nkill = os.remove\nkill('a')":                                 "os.remove",
		// Node
		"const fs = require('fs'); fs.rmSync('src', {recursive: true})":          "fs.rmSync",
		"require('fs').rmSync('src',{recursive:true})":                           "fs.rmSync",
		"const f = require('node:fs')\nf.unlinkSync('a')":                        "fs.unlinkSync",
		"import fs from 'fs'\nfs.rmSync('x')":                                    "fs.rmSync",
		"import * as nfs from 'node:fs'\nnfs.rmdirSync('d')":                     "fs.rmdirSync",
		"import {rmSync as r} from 'fs'\nr('x', {recursive: true})":              "fs.rmSync",
		"import { rm } from 'fs/promises'; await rm('src', {recursive: true})":   "fs.rm",
		"const {rmSync} = require('fs'); rmSync('x', {recursive: true})":         "fs.rmSync",
		"const { unlink: del } = require('node:fs/promises')\nawait del('a')":    "fs.unlink",
		"const fs = require('fs')\nawait fs.promises.rm('x', {recursive: true})": "fs.rm",
		"const fsp = require('fs').promises\nawait fsp.unlink('a')":              "fs.unlink",
		"const { promises: p } = require('fs')\nawait p.rmdir('d')":              "fs.rmdir",
		"const fse = require('fs-extra')\nfse.removeSync('dist2')":               "fs.removeSync",
		"const {rmSync} = await import('node:fs')\nrmSync('x')":                  "fs.rmSync",
		// Go
		"package main\nimport \"os\"\nfunc main(){ os.RemoveAll(\"data\") }":                                    "os.RemoveAll",
		"package main\nimport o \"os\"\nfunc main(){ o.Remove(\"thesis.docx\") }":                               "os.Remove",
		"package main\nimport (\n\t\"fmt\"\n\tfs \"os\"\n)\nfunc main(){ fmt.Println(1); fs.RemoveAll(\"x\") }": "os.RemoveAll",
		"package main\nimport . \"os\"\nfunc main(){ RemoveAll(\"x\") }":                                        "os.RemoveAll",
		// Others: precise call names
		"Deno.removeSync('src', {recursive:true})":                                   "Deno.removeSync",
		"await Deno.remove('a')":                                                     "Deno.remove",
		"require 'fileutils'\nFileUtils.rm_rf('src')":                                "FileUtils.rm_rf",
		"FileUtils.rm_r 'src'":                                                       "FileUtils.rm_r",
		"FileUtils.rm('a')":                                                          "FileUtils.rm",
		"Dir.glob('*').each{|f| File.unlink(f)}":                                     "File.unlink",
		"File.delete('a')":                                                           "File.delete",
		"File.Delete(\"a\")":                                                         "File.Delete",
		"Directory.Delete(\"src\", true)":                                            "Directory.Delete",
		"System.IO.Directory.Delete(@\"C:\\x\", true);":                              "Directory.Delete",
		"[System.IO.Directory]::Delete('src',$true)":                                 "Directory.Delete",
		"fn main(){ std::fs::remove_dir_all(\"src\").unwrap(); }":                    "fs::remove_dir_all",
		"use std::fs;\nfn main(){ fs::remove_file(\"a\").unwrap(); }":                "fs::remove_file",
		"use std::fs::remove_dir_all;\nfn main(){ remove_dir_all(\"x\").unwrap(); }": "fs::remove_dir_all",
		"use std::fs::{self, remove_file as rf};\nfn main(){ rf(\"x\").unwrap(); }":  "fs::remove_file",
		"Remove-Item -Recurse -Force src":                                            "Remove-Item",
		"Get-ChildItem *.txt | Remove-Item":                                          "Remove-Item",
		"unlink(\"a.txt\");":                                                         "unlink",
		"use File::Path qw(remove_tree);\nremove_tree('x');":                         "remove_tree",
	} {
		if got := codeDeletes(code); got != want {
			t.Errorf("codeDeletes(%q) = %q, want %q", code, got, want)
		}
		if FloorReasonCode(code) == "" {
			t.Errorf("run_code not on the floor: %q", code)
		}
	}
}

// What only looks like a delete: a call that isn't imported from the module, a name in a string or a comment, the
// module's other functions.
func TestCodeDeletesNoFalsePositive(t *testing.T) {
	for _, code := range []string{
		"import shutil as s\ns.copy('a', 'b')",
		"from os import path\nprint(path.join('a','b'))",
		"def rmtree(p):\n    print(p)\nrmtree('x')",
		"print('shutil.rmtree(x)')",
		"import shutil\nprint(\"call shutil.rmtree('x') to delete\")",
		"import shutil\n# shutil.rmtree('x') would delete it\nprint(1)",
		"const r = require('fs'); r.readFileSync('x')",
		"console.log('fs.rmSync(x)')",
		"import { readFile } from 'fs/promises'",
		"package main\nimport o \"os\"\nfunc main(){ println(o.Getenv(\"HOME\")) }",
		"import shutil\nshutil.move('a', 'b')",
		"s = 'Remember to npm publish'\nprint(s)",
		"x = {'cmd': 'remove'}",
		"items.remove(3)",
		"list.remove(x)",
		"my_dict.pop('rmtree')",
	} {
		if got := codeDeletes(code); got != "" {
			t.Errorf("codeDeletes(%q) = %q, want none", code, got)
		}
	}
}
