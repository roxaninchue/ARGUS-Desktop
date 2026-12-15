package main

import "testing"

// A bare hello is sent no tools; anything that could need one (a go-ahead, a request, a thanks after work) is not
// a greeting.
func TestGreetingOnly(t *testing.T) {
	for _, s := range []string{"hi", "Hi!", "hey there", "hello Argus", "good morning", "yo", "gm", "Hey, Argus."} {
		if !greetingOnly(s) {
			t.Errorf("%q is a bare hello", s)
		}
	}
	for _, s := range []string{"", "ok", "okay", "thanks", "good", "there", "hi, check my mail", "hey can you open the report",
		"hello there my old friend how are you", "good morning, what is on my calendar"} {
		if greetingOnly(s) {
			t.Errorf("%q is not a bare hello", s)
		}
	}
}
