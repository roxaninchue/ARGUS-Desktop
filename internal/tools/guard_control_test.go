package tools

import (
	"strings"
	"testing"
)

// B2 (Push B review, 2026-12-14): inside if/for/while/until/select/case the command after then/else/elif/do/! was
// read with the keyword as its name, so the rm was never seen. Each of these must be on the floor, ask in Auto, and
// read as the command itself in runsOf.
func TestFloorControlStructures(t *testing.T) {
	for c, line := range map[string]string{
		`if [ -f a.txt ]; then rm a.txt; fi`:                "rm a.txt",
		`for f in *; do rm "$f"; done`:                      "rm $f",
		`for d in src docs; do rm -rf $d; done`:             "rm -rf $d",
		`if test -f a; then echo ok; else rm notes.txt; fi`: "rm notes.txt",
		`if false; then :; elif rm notes.txt; then :; fi`:   "rm notes.txt",
		`if rm notes.txt; then echo gone; fi`:               "rm notes.txt",
		`while read f; do rm -- "$f"; done < list`:          "rm -- $f",
		`while rm notes.txt; do :; done`:                    "rm notes.txt",
		`until false; do rm a; done`:                        "rm a",
		`until git push; do sleep 1; done`:                  "git push",
		`select f in *; do rm $f; done`:                     "rm $f",
		`! rm x`:                                            "rm x",
		`if ! rm notes.txt; then echo no; fi`:               "rm notes.txt",
		`time rm notes.txt`:                                 "rm notes.txt",
		"for f in *.md\ndo\n  rm \"$f\"\ndone":              "rm $f",
		`[ -d x ] && rm -rf x`:                              "rm -rf x",
		`if true; then git push; fi`:                        "git push",
		`for r in a b; do (cd $r && git push); done`:        "git push",
		`while true; do npm publish; break; done`:           "npm publish",
	} {
		if FloorReason(c) == "" {
			t.Errorf("not on the floor: %q (runsOf=%q)", c, runsOf(c))
		}
		if !risky(c) {
			t.Errorf("not risky: %q", c)
		}
		found := false
		for _, l := range strings.Split(runsOf(c), "\n") {
			if l == line {
				found = true
			}
		}
		if !found {
			t.Errorf("runsOf(%q) = %q, want a line %q", c, runsOf(c), line)
		}
	}
	// removesIn reads the raw text too: its skipped prefixes include the keywords.
	for _, c := range []string{`then rm a.txt`, `do rm a.txt`, `else rm a.txt`, `elif rm a.txt`, `! rm a.txt`, `if rm a.txt`, `while rm a.txt`, `until rm a.txt`, `time rm a.txt`} {
		if !removesIn(c) {
			t.Errorf("removesIn(%q) = false", c)
		}
	}
}

// The keywords alone don't put anything on the floor.
func TestFloorControlStructuresNoFalsePositive(t *testing.T) {
	for _, c := range []string{
		`if [ -f a.txt ]; then echo yes; fi`, `for f in *.go; do gofmt -l "$f"; done`, `while read l; do echo "$l"; done < f`,
		`if true; then rm -rf build; fi`, `for d in a b; do rm -rf build/$d; done`, `! grep -q x f`,
		`if command -v rm >/dev/null; then echo ok; fi`, `until curl -s localhost:8080 >/dev/null; do sleep 1; done`,
	} {
		if r := FloorReason(c); r != "" {
			t.Errorf("on the floor: %q (%s; runsOf=%q)", c, r, runsOf(c))
		}
	}
}
