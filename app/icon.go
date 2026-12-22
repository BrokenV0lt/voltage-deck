package main

// The Voltage Deck icon: a two-tone lightning bolt with a soft glow on a rounded square, circle, or nothing.
// One design drives the exe's built-in icon, the live preview in Settings, and the recolored desktop icon.

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"math"
)

type IconStyle struct {
	Preset    string `json:"preset"`
	Bolt      string `json:"bolt"`
	Highlight string `json:"highlight"`
	Bg        string `json:"bg"`
	Border    string `json:"border"`
	Shape     string `json:"shape"` // rounded | circle | bolt
}

var IconPresets = []IconStyle{
	{"Voltage", "#ffc21a", "#ffec8c", "#0e0e12", "#ffc21a", "rounded"},
	{"BrokenV0lt", "#ff2a4d", "#ff8a1f", "#0c080a", "#ff2a4d", "rounded"},
	{"Ice", "#3ec6ff", "#d6f4ff", "#080c12", "#3ec6ff", "rounded"},
	{"Toxic", "#39ff88", "#c6ff3d", "#080e0a", "#39ff88", "rounded"},
	{"Ultraviolet", "#9b5cff", "#ff4fd8", "#0b0812", "#9b5cff", "rounded"},
	{"Blaze", "#ff5a1f", "#ffc21f", "#0e0907", "#ff5a1f", "rounded"},
	{"Sakura", "#ff6fae", "#ffd1e6", "#110a0e", "#ff6fae", "rounded"},
	{"Stealth", "#d8dde6", "#ffffff", "#101216", "#5a6070", "rounded"},
	{"Daylight", "#ffb300", "#ffd75e", "#f4f4f6", "#d9dbe3", "rounded"},
}

var IconShapes = []struct{ ID, Name string }{{"rounded", "Rounded"}, {"circle", "Circle"}, {"bolt", "Bolt only"}}

func DefaultIcon() IconStyle { return IconPresets[0] }

// IsCustomIcon reports whether the user picked anything other than the built-in icon.
func (s IconStyle) IsCustom() bool {
	d := DefaultIcon()
	return s.Bolt != "" && (s.Bolt != d.Bolt || s.Highlight != d.Highlight || s.Bg != d.Bg || s.Border != d.Border || s.Shape != d.Shape)
}

func (s *IconStyle) normalize() {
	d := DefaultIcon()
	if s.Bolt == "" {
		*s = d
		return
	}
	if s.Highlight == "" {
		s.Highlight = s.Bolt
	}
	if s.Bg == "" {
		s.Bg = d.Bg
	}
	if s.Border == "" {
		s.Border = s.Bolt
	}
	if s.Shape != "circle" && s.Shape != "bolt" {
		s.Shape = "rounded"
	}
}

// bolt outline and its upper facet, in a 100×100 box
var boltFull = []float32{57, 3, 18, 58, 45, 58, 35, 97, 82, 40, 55, 40, 72, 3}
var boltUpper = []float32{57, 3, 18, 58, 45, 58, 55, 40, 72, 3}

func scalePoly(p []float32, s float32) []float32 {
	o := make([]float32, len(p))
	for i := 0; i < len(p); i += 2 {
		o[i] = (p[i]-50)*s + 50
		o[i+1] = (p[i+1]-50)*s + 50
	}
	return o
}

func roundRectPoly(x0, y0, x1, y1, r float32) []float32 {
	pts := []float32{}
	corner := func(cx, cy float32, a0 float64) {
		for i := 0; i <= 10; i++ {
			a := a0 + float64(i)/10*math.Pi/2
			pts = append(pts, cx+r*float32(math.Cos(a)), cy+r*float32(math.Sin(a)))
		}
	}
	corner(x1-r, y1-r, 0)
	corner(x0+r, y1-r, math.Pi/2)
	corner(x0+r, y0+r, math.Pi)
	corner(x1-r, y0+r, 3*math.Pi/2)
	return pts
}

func circlePoly(cx, cy, r float32) []float32 {
	pts := []float32{}
	for i := 0; i < 64; i++ {
		a := float64(i) / 64 * 2 * math.Pi
		pts = append(pts, cx+r*float32(math.Cos(a)), cy+r*float32(math.Sin(a)))
	}
	return pts
}

func hexRGB(h string) (r, g, b float64) {
	var v [3]float64
	if len(h) == 7 && h[0] == '#' {
		for i := 0; i < 3; i++ {
			var x int
			for _, c := range h[1+2*i : 3+2*i] {
				x *= 16
				switch {
				case c >= '0' && c <= '9':
					x += int(c - '0')
				case c >= 'a' && c <= 'f':
					x += int(c-'a') + 10
				case c >= 'A' && c <= 'F':
					x += int(c-'A') + 10
				}
			}
			v[i] = float64(x)
		}
	}
	return v[0], v[1], v[2]
}

// paint composites a solid color through a coverage mask (0..255) scaled by opacity, onto premultiplied RGBA.
func paint(img *image.RGBA, mask []byte, color string, opacity float64) {
	r, g, b := hexRGB(color)
	for i, m := range mask {
		if m == 0 {
			continue
		}
		a := float64(m) / 255 * opacity
		p := img.Pix[i*4 : i*4+4]
		p[0] = byte(r*a + float64(p[0])*(1-a) + 0.5)
		p[1] = byte(g*a + float64(p[1])*(1-a) + 0.5)
		p[2] = byte(b*a + float64(p[2])*(1-a) + 0.5)
		p[3] = byte(255*a + float64(p[3])*(1-a) + 0.5)
	}
}

func blurMask(m []byte, size, radius int) []byte {
	if radius < 1 {
		return m
	}
	src := make([]float64, len(m))
	for i, v := range m {
		src[i] = float64(v)
	}
	tmp := make([]float64, len(m))
	for pass := 0; pass < 3; pass++ { // three box blurs ≈ a Gaussian
		for y := 0; y < size; y++ {
			for x := 0; x < size; x++ {
				s, n := 0.0, 0
				for k := -radius; k <= radius; k++ {
					if xx := x + k; xx >= 0 && xx < size {
						s += src[y*size+xx]
						n++
					}
				}
				tmp[y*size+x] = s / float64(n)
			}
		}
		for y := 0; y < size; y++ {
			for x := 0; x < size; x++ {
				s, n := 0.0, 0
				for k := -radius; k <= radius; k++ {
					if yy := y + k; yy >= 0 && yy < size {
						s += tmp[yy*size+x]
						n++
					}
				}
				src[y*size+x] = s / float64(n)
			}
		}
	}
	out := make([]byte, len(m))
	for i, v := range src {
		out[i] = byte(math.Min(255, v))
	}
	return out
}

// RenderIcon draws the icon at size×size (premultiplied RGBA).
func RenderIcon(st IconStyle, size int) *image.RGBA {
	st.normalize()
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	ring := float32(3)
	if size <= 24 {
		ring = 6 // keep the border visible at tiny sizes
	}
	boltScale := float32(0.86)
	switch st.Shape {
	case "rounded":
		outer := roundRectPoly(2, 2, 98, 98, 22)
		inner := roundRectPoly(2+ring, 2+ring, 98-ring, 98-ring, 22-ring)
		paint(img, rasterize([][]float32{outer}, 100, size), st.Bg, 1)
		paint(img, rasterize([][]float32{outer, inner}, 100, size), st.Border, 1)
	case "circle":
		outer := circlePoly(50, 50, 48)
		inner := circlePoly(50, 50, 48-ring)
		paint(img, rasterize([][]float32{outer}, 100, size), st.Bg, 1)
		paint(img, rasterize([][]float32{outer, inner}, 100, size), st.Border, 1)
	default:
		boltScale = 1.02
	}
	full := scalePoly(boltFull, boltScale)
	if size >= 32 {
		glow := 0.6
		if r, g, b := hexRGB(st.Bg); st.Shape != "bolt" && (0.2126*r+0.7152*g+0.0722*b)/255 > 0.6 {
			glow = 0.22 // a strong glow looks muddy on a light background
		}
		paint(img, blurMask(rasterize([][]float32{full}, 100, size), size, size/22), st.Bolt, glow)
	}
	paint(img, rasterize([][]float32{full}, 100, size), st.Bolt, 1)
	paint(img, rasterize([][]float32{scalePoly(boltUpper, boltScale)}, 100, size), st.Highlight, 1)
	return img
}

var IconSizes = []int{16, 20, 24, 32, 40, 48, 64, 96, 128, 256}

// BuildICO packs PNG-compressed renders into a Windows .ico file (Vista and later read PNG entries).
func BuildICO(st IconStyle) []byte {
	pngs := [][]byte{}
	for _, s := range IconSizes {
		var b bytes.Buffer
		png.Encode(&b, RenderIcon(st, s))
		pngs = append(pngs, b.Bytes())
	}
	var out bytes.Buffer
	binary.Write(&out, binary.LittleEndian, []uint16{0, 1, uint16(len(pngs))})
	off := 6 + 16*len(pngs)
	for i, p := range pngs {
		d := byte(IconSizes[i])
		if IconSizes[i] >= 256 {
			d = 0
		}
		out.Write([]byte{d, d, 0, 0})
		binary.Write(&out, binary.LittleEndian, []uint16{1, 32})
		binary.Write(&out, binary.LittleEndian, []uint32{uint32(len(p)), uint32(off)})
		off += len(p)
	}
	for _, p := range pngs {
		out.Write(p)
	}
	return out.Bytes()
}

// IconPNG returns the PNG bytes for one size out of a BuildICO-style render (used for window/tray icons).
func IconPNG(st IconStyle, size int) []byte {
	var b bytes.Buffer
	png.Encode(&b, RenderIcon(st, size))
	return b.Bytes()
}
