package main

import (
	"image"
	"image/color"
	"image/draw"
	"testing"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// csvMenuImage draws a 1280x720 desktop with a light menu at 300,300 holding items 24 px apart (text 12 px).
func csvMenuImage(t *testing.T, items []string) *image.RGBA {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, termDesktopW, termDesktopH))
	draw.Draw(img, img.Bounds(), &image.Uniform{color.RGBA{30, 40, 60, 255}}, image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(300, 300, 460, 410), &image.Uniform{color.RGBA{242, 242, 242, 255}}, image.Point{}, draw.Src)
	f, err := opentype.Parse(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: 12, DPI: 72})
	if err != nil {
		t.Fatal(err)
	}
	d := &font.Drawer{Dst: img, Src: image.NewUniform(color.RGBA{20, 20, 20, 255}), Face: face}
	for i, it := range items {
		d.Dot = fixed.P(312, 318+i*24)
		d.DrawString(it)
	}
	return img
}
