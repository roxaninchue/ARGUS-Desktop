package voicecall

import (
	"math/rand"
	"reflect"
	"strings"
	"testing"
)

// ---------------- chunking (SpeechChunkerTest on mobile) ----------------

func TestSentencesKeepAbbreviationsAndNumbers(t *testing.T) {
	got := Sentences("Dr. Smith paid 3.5 dollars, e.g. for tea. Then he left! Did he? Yes…")
	want := []string{"Dr. Smith paid 3.5 dollars, e.g. for tea.", "Then he left!", "Did he?", "Yes…"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
	if got := Sentences("J. R. R. Tolkien wrote it.\nNew line"); len(got) != 2 {
		t.Fatalf("initials or line break: %q", got)
	}
}

func TestChunksFirstShortJoinTiny(t *testing.T) {
	long := "Okay, so the weather in Lusaka today is going to be warm and sunny, with a light breeze in the afternoon and no rain at all. Take a hat."
	ps := Chunks(long, FirstMax, Max, MinLen)
	if len(ps) < 2 || len(ps[0]) > FirstMax {
		t.Fatalf("first piece should be short: %q", ps)
	}
	if !strings.HasPrefix(ps[0], "Okay, so the weather") {
		t.Fatalf("first piece: %q", ps[0])
	}
	// tiny sentences join the next one
	ps = Chunks("Okay. Sure. The meeting moved to three o'clock.", FirstMax, Max, MinLen)
	if len(ps) != 1 || ps[0] != "Okay. Sure. The meeting moved to three o'clock." {
		t.Fatalf("tiny pieces should join: %q", ps)
	}
	// a trailing tiny piece joins the last one
	ps = Chunks("The meeting moved to three o'clock. Ok.", FirstMax, Max, MinLen)
	if len(ps) != 1 {
		t.Fatalf("trailing tiny: %q", ps)
	}
	// nothing speakable
	if ps := Chunks(" … ?! ", FirstMax, Max, MinLen); len(ps) != 0 {
		t.Fatalf("punctuation only: %q", ps)
	}
	// over-long sentence is cut, never above Max
	w := strings.Repeat("word ", 100)
	for _, p := range Chunks(w, FirstMax, Max, MinLen) {
		if len(p) > Max {
			t.Fatalf("piece over max: %d", len(p))
		}
	}
}

func TestCutOncePrefersComma(t *testing.T) {
	a, b := cutOnce("We could go to the market first, then the bank and the post office after lunch today", 50)
	if a != "We could go to the market first," || !strings.HasPrefix(b, "then") {
		t.Fatalf("got %q | %q", a, b)
	}
}

func TestClean(t *testing.T) {
	got := Clean("**Done.** See [the docs](https://x.y/z) or https://a.b/c [1]\n- one\n- `two`")
	if strings.ContainsAny(got, "*[]`") || strings.Contains(got, "http") || !strings.Contains(got, "the docs") || !strings.Contains(got, "two") {
		t.Fatalf("got %q", got)
	}
	if Clean("[re:m7] Hi") != "Hi" {
		t.Fatal("reply marker should go")
	}
}

func TestStreamerSpeaksWholeSentencesAsTheyArrive(t *testing.T) {
	var s Streamer
	var said []string
	for _, d := range []string{"Sure, I can ", "help with that right now. The weath", "er is sunny and twenty six degrees", ". Anything else?"} {
		said = append(said, s.Feed(d)...)
	}
	if len(said) != 2 || said[0] != "Sure, I can help with that right now." || said[1] != "The weather is sunny and twenty six degrees." {
		t.Fatalf("streamed: %q", said)
	}
	rest := s.Flush()
	if len(rest) != 1 || rest[0] != "Anything else?" {
		t.Fatalf("flush: %q", rest)
	}
	if s.Parts() != 3 {
		t.Fatalf("parts %d", s.Parts())
	}
}

func TestStreamerSkipsCode(t *testing.T) {
	var s Streamer
	var said []string
	for _, d := range []string{"Here is the script you asked for.\n``", "`python\nprint('hello. world. ')\n", "x = 1\n```\nRun it with python.", ""} {
		said = append(said, s.Feed(d)...)
	}
	said = append(said, s.Flush()...)
	j := strings.Join(said, " | ")
	if strings.Contains(j, "print") || strings.Contains(j, "x = 1") || strings.Contains(j, "```") {
		t.Fatalf("code was spoken: %q", said)
	}
	if strings.Count(j, CodeNote) != 1 || !strings.Contains(j, "Here is the script") || !strings.HasSuffix(j, "Run it with python.") {
		t.Fatalf("got %q", said)
	}
	// an unclosed fence at the end is dropped
	s.Reset()
	s.Feed("Okay, the code is below.\n```go\nfunc main() {")
	if r := s.Flush(); strings.Contains(strings.Join(r, ""), "func") {
		t.Fatalf("unclosed fence spoken: %q", r)
	}
}

func TestStreamerHoldsShortFirstSentence(t *testing.T) {
	var s Streamer
	if got := s.Feed("Ok. "); len(got) != 0 {
		t.Fatalf("a tiny sentence should wait: %q", got)
	}
	got := s.Feed("Opening the file now. Done")
	if len(got) != 1 || got[0] != "Ok. Opening the file now." {
		t.Fatalf("got %q", got)
	}
}

// ---------------- VAD ----------------

func feed(v *VAD, level float64, ms int) []Event {
	var ev []Event
	for i := 0; i < ms/v.C.FrameMs; i++ {
		if e := v.Push(level); e != None {
			ev = append(ev, e)
		}
	}
	return ev
}

func TestVADTurn(t *testing.T) {
	c := DefaultVAD()
	v := NewVAD(c)
	if ev := feed(v, 0.004, 1500); len(ev) != 0 { // quiet room
		t.Fatalf("quiet room: %v", ev)
	}
	if v.Floor() > 0.006 || v.Floor() < 0.002 {
		t.Fatalf("floor should learn the room: %v", v.Floor())
	}
	ev := feed(v, 0.08, 1200) // speech
	if len(ev) != 1 || ev[0] != SpeechStart {
		t.Fatalf("speech: %v", ev)
	}
	// a short pause inside a sentence does not end the turn
	if ev := feed(v, 0.004, 400); len(ev) != 0 {
		t.Fatalf("mid-sentence pause: %v", ev)
	}
	feed(v, 0.08, 600)
	ev = feed(v, 0.004, c.EndSilenceMs+60)
	if len(ev) != 1 || ev[0] != TurnEnd {
		t.Fatalf("end of turn: %v", ev)
	}
	if v.InSpeech() {
		t.Fatal("turn should be over")
	}
}

func TestVADDropsClicksAndTimesOut(t *testing.T) {
	c := DefaultVAD()
	v := NewVAD(c)
	feed(v, 0.004, 900)
	ev := append(feed(v, 0.09, 150), feed(v, 0.004, c.EndSilenceMs+60)...) // a click/cough
	if len(ev) != 2 || ev[0] != SpeechStart || ev[1] != TooShort {
		t.Fatalf("burst: %v", ev)
	}
	// a single loud frame never starts a turn
	v.Reset()
	if ev := append(feed(v, 0.2, 30), feed(v, 0.004, 300)...); len(ev) != 0 {
		t.Fatalf("one frame: %v", ev)
	}
	v.Reset()
	ev = feed(v, 0.004, c.NoSpeechMs+60)
	if len(ev) != 1 || ev[0] != NoSpeech {
		t.Fatalf("no speech: %v", ev)
	}
	v.Reset()
	ev = feed(v, 0.1, c.MaxTurnMs+300)
	if len(ev) < 2 || ev[0] != SpeechStart || ev[1] != MaxLength {
		t.Fatalf("max length: %v", ev)
	}
	// that gapless "turn" was a noise: it is now the floor and no longer starts turns
	v.Reset()
	if ev := feed(v, 0.1, 2000); len(ev) != 0 {
		t.Fatalf("steady noise after max length: %v", ev)
	}
	// real speech, with its gaps, keeps the floor where it was
	v2 := NewVAD(c)
	feed(v2, 0.004, 900)
	for i := 0; i < 40; i++ {
		feed(v2, 0.1, 600)
		feed(v2, 0.004, 120)
	}
	if v2.Threshold() > 0.07 {
		t.Fatalf("speech should not become the floor: %v", v2.Floor())
	}
}

func TestVADFollowsANoisyRoom(t *testing.T) {
	v := NewVAD(DefaultVAD())
	// a fan: steady 0.03, which is above MinLevel, must not count as speech once learned
	ev := feed(v, 0.03, 6000)
	starts := 0
	for _, e := range ev {
		if e == SpeechStart {
			starts++
		}
	}
	if v.Floor() < 0.02 {
		t.Fatalf("floor should rise to the fan: %v (events %v)", v.Floor(), ev)
	}
	v.Reset()
	if ev := feed(v, 0.03, 2000); len(ev) != 0 {
		t.Fatalf("fan after learning: %v", ev)
	}
	// speaking over the fan still works
	if ev := feed(v, 0.15, 300); len(ev) != 1 || ev[0] != SpeechStart {
		t.Fatalf("speech over fan: %v", ev)
	}
}

func TestVADBargeIn(t *testing.T) {
	c := DefaultVAD()
	v := NewVAD(c)
	feed(v, 0.004, 900)
	v.Talking = true
	// Blaze's own voice leaking into the mic at a normal speech level is not a barge-in
	if ev := feed(v, 0.02, 2000); len(ev) != 0 {
		t.Fatalf("echo counted as barge-in: %v (threshold %v)", ev, v.Threshold())
	}
	// the caller talking clearly over it is
	ev := feed(v, 0.12, c.BargeMs+30)
	if len(ev) != 1 || ev[0] != BargeIn {
		t.Fatalf("barge-in: %v", ev)
	}
	if v.Talking || !v.InSpeech() {
		t.Fatal("after a barge-in the caller's turn is being heard")
	}
	ev = append(feed(v, 0.12, 600), feed(v, 0.004, c.EndSilenceMs+60)...)
	if len(ev) != 1 || ev[0] != TurnEnd {
		t.Fatalf("turn after barge-in: %v", ev)
	}
}

func TestRMSAndLevel(t *testing.T) {
	if RMS(nil) != 0 || RMS([]int16{0, 0}) != 0 {
		t.Fatal("silence")
	}
	if r := RMS([]int16{16384, -16384}); r < 0.49 || r > 0.51 {
		t.Fatalf("rms %v", r)
	}
	if Level(0) != 0 || Level(1) != 1 || Level(0.003) != 0 {
		t.Fatal("level bounds")
	}
	if l := Level(0.05); l <= 0.2 || l >= 0.9 {
		t.Fatalf("speech level %v", l)
	}
}

// ---------------- routing ----------------

func TestPick(t *testing.T) {
	cases := []struct {
		c    Caps
		stt  string
		tts  string
		cap  string
		fix  string
		call bool
	}{
		{Caps{Whisper: true, Mic: true, BrowserSTT: true, BrowserTTS: true, OSTTS: true}, "whisper", "browser", "window", "", true},
		// WebKitGTK: no window mic, no speechSynthesis: pw-record + Whisper + espeak-ng
		{Caps{Whisper: true, NativeMic: true, OSTTS: true}, "whisper", "os", "native", "", true},
		{Caps{CloudSTT: true, CloudTTS: true, Mic: true, BrowserTTS: true}, "cloud", "cloud", "window", "", true},
		{Caps{BrowserSTT: true, BrowserTTS: true}, "browser", "browser", "browser", "", true},
		{Caps{Mic: true, BrowserTTS: true}, "none", "browser", "window", "stt_setup", false},
		{Caps{Whisper: true}, "none", "none", "none", "mic", false},
		{Caps{Whisper: true, Mic: true}, "whisper", "none", "window", "", true},
		{Caps{Whisper: true, Mic: true, BrowserTTS: true, OSTTS: true, PreferTTS: "os"}, "whisper", "os", "window", "", true},
		{Caps{Whisper: true, Mic: true, BrowserTTS: true, PreferTTS: "os"}, "whisper", "browser", "window", "", true},
	}
	for i, k := range cases {
		r := Pick(k.c)
		if r.STT != k.stt || r.TTS != k.tts || r.Capture != k.cap || r.Fix != k.fix || r.CanCall() != k.call {
			t.Errorf("%d: %+v", i, r)
		}
		if (r.STT == "none" || r.TTS == "none") && r.Line == "" {
			t.Errorf("%d: a missing piece needs a plain line", i)
		}
		if strings.ContainsAny(r.Line, "{}`") {
			t.Errorf("%d: line should be plain: %q", i, r.Line)
		}
	}
}

func TestTTSCommand(t *testing.T) {
	only := func(names ...string) func(string) string {
		return func(n string) string {
			for _, x := range names {
				if x == n {
					return "/usr/bin/" + n
				}
			}
			return ""
		}
	}
	p, a := TTSCommand("darwin", only("say"), "Hello there", "Samantha", 1)
	if p != "/usr/bin/say" || !reflect.DeepEqual(a, []string{"-r", "180", "-v", "Samantha", "--", "Hello there"}) {
		t.Fatalf("say: %v %v", p, a)
	}
	p, a = TTSCommand("linux", only("spd-say", "espeak-ng"), "-rf /", "", 1.2)
	if p != "/usr/bin/espeak-ng" || a[len(a)-2] != "--" || a[len(a)-1] != "-rf /" {
		t.Fatalf("espeak-ng first, text after --: %v %v", p, a)
	}
	p, a = TTSCommand("linux", only("spd-say"), "Hi", "", 1)
	if p != "/usr/bin/spd-say" || a[0] != "-w" {
		t.Fatalf("spd-say waits: %v", a)
	}
	p, a = TTSCommand("windows", only("powershell"), "It's done", "", 1.5)
	if p == "" || !strings.Contains(a[len(a)-1], "Speak('It''s done')") || !strings.Contains(a[len(a)-1], "$s.Rate=5") {
		t.Fatalf("powershell: %v", a)
	}
	if p, _ := TTSCommand("linux", only(), "Hi", "", 1); p != "" {
		t.Fatal("nothing installed")
	}
	if p, _ := TTSCommand("linux", only("festival"), "Hi", "", 1); !TTSStdin(p) {
		t.Fatal("festival reads stdin")
	}
}

// ---------------- words ----------------

func TestClassify(t *testing.T) {
	for in, want := range map[string]Intent{
		"":                      Blank,
		"  ":                    Blank,
		"…":                     Blank,
		"(music)":               Blank,
		"you":                   Blank,
		"Thank you.":            Blank, // Whisper on a quiet clip
		"Bye!":                  Hangup,
		"that's all":            Hangup,
		"OK thanks":             Hangup,
		"hang up":               Hangup,
		"stop":                  Hush,
		"Never mind.":           Hush,
		"what's the weather":    Say,
		"bye the way, open it":  Say,
		"thanks, now email Sam": Say,
	} {
		if got := Classify(in, true); got != want {
			t.Errorf("%q: %s, want %s", in, got, want)
		}
	}
	if Classify("bye", false) != Say {
		t.Error("with Bye hangs up off, bye is just words")
	}
}

func TestGreetingAndTimer(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for i := 0; i < 20; i++ {
		if g := Greeting("", r); strings.Contains(g, "Luke") || g == "" {
			t.Fatalf("greeting %q", g)
		}
	}
	seen := false
	for i := 0; i < 50; i++ {
		seen = seen || strings.Contains(Greeting("Ana", r), "Ana")
	}
	if !seen {
		t.Fatal("the name should sometimes be used")
	}
	for in, want := range map[int]string{0: "0:00", 9: "0:09", 75: "1:15", 3601: "1:00:01", -3: "0:00"} {
		if Timer(in) != want {
			t.Errorf("%d: %s", in, Timer(in))
		}
	}
	if !strings.Contains(PromptLine, "VOICE CALL") || !strings.Contains(PromptLine, "short") {
		t.Fatal("prompt line")
	}
}

// ---------------- Go-side capture ----------------

func TestRawRecordArgsAndWAV(t *testing.T) {
	for _, p := range RawRecorders("linux") {
		a := RawRecordArgs(p, "linux")
		if len(a) == 0 {
			t.Fatalf("%s has no raw args", p)
		}
		j := strings.Join(a, " ")
		if !strings.Contains(j, "16000") {
			t.Fatalf("%s: %s", p, j)
		}
	}
	if RawRecordArgs("ffmpeg", "darwin")[6] != "avfoundation" {
		t.Fatal("ffmpeg on macOS reads avfoundation")
	}
	if RawRecorders("windows") != nil {
		t.Fatal("WebView2 has its own mic")
	}
	w := WAV([]int16{1, -1, 300})
	if string(w[:4]) != "RIFF" || string(w[8:16]) != "WAVEfmt " || len(w) != 44+6 || w[44] != 1 || w[46] != 0xff {
		t.Fatalf("wav header: %v", w[:48])
	}
	buf := make([]int16, 3)
	if err := ReadFrame(strings.NewReader(string(w[44:])), buf); err != nil || buf[1] != -1 || buf[2] != 300 {
		t.Fatalf("read frame %v %v", buf, err)
	}
	if err := ReadFrame(strings.NewReader("ab"), buf); err == nil {
		t.Fatal("short read should fail")
	}
}

func TestTurnKeepsPreRoll(t *testing.T) {
	c := DefaultVAD()
	v := NewVAD(c)
	var tr = Turn{C: c}
	n := FrameSamples(c)
	frame := func(amp int16) []int16 {
		f := make([]int16, n)
		for i := range f {
			if i%2 == 0 {
				f[i] = amp
			} else {
				f[i] = -amp
			}
		}
		return f
	}
	var got []int16
	push := func(amp int16, frames int) {
		for i := 0; i < frames; i++ {
			f := frame(amp)
			ev := v.Push(RMS(f))
			tr.Add(f, ev)
			if ev == TurnEnd {
				got = tr.Take()
			}
		}
	}
	push(120, 60)  // quiet room, 1.8 s
	push(3000, 30) // 0.9 s of speech
	push(120, 40)  // silence ends it
	if got == nil {
		t.Fatal("turn not taken")
	}
	frames := len(got) / n
	// speech (30) + pre-roll (<= (300+120)/30 = 14) + end silence (~29)
	if frames < 30+4+25 || frames > 30+14+30 {
		t.Fatalf("frames %d", frames)
	}
	if got[0] != 120 {
		t.Fatalf("the turn should open on the pre-roll, got %d", got[0])
	}
	tr.Drop()
	if tr.Take() != nil {
		t.Fatal("drop")
	}
}
