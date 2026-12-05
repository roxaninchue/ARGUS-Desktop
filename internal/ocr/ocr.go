// Package ocr reads images on this computer, with nothing sent anywhere: the OS's own
// text recognition (Windows.Media.Ocr, macOS Vision, Tesseract on Linux when installed)
// and a pure-Go readout of size and main colours. Private vision uses it so cloud
// models get text about a picture instead of the picture.
package ocr

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"sort"
	"strings"
	"time"
)

// ErrNoEngine means this computer has no text recognition Argus can use.
var ErrNoEngine = errors.New("no on-device text recognition available")

// Engine names the OCR this OS offers ("" when none) and a note for Settings.
func Engine() (name, note string) { return engine() }

// Text recognises the text in an image file, line by line, on this computer.
func Text(ctx context.Context, path string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	s, err := recognise(ctx, path)
	return strings.TrimSpace(s), err
}

// Summary is a one-line readout of an image's size, brightness and main colours,
// made in Go from the pixels ("" for formats Go can't decode, like WebP).
func Summary(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return ""
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w == 0 || h == 0 {
		return ""
	}
	// Sample about 40k pixels into a 4-bit-per-channel histogram.
	step := 1
	for (w/step)*(h/step) > 40000 {
		step++
	}
	counts := map[uint32]int{}
	var lum float64
	n := 0
	for y := b.Min.Y; y < b.Max.Y; y += step {
		for x := b.Min.X; x < b.Max.X; x += step {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			if c.A < 32 {
				continue
			}
			counts[uint32(c.R>>4)<<8|uint32(c.G>>4)<<4|uint32(c.B>>4)]++
			lum += 0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)
			n++
		}
	}
	if n == 0 {
		return fmt.Sprintf("%d×%d px, transparent", w, h)
	}
	type kv struct {
		k uint32
		v int
	}
	var all []kv
	for k, v := range counts {
		all = append(all, kv{k, v})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].v > all[j].v || (all[i].v == all[j].v && all[i].k < all[j].k) })
	var cols []string
	for _, e := range all {
		if len(cols) == 5 {
			break
		}
		pct := e.v * 100 / n
		if pct < 2 && len(cols) > 0 {
			break
		}
		r, g, bl := (e.k>>8&15)*17, (e.k>>4&15)*17, (e.k&15)*17
		cols = append(cols, fmt.Sprintf("#%02x%02x%02x %d%%", r, g, bl, pct))
	}
	tone := "mid-tone"
	switch avg := lum / float64(n); {
	case avg < 85:
		tone = "mostly dark"
	case avg > 170:
		tone = "mostly light"
	}
	return fmt.Sprintf("%d×%d px, %s; main colours %s", w, h, tone, strings.Join(cols, ", "))
}

// Describe is what Private vision sends in place of a picture: the readout plus the
// recognised text. It never fails outright; what it couldn't do is said in the text.
func Describe(ctx context.Context, path string) string {
	var b strings.Builder
	if s := Summary(path); s != "" {
		b.WriteString("Image: " + s + ".\n")
	}
	name, _ := Engine()
	txt, err := Text(ctx, path)
	switch {
	case errors.Is(err, ErrNoEngine):
		b.WriteString("Text: not read (this computer has no on-device text recognition; on Linux install tesseract).")
	case err != nil:
		b.WriteString("Text: couldn't be read (" + err.Error() + ").")
	case txt == "":
		b.WriteString("Text (" + name + " OCR): none found. It's likely a photo, illustration or graphic; the picture itself can't be described without sending it.")
	default:
		if len(txt) > 6000 {
			txt = txt[:6000] + "\n…"
		}
		b.WriteString("Text (" + name + " OCR, line by line):\n" + txt)
	}
	return b.String()
}

// Line is one line of text and the box it covers in the image, in the image's pixels.
type Line struct {
	Text       string
	X, Y, W, H int
}

// Lines recognises the text in an image file with where each line sits. Only Tesseract gives boxes today, so it
// answers ErrNoEngine on Windows and macOS, and on Linux without Tesseract.
func Lines(ctx context.Context, path string) ([]Line, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	return recogniseLines(ctx, path)
}

// parseTSV turns Tesseract's TSV (one row per word, level 5) into lines: the words of each block/paragraph/line, in
// order, with their boxes joined.
func parseTSV(tsv string) []Line {
	type key struct{ b, p, l string }
	idx := map[key]int{}
	var out []Line
	for i, row := range strings.Split(tsv, "\n") {
		f := strings.Split(strings.TrimRight(row, "\r"), "\t")
		if i == 0 || len(f) < 12 || f[0] != "5" {
			continue
		}
		word := strings.TrimSpace(f[11])
		if word == "" {
			continue
		}
		var x, y, w, h int
		fmt.Sscan(f[6], &x)
		fmt.Sscan(f[7], &y)
		fmt.Sscan(f[8], &w)
		fmt.Sscan(f[9], &h)
		k := key{f[2], f[3], f[4]}
		j, ok := idx[k]
		if !ok {
			idx[k] = len(out)
			out = append(out, Line{Text: word, X: x, Y: y, W: w, H: h})
			continue
		}
		l := &out[j]
		x1, y1 := max(l.X+l.W, x+w), max(l.Y+l.H, y+h)
		l.X, l.Y = min(l.X, x), min(l.Y, y)
		l.W, l.H = x1-l.X, y1-l.Y
		l.Text += " " + word
	}
	return out
}
