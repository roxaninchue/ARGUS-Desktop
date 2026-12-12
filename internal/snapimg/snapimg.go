// Package snapimg turns the native browsers' page pictures into opaque images for JPEG.
//
// Why (Finn, 2026-12-12): the built-in browser's page came out dark (app.hark.com/settings: light cards grey,
// the page black, opaque things like the blue avatar and the black Upgrade button unchanged). The pictures the
// native webviews hand back carry alpha: WebView2's PrintWindow(PW_RENDERFULLCONTENT) gives premultiplied BGRA,
// and WKWebView / WebKitGTK give PNGs with an alpha channel where the page or a layer is see-through. JPEG has no
// alpha, so the old code dropped it (Windows set A=255 on premultiplied colours; image/jpeg reads colours
// premultiplied): every see-through pixel was composited on black. Here they are composited on white, the
// colour a browser paints under a page that sets no background of its own.
package snapimg

import (
	"image"
	"image/color"
)

// Opaque returns img composited on white, fully opaque. An image that is already opaque comes back unchanged
// in its colours.
func Opaque(img image.Image) *image.RGBA {
	b := img.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	i := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, a := img.At(x, y).RGBA() // premultiplied, 16-bit
			k := 0xffff - a
			out.Pix[i+0] = uint8((r + k) >> 8)
			out.Pix[i+1] = uint8((g + k) >> 8)
			out.Pix[i+2] = uint8((bl + k) >> 8)
			out.Pix[i+3] = 0xff
			i += 4
		}
	}
	return out
}

// FromBGRA is a w×h top-down 32-bit DIB (B, G, R, A per pixel, as PrintWindow fills it) as an opaque image.
// Plain GDI drawing leaves alpha at 0 everywhere, which means opaque: the colours are kept as they are. Content
// the compositor drew (WebView2) has real, premultiplied alpha: it is composited on white.
func FromBGRA(raw []byte, w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	n := w * h * 4
	if w <= 0 || h <= 0 || len(raw) < n {
		return img
	}
	hasAlpha := false
	for i := 3; i < n; i += 4 {
		if raw[i] != 0 {
			hasAlpha = true
			break
		}
	}
	for i := 0; i < n; i += 4 {
		bl, g, r, a := raw[i], raw[i+1], raw[i+2], raw[i+3]
		if hasAlpha && a != 0xff {
			k := 0xff - a
			r, g, bl = add(r, k), add(g, k), add(bl, k)
		}
		img.Pix[i+0], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = r, g, bl, 0xff
	}
	return img
}

// add is c + k, capped at 255 (a premultiplied colour is never above its alpha, but a bad driver can send one).
func add(c, k uint8) uint8 {
	if s := int(c) + int(k); s < 0xff {
		return uint8(s)
	}
	return 0xff
}

// White is what a see-through pixel becomes.
var White = color.RGBA{0xff, 0xff, 0xff, 0xff}
