// Package mediacheck looks at a video, picture or sound the way a person would before handing it over (the owner,
// 11 Dec 2026: a generated title video "was absolutely horrible", a white blob where the logo should be and two
// mangled glyphs for a title, and nothing in the turn noticed, because a command that exits 0 is not a check).
//
// It never trusts that a file is right because it exists. A video is probed (streams, size, length), then frames
// are sampled across it and each is looked at: blank, frozen, a solid blown-out block, and the text on it read back
// with OCR and compared with the text the request asked for. A picture is one such frame. A sound is probed and its
// loudness measured: silence, mostly silence, clipping.
//
// Everything runs on this computer with ffmpeg/ffprobe, and OCR when there is an engine; a missing tool is said
// plainly instead of passing the file.
package mediacheck

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	_ "image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/lacksonkapapahue/argus-desktop/internal/hidecmd"
)

// Kinds by extension.
var exts = map[string]string{
	".mp4": "video", ".m4v": "video", ".mov": "video", ".webm": "video", ".mkv": "video", ".avi": "video", ".ogv": "video", ".gif": "video",
	".png": "image", ".jpg": "image", ".jpeg": "image", ".webp": "image", ".bmp": "image", ".tif": "image", ".tiff": "image", ".avif": "image",
	".mp3": "audio", ".wav": "audio", ".m4a": "audio", ".aac": "audio", ".flac": "audio", ".ogg": "audio", ".oga": "audio", ".opus": "audio", ".weba": "audio",
}

// Kind is video, image or audio for a media file's name, "" otherwise.
func Kind(path string) string { return exts[strings.ToLower(filepath.Ext(path))] }

// Exts is every extension Kind knows, for finding media paths in text.
func Exts() []string {
	out := make([]string, 0, len(exts))
	for e := range exts {
		out = append(out, strings.TrimPrefix(e, "."))
	}
	sort.Strings(out)
	return out
}

// Report is what the check found.
type Report struct {
	Path     string   `json:"path"`
	Kind     string   `json:"kind"`
	OK       bool     `json:"ok"`
	Problems []string `json:"problems,omitempty"` // each one keeps the file red
	Notes    []string `json:"notes,omitempty"`    // facts and warnings that don't
	Read     string   `json:"read,omitempty"`     // the text OCR read in the frames
}

// Line is the report in one line for a tool result.
func (r Report) Line() string {
	var w strings.Builder
	if r.OK {
		w.WriteString("passed")
	} else {
		w.WriteString("failed: " + strings.Join(r.Problems, "; "))
	}
	if len(r.Notes) > 0 {
		w.WriteString(" (" + strings.Join(r.Notes, "; ") + ")")
	}
	return w.String()
}

// Options are what the check compares against.
type Options struct {
	Expect []string                                              // text the picture or video must show (titles, captions)
	OCR    func(ctx context.Context, png string) (string, error) // nil = no OCR on this computer
	FFmpeg string                                                // "" = look on PATH
	Frames int                                                   // frames sampled from a video (default 5)
}

// Check looks at one file.
func Check(ctx context.Context, path string, o Options) Report {
	r := Report{Path: path, Kind: Kind(path)}
	ff, fp := tools(o.FFmpeg)
	st, err := os.Stat(path)
	switch {
	case err != nil:
		r.Problems = append(r.Problems, "the file isn't there")
	case st.Size() == 0:
		r.Problems = append(r.Problems, "the file is empty")
	case r.Kind == "":
		r.Notes = append(r.Notes, "not a media file")
	case ff == "" || fp == "":
		r.Problems = append(r.Problems, "ffmpeg and ffprobe are needed to check "+r.Kind+" files and aren't installed (install ffmpeg)")
	default:
		ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
		defer cancel()
		switch r.Kind {
		case "video":
			checkVideo(ctx, ff, fp, path, o, &r)
		case "image":
			checkImage(ctx, ff, path, o, &r)
		case "audio":
			checkAudio(ctx, ff, fp, path, &r)
		}
	}
	r.OK = len(r.Problems) == 0
	return r
}

func tools(ff string) (string, string) {
	if ff == "" {
		ff, _ = exec.LookPath("ffmpeg")
	}
	if ff == "" {
		return "", ""
	}
	fp := filepath.Join(filepath.Dir(ff), "ffprobe"+filepath.Ext(ff))
	if _, err := os.Stat(fp); err != nil {
		fp, _ = exec.LookPath("ffprobe")
	}
	return ff, fp
}

// ---------------- probing ----------------

type probe struct {
	Streams []struct {
		CodecType string `json:"codec_type"`
		CodecName string `json:"codec_name"`
		Width     int    `json:"width"`
		Height    int    `json:"height"`
		NbFrames  string `json:"nb_frames"`
		Duration  string `json:"duration"`
	} `json:"streams"`
	Format struct {
		Duration string `json:"duration"`
	} `json:"format"`
}

func runProbe(ctx context.Context, fp, path string) (*probe, error) {
	out, err := hidecmd.Hide(exec.CommandContext(ctx, fp, "-v", "error", "-show_entries", "stream=codec_type,codec_name,width,height,nb_frames,duration:format=duration", "-of", "json", path)).Output()
	if err != nil {
		return nil, err
	}
	var p probe
	if err := json.Unmarshal(out, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

func (p *probe) duration() float64 {
	d, _ := strconv.ParseFloat(p.Format.Duration, 64)
	if d > 0 {
		return d
	}
	for _, s := range p.Streams {
		if v, _ := strconv.ParseFloat(s.Duration, 64); v > d {
			d = v
		}
	}
	return d
}

func (p *probe) has(kind string) (w, h int, codec string, ok bool) {
	for _, s := range p.Streams {
		if s.CodecType == kind {
			return s.Width, s.Height, s.CodecName, true
		}
	}
	return 0, 0, "", false
}

// ---------------- video ----------------

func checkVideo(ctx context.Context, ff, fp, path string, o Options, r *Report) {
	p, err := runProbe(ctx, fp, path)
	if err != nil {
		r.Problems = append(r.Problems, "ffprobe can't read it, so no player will (the file is broken or not finished)")
		return
	}
	w, h, codec, ok := p.has("video")
	if !ok {
		r.Problems = append(r.Problems, "it has no video stream")
		return
	}
	d := p.duration()
	_, _, acodec, hasAudio := p.has("audio")
	r.Notes = append(r.Notes, fmt.Sprintf("%dx%d %s, %.1f s", w, h, codec, d))
	if hasAudio {
		r.Notes = append(r.Notes, "audio "+acodec)
	}
	if d > 0 && d < 0.5 && strings.ToLower(filepath.Ext(path)) != ".gif" {
		r.Problems = append(r.Problems, fmt.Sprintf("it is only %.2f s long", d))
	}
	if w < 16 || h < 16 {
		r.Problems = append(r.Problems, fmt.Sprintf("its picture is %dx%d", w, h))
		return
	}
	n := o.Frames
	if n <= 0 {
		n = 5
	}
	dir, err := os.MkdirTemp("", "argus-mediacheck-")
	if err != nil {
		r.Problems = append(r.Problems, "no room to sample frames: "+err.Error())
		return
	}
	defer os.RemoveAll(dir)
	var frames []frameStats
	var pngs []string
	for i := 0; i < n; i++ {
		at := 0.0
		if d > 0 {
			at = d * (float64(i) + 0.5) / float64(n)
		}
		png := filepath.Join(dir, fmt.Sprintf("f%02d.png", i))
		args := []string{"-v", "error", "-y", "-ss", strconv.FormatFloat(at, 'f', 3, 64), "-i", path, "-frames:v", "1", "-vf", "scale='min(960,iw)':-2", png}
		if err := hidecmd.Hide(exec.CommandContext(ctx, ff, args...)).Run(); err != nil {
			continue
		}
		fs, err := analyse(png)
		if err != nil {
			continue
		}
		fs.at = at
		frames = append(frames, fs)
		pngs = append(pngs, png)
	}
	if len(frames) == 0 {
		r.Problems = append(r.Problems, "no frame could be decoded from it")
		return
	}
	judgeFrames(frames, r, true)
	readText(ctx, pngs, frames, o, r)
}

// ---------------- pictures ----------------

func checkImage(ctx context.Context, ff, path string, o Options, r *Report) {
	dir, err := os.MkdirTemp("", "argus-mediacheck-")
	if err != nil {
		r.Problems = append(r.Problems, "no room to check it: "+err.Error())
		return
	}
	defer os.RemoveAll(dir)
	png := filepath.Join(dir, "img.png")
	if err := hidecmd.Hide(exec.CommandContext(ctx, ff, "-v", "error", "-y", "-i", path, "-frames:v", "1", "-vf", "scale='min(1600,iw)':-2", png)).Run(); err != nil {
		r.Problems = append(r.Problems, "it can't be decoded as a picture")
		return
	}
	fs, err := analyse(png)
	if err != nil {
		r.Problems = append(r.Problems, "it can't be decoded as a picture")
		return
	}
	r.Notes = append(r.Notes, fmt.Sprintf("%dx%d", fs.w, fs.h))
	judgeFrames([]frameStats{fs}, r, false)
	readText(ctx, []string{png}, []frameStats{fs}, o, r)
}

// ---------------- what a frame shows ----------------

type frameStats struct {
	at        float64
	w, h      int
	mean, std float64 // luma 0..255
	white     float64 // share of pixels at 250+ on every channel
	block     float64 // the biggest solid white block, as a share of the frame (0 = none)
	bloom     bool    // that block fades out into a glow around it: overexposed, not a white shape meant to be there
	thumb     []float64
}

const thumbSide = 16

func analyse(path string) (frameStats, error) {
	f, err := os.Open(path)
	if err != nil {
		return frameStats{}, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return frameStats{}, err
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	fs := frameStats{w: w, h: h, thumb: make([]float64, thumbSide*thumbSide)}
	if w == 0 || h == 0 {
		return fs, fmt.Errorf("empty picture")
	}
	counts := make([]int, thumbSide*thumbSide)
	white := make([]bool, w*h)
	luma := make([]float64, w*h)
	minc := make([]uint8, w*h)
	var hist [256]int
	var sum, sum2 float64
	nw := 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			rr, gg, bb, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			r8, g8, b8 := float64(rr>>8), float64(gg>>8), float64(bb>>8)
			l := 0.2126*r8 + 0.7152*g8 + 0.0722*b8
			luma[y*w+x] = l
			sum += l
			sum2 += l * l
			if r8 >= 250 && g8 >= 250 && b8 >= 250 {
				nw++
			}
			m := uint8(math.Min(r8, math.Min(g8, b8)))
			minc[y*w+x] = m
			hist[m]++
			ti := (y*thumbSide/h)*thumbSide + x*thumbSide/w
			fs.thumb[ti] += l
			counts[ti]++
		}
	}
	// "Clipped" is relative to the frame's own top: a screenshot under a dimmed overlay or a video in limited range
	// tops out below 255, and its blown-out patches sit at that top, grey-white, with no colour left.
	top, seen := 255, 0
	for top > 0 && seen*1000 < w*h {
		seen += hist[top]
		top--
	}
	clip := max(200, top-6)
	for i, m := range minc {
		white[i] = int(m) >= clip
	}
	n := float64(w * h)
	fs.mean = sum / n
	fs.std = math.Sqrt(math.Max(0, sum2/n-fs.mean*fs.mean))
	fs.white = float64(nw) / n
	for i := range fs.thumb {
		if counts[i] > 0 {
			fs.thumb[i] /= float64(counts[i])
		}
	}
	var box [4]int
	fs.block, box = solidBlock(white, w, h)
	if fs.block > 0 {
		fs.bloom = bloomed(luma, w, h, box)
	}
	return fs, nil
}

// solidBlock is the biggest connected patch of pure white that fills most of its own bounding box (a glow or an
// emblem blown out to a slab, unlike text, whose strokes fill little of theirs), as a share of the frame. Patches
// under 0.3% of the frame don't count.
func solidBlock(white []bool, w, h int) (float64, [4]int) {
	seen := make([]bool, len(white))
	best := 0.0
	var bestBox [4]int
	stack := make([]int, 0, 1024)
	for i, on := range white {
		if !on || seen[i] {
			continue
		}
		area, x0, y0, x1, y1 := 0, w, h, -1, -1
		stack = append(stack[:0], i)
		seen[i] = true
		for len(stack) > 0 {
			j := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			area++
			x, y := j%w, j/w
			x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
			for _, k := range [4]int{j - 1, j + 1, j - w, j + w} {
				if k < 0 || k >= len(white) || seen[k] || !white[k] {
					continue
				}
				if (k == j-1 && x == 0) || (k == j+1 && x == w-1) {
					continue
				}
				seen[k] = true
				stack = append(stack, k)
			}
		}
		share := float64(area) / float64(w*h)
		box := float64((x1 - x0 + 1) * (y1 - y0 + 1))
		if share >= 0.003 && float64(area)/box >= 0.75 && share > best {
			best, bestBox = share, [4]int{x0, y0, x1, y1}
		}
	}
	return best, bestBox
}

// bloomed is whether a block fades out into a bright halo on most of its sides: brightness just outside it is high
// and falls off with distance, the way a glow that blew out to white looks. A white shape drawn on purpose (a bar,
// a card) has a hard edge: what lies next to it is its own flat colour at every distance.
func bloomed(luma []float64, w, h int, b [4]int) bool {
	line := func(side, off int) (float64, bool) {
		x0, y0, x1, y1 := b[0], b[1], b[2], b[3]
		sum, n := 0.0, 0
		add := func(x, y int) {
			if x >= 0 && y >= 0 && x < w && y < h {
				sum += luma[y*w+x]
				n++
			}
		}
		switch side {
		case 0:
			for x := x0; x <= x1; x++ {
				add(x, y0-off)
			}
		case 1:
			for x := x0; x <= x1; x++ {
				add(x, y1+off)
			}
		case 2:
			for y := y0; y <= y1; y++ {
				add(x0-off, y)
			}
		default:
			for y := y0; y <= y1; y++ {
				add(x1+off, y)
			}
		}
		if n == 0 {
			return 0, false
		}
		return sum / float64(n), true
	}
	glow := 0
	for side := 0; side < 4; side++ {
		near, ok1 := line(side, 2)
		mid, ok2 := line(side, 6)
		far, ok3 := line(side, 14)
		if ok1 && ok2 && ok3 && near > 110 && near-far > 35 && near >= mid-3 && mid >= far-3 {
			glow++
		}
	}
	return glow >= 3
}

func judgeFrames(fr []frameStats, r *Report, video bool) {
	blank := 0
	for _, f := range fr {
		if f.std < 4 {
			blank++
		}
	}
	what := "frame"
	if !video {
		what = "picture"
	}
	switch {
	case blank == len(fr):
		r.Problems = append(r.Problems, fmt.Sprintf("every sampled %s is a flat colour (mean brightness %.0f/255): nothing was drawn", what, fr[0].mean))
	case video && blank*2 > len(fr):
		r.Problems = append(r.Problems, fmt.Sprintf("%d of %d sampled frames are a flat colour", blank, len(fr)))
	}
	for _, f := range fr {
		if f.white > 0.6 {
			r.Problems = append(r.Problems, fmt.Sprintf("the %s is blown out to white (%.0f%% of it at full white)%s", what, f.white*100, at(f, video)))
			break
		}
	}
	worst := frameStats{}
	for _, f := range fr {
		if f.bloom && f.block > worst.block {
			worst = f
		}
	}
	if worst.block >= 0.003 && worst.white <= 0.6 {
		r.Problems = append(r.Problems, fmt.Sprintf("a solid white block with a glow around it covers %.1f%% of the %s%s: something blew out to white (a glow, emblem or text drawn too bright) instead of showing detail", worst.block*100, what, at(worst, video)))
	}
	if video && len(fr) >= 3 && blank < len(fr) {
		moved := 0.0
		for i := 1; i < len(fr); i++ {
			moved = math.Max(moved, diff(fr[i-1].thumb, fr[i].thumb))
		}
		if moved < 0.8 {
			r.Notes = append(r.Notes, "nothing moves: every sampled frame is the same picture (fine for a still card, wrong for an animation)")
		}
	}
}

func at(f frameStats, video bool) string {
	if !video {
		return ""
	}
	return fmt.Sprintf(" at %.1f s", f.at)
}

func diff(a, b []float64) float64 {
	s := 0.0
	for i := range a {
		s += math.Abs(a[i] - b[i])
	}
	return s / float64(len(a))
}

// ---------------- reading the text back ----------------

func readText(ctx context.Context, pngs []string, fr []frameStats, o Options, r *Report) {
	if o.OCR == nil {
		if len(o.Expect) > 0 {
			r.Notes = append(r.Notes, "no OCR on this computer, so the text "+quoteAll(o.Expect)+" wasn't read back")
		}
		return
	}
	var reads []string
	for i, p := range pngs {
		if fr[i].std < 4 {
			continue
		}
		t, err := o.OCR(ctx, p)
		if err != nil {
			if len(o.Expect) > 0 {
				r.Notes = append(r.Notes, "OCR failed: "+err.Error())
			}
			return
		}
		if t = strings.Join(strings.Fields(t), " "); t != "" {
			reads = append(reads, t)
		}
	}
	all := strings.Join(dedupe(reads), " | ")
	r.Read = clip(all, 400)
	for _, want := range o.Expect {
		if !Found(want, reads) {
			got := "no text at all"
			if all != "" {
				got = "only " + strconv.Quote(clip(all, 160))
			}
			r.Problems = append(r.Problems, fmt.Sprintf("the text %q never appears legibly: OCR read %s", want, got))
		}
	}
	if len(o.Expect) == 0 && all != "" {
		if g := garbled(all); g != "" {
			r.Notes = append(r.Notes, "the on-screen text reads as garbled ("+g+"); check it renders as real words")
		}
	}
}

// Found is whether the wanted text shows in any of the reads: its words, in order, each read well enough (at most
// one wrong letter in five), allowing OCR's usual slips with case, spacing and punctuation.
func Found(want string, reads []string) bool {
	ww := words(want)
	if len(ww) == 0 {
		return true
	}
	for _, rd := range reads {
		rw := words(rd)
		joined := strings.Join(rw, "")
		if strings.Contains(joined, strings.Join(ww, "")) {
			return true
		}
		j := 0
		for _, w := range rw {
			if j < len(ww) && near(w, ww[j]) {
				j++
			}
		}
		if j == len(ww) {
			return true
		}
	}
	return false
}

func words(s string) []string {
	var out []string
	for _, f := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		out = append(out, f)
	}
	return out
}

func near(a, b string) bool {
	if a == b {
		return true
	}
	d := lev(a, b)
	return d <= max(1, len([]rune(b))/5) && len([]rune(b)) >= 3
}

func lev(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			c := 1
			if ra[i-1] == rb[j-1] {
				c = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+c)
		}
		prev = cur
	}
	return prev[len(rb)]
}

// garbled says why read text looks like noise ("" when it reads as words): mostly 1-2 character tokens or tokens
// with no vowel.
func garbled(s string) string {
	toks := strings.Fields(s)
	if len(toks) == 0 {
		return ""
	}
	bad := 0
	for _, t := range toks {
		t = strings.Trim(t, ".,:;!?\"'()[]|-")
		rs := []rune(t)
		letters, vowels := 0, 0
		for _, r := range rs {
			if unicode.IsLetter(r) {
				letters++
				if strings.ContainsRune("aeiouyAEIOUY", r) {
					vowels++
				}
			}
		}
		if letters == 0 || len(rs) <= 2 || (letters >= 3 && vowels == 0) || letters*2 < len(rs) {
			bad++
		}
	}
	if bad*2 > len(toks) {
		return fmt.Sprintf("%d of %d pieces aren't words: %q", bad, len(toks), clip(s, 60))
	}
	return ""
}

// ---------------- sound ----------------

var volRe = regexp.MustCompile(`(mean|max)_volume: (-?[0-9.]+|-inf) dB`)
var silRe = regexp.MustCompile(`silence_duration: ([0-9.]+)`)

func checkAudio(ctx context.Context, ff, fp, path string, r *Report) {
	p, err := runProbe(ctx, fp, path)
	if err != nil {
		r.Problems = append(r.Problems, "ffprobe can't read it, so no player will (the file is broken or not finished)")
		return
	}
	_, _, codec, ok := p.has("audio")
	if !ok {
		r.Problems = append(r.Problems, "it has no audio stream")
		return
	}
	d := p.duration()
	r.Notes = append(r.Notes, fmt.Sprintf("%s, %.1f s", codec, d))
	if d > 0 && d < 0.3 {
		r.Problems = append(r.Problems, fmt.Sprintf("it is only %.2f s long", d))
	}
	var errb bytes.Buffer
	c := hidecmd.Hide(exec.CommandContext(ctx, ff, "-hide_banner", "-nostats", "-i", path, "-vn", "-af", "volumedetect,silencedetect=noise=-50dB:d=0.5", "-f", "null", "-"))
	c.Stderr = &errb
	if err := c.Run(); err != nil {
		r.Problems = append(r.Problems, "ffmpeg can't decode it")
		return
	}
	vals := map[string]float64{}
	for _, m := range volRe.FindAllStringSubmatch(errb.String(), -1) {
		v := -200.0
		if m[2] != "-inf" {
			v, _ = strconv.ParseFloat(m[2], 64)
		}
		vals[m[1]] = v
	}
	silent := 0.0
	for _, m := range silRe.FindAllStringSubmatch(errb.String(), -1) {
		v, _ := strconv.ParseFloat(m[1], 64)
		silent += v
	}
	mx, hasMax := vals["max"]
	switch {
	case hasMax && mx <= -50:
		r.Problems = append(r.Problems, fmt.Sprintf("it is silent (loudest point %.0f dB)", mx))
	case d > 1 && silent/d > 0.8:
		r.Problems = append(r.Problems, fmt.Sprintf("it is mostly silence (%.1f of %.1f s)", silent, d))
	}
	if hasMax {
		r.Notes = append(r.Notes, fmt.Sprintf("mean %.0f dB, peak %.1f dB", vals["mean"], mx))
		if mx >= -0.1 && vals["mean"] > -8 {
			r.Notes = append(r.Notes, "it is very loud and likely clipping")
		}
	}
}

// ---------------- the text a request asks to see ----------------

var (
	quoted   = regexp.MustCompile(`["“”'‘’]([^"“”'‘’\n]{2,80})["“”'‘’]`)
	saysLike = regexp.MustCompile(`\b(?i:titled|title card(?: video| animation| clip)? (?:for|of|saying|reading)|title(?: video| animation| clip)? for|title|called|named|saying|says|that says|which says|reads|reading|with the (?:text|words|caption|title)|caption(?:ed)?)\s*:?\s+([A-Z0-9][\w'&.-]*(?:\s+[A-Z0-9][\w'&.-]*){0,5})`)
)

// ExpectedText is the text a request asks a picture or video to show: what it quotes, and a capitalised name after
// "titled", "saying", "with the text", … ("a title card for Argus" → Argus). It looks only at requests that ask for a
// picture or video.
func ExpectedText(request string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(s string) {
		s = strings.TrimSpace(strings.Trim(s, ".,;:!?"))
		k := strings.ToLower(s)
		if s == "" || seen[k] || len(words(s)) == 0 || len(s) > 80 {
			return
		}
		seen[k] = true
		out = append(out, s)
	}
	for _, m := range quoted.FindAllStringSubmatch(request, -1) {
		if !strings.Contains(m[1], "/") && Kind(m[1]) == "" {
			add(m[1])
		}
	}
	for _, m := range saysLike.FindAllStringSubmatch(request, -1) {
		add(m[1])
	}
	return out
}

// ---------------- helpers ----------------

func dedupe(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func quoteAll(in []string) string {
	q := make([]string, len(in))
	for i, s := range in {
		q[i] = strconv.Quote(s)
	}
	return strings.Join(q, ", ")
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
