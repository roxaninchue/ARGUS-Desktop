package voicecall

import "math"

// Voice activity detection for the call (mobile leaves this to Android's recognizer; on the desktop
// the call does it itself). It works on short frames of microphone level (RMS, 0..1) and follows the
// room: the noise floor is learned while nobody speaks, and speech is a frame well above it.
//
// The same numbers drive the window (call-logic.js reads VADConfig from CallStart) and the Go-side
// recorder used where the window has no microphone (WebKitGTK on Linux).

// VADConfig holds the thresholds. All times in milliseconds.
type VADConfig struct {
	FrameMs      int     `json:"frame_ms"`       // one level reading per frame
	MinLevel     float64 `json:"min_level"`      // a frame quieter than this is never speech (RMS)
	Ratio        float64 `json:"ratio"`          // speech = level above noise floor × Ratio
	StartMs      int     `json:"start_ms"`       // this much speech in a row starts a turn
	EndSilenceMs int     `json:"end_silence_ms"` // this much quiet after speech ends the turn
	MinTurnMs    int     `json:"min_turn_ms"`    // shorter bursts (a cough, a click) are dropped
	MaxTurnMs    int     `json:"max_turn_ms"`    // a turn never runs longer than this
	NoSpeechMs   int     `json:"no_speech_ms"`   // listening this long with no speech = a silent turn
	BargeRatio   float64 `json:"barge_ratio"`    // while Blaze talks, the caller must be this much louder…
	BargeMs      int     `json:"barge_ms"`       // …for this long, to cut in (Blaze's own voice leaks into the mic)
	FloorAttack  float64 `json:"floor_attack"`   // how fast the floor rises to a louder room (per frame)
	FloorRelease float64 `json:"floor_release"`  // how fast it falls to a quieter one (per frame)
	PreRollMs    int     `json:"pre_roll_ms"`    // audio kept from before speech started (first syllable)
	CalibrateMs  int     `json:"calibrate_ms"`   // the first frames only learn the room (the call just opened)
	SpeechDrift  float64 `json:"speech_drift"`   // the floor still creeps up during "speech" (a fan that never stops)
}

// DefaultVAD is tuned for a laptop mic in a quiet room; StartMs and EndSilenceMs match how fast a
// phone call feels (Android's recognizer ends a phrase after about 0.7-1 s of quiet).
func DefaultVAD() VADConfig {
	return VADConfig{
		FrameMs: 30, MinLevel: 0.012, Ratio: 2.6, StartMs: 120, EndSilenceMs: 850, MinTurnMs: 300,
		MaxTurnMs: 30000, NoSpeechMs: 12000, BargeRatio: 2.0, BargeMs: 300,
		FloorAttack: 0.02, FloorRelease: 0.15, PreRollMs: 300, CalibrateMs: 450, SpeechDrift: 0.0003,
	}
}

// Event is what one frame changed.
type Event int

const (
	None        Event = iota
	SpeechStart       // the caller started talking
	TurnEnd           // the caller stopped: transcribe what was said
	TooShort          // a burst too short to be words: ignore, keep listening
	NoSpeech          // nothing said for NoSpeechMs
	MaxLength         // the turn hit MaxTurnMs: transcribe it now
	BargeIn           // the caller spoke over Blaze: stop Blaze's voice
)

func (e Event) String() string {
	return [...]string{"none", "speech_start", "turn_end", "too_short", "no_speech", "max_length", "barge_in"}[e]
}

// VAD is one listener's state. Not safe for concurrent use.
type VAD struct {
	C        VADConfig
	floor    float64
	inSpeech bool
	loud     int  // ms of speech in a row
	quiet    int  // ms of quiet in a row (in speech)
	turn     int  // ms since the turn started
	idle     int  // ms listening without speech
	Talking  bool // Blaze is speaking: only a barge-in counts
	barge    int
	heard    int     // ms of frames seen (calibration)
	sum      float64 // level sum over the turn
	gaps     int     // quiet ms over the turn
}

// NewVAD starts a detector.
func NewVAD(c VADConfig) *VAD { return &VAD{C: c, floor: c.MinLevel / c.Ratio} }

// Floor is the learned noise floor.
func (v *VAD) Floor() float64 { return v.floor }

// InSpeech says whether a turn is being heard.
func (v *VAD) InSpeech() bool { return v.inSpeech }

// Threshold is the level a frame must reach to count as speech now.
func (v *VAD) Threshold() float64 {
	t := math.Max(v.C.MinLevel, v.floor*v.C.Ratio)
	if v.Talking {
		t *= v.C.BargeRatio
	}
	return t
}

// Reset forgets the current turn (the floor is kept: the room did not change).
func (v *VAD) Reset() {
	v.inSpeech, v.loud, v.quiet, v.turn, v.idle, v.barge, v.sum, v.gaps = false, 0, 0, 0, 0, 0, 0, 0
}

// Push reads one frame's level.
func (v *VAD) Push(level float64) Event {
	ms := v.C.FrameMs
	if v.heard < v.C.CalibrateMs {
		// calibration: everything is the room, learned fast (a running mean)
		n := float64(v.heard/ms + 1)
		if v.heard == 0 {
			v.floor = level
		} else {
			v.floor += (level - v.floor) / n
		}
		v.floor = math.Max(v.floor, v.C.MinLevel/v.C.Ratio/4)
		v.heard += ms
		return None
	}
	speech := level >= v.Threshold()
	if v.inSpeech && level > v.floor {
		v.floor += (level - v.floor) * v.C.SpeechDrift
	}
	if !v.inSpeech && !speech {
		// learn the room from frames that are not speech
		k := v.C.FloorRelease
		if level > v.floor {
			k = v.C.FloorAttack
		}
		v.floor += (level - v.floor) * k
	}
	if v.Talking {
		if speech {
			v.barge += ms
			if v.barge >= v.C.BargeMs {
				v.barge = 0
				v.Talking = false
				v.inSpeech, v.loud, v.quiet, v.turn, v.idle = true, v.C.BargeMs, 0, v.C.BargeMs, 0
				return BargeIn
			}
		} else {
			v.barge = 0
		}
		return None
	}
	if !v.inSpeech {
		if speech {
			v.loud += ms
			if v.loud >= v.C.StartMs {
				v.inSpeech, v.quiet, v.turn, v.idle = true, 0, v.loud, 0
				return SpeechStart
			}
			return None
		}
		v.loud = 0
		v.idle += ms
		if v.C.NoSpeechMs > 0 && v.idle >= v.C.NoSpeechMs {
			v.idle = 0
			return NoSpeech
		}
		return None
	}
	v.turn += ms
	v.sum += level
	if !speech {
		v.gaps += ms
	}
	if speech {
		v.loud += ms
		v.quiet = 0
	} else {
		v.quiet += ms
	}
	if v.turn >= v.C.MaxTurnMs {
		// A turn with no gaps at all is a steady noise (a fan, music), not a person: learn it.
		if v.gaps*20 < v.turn {
			v.floor = v.sum / float64(v.turn/ms)
		}
		v.Reset()
		return MaxLength
	}
	if v.quiet >= v.C.EndSilenceMs {
		spoken := v.turn - v.quiet
		v.Reset()
		if spoken < v.C.MinTurnMs {
			return TooShort
		}
		return TurnEnd
	}
	return None
}

// RMS of 16-bit PCM samples, 0..1.
func RMS(pcm []int16) float64 {
	if len(pcm) == 0 {
		return 0
	}
	var s float64
	for _, x := range pcm {
		f := float64(x) / 32768
		s += f * f
	}
	return math.Sqrt(s / float64(len(pcm)))
}

// Level maps RMS to the 0..1 the orb grows with (speech sits around 0.02-0.2 RMS).
func Level(rms float64) float64 {
	if rms <= 0 {
		return 0
	}
	l := (20*math.Log10(rms) + 50) / 40 // -50 dB → 0, -10 dB → 1
	return math.Max(0, math.Min(1, l))
}
