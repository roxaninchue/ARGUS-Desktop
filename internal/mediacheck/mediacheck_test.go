package mediacheck

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/ocr"
)

func ff(t *testing.T, args ...string) {
	t.Helper()
	if out, err := exec.Command("ffmpeg", append([]string{"-v", "error", "-y"}, args...)...).CombinedOutput(); err != nil {
		t.Skipf("ffmpeg can't make the fixture: %s", out)
	}
}

func need(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg isn't installed")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe isn't installed")
	}
}

func ocrOrSkip(t *testing.T) func(context.Context, string) (string, error) {
	if n, _ := ocr.Engine(); n == "" {
		t.Skip("no OCR engine")
	}
	return ocr.Text
}

const font = "/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf"

// The owner's broken title video, rebuilt: starfield-dark background, a white slab where the emblem should be, a
// scrawl for the title. It must fail, naming the slab and the missing title.
func TestBrokenTitleVideoFails(t *testing.T) {
	need(t)
	dir := t.TempDir()
	p := filepath.Join(dir, "argus_title.mp4")
	ff(t, "-f", "lavfi", "-i", "color=c=0x060a14:s=640x360:d=4:r=25",
		"-filter_complex", "[0]drawbox=x=280:y=60:w=80:h=70:color=white:t=fill,split[a][b];[a]gblur=sigma=14,eq=brightness=0.25:saturation=2,colorbalance=bs=0.6:bm=0.6[g];[g][b]blend=all_mode=lighten,drawbox=x=170:y=170:w=300:h=3:color=0xd08020:t=fill,drawtext=fontfile="+font+":text='ษ/':x=310:y=185:fontsize=22:fontcolor=0x88aaff,drawbox=x='200+mod(t*40\\,40)':y=230:w=4:h=4:color=0x5599cc:t=fill",
		"-pix_fmt", "yuv420p", p)
	r := Check(context.Background(), p, Options{Expect: ExpectedText("render a title card video for Argus"), OCR: ocrOrSkip(t)})
	if r.OK {
		t.Fatalf("passed: %+v", r)
	}
	all := strings.Join(r.Problems, " | ")
	if !strings.Contains(all, "solid white block") || !strings.Contains(all, `"Argus" never appears`) {
		t.Fatalf("problems: %s", all)
	}
}

func TestGoodTitleVideoPasses(t *testing.T) {
	need(t)
	dir := t.TempDir()
	p := filepath.Join(dir, "title.mp4")
	ff(t, "-f", "lavfi", "-i", "color=c=0x101830:s=640x360:d=4:r=25",
		"-vf", "drawtext=fontfile="+font+":text='ARGUS':x=(w-tw)/2:y=(h-th)/2:fontsize=72:fontcolor=0xdde6ff,drawbox=x='mod(t*120\\,600)':y=300:w=30:h=6:color=0x40a0ff:t=fill",
		"-pix_fmt", "yuv420p", p)
	r := Check(context.Background(), p, Options{Expect: []string{"Argus"}, OCR: ocrOrSkip(t)})
	if !r.OK || !strings.Contains(strings.ToLower(r.Read), "argus") {
		t.Fatalf("%+v", r)
	}
	if !strings.Contains(r.Line(), "passed") || !strings.Contains(r.Line(), "640x360") {
		t.Fatalf("line %q", r.Line())
	}
}

func TestBlankStaticAndShortVideo(t *testing.T) {
	need(t)
	dir := t.TempDir()
	black := filepath.Join(dir, "black.mp4")
	ff(t, "-f", "lavfi", "-i", "color=c=black:s=320x240:d=3", "-pix_fmt", "yuv420p", black)
	if r := Check(context.Background(), black, Options{}); r.OK || !strings.Contains(strings.Join(r.Problems, ";"), "flat colour") {
		t.Fatalf("black: %+v", r)
	}
	still := filepath.Join(dir, "still.mp4")
	ff(t, "-f", "lavfi", "-i", "testsrc=s=320x240:d=1:r=1", "-frames:v", "1", filepath.Join(dir, "one.png"))
	ff(t, "-loop", "1", "-i", filepath.Join(dir, "one.png"), "-t", "3", "-pix_fmt", "yuv420p", still)
	if r := Check(context.Background(), still, Options{}); !r.OK || !strings.Contains(strings.Join(r.Notes, ";"), "nothing moves") {
		t.Fatalf("still: %+v", r)
	}
	short := filepath.Join(dir, "short.mp4")
	ff(t, "-f", "lavfi", "-i", "testsrc=s=320x240:d=0.2:r=25", "-pix_fmt", "yuv420p", short)
	if r := Check(context.Background(), short, Options{}); r.OK || !strings.Contains(strings.Join(r.Problems, ";"), "only 0.") {
		t.Fatalf("short: %+v", r)
	}
	moving := filepath.Join(dir, "ok.mp4")
	ff(t, "-f", "lavfi", "-i", "testsrc=s=320x240:d=3:r=25", "-pix_fmt", "yuv420p", moving)
	if r := Check(context.Background(), moving, Options{}); !r.OK {
		t.Fatalf("testsrc: %+v", r)
	}
}

func TestBrokenAndMissingFiles(t *testing.T) {
	need(t)
	dir := t.TempDir()
	if r := Check(context.Background(), filepath.Join(dir, "nope.mp4"), Options{}); r.OK {
		t.Fatal("missing passed")
	}
	bad := filepath.Join(dir, "bad.mp4")
	_ = writeFile(bad, "not a video at all")
	if r := Check(context.Background(), bad, Options{}); r.OK || !strings.Contains(r.Problems[0], "ffprobe can't read it") {
		t.Fatalf("bad: %+v", r)
	}
	empty := filepath.Join(dir, "e.mp3")
	_ = writeFile(empty, "")
	if r := Check(context.Background(), empty, Options{}); r.OK {
		t.Fatal("empty passed")
	}
	if r := Check(context.Background(), bad, Options{FFmpeg: filepath.Join(dir, "no-ffmpeg")}); r.OK {
		t.Fatalf("no tools: %+v", r)
	}
}

func TestImages(t *testing.T) {
	need(t)
	dir := t.TempDir()
	white := filepath.Join(dir, "white.png")
	ff(t, "-f", "lavfi", "-i", "color=c=white:s=200x200", "-frames:v", "1", white)
	if r := Check(context.Background(), white, Options{}); r.OK {
		t.Fatalf("white: %+v", r)
	}
	// A white card drawn on purpose, hard-edged, is not a blown-out glow.
	card := filepath.Join(dir, "card.png")
	ff(t, "-f", "lavfi", "-i", "color=c=0x2a3040:s=400x300", "-vf", "drawbox=x=100:y=80:w=200:h=120:color=white:t=fill", "-frames:v", "1", card)
	if r := Check(context.Background(), card, Options{}); !r.OK {
		t.Fatalf("card: %+v", r)
	}
	logo := filepath.Join(dir, "logo.webp")
	ff(t, "-f", "lavfi", "-i", "color=c=0x223344:s=600x200", "-vf", "drawtext=fontfile="+font+":text='Hello World':x=40:y=70:fontsize=60:fontcolor=0xffcc66", "-frames:v", "1", logo)
	r := Check(context.Background(), logo, Options{Expect: ExpectedText(`a banner that says "Hello World"`), OCR: ocrOrSkip(t)})
	if !r.OK {
		t.Fatalf("logo: %+v", r)
	}
	r = Check(context.Background(), logo, Options{Expect: []string{"Goodbye Moon"}, OCR: ocrOrSkip(t)})
	if r.OK || !strings.Contains(r.Problems[0], "Goodbye Moon") {
		t.Fatalf("wrong text: %+v", r)
	}
}

func TestAudio(t *testing.T) {
	need(t)
	dir := t.TempDir()
	tone := filepath.Join(dir, "rocket.mp3")
	ff(t, "-f", "lavfi", "-i", "anoisesrc=d=3:c=brown:a=0.4", "-c:a", "libmp3lame", tone)
	if r := Check(context.Background(), tone, Options{}); !r.OK || !strings.Contains(r.Line(), "mp3") {
		t.Fatalf("tone: %+v", r)
	}
	silent := filepath.Join(dir, "silent.wav")
	ff(t, "-f", "lavfi", "-i", "anullsrc=r=44100:cl=mono", "-t", "3", silent)
	if r := Check(context.Background(), silent, Options{}); r.OK || !strings.Contains(r.Problems[0], "silent") {
		t.Fatalf("silent: %+v", r)
	}
	mostly := filepath.Join(dir, "mostly.wav")
	ff(t, "-f", "lavfi", "-i", "sine=f=440:d=0.4", "-f", "lavfi", "-i", "anullsrc=r=44100:cl=mono:d=5", "-filter_complex", "[0][1]concat=n=2:v=0:a=1", "-ar", "44100", mostly)
	if r := Check(context.Background(), mostly, Options{}); r.OK || !strings.Contains(strings.Join(r.Problems, ";"), "mostly silence") {
		t.Fatalf("mostly: %+v", r)
	}
}

func TestExpectedText(t *testing.T) {
	cases := map[string][]string{
		"render a title card video for Argus":                 {"Argus"},
		`make a poster that says "Grand Opening" in gold`:     {"Grand Opening"},
		"an intro titled Blaze Gateway with a whoosh":         {"Blaze Gateway"},
		"save it as 'intro.mp4' please":                       nil,
		"make a video of a rocket launch":                     nil,
		`a thumbnail with the text "10 Tips" and a "NEW" tag`: {"10 Tips", "NEW"},
	}
	for in, want := range cases {
		got := ExpectedText(in)
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestFoundAndGarbled(t *testing.T) {
	if !Found("Argus Desktop", []string{"ARGUS DESKT0P"}) || !Found("Argus", []string{"x | Arqus"}) || Found("Argus", []string{"ษ/ |"}) {
		t.Fatal("found")
	}
	if garbled("Welcome to Argus") != "" || garbled("ษ/ q| zx") == "" {
		t.Fatal("garbled")
	}
	if Kind("a.MP4") != "video" || Kind("a.txt") != "" || len(Exts()) < 20 {
		t.Fatal("kind")
	}
}

func writeFile(p, s string) error          { return osWriteFile(p, []byte(s)) }
func osWriteFile(p string, b []byte) error { return os.WriteFile(p, b, 0o600) }
