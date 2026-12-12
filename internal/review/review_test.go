package review

import (
	"strings"
	"testing"
)

func TestLensPerKind(t *testing.T) {
	for k, want := range map[string]string{"math": "quantifiers", "science": "dimensions", "research": "invented", "code": "exit codes", "video": "frames", "web": "earlier topic", "doc": "references", "chat": "accurately"} {
		if !strings.Contains(System(k), want) {
			t.Errorf("%s lens misses %q", k, want)
		}
	}
}

func TestUser(t *testing.T) {
	u := User(Input{Request: "Prove sqrt 2 is irrational", TaskNote: "Done when: contradiction shown", Reply: "Suppose..."})
	if !strings.Contains(u, "Nothing was run") || !strings.Contains(u, "Done when: contradiction") || !strings.Contains(u, "Suppose") {
		t.Fatal(u)
	}
	ev := make([]string, 30)
	for i := range ev {
		ev[i] = "exit 0 · check " + strings.Repeat("x", i)
	}
	u = User(Input{Request: "r", Evidence: ev, Reply: strings.Repeat("y", 30000)})
	if strings.Count(u, "exit 0") != 20 || !strings.Contains(u, "(cut)") {
		t.Fatalf("evidence kept %d", strings.Count(u, "exit 0"))
	}
}

func TestParse(t *testing.T) {
	v, ok := Parse("```json\n{\"verdict\":\"fix\",\"issues\":[{\"where\":\"step 3\",\"problem\":\"divides by x, which may be 0\",\"fix\":\"treat x=0 separately\",\"check\":\"sympy.solve\",\"serious\":true},{\"problem\":\"  \"}]}\n```")
	if !ok || v.Pass || len(v.Issues) != 1 || v.Issues[0].Where != "step 3" {
		t.Fatalf("%+v %v", v, ok)
	}
	v, ok = Parse(`Sure. {"verdict":"PASS","issues":[]} done`)
	if !ok || !v.Pass {
		t.Fatalf("pass: %+v", v)
	}
	v, ok = Parse(`{"verdict":"fix","issues":[]}`)
	if !ok || !v.Pass {
		t.Fatal("fix with no issues is a pass")
	}
	for _, bad := range []string{"", "looks fine", `{"verdict":"maybe"}`, "{not json}"} {
		if _, ok := Parse(bad); ok {
			t.Errorf("%q parsed", bad)
		}
	}
	many := `{"verdict":"fix","issues":[` + strings.TrimSuffix(strings.Repeat(`{"problem":"p"},`, 12), ",") + `]}`
	if v, _ := Parse(many); len(v.Issues) != 8 {
		t.Fatalf("capped: %d", len(v.Issues))
	}
}

func TestLine(t *testing.T) {
	v := Verdict{Raw: "fix", Issues: []Issue{{Where: "step 2", Problem: "sign error", Fix: "flip it", Check: "evaluate at x=1"}, {Problem: "missing units"}}}
	l := Line("[M]", v, true)
	if !strings.HasPrefix(l, "[M] ") || !strings.Contains(l, "2 problems") || !strings.Contains(l, "1. step 2: sign error Fix: flip it Check: evaluate at x=1") || !strings.Contains(l, "compute with code") {
		t.Fatal(l)
	}
	if l := Line("[M]", Verdict{Issues: []Issue{{Problem: "p"}}}, false); !strings.Contains(l, "1 problem,") || strings.Contains(l, "compute with code") {
		t.Fatal(l)
	}
}

// 12 Dec 2026: the rubric decides. A "pass" with a Done when item not met is a fix, and the item becomes an issue.
func TestParseCriteriaDecide(t *testing.T) {
	v, ok := Parse(`{"verdict":"pass","criteria":[{"item":"holds for every integer","met":true},{"item":"checked for n in -5..5","met":false,"evidence":"no run in the evidence"}],"issues":[]}`)
	if !ok || v.Pass || len(v.Issues) != 1 || !strings.Contains(v.Issues[0].Problem, "Done when not shown: checked for n in -5..5") || !strings.Contains(v.Issues[0].Problem, "no run") {
		t.Fatalf("unmet item passed: %+v", v)
	}
	v, ok = Parse(`{"verdict":"pass","criteria":[{"item":"a","met":true}],"issues":[{"problem":"style nit"}]}`)
	if !ok || !v.Pass {
		t.Fatalf("all met, pass: %+v", v)
	}
	v, _ = Parse(`{"verdict":"fix","criteria":[{"item":"units stated","met":false}],"issues":[{"problem":"Units stated nowhere in the result","serious":true}]}`)
	if v.Pass || len(v.Issues) != 1 {
		t.Fatalf("an unmet item already named by an issue isn't added twice: %+v", v.Issues)
	}
	if !strings.Contains(System("math"), `"criteria"`) {
		t.Fatal("the brief asks for criteria")
	}
}

// An item the request doesn't call for (the task note misread it) never sends a right reply back.
func TestParseUnaskedItemIgnored(t *testing.T) {
	v, ok := Parse(`{"verdict":"pass","criteria":[{"item":"asks for the bot's name","met":false,"asked":false}],"issues":[]}`)
	if !ok || !v.Pass || len(v.Issues) != 0 {
		t.Fatalf("unasked item should not count: %+v", v)
	}
	v, ok = Parse(`{"verdict":"pass","criteria":[{"item":"lists /new","met":false,"asked":true}],"issues":[]}`)
	if !ok || v.Pass {
		t.Fatalf("asked unmet item should count: %+v", v)
	}
}
