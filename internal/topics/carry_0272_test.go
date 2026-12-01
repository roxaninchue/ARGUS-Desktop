package topics

import "testing"

func TestCarry0272(t *testing.T) {
	if cs := ExtractCarry("user", "what's the deadline on the Kazi fix and which field was the problem?"); len(cs) != 0 {
		t.Fatalf("a question was carried: %+v", cs)
	}
	s := New()
	s.AddCarry([]Carry{{Topic: 2, Kind: "preference", Text: "from now on I prefer answers in bullet points", Who: "user"}})
	s.AddCarry([]Carry{{Topic: 2, Kind: "preference", Text: "I prefer short paragraphs, never bullet points", Who: "user"}})
	if len(s.Carry) != 1 || s.Carry[0].Text != "I prefer short paragraphs, never bullet points" {
		t.Fatalf("the newer preference should replace the older: %+v", s.Carry)
	}
	s.AddCarry([]Carry{{Topic: 1, Kind: "important", Text: "Nephew is allergic to walnuts", Who: "user"}})
	s.ReplaceCarry(2, []Carry{{Topic: 2, Kind: "deadline", Text: "Kazi fix ships Thursday 5pm", Who: "user"}})
	if len(s.Carry) != 2 {
		t.Fatalf("replace should keep other topics' lines: %+v", s.Carry)
	}
	if n := s.ForgetCarry(func(x string) bool { return x == "Kazi fix ships Thursday 5pm" }); n != 1 || len(s.Carry) != 1 {
		t.Fatalf("forget: %d %+v", n, s.Carry)
	}
}
