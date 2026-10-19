package voicecall

import (
	"fmt"
	"strings"
)

// The system voice, for windows that have no speechSynthesis (WebKitGTK on Linux) or when the user
// picks "System voice" in the call's voice menu.

// OSVoiceProgs are tried in this order on each OS.
var OSVoiceProgs = map[string][]string{
	"darwin":  {"say"},
	"linux":   {"espeak-ng", "espeak", "spd-say", "festival"},
	"windows": {"powershell"},
}

// TTSCommand returns the program and arguments that speak text in the system voice. have finds a
// program ("" = not installed). rate is 0.5-2 (1 = normal). It returns "" when nothing can speak.
// The text is passed as an argument (never through a shell); PowerShell gets it base64-free inside a
// single-quoted literal with quotes doubled.
func TTSCommand(goos string, have func(string) string, text, voice string, rate float64) (string, []string) {
	if rate <= 0 {
		rate = 1
	}
	rate = max(0.5, min(2, rate))
	for _, p := range OSVoiceProgs[goos] {
		path := have(p)
		if path == "" {
			continue
		}
		switch p {
		case "say":
			a := []string{"-r", fmt.Sprint(int(180 * rate))}
			if voice != "" {
				a = append(a, "-v", voice)
			}
			return path, append(a, "--", text)
		case "espeak-ng", "espeak":
			a := []string{"-s", fmt.Sprint(int(165 * rate))}
			if voice != "" {
				a = append(a, "-v", voice)
			}
			return path, append(a, "--", text)
		case "spd-say":
			// -w waits until spoken, so the next piece does not cut this one off
			a := []string{"-w", "-r", fmt.Sprint(int((rate - 1) * 100))}
			if voice != "" {
				a = append(a, "-y", voice)
			}
			return path, append(a, "--", text)
		case "festival":
			return path, []string{"--tts", "-"} // text on stdin
		case "powershell":
			r := int((rate - 1) * 10)
			q := strings.ReplaceAll(text, "'", "''")
			sel := ""
			if voice != "" {
				sel = "$s.SelectVoice('" + strings.ReplaceAll(voice, "'", "''") + "');"
			}
			script := "Add-Type -AssemblyName System.Speech;$s=New-Object System.Speech.Synthesis.SpeechSynthesizer;" +
				sel + fmt.Sprintf("$s.Rate=%d;$s.Speak('%s')", r, q)
			return path, []string{"-NoProfile", "-NonInteractive", "-Command", script}
		}
	}
	return "", nil
}

// TTSStdin: festival reads its text from stdin.
func TTSStdin(prog string) bool { return strings.HasSuffix(prog, "festival") }
