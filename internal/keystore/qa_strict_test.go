package keystore

import "testing"

// QA 2026-12-10 (QS-06): a stamp from a clock years ahead doesn't beat a later edit here.
func TestMergeFutureStampDoesNotWinForever(t *testing.T) {
	now := int64(1_800_000_000_000)
	p := "groq"
	local := map[string]Entry{p: {K: []string{"gsk_new"}, T: now - 60_000}}
	remote := map[string]Entry{p: {K: []string{"gsk_old"}, T: now + 10*365*24*3600*1000}}
	m, _, push := Merge(local, remote, now)
	if got := m[p].K; len(got) != 1 || got[0] != "gsk_new" || !push {
		t.Fatalf("future remote stamp won: %+v push=%v", m[p], push)
	}
	if m[p].T > now {
		t.Fatalf("future stamp kept: %d", m[p].T)
	}
	// A little ahead (another device's clock a few minutes fast) still wins normally.
	remote[p] = Entry{K: []string{"gsk_other"}, T: now + 5*60_000}
	if m, _, _ := Merge(local, remote, now); m[p].K[0] != "gsk_other" {
		t.Fatalf("small skew lost: %+v", m[p])
	}
}
