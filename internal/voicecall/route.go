package voicecall

// Routing: which speech-to-text (STT) and text-to-speech (TTS) a call uses on this PC.
//
// Mobile hears with Android's recognizer and speaks with Android's TextToSpeech (or My voice). The
// Blaze Cloud gateway has no speech endpoints (only /v1/models and /v1/chat/completions), so on the
// desktop the order is:
//
//	STT  whisper  local whisper.cpp, set up from the composer mic (free, nothing leaves the PC)
//	     cloud    Blaze Cloud speech-to-text, once the gateway offers it (Caps.CloudSTT)
//	     browser  the window's own SpeechRecognition (WebView2 / WKWebView; may use the OS vendor's service)
//	     none     → a plain line and the Set up voice input button
//	TTS  cloud    Blaze Cloud voices, once the gateway offers them (Caps.CloudTTS)
//	     browser  the window's speechSynthesis voices
//	     os       the system voice program (say, espeak-ng, spd-say, PowerShell SAPI): WebKitGTK has no speechSynthesis
//	     none     → replies are captions only (the call still works)

// Caps is what this PC and window can do, gathered by the app (Go) and the window (JS).
type Caps struct {
	Whisper    bool `json:"whisper"`     // whisper-cli and the model are set up
	CloudSTT   bool `json:"cloud_stt"`   // the signed-in gateway offers speech-to-text
	BrowserSTT bool `json:"browser_stt"` // window.SpeechRecognition / webkitSpeechRecognition exists
	Mic        bool `json:"mic"`         // getUserMedia in the window
	NativeMic  bool `json:"native_mic"`  // a recorder program (pw-record, parecord, arecord, sox, ffmpeg)
	CloudTTS   bool `json:"cloud_tts"`
	BrowserTTS bool `json:"browser_tts"` // speechSynthesis with at least one voice
	OSTTS      bool `json:"os_tts"`      // a system voice program
	// Prefer is the user's choice from the call's voice menu ("" = automatic).
	PreferTTS string `json:"prefer_tts"`
}

// Route is the pick for one call.
type Route struct {
	STT     string `json:"stt"`     // whisper | cloud | browser | none
	TTS     string `json:"tts"`     // cloud | browser | os | none
	Capture string `json:"capture"` // window | native | none (where the mic is read)
	Line    string `json:"line"`    // a plain line to show when something is missing ("" = all good)
	Fix     string `json:"fix"`     // stt_setup | mic | "" — what the button on that line does
}

// Pick chooses the routes.
func Pick(c Caps) Route {
	r := Route{STT: "none", TTS: "none", Capture: "none"}
	switch {
	case c.Mic:
		r.Capture = "window"
	case c.NativeMic:
		r.Capture = "native"
	}
	// Whisper and Blaze Cloud need audio from us; the browser recognizer reads the mic itself.
	switch {
	case c.Whisper && r.Capture != "none":
		r.STT = "whisper"
	case c.CloudSTT && r.Capture != "none":
		r.STT = "cloud"
	case c.BrowserSTT:
		r.STT = "browser"
		if r.Capture == "none" {
			r.Capture = "browser"
		}
	}
	switch {
	case c.PreferTTS == "browser" && c.BrowserTTS, c.PreferTTS == "os" && c.OSTTS, c.PreferTTS == "cloud" && c.CloudTTS:
		r.TTS = c.PreferTTS
	case c.CloudTTS:
		r.TTS = "cloud"
	case c.BrowserTTS:
		r.TTS = "browser"
	case c.OSTTS:
		r.TTS = "os"
	}
	switch {
	case r.Capture == "none" && r.STT == "none":
		r.Line = "Blaze can't find a microphone on this PC. Connect one (or allow it in your system's privacy settings) and call again."
		r.Fix = "mic"
	case r.STT == "none":
		r.Line = "To hear you, Blaze needs voice input. Set up Whisper once (free, it runs on this PC) and call again."
		r.Fix = "stt_setup"
	case r.TTS == "none":
		r.Line = "This PC has no voice Blaze can use, so its answers show as captions."
	}
	return r
}

// CanCall: the call can start (Blaze can hear the caller). Without a voice it still runs on captions.
func (r Route) CanCall() bool { return r.STT != "none" }
