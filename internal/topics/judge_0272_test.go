package topics

import "testing"

func TestJudgeOnWeakOverlap0272(t *testing.T) {
	mk := func(id int, title string, words ...string) *Topic {
		tm := map[string]float64{}
		for _, w := range words {
			tm[Stem(w)] = 1
		}
		return &Topic{ID: id, Title: title, Terms: tm, Last: id}
	}
	s := New()
	s.Topics = []*Topic{mk(1, "Nephew's birthday", "baking", "banana", "bread", "oven", "nephew", "birthday", "walnut"),
		mk(2, "Python KeyError Fix", "python", "script", "keyerror", "price", "orders", "json")}
	s.Active, s.NextID = 2, 3
	asked := 0
	judge := func(want int) Judge {
		return func(string, *Topic, []*Topic) (int, string, error) { asked++; return want, "Neighbour's python", nil }
	}
	if d := s.Decide("how long should it bake given my oven?", judge(1)); d.Topic != 1 || d.Why != "judge" {
		t.Fatalf("bake/oven should go back to the banana bread via the judge: %+v", d)
	}
	if d := s.Decide("also my neighbour found a python in his garden in Lusaka this morning. is that dangerous for his kids?", judge(0)); d.Kind != NewTopic {
		t.Fatalf("the snake is a new topic: %+v", d)
	}
	n := asked
	if d := s.Decide("what if price is there but is null?", judge(1)); d.Topic != 2 || asked != n {
		t.Fatalf("a clear follow-up stays without asking the judge: %+v (judge asked %d)", d, asked-n)
	}
	if Stem("bake") != Stem("baking") || Stem("baked") != Stem("bake") {
		t.Fatalf("bake/baking/baked: %s %s %s", Stem("bake"), Stem("baking"), Stem("baked"))
	}
}
