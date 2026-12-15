package snapimg

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func near(t *testing.T, what string, got color.RGBA, want color.RGBA, tol int) {
	t.Helper()
	d := func(a, b uint8) int {
		if a > b {
			return int(a - b)
		}
		return int(b - a)
	}
	if d(got.R, want.R) > tol || d(got.G, want.G) > tol || d(got.B, want.B) > tol || got.A != 0xff {
		t.Errorf("%s: got %v, want about %v", what, got, want)
	}
}

func at(img *image.RGBA, x, y int) color.RGBA { return img.RGBAAt(x, y) }

// The picture behind the owner's report, in four pixels: a transparent page, a half see-through white card, the opaque
// blue avatar and the opaque black button.
func settingsPage() *image.NRGBA {
	m := image.NewNRGBA(image.Rect(0, 0, 4, 1))
	m.SetNRGBA(0, 0, color.NRGBA{0, 0, 0, 0})            // page with no background
	m.SetNRGBA(1, 0, color.NRGBA{255, 255, 255, 140})    // card: white at 55%
	m.SetNRGBA(2, 0, color.NRGBA{0x4f, 0x8c, 0xff, 255}) // avatar
	m.SetNRGBA(3, 0, color.NRGBA{0x20, 0x20, 0x20, 255}) // Upgrade button
	return m
}

func jpegRoundTrip(t *testing.T, img image.Image) *image.RGBA {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 100}); err != nil {
		t.Fatal(err)
	}
	d, err := jpeg.Decode(&buf)
	if err != nil {
		t.Fatal(err)
	}
	out := image.NewRGBA(d.Bounds())
	for y := d.Bounds().Min.Y; y < d.Bounds().Max.Y; y++ {
		for x := d.Bounds().Min.X; x < d.Bounds().Max.X; x++ {
			out.Set(x, y, d.At(x, y))
		}
	}
	return out
}

// TestOldPipelineDarkened pins the bug: a PNG with alpha straight to JPEG goes dark.
func TestOldPipelineDarkened(t *testing.T) {
	var p bytes.Buffer
	if err := png.Encode(&p, settingsPage()); err != nil {
		t.Fatal(err)
	}
	dec, _ := png.Decode(&p)
	got := jpegRoundTrip(t, dec)
	if c := at(got, 0, 0); c.R > 40 {
		t.Errorf("expected the old path to paint the transparent page black, got %v", c)
	}
	if c := at(got, 1, 0); c.R > 180 {
		t.Errorf("expected the old path to grey the card, got %v", c)
	}
}

func TestOpaqueComposesOnWhite(t *testing.T) {
	o := Opaque(settingsPage())
	near(t, "transparent page", at(o, 0, 0), White, 0)
	near(t, "see-through white card", at(o, 1, 0), White, 1)
	near(t, "opaque avatar unchanged", at(o, 2, 0), color.RGBA{0x4f, 0x8c, 0xff, 255}, 0)
	near(t, "opaque button unchanged", at(o, 3, 0), color.RGBA{0x20, 0x20, 0x20, 255}, 0)
	// Through JPEG it stays light (the fix end to end).
	j := jpegRoundTrip(t, o)
	near(t, "card after JPEG", at(j, 1, 0), White, 6)
}

func TestOpaqueSeeThroughColour(t *testing.T) {
	m := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	m.SetNRGBA(0, 0, color.NRGBA{0, 0, 0, 128}) // half black
	near(t, "half black on white is mid grey", at(Opaque(m), 0, 0), color.RGBA{127, 127, 127, 255}, 1)
	m.SetNRGBA(0, 0, color.NRGBA{255, 0, 0, 64})
	near(t, "quarter red on white", at(Opaque(m), 0, 0), color.RGBA{255, 191, 191, 255}, 1)
}

func TestOpaqueKeepsBoundsOrigin(t *testing.T) {
	m := image.NewNRGBA(image.Rect(10, 20, 13, 22))
	m.SetNRGBA(12, 21, color.NRGBA{1, 2, 3, 255})
	o := Opaque(m)
	if o.Bounds() != image.Rect(0, 0, 3, 2) {
		t.Fatalf("bounds %v", o.Bounds())
	}
	near(t, "last pixel", at(o, 2, 1), color.RGBA{1, 2, 3, 255}, 0)
}

func TestOpaqueAlreadyOpaqueRGBA(t *testing.T) {
	m := image.NewRGBA(image.Rect(0, 0, 2, 1))
	m.SetRGBA(0, 0, color.RGBA{10, 20, 30, 255})
	m.SetRGBA(1, 0, color.RGBA{250, 240, 230, 255})
	o := Opaque(m)
	if !bytes.Equal(o.Pix, m.Pix) {
		t.Errorf("an opaque picture changed: %v -> %v", m.Pix, o.Pix)
	}
}

func bgra(px ...[4]uint8) []byte {
	var b []byte
	for _, p := range px {
		b = append(b, p[0], p[1], p[2], p[3])
	}
	return b
}

func TestFromBGRAGDIZeroAlphaIsOpaque(t *testing.T) {
	// Plain GDI: alpha 0 everywhere, colours as drawn.
	o := FromBGRA(bgra([4]uint8{30, 20, 10, 0}, [4]uint8{255, 255, 255, 0}), 2, 1)
	near(t, "gdi pixel kept (BGR swapped to RGB)", at(o, 0, 0), color.RGBA{10, 20, 30, 255}, 0)
	near(t, "gdi white", at(o, 1, 0), White, 0)
}

func TestFromBGRAPremultipliedOnWhite(t *testing.T) {
	// WebView2 through DWM: premultiplied. Transparent page, 55% white card, opaque blue, opaque black.
	o := FromBGRA(bgra(
		[4]uint8{0, 0, 0, 0},
		[4]uint8{140, 140, 140, 140},
		[4]uint8{0xff, 0x8c, 0x4f, 0xff},
		[4]uint8{0x20, 0x20, 0x20, 0xff},
	), 4, 1)
	near(t, "transparent page -> white", at(o, 0, 0), White, 0)
	near(t, "see-through card -> white", at(o, 1, 0), White, 0)
	near(t, "blue avatar kept", at(o, 2, 0), color.RGBA{0x4f, 0x8c, 0xff, 255}, 0)
	near(t, "black button kept", at(o, 3, 0), color.RGBA{0x20, 0x20, 0x20, 255}, 0)
}

func TestFromBGRAClampsBadDriver(t *testing.T) {
	o := FromBGRA(bgra([4]uint8{250, 250, 250, 10}, [4]uint8{0, 0, 0, 255}), 2, 1)
	near(t, "colour above alpha is capped", at(o, 0, 0), White, 0)
}

func TestFromBGRAShortBuffer(t *testing.T) {
	o := FromBGRA([]byte{1, 2, 3}, 2, 2)
	if o.Bounds().Dx() != 2 || o.Bounds().Dy() != 2 {
		t.Fatalf("bounds %v", o.Bounds())
	}
	if o := FromBGRA(nil, 0, 0); o.Bounds().Dx() != 0 {
		t.Fatalf("empty: %v", o.Bounds())
	}
}

func TestFromBGRALargeAllOpaque(t *testing.T) {
	w, h := 64, 32
	raw := make([]byte, w*h*4)
	for i := 0; i < len(raw); i += 4 {
		raw[i], raw[i+1], raw[i+2], raw[i+3] = 9, 8, 7, 0xff
	}
	o := FromBGRA(raw, w, h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if c := at(o, x, y); c != (color.RGBA{7, 8, 9, 255}) {
				t.Fatalf("(%d,%d) %v", x, y, c)
			}
		}
	}
}
