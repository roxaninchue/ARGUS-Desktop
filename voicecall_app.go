package main

// Call Blaze (v0.19): a hands-free, two-way spoken conversation with Blaze, ported from Blaze Mobile's
// CallScreen.kt / Voice.kt. The window (call.js) runs the screen, the microphone and the voice; this
// file is the Go side:
//
//   - CallStart / CallEnd: the call is on. While it is on, every turn of the chat on screen is spoken:
//     temit taps the reply stream (callTap) and sends whole sentences as call_say events, the system
//     prompt gets a spoken-style line (callLine), and turns stay in the one chat like any other.
//   - CallClassify: "bye", "stop" and silence (internal/voicecall/words.go).
//   - CallSay / CallStopSpeaking: the system voice (say, espeak-ng, spd-say, Windows SAPI) for windows
//     without speechSynthesis (WebKitGTK).
//   - CallMicStart / CallMicStop / CallMicTalking / CallMicMute: a Go-side microphone for windows
//     without getUserMedia (WebKitGTK): a recorder program streams raw PCM, internal/voicecall's VAD
//     ends turns on silence, Whisper transcribes, the window gets call_level / call_vad / call_heard.
//
// Nothing here writes to ~/.blaze; the call's own settings live in the window (localStorage).

import (
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/blaze-desktop/internal/home"
	"github.com/lacksonkapapahue/blaze-desktop/internal/voicecall"
)

var vcall struct {
	sync.Mutex
	on    bool
	hush  bool // the caller cut in: say nothing more of this reply
	st    voicecall.Streamer
	seq   int
	start time.Time

	// system voice
	sayQ    []callPiece
	sayCmd  *exec.Cmd
	sayGen  int
	sayBusy bool

	// Go-side microphone
	mic      *exec.Cmd
	micGen   int
	vad      *voicecall.VAD
	muted    bool
	talking  bool
	thinking bool
}

type callPiece struct {
	ID    string  `json:"id"`
	Text  string  `json:"text"`
	Final bool    `json:"final"`
	Voice string  `json:"-"`
	Rate  float64 `json:"-"`
}

// CallView is what the Call screen needs to start.
type CallView struct {
	Whisper  bool                `json:"whisper"`   // local Whisper is set up
	Native   string              `json:"native"`    // a raw recorder program for a Go-side mic ("" = none)
	OSVoice  string              `json:"os_voice"`  // the system voice program ("" = none)
	CloudSTT bool                `json:"cloud_stt"` // Blaze Cloud speech-to-text (the gateway has none yet)
	CloudTTS bool                `json:"cloud_tts"` // Blaze Cloud voices (none yet)
	Greeting string              `json:"greeting"`
	Goodbye  string              `json:"goodbye"`
	VAD      voicecall.VADConfig `json:"vad"`
	Model    string              `json:"model"` // the Whisper model (for the "Transcribing" line)
	Lang     string              `json:"lang"`
}

// CallCaps is CallView without starting a call (Settings, the Call button's tooltip).
func (a *App) CallCaps() CallView {
	st := a.STTStatus()
	v := CallView{Whisper: st.Ready, Native: rawRecorder(), OSVoice: osVoice(), VAD: voicecall.DefaultVAD(),
		Goodbye: voicecall.Goodbye, Model: st.Model, Lang: st.Lang}
	v.Greeting = voicecall.Greeting(home.NameFrom(memoryTexts()), rand.New(rand.NewSource(time.Now().UnixNano())))
	return v
}

// CallRoute picks STT/TTS for the window's capabilities (the window adds what only it knows).
func (a *App) CallRoute(c voicecall.Caps) voicecall.Route { return voicecall.Pick(c) }

// CallStart turns the call on.
func (a *App) CallStart() CallView {
	vcall.Lock()
	vcall.on, vcall.hush, vcall.start = true, false, time.Now()
	vcall.st.Reset()
	vcall.Unlock()
	return a.CallCaps()
}

// CallEnd hangs up: the voice stops, the mic closes, replies are no longer spoken.
func (a *App) CallEnd() {
	vcall.Lock()
	vcall.on = false
	vcall.st.Reset()
	vcall.Unlock()
	a.CallStopSpeaking()
	a.CallMicStop()
}

// CallHush stops the rest of the current reply from being spoken (the caller cut in). The answer
// itself keeps going in the chat; the next turn is spoken again.
func (a *App) CallHush() {
	vcall.Lock()
	vcall.hush = true
	vcall.Unlock()
	a.CallStopSpeaking()
}

// CallClassify reads what the caller said: say | blank | hangup | stop.
func (a *App) CallClassify(text string, byeHangsUp bool) string {
	return string(voicecall.Classify(text, byeHangsUp))
}

// CallTranscribe is Transcribe for one call turn (a WAV from the window, base64).
func (a *App) CallTranscribe(wavB64 string) Transcript { return a.Transcribe(wavB64) }

func callOn() bool { vcall.Lock(); defer vcall.Unlock(); return vcall.on }

// callLine is the spoken-style hint for the system prompt while a call is on.
func (a *App) callLine() string {
	if !callOn() {
		return ""
	}
	return voicecall.PromptLine
}

// callTap sees every event of the chat on screen (temit) and turns the reply into speech pieces.
func (a *App) callTap(ev string, d any) {
	vcall.Lock()
	if !vcall.on {
		vcall.Unlock()
		return
	}
	var out []string
	final := false
	switch ev {
	case "turn":
		vcall.st.Reset()
		vcall.hush = false
	case "delta":
		if s, ok := d.(string); ok {
			out = vcall.st.Feed(s)
		}
	case "done", "stopped":
		out, final = vcall.st.Flush(), true
		if ev == "done" && vcall.st.Parts() == 0 && len(out) == 0 {
			out = []string{"Done. It's in the chat."}
		}
		vcall.st.Reset()
	case "error":
		vcall.st.Flush()
		vcall.st.Reset()
		out, final = []string{"Sorry, that didn't work. The details are in the chat."}, true
	default:
		vcall.Unlock()
		return
	}
	hushed := vcall.hush
	if final {
		vcall.hush = false
	}
	var ps []callPiece
	for i, t := range out {
		vcall.seq++
		ps = append(ps, callPiece{ID: "c" + strconv.Itoa(vcall.seq), Text: t, Final: final && i == len(out)-1})
	}
	if final && len(ps) == 0 {
		vcall.seq++
		ps = append(ps, callPiece{ID: "c" + strconv.Itoa(vcall.seq), Final: true})
	}
	vcall.Unlock()
	for _, p := range ps {
		if hushed {
			if p.Final {
				emit(a.ctx, "call_say", callPiece{ID: p.ID, Final: true})
			}
			continue
		}
		emit(a.ctx, "call_say", p)
	}
}

// ---------------- the system voice ----------------

func osVoice() string {
	p, _ := voicecall.TTSCommand(runtime.GOOS, lookCmd, "x", "", 1)
	return p
}

// CallSay speaks one piece in the system voice, after the pieces already queued. When it has been
// spoken the window gets call_spoken {id}. voice "" = the system default, rate 1 = normal.
func (a *App) CallSay(id, text, voice string, rate float64) string {
	prog, _ := voicecall.TTSCommand(runtime.GOOS, lookCmd, "x", voice, rate)
	if prog == "" {
		return "This PC has no system voice (install espeak-ng or speech-dispatcher)."
	}
	vcall.Lock()
	vcall.sayQ = append(vcall.sayQ, callPiece{ID: id, Text: text, Voice: voice, Rate: rate})
	start := !vcall.sayBusy
	vcall.sayBusy = true
	gen := vcall.sayGen
	vcall.Unlock()
	if start {
		go a.sayLoop(gen)
	}
	return ""
}

func (a *App) sayLoop(gen int) {
	for {
		vcall.Lock()
		if gen != vcall.sayGen || len(vcall.sayQ) == 0 {
			if gen == vcall.sayGen {
				vcall.sayBusy = false
			}
			vcall.Unlock()
			return
		}
		p := vcall.sayQ[0]
		vcall.sayQ = vcall.sayQ[1:]
		prog, args := voicecall.TTSCommand(runtime.GOOS, lookCmd, p.Text, p.Voice, p.Rate)
		c := quiet(exec.Command(prog, args...))
		if voicecall.TTSStdin(prog) {
			c.Stdin = strings.NewReader(p.Text)
		}
		vcall.sayCmd = c
		vcall.Unlock()
		if p.Text != "" {
			_ = c.Run()
		}
		vcall.Lock()
		same := gen == vcall.sayGen
		vcall.sayCmd = nil
		vcall.Unlock()
		if !same {
			return
		}
		emit(a.ctx, "call_spoken", map[string]string{"id": p.ID})
	}
}

// CallStopSpeaking stops the system voice now and drops what was queued.
func (a *App) CallStopSpeaking() {
	vcall.Lock()
	vcall.sayGen++
	vcall.sayQ = nil
	vcall.sayBusy = false
	c := vcall.sayCmd
	vcall.sayCmd = nil
	vcall.Unlock()
	if c != nil && c.Process != nil {
		_ = c.Process.Kill()
	}
}

// ---------------- the Go-side microphone ----------------

func rawRecorder() string {
	for _, n := range voicecall.RawRecorders(runtime.GOOS) {
		if haveCmd(n) {
			return n
		}
	}
	return ""
}

// CallMicStart opens the microphone with a recorder program and listens for turns. Events:
// call_level {level} (~16 a second), call_vad {ev}, call_heard {text, error}.
func (a *App) CallMicStart() string {
	prog := rawRecorder()
	if prog == "" {
		return "No microphone recorder was found on this PC (parecord, arecord, pw-record, sox or ffmpeg)."
	}
	vcall.Lock()
	if vcall.mic != nil {
		vcall.Unlock()
		return ""
	}
	c := exec.Command(lookCmd(prog), voicecall.RawRecordArgs(prog, runtime.GOOS)...)
	out, err := c.StdoutPipe()
	if err != nil {
		vcall.Unlock()
		return "Couldn't open the microphone: " + err.Error()
	}
	if err := quiet(c).Start(); err != nil {
		vcall.Unlock()
		return "Couldn't open the microphone: " + err.Error()
	}
	vcall.mic = c
	vcall.micGen++
	gen := vcall.micGen
	cfg := voicecall.DefaultVAD()
	vcall.vad = voicecall.NewVAD(cfg)
	vcall.Unlock()
	go a.micLoop(gen, c, out, cfg)
	return ""
}

func (a *App) micLoop(gen int, c *exec.Cmd, r interface{ Read([]byte) (int, error) }, cfg voicecall.VADConfig) {
	buf := make([]int16, voicecall.FrameSamples(cfg))
	turn := voicecall.Turn{C: cfg}
	n := 0
	for {
		if err := voicecall.ReadFrame(r, buf); err != nil {
			vcall.Lock()
			mine := vcall.micGen == gen
			if mine {
				vcall.mic = nil
			}
			vcall.Unlock()
			if mine {
				emit(a.ctx, "call_heard", map[string]string{"error": "The microphone stopped. Check that it's still connected."})
			}
			return
		}
		vcall.Lock()
		if vcall.micGen != gen {
			vcall.Unlock()
			return
		}
		v, muted, busy := vcall.vad, vcall.muted, vcall.thinking
		v.Talking = vcall.talking
		vcall.Unlock()
		rms := voicecall.RMS(buf)
		if muted || busy {
			turn.Drop()
			v.Reset()
			continue
		}
		ev := v.Push(rms)
		vcall.Lock()
		if vcall.talking && !v.Talking { // barge-in turned it off
			vcall.talking = false
		}
		vcall.Unlock()
		turn.Add(buf, ev)
		if n++; n%2 == 0 {
			emit(a.ctx, "call_level", map[string]float64{"level": voicecall.Level(rms)})
		}
		switch ev {
		case voicecall.SpeechStart, voicecall.BargeIn, voicecall.NoSpeech, voicecall.TooShort:
			emit(a.ctx, "call_vad", map[string]string{"ev": ev.String()})
			if ev == voicecall.TooShort {
				turn.Drop()
			}
		case voicecall.TurnEnd, voicecall.MaxLength:
			pcm := turn.Take()
			emit(a.ctx, "call_vad", map[string]string{"ev": ev.String()})
			vcall.Lock()
			vcall.thinking = true // no new turn while this one is transcribed
			vcall.Unlock()
			go func() {
				t := a.transcribePCM(pcm)
				vcall.Lock()
				vcall.thinking = false
				vcall.Unlock()
				emit(a.ctx, "call_heard", map[string]string{"text": t.Text, "error": t.Error})
			}()
		}
	}
}

func (a *App) transcribePCM(pcm []int16) Transcript {
	f, err := os.CreateTemp("", "blaze-call-*.wav")
	if err != nil {
		return Transcript{Error: "Couldn't save the recording: " + err.Error()}
	}
	defer os.Remove(f.Name())
	_, _ = f.Write(voicecall.WAV(pcm))
	f.Close()
	return a.transcribeFile(filepath.Clean(f.Name()))
}

// CallMicTalking tells the Go-side mic that Blaze is talking (only a barge-in counts then).
func (a *App) CallMicTalking(on bool) {
	vcall.Lock()
	vcall.talking = on
	vcall.Unlock()
}

// CallMicMute mutes the Go-side mic (frames are read and thrown away).
func (a *App) CallMicMute(on bool) {
	vcall.Lock()
	vcall.muted = on
	vcall.Unlock()
}

// CallMicStop closes the Go-side mic.
func (a *App) CallMicStop() {
	vcall.Lock()
	c := vcall.mic
	vcall.mic = nil
	vcall.micGen++
	vcall.muted, vcall.talking, vcall.thinking = false, false, false
	vcall.Unlock()
	if c != nil && c.Process != nil {
		_ = c.Process.Kill()
		go func() { _ = c.Wait() }()
	}
}
