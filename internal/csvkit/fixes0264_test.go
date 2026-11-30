package csvkit

import (
	"strings"
	"testing"
)

// 0.26.4 (sales export retest): local currency prefixes, dates with no year, spelling
// variants that differ only by punctuation, and copies as written vs rows that only look alike.
func TestLocalCurrencyPrefixes(t *testing.T) {
	for in, want := range map[string]float64{"K45": 45, "K 1,200": 1200, "-K350": -350, "R20.50": 20.5, "KSh 50": 50, "Rs 300": 300} {
		n, ok := ParseNumber(in)
		if !ok || n.Value != want {
			t.Errorf("%q = %v %v, want %v", in, n.Value, ok, want)
		}
	}
	for _, in := range []string{"Kitchen", "Room 4", "K9 unit", "R2-D2"} {
		if _, ok := ParseNumber(in); ok {
			t.Errorf("%q read as a number", in)
		}
	}
}

const till = `Date,Item,Qty,Total,Paid with
2026-10-03,Banana bread,1,K45,Cash
03/10/2026,banana bread ,2,90.00,Airtel Money
Oct 5,Samosa beef,1,K 12,Cash
2026-10-06,Samosa (beef),1,12.00,Cash
2026-10-06,Samosa (beef),1,12.00,Cash
2026-10-07,Scones,1,K8,Cash
Oct 7,Scones,1,8.00,Cash
25/10/2026,Scones,1,K8,Cash
`

func TestTillExport(t *testing.T) {
	r, err := Analyze([]byte(till), "till.csv", Options{GroupBy: "Item", Value: "Total"})
	if err != nil {
		t.Fatal(err)
	}
	st := r.Stats
	if st.Duplicates != 1 {
		t.Errorf("copies as written dropped = %d, want 1 (only the identical Samosa line)", st.Duplicates)
	}
	if st.Repeats != 1 {
		t.Errorf("repeats kept = %d, want 1 (Scones on Oct 7, written two ways)", st.Repeats)
	}
	if st.NoYear != 2 {
		t.Errorf("dates with no year = %d, want 2", st.NoYear)
	}
	if r.Columns[0].Type != TypeDate || r.Columns[3].Type != TypeNumber {
		t.Fatalf("types %s/%s", r.Columns[0].Type, r.Columns[3].Type)
	}
	got := map[string]float64{}
	for _, g := range r.Summary.Groups {
		got[g.Key] = g.Sum
	}
	want := map[string]float64{"Banana bread": 135, "Samosa (beef)": 24, "Scones": 24}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v (groups %v)", k, got[k], v, got)
		}
	}
	if len(got) != 3 {
		t.Errorf("spelling variants not merged: %v", got)
	}
	for _, row := range r.table.Rows {
		if !strings.HasPrefix(row[0], "2026-10-") {
			t.Errorf("date %q not read as October 2026", row[0])
		}
	}
	notes := strings.Join(r.Notes, " ")
	for _, w := range []string{"exact cop", "only once cleaned", "no year"} {
		if !strings.Contains(notes, w) {
			t.Errorf("notes don't say %q: %s", w, notes)
		}
	}
}

func TestNoYearWithoutAnyYearStaysAsWritten(t *testing.T) {
	out, _, _, bad, noYear := normaliseDates([]string{"Oct 5", "Oct 6"})
	if bad != 2 || noYear != 0 || out[0] != "Oct 5" {
		t.Errorf("a year was guessed: %v bad=%d noYear=%d", out, bad, noYear)
	}
}

func TestDateRange(t *testing.T) {
	csv := till + "2026-09-30,Scones,1,K8,Cash\n2026-11-01,Scones,1,K8,Cash\n"
	r, err := Analyze([]byte(csv), "till.csv", Options{GroupBy: "Item", Value: "Total", From: "2026-10-01", To: "2026-10-31"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Stats.OutOfRange != 2 || r.Summary.Total.Sum != 183 {
		t.Errorf("out of range %d, total %v; want 2 and 183", r.Stats.OutOfRange, r.Summary.Total.Sum)
	}
	if !strings.Contains(strings.Join(r.Notes, " "), "from 2026-10-01 to 2026-10-31") {
		t.Errorf("notes: %v", r.Notes)
	}
	if _, err := Analyze([]byte(csv), "till.csv", Options{From: "Oct 1"}); err == nil {
		t.Error("a bad from date was accepted")
	}
}
