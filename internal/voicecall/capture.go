package voicecall

import (
	"encoding/binary"
	"io"
)

// Go-side microphone, for windows with no WebView microphone (WebKitGTK on Linux): a recorder
// program writes raw 16 kHz mono 16-bit PCM to stdout, and the call reads it frame by frame.

// Rate is the sample rate the call records at (what Whisper wants).
const Rate = 16000

// RawRecordArgs are the arguments that make prog stream raw PCM to stdout (nil = prog can't).
// ffmpeg reads PulseAudio on Linux and avfoundation on macOS.
func RawRecordArgs(prog, goos string) []string {
	switch prog {
	case "parecord":
		return []string{"--raw", "--rate=16000", "--channels=1", "--format=s16le", "--latency-msec=30"}
	case "arecord":
		return []string{"-q", "-f", "S16_LE", "-r", "16000", "-c", "1", "-t", "raw", "--buffer-time=60000"}
	case "pw-record":
		return []string{"--rate", "16000", "--channels", "1", "--format", "s16", "--latency", "30ms", "-"}
	case "rec":
		return []string{"-q", "-t", "raw", "-r", "16000", "-c", "1", "-b", "16", "-e", "signed-integer", "-"}
	case "ffmpeg":
		in := []string{"-f", "pulse", "-i", "default"}
		if goos == "darwin" {
			in = []string{"-f", "avfoundation", "-i", ":0"}
		}
		return append(append([]string{"-hide_banner", "-loglevel", "error", "-fflags", "nobuffer"}, in...), "-ar", "16000", "-ac", "1", "-f", "s16le", "-")
	}
	return nil
}

// RawRecorders in the order the call prefers them (parecord and arecord stream raw PCM most reliably).
func RawRecorders(goos string) []string {
	if goos == "darwin" {
		return []string{"rec", "ffmpeg"}
	}
	if goos == "windows" {
		return nil
	}
	return []string{"parecord", "arecord", "pw-record", "rec", "ffmpeg"}
}

// FrameSamples is one VAD frame of PCM at Rate.
func FrameSamples(c VADConfig) int { return Rate * c.FrameMs / 1000 }

// ReadFrame reads one frame of little-endian 16-bit PCM.
func ReadFrame(r io.Reader, buf []int16) error {
	raw := make([]byte, len(buf)*2)
	if _, err := io.ReadFull(r, raw); err != nil {
		return err
	}
	for i := range buf {
		buf[i] = int16(binary.LittleEndian.Uint16(raw[i*2:]))
	}
	return nil
}

// WAV wraps 16 kHz mono 16-bit PCM in a WAV header.
func WAV(pcm []int16) []byte {
	n := len(pcm) * 2
	b := make([]byte, 44+n)
	copy(b[0:], "RIFF")
	binary.LittleEndian.PutUint32(b[4:], uint32(36+n))
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1)
	binary.LittleEndian.PutUint16(b[22:], 1)
	binary.LittleEndian.PutUint32(b[24:], Rate)
	binary.LittleEndian.PutUint32(b[28:], Rate*2)
	binary.LittleEndian.PutUint16(b[32:], 2)
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], uint32(n))
	for i, s := range pcm {
		binary.LittleEndian.PutUint16(b[44+i*2:], uint16(s))
	}
	return b
}

// Turn collects one caller turn: a short pre-roll from before speech started (so the first
// syllable is not lost), then everything until the VAD ends the turn.
type Turn struct {
	C      VADConfig
	pre    [][]int16
	frames [][]int16
	on     bool
}

// Add keeps a frame (after the VAD saw it). ev is that frame's event.
func (t *Turn) Add(frame []int16, ev Event) {
	f := append([]int16(nil), frame...)
	if ev == SpeechStart || ev == BargeIn {
		t.on = true
		// the frames that made the VAD decide are in pre: they are the start of the turn
		t.frames = append(t.frames, t.pre...)
		t.pre = nil
	}
	if t.on {
		t.frames = append(t.frames, f)
		return
	}
	t.pre = append(t.pre, f)
	keep := (t.C.PreRollMs + t.C.StartMs) / max(1, t.C.FrameMs)
	if len(t.pre) > keep {
		t.pre = t.pre[len(t.pre)-keep:]
	}
}

// Take returns the turn's PCM and starts over.
func (t *Turn) Take() []int16 {
	var out []int16
	for _, f := range t.frames {
		out = append(out, f...)
	}
	t.frames, t.on = nil, false
	return out
}

// Drop forgets the turn (too short, muted).
func (t *Turn) Drop() { t.frames, t.pre, t.on = nil, nil, false }
