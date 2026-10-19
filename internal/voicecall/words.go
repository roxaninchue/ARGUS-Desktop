package voicecall

import (
	"math/rand"
	"regexp"
	"strings"
)

// The words that steer a call (Voice.conversationListen on mobile).
var (
	endWords  = regexp.MustCompile(`(?i)^(thanks?( you)?|thank u|cheers|that'?s (all|it)|nothing|no( thanks)?|bye|bye bye|goodbye|good ?night|i'?m (good|done)|done|ok(ay)? thanks?|hang up|end (the )?call)[.!, ]*$`)
	stopWords = regexp.MustCompile(`(?i)^(stop|cancel|never ?mind|abort|quiet|shut up|hold on)[.!, ]*$`)
	// Whisper writes these for silence or noise ("[BLANK_AUDIO]" is already removed by cleanTranscript).
	noise = regexp.MustCompile(`(?i)^[\s.…,!?-]*$|^\(?(music|silence|noise|applause|laughter|inaudible|background noise)\)?[.!]*$|^(you|thank you\.?|thanks for watching[.!]*)$`)
)

// Intent is what a heard line asks the call to do.
type Intent string

const (
	Say    Intent = "say"    // send it to Blaze
	Blank  Intent = "blank"  // nothing heard: listen again
	Hangup Intent = "hangup" // "bye", "that's all": say goodbye and end
	Hush   Intent = "stop"   // "stop", "cancel": stop what Blaze is doing
)

// Classify reads a transcript. byeHangsUp is the user's "Bye hangs up" setting (on by default).
// A lone "you" or "thank you" from Whisper on a quiet clip is noise, not a goodbye.
func Classify(text string, byeHangsUp bool) Intent {
	t := strings.TrimSpace(text)
	if t == "" || noise.MatchString(t) {
		return Blank
	}
	if stopWords.MatchString(t) {
		return Hush
	}
	if byeHangsUp && endWords.MatchString(t) {
		return Hangup
	}
	return Say
}

var greetings = []string{"Hey, I'm here. What's up?", "Hi! What can I do?", "Hey, go ahead."}

// Greeting is Blaze's hello when the call connects (Settings › Voice › Say hello). name may be "".
func Greeting(name string, r *rand.Rand) string {
	if name != "" {
		greetings := append(append([]string{}, greetings...), "Hey "+name+", go ahead.")
		return greetings[r.Intn(len(greetings))]
	}
	return greetings[r.Intn(len(greetings))]
}

// Goodbye is what Blaze says before hanging up.
const Goodbye = "Talk soon."

// Timer formats the call clock (m:ss, then h:mm:ss).
func Timer(secs int) string {
	if secs < 0 {
		secs = 0
	}
	h, m, s := secs/3600, secs/60%60, secs%60
	if h > 0 {
		return itoa(h) + ":" + pad(m) + ":" + pad(s)
	}
	return itoa(m) + ":" + pad(s)
}

func pad(n int) string {
	if n < 10 {
		return "0" + itoa(n)
	}
	return itoa(n)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
