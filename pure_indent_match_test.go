package main

import "testing"

func TestPureIndentMatch(t *testing.T) {
	cur := "export function f(tabs) {\n  var handlers = [];\n  for (var i = 0; i < 3; i++) {\n    handlers.push(i);\n  }\n}\n"
	o, n, ok := pureIndentMatch(cur, "    for (var i = 0; i < 3; i++) {\n      handlers.push(i);", "    for (let i = 0; i < 3; i++) {\n      handlers.push(i);")
	if !ok || o != "  for (var i = 0; i < 3; i++) {\n    handlers.push(i);" || n != "  for (let i = 0; i < 3; i++) {\n    handlers.push(i);" {
		t.Fatalf("shifted match: ok=%v old=%q new=%q", ok, o, n)
	}
	if _, _, ok := pureIndentMatch("a\n  x = 1\n  x = 1\n", "x = 1", "x = 2"); ok {
		t.Fatal("two matches must not edit")
	}
	if _, _, ok := pureIndentMatch(cur, "    var handlers = [];\n  for (var i = 0; i < 3; i++) {", "    const handlers = [];\n  for (let i = 0; i < 3; i++) {"); ok {
		t.Fatal("uneven shift must not edit")
	}
	if h := pureNearLine(cur, "    var handlers = [];"); h == "" {
		t.Fatal("expected a hint")
	}
}
