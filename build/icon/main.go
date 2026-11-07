// Command icon regenerates every ARGUS Desktop icon from the SVG master (0.20.0).
//
//	go run ./build/icon        (from the repo root)
//
// It reads the four polygons and the silver stops of build/icon/argus-mark.svg (the A from
// Argus Mobile's ArgusGeom.BARS) and draws them with a small anti-aliased rasteriser, using
// only the standard library, so the output is the same on every machine:
//
//	build/appicon.png                         1024 px app icon (Wails, the .deb and Arch packages)
//	build/windows/icon.ico                    16 to 256 px, PNG-in-ICO (Wails picks it up for setup.exe)
//	build/darwin/iconfile.icns                16 to 1024 px (ic04..ic10), for the .app bundle
//	build/linux/hicolor/<n>x<n>/apps/argus.png 16 to 512 px for the .desktop file
//	build/tray/tray.png, tray.ico             the A on a small cobalt-black tile (reads on any panel)
//	build/tray/tray-light.png                 dark A, for light panels
//	build/tray/tray-dark.png                  silver A, for dark panels
//	build/tray/tray-template.png              black A with alpha, the macOS menu-bar template
//	frontend/dist/logo.svg                    the in-app logo (the master's A, no tile)
//	frontend/dist/favicon.png, favicon.svg    favicon
//
// The app tile: a rounded square, cobalt night #06103D at the top to Argus Black #0A0A0A,
// a cobalt #0D28FF glow rising from the bottom edge and a thin Electric Blue #3466FF rim
// light, with the silver A in the middle. No gold halo and no drop (those were Blaze).
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type pt struct{ x, y float64 }

type stop struct {
	at  float64
	rgb [3]float64
}

var (
	bars   [][]pt // in 0..1 units of the master's 1000-unit box
	silver []stop
)

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "icon:", err)
		os.Exit(1)
	}
}

func hex(s string) [3]float64 {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	v, err := strconv.ParseUint(s, 16, 32)
	must(err)
	return [3]float64{float64(v>>16&255) / 255, float64(v>>8&255) / 255, float64(v&255) / 255}
}

func readMaster(path string) string {
	b, err := os.ReadFile(path)
	must(err)
	src := string(b)
	for _, m := range regexp.MustCompile(`<polygon points="([^"]+)"`).FindAllStringSubmatch(src, -1) {
		var poly []pt
		for _, xy := range strings.Fields(m[1]) {
			p := strings.Split(xy, ",")
			x, err1 := strconv.ParseFloat(p[0], 64)
			y, err2 := strconv.ParseFloat(p[1], 64)
			must(err1)
			must(err2)
			poly = append(poly, pt{x / 1000, y / 1000})
		}
		bars = append(bars, poly)
	}
	for _, m := range regexp.MustCompile(`<stop offset="([\d.]+)" stop-color="(#[0-9A-Fa-f]{6})"`).FindAllStringSubmatch(src, -1) {
		at, err := strconv.ParseFloat(m[1], 64)
		must(err)
		silver = append(silver, stop{at, hex(m[2])})
	}
	if len(bars) != 4 || len(silver) < 2 {
		must(fmt.Errorf("%s: expected 4 polygons and the silver stops, found %d and %d", path, len(bars), len(silver)))
	}
	return src
}

// inPoly: even-odd test.
func inPoly(p []pt, x, y float64) bool {
	in := false
	for i, j := 0, len(p)-1; i < len(p); j, i = i, i+1 {
		if (p[i].y > y) != (p[j].y > y) && x < (p[j].x-p[i].x)*(y-p[i].y)/(p[j].y-p[i].y)+p[i].x {
			in = !in
		}
	}
	return in
}

func lerp(a, b, t float64) float64 { return a + (b-a)*t }

func ramp(st []stop, t float64) [3]float64 {
	if t <= st[0].at {
		return st[0].rgb
	}
	for i := 1; i < len(st); i++ {
		if t <= st[i].at {
			k := (t - st[i-1].at) / (st[i].at - st[i-1].at)
			a, b := st[i-1].rgb, st[i].rgb
			return [3]float64{lerp(a[0], b[0], k), lerp(a[1], b[1], k), lerp(a[2], b[2], k)}
		}
	}
	return st[len(st)-1].rgb
}

// rgba is premultiplied-free straight colour with coverage.
type rgba struct{ r, g, b, a float64 }

func over(top, under rgba) rgba {
	a := top.a + under.a*(1-top.a)
	if a <= 0 {
		return rgba{}
	}
	mix := func(t, u float64) float64 { return (t*top.a + u*under.a*(1-top.a)) / a }
	return rgba{mix(top.r, under.r), mix(top.g, under.g), mix(top.b, under.b), a}
}

// style says how one picture is drawn.
type style struct {
	tile     bool        // draw the cobalt-black rounded tile
	radius   float64     // tile corner radius, fraction of the side
	inset    float64     // tile inset from the edge, fraction of the side
	markFill float64     // the A's width as a fraction of the side
	ink      *[3]float64 // flat colour for the A (nil = silver gradient)
}

var (
	cobaltNight = hex("#06103D")
	argusBlack  = hex("#0A0A0A")
	cobalt      = hex("#0D28FF")
	electric    = hex("#3466FF")
)

// render draws one square picture of n px, supersampled ss×ss per pixel.
func render(n int, s style) *image.NRGBA {
	ss := 4
	if n <= 64 {
		ss = 8
	}
	img := image.NewNRGBA(image.Rect(0, 0, n, n))
	N := float64(n)
	in := s.inset
	side := 1 - 2*in
	rad := s.radius * side
	mk := s.markFill
	// the A sits a touch low of centre so its optical weight is centred (as on mobile)
	ox, oy := 0.5-mk/2, 0.5-mk/2+0.012
	for py := 0; py < n; py++ {
		for px := 0; px < n; px++ {
			var acc rgba
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					x := (float64(px) + (float64(sx)+0.5)/float64(ss)) / N
					y := (float64(py) + (float64(sy)+0.5)/float64(ss)) / N
					c := rgba{}
					if s.tile {
						if d := roundRectDist(x, y, in, side, rad); d <= 0 {
							t := (y - in) / side
							bg := [3]float64{lerp(cobaltNight[0], argusBlack[0], math.Min(1, t*1.15)), lerp(cobaltNight[1], argusBlack[1], math.Min(1, t*1.15)), lerp(cobaltNight[2], argusBlack[2], math.Min(1, t*1.15))}
							c = rgba{bg[0], bg[1], bg[2], 1}
							// cobalt glow rising from the bottom edge
							gx, gy := x-0.5, (y-(in+side*1.08))/side
							g := math.Max(0, 1-math.Sqrt(gx*gx/(side*side)+gy*gy)/0.9)
							c = over(rgba{cobalt[0], cobalt[1], cobalt[2], 0.55 * g * g}, c)
							// thin electric rim light along the inside of the edge
							if -d < 0.012*side {
								k := 1 - (-d)/(0.012*side)
								c = over(rgba{electric[0], electric[1], electric[2], 0.28 * k * (1 - t*0.6)}, c)
							}
						}
					}
					mxu, myu := (x-ox)/mk, (y-oy)/mk
					if mxu >= 0 && mxu <= 1 && myu >= 0 && myu <= 1 {
						for _, b := range bars {
							if inPoly(b, mxu, myu) {
								var col [3]float64
								if s.ink != nil {
									col = *s.ink
								} else {
									col = ramp(silver, (mxu+myu)/2)
								}
								c = over(rgba{col[0], col[1], col[2], 1}, c)
								break
							}
						}
					}
					acc.r += c.r * c.a
					acc.g += c.g * c.a
					acc.b += c.b * c.a
					acc.a += c.a
				}
			}
			k := float64(ss * ss)
			if acc.a > 0 {
				img.SetNRGBA(px, py, color.NRGBA{
					R: uint8(math.Round(acc.r / acc.a * 255)), G: uint8(math.Round(acc.g / acc.a * 255)),
					B: uint8(math.Round(acc.b / acc.a * 255)), A: uint8(math.Round(acc.a / k * 255)),
				})
			}
		}
	}
	return img
}

// roundRectDist: signed distance (negative inside) to a rounded square at (in,in) with side and radius.
func roundRectDist(x, y, in, side, r float64) float64 {
	cx, cy := in+side/2, in+side/2
	qx := math.Abs(x-cx) - (side/2 - r)
	qy := math.Abs(y-cy) - (side/2 - r)
	ox, oy := math.Max(qx, 0), math.Max(qy, 0)
	return math.Hypot(ox, oy) + math.Min(math.Max(qx, qy), 0) - r
}

func pngBytes(img image.Image) []byte {
	var b bytes.Buffer
	must((&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&b, img))
	return b.Bytes()
}

func write(path string, b []byte) {
	must(os.MkdirAll(filepath.Dir(path), 0o755))
	must(os.WriteFile(path, b, 0o644))
	fmt.Printf("%-48s %7d bytes\n", path, len(b))
}

// ico: PNG-compressed entries (Windows Vista and later read them at every size).
func ico(imgs map[int][]byte, sizes []int) []byte {
	var b bytes.Buffer
	le := binary.LittleEndian
	must(binary.Write(&b, le, [3]uint16{0, 1, uint16(len(sizes))}))
	off := 6 + 16*len(sizes)
	for _, s := range sizes {
		d := byte(s)
		if s >= 256 {
			d = 0
		}
		must(binary.Write(&b, le, struct {
			W, H, Colors, Res byte
			Planes, Bits      uint16
			Size, Off         uint32
		}{d, d, 0, 0, 1, 32, uint32(len(imgs[s])), uint32(off)}))
		off += len(imgs[s])
	}
	for _, s := range sizes {
		b.Write(imgs[s])
	}
	return b.Bytes()
}

// icns: PNG entries by OSType (ic04 16, ic05 32, ic07 128, ic08 256, ic09 512, ic10 1024,
// ic11 32@2x, ic12 64@2x, ic13 256@2x, ic14 512@2x).
func icns(imgs map[int][]byte) []byte {
	types := []struct {
		t string
		n int
	}{{"ic04", 16}, {"ic05", 32}, {"ic11", 32}, {"ic12", 64}, {"ic07", 128}, {"ic08", 256}, {"ic13", 256}, {"ic09", 512}, {"ic14", 512}, {"ic10", 1024}}
	var body bytes.Buffer
	for _, e := range types {
		body.WriteString(e.t)
		must(binary.Write(&body, binary.BigEndian, uint32(8+len(imgs[e.n]))))
		body.Write(imgs[e.n])
	}
	var b bytes.Buffer
	b.WriteString("icns")
	must(binary.Write(&b, binary.BigEndian, uint32(8+body.Len())))
	b.Write(body.Bytes())
	return b.Bytes()
}

func main() {
	root := "."
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	at := func(p string) string { return filepath.Join(root, p) }
	readMaster(at("build/icon/argus-mark.svg"))

	app := style{tile: true, radius: 0.225, inset: 0.0, markFill: 0.56}
	// macOS draws the icon inside a 824/1024 grid with its own shadow room (Big Sur template).
	mac := style{tile: true, radius: 0.225, inset: 100.0 / 1024, markFill: 0.46}

	appPNG := map[int][]byte{}
	for _, n := range []int{16, 24, 32, 48, 64, 128, 256, 512, 1024} {
		appPNG[n] = pngBytes(render(n, app))
	}
	write(at("build/appicon.png"), appPNG[1024])
	write(at("build/windows/icon.ico"), ico(appPNG, []int{16, 24, 32, 48, 64, 128, 256}))
	for _, n := range []int{16, 24, 32, 48, 64, 128, 256, 512} {
		write(at(fmt.Sprintf("build/linux/hicolor/%dx%d/apps/argus.png", n, n)), appPNG[n])
	}
	macPNG := map[int][]byte{}
	for _, n := range []int{16, 32, 64, 128, 256, 512, 1024} {
		macPNG[n] = pngBytes(render(n, mac))
	}
	write(at("build/darwin/iconfile.icns"), icns(macPNG))

	// tray
	tile := style{tile: true, radius: 0.24, inset: 0.03, markFill: 0.66}
	trayTile := map[int][]byte{}
	for _, n := range []int{16, 20, 24, 32, 48, 64} {
		trayTile[n] = pngBytes(render(n, tile))
	}
	write(at("build/tray/tray.png"), trayTile[64])
	write(at("build/tray/tray.ico"), ico(trayTile, []int{16, 20, 24, 32, 48, 64}))
	dark := argusBlack
	write(at("build/tray/tray-light.png"), pngBytes(render(64, style{markFill: 0.86, ink: &dark})))
	write(at("build/tray/tray-dark.png"), pngBytes(render(64, style{markFill: 0.86})))
	black := [3]float64{0, 0, 0}
	write(at("build/tray/tray-template.png"), pngBytes(render(32, style{markFill: 0.86, ink: &black})))

	// in-app logo and favicon
	write(at("frontend/dist/favicon.png"), appPNG[64])
	write(at("frontend/dist/logo.svg"), []byte(markSVG(false)))
	write(at("frontend/dist/favicon.svg"), []byte(markSVG(true)))
}

// markSVG: the A on its own (logo) or on the app tile (favicon), from the master's numbers.
func markSVG(tile bool) string {
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 512 512" width="512" height="512">` + "\n")
	b.WriteString(`<!-- ARGUS mark, generated by build/icon from build/icon/argus-mark.svg; do not edit by hand. -->` + "\n<defs>")
	mk, off := 0.86, 0.07
	if tile {
		mk, off = 0.56, 0.22
	}
	fmt.Fprintf(&b, `<linearGradient id="s" x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" gradientUnits="userSpaceOnUse">`, off*512, (off+0.012)*512, (off+mk)*512, (off+mk+0.012)*512)
	for _, s := range silver {
		fmt.Fprintf(&b, `<stop offset="%.3f" stop-color="#%02X%02X%02X"/>`, s.at, int(math.Round(s.rgb[0]*255)), int(math.Round(s.rgb[1]*255)), int(math.Round(s.rgb[2]*255)))
	}
	b.WriteString(`</linearGradient>`)
	if tile {
		b.WriteString(`<linearGradient id="g" x1="0" y1="0" x2="0" y2="512" gradientUnits="userSpaceOnUse"><stop offset="0" stop-color="#06103D"/><stop offset="0.87" stop-color="#0A0A0A"/></linearGradient>`)
		b.WriteString(`<radialGradient id="glow" cx="256" cy="553" r="461" gradientUnits="userSpaceOnUse"><stop offset="0" stop-color="#0D28FF" stop-opacity="0.55"/><stop offset="1" stop-color="#0D28FF" stop-opacity="0"/></radialGradient>`)
	}
	b.WriteString("</defs>\n")
	if tile {
		b.WriteString(`<rect width="512" height="512" rx="115" fill="url(#g)"/><rect width="512" height="512" rx="115" fill="url(#glow)"/>` + "\n")
	}
	b.WriteString(`<g fill="url(#s)">`)
	for _, p := range bars {
		b.WriteString(`<polygon points="`)
		for i, q := range p {
			if i > 0 {
				b.WriteByte(' ')
			}
			fmt.Fprintf(&b, "%.1f,%.1f", (off+q.x*mk)*512, (off+0.012+q.y*mk)*512)
		}
		b.WriteString(`"/>`)
	}
	b.WriteString("</g>\n</svg>\n")
	return b.String()
}
