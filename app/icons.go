package main

import (
	"math"
	"sort"
)

// Key icons: simple line icons drawn on the keys in the app (24×24 design box).
// Each icon is built from strokes, discs and filled shapes, turned into polygons
// that are filled with the non-zero rule, so overlapping strokes join cleanly.

type KeyIcon struct {
	ID, Name string
	polys    [][]float32
}

const iconStroke = 1.9

// shape builders -------------------------------------------------------------

type iconShape struct{ polys [][]float32 }

func signedArea(p []float32) float32 {
	var a float32
	n := len(p) / 2
	for i := 0; i < n; i++ {
		j := (i + 1) % n
		a += p[2*i]*p[2*j+1] - p[2*j]*p[2*i+1]
	}
	return a / 2
}

// orient returns p with positive (or, with neg, negative) winding.
func orient(p []float32, neg bool) []float32 {
	if (signedArea(p) < 0) != neg {
		n := len(p) / 2
		q := make([]float32, 0, len(p))
		for i := n - 1; i >= 0; i-- {
			q = append(q, p[2*i], p[2*i+1])
		}
		return q
	}
	return p
}

func disc(cx, cy, r float32, neg bool) []float32 {
	n := 20
	if r > 4 {
		n = 32
	}
	p := make([]float32, 0, 2*n)
	for i := 0; i < n; i++ {
		a := 2 * math.Pi * float64(i) / float64(n)
		p = append(p, cx+r*float32(math.Cos(a)), cy+r*float32(math.Sin(a)))
	}
	return orient(p, neg)
}

func (s *iconShape) fill(pts ...float32) *iconShape {
	s.polys = append(s.polys, orient(pts, false))
	return s
}

func (s *iconShape) dot(cx, cy, r float32) *iconShape {
	s.polys = append(s.polys, disc(cx, cy, r, false))
	return s
}

// line strokes an open polyline with round caps and joins.
func (s *iconShape) line(pts ...float32) *iconShape {
	w := float32(iconStroke) / 2
	n := len(pts) / 2
	for i := 0; i < n; i++ {
		s.polys = append(s.polys, disc(pts[2*i], pts[2*i+1], w, false))
		if i+1 < n {
			x0, y0, x1, y1 := pts[2*i], pts[2*i+1], pts[2*i+2], pts[2*i+3]
			dx, dy := x1-x0, y1-y0
			l := float32(math.Hypot(float64(dx), float64(dy)))
			if l == 0 {
				continue
			}
			nx, ny := -dy/l*w, dx/l*w
			s.polys = append(s.polys, orient([]float32{x0 + nx, y0 + ny, x1 + nx, y1 + ny, x1 - nx, y1 - ny, x0 - nx, y0 - ny}, false))
		}
	}
	return s
}

// closed strokes a closed outline.
func (s *iconShape) closed(pts ...float32) *iconShape {
	return s.line(append(append([]float32{}, pts...), pts[0], pts[1])...)
}

// ring strokes a circle.
func (s *iconShape) ring(cx, cy, r float32) *iconShape {
	w := float32(iconStroke) / 2
	s.polys = append(s.polys, disc(cx, cy, r+w, false), disc(cx, cy, r-w, true))
	return s
}

// arc strokes part of a circle from a0 to a1 degrees (0 = right, 90 = down).
func (s *iconShape) arc(cx, cy, r, a0, a1 float32) *iconShape {
	pts := []float32{}
	steps := int(math.Abs(float64(a1-a0)) / 12)
	if steps < 3 {
		steps = 3
	}
	for i := 0; i <= steps; i++ {
		a := float64(a0+(a1-a0)*float32(i)/float32(steps)) * math.Pi / 180
		pts = append(pts, cx+r*float32(math.Cos(a)), cy+r*float32(math.Sin(a)))
	}
	return s.line(pts...)
}

// rounded rectangle outline
func (s *iconShape) rect(x0, y0, x1, y1, r float32) *iconShape {
	if r <= 0 {
		return s.closed(x0, y0, x1, y0, x1, y1, x0, y1)
	}
	pts := []float32{}
	corner := func(cx, cy float32, a0 float64) {
		for i := 0; i <= 4; i++ {
			a := (a0 + 90*float64(i)/4) * math.Pi / 180
			pts = append(pts, cx+r*float32(math.Cos(a)), cy+r*float32(math.Sin(a)))
		}
	}
	corner(x1-r, y0+r, 270)
	corner(x1-r, y1-r, 0)
	corner(x0+r, y1-r, 90)
	corner(x0+r, y0+r, 180)
	return s.closed(pts...)
}

func scaled(p []float32, k, dx, dy float32) []float32 {
	q := make([]float32, len(p))
	for i := 0; i < len(p); i += 2 {
		q[i], q[i+1] = p[i]*k+dx, p[i+1]*k+dy
	}
	return q
}

func mkIcon(id, name string, f func(s *iconShape)) KeyIcon {
	s := &iconShape{}
	f(s)
	return KeyIcon{ID: id, Name: name, polys: s.polys}
}

func micShape(s *iconShape) {
	s.rect(9, 3, 15, 14, 3)
	s.arc(12, 11, 7, 0, 180)
	s.line(12, 18, 12, 21)
	s.line(9, 21, 15, 21)
}
func camShape(s *iconShape) {
	s.rect(3, 7, 15, 17, 2)
	s.closed(15, 10.5, 21, 7.5, 21, 16.5, 15, 13.5)
}
func speakerShape(s *iconShape) {
	s.fill(3.5, 9, 7.5, 9, 12.5, 4.5, 12.5, 19.5, 7.5, 15, 3.5, 15)
}

// KeyIcons is the icon set offered in the key editor, in picker order.
var KeyIcons = []KeyIcon{
	mkIcon("mic", "Microphone", micShape),
	mkIcon("mic-off", "Mic off", func(s *iconShape) { micShape(s); s.line(3, 3, 21, 21) }),
	mkIcon("cam", "Camera", camShape),
	mkIcon("cam-off", "Camera off", func(s *iconShape) { camShape(s); s.line(2.5, 3, 21.5, 21) }),
	mkIcon("record", "Record", func(s *iconShape) { s.ring(12, 12, 8); s.dot(12, 12, 4.2) }),
	mkIcon("stop", "Stop", func(s *iconShape) { s.fill(6.5, 6.5, 17.5, 6.5, 17.5, 17.5, 6.5, 17.5) }),
	mkIcon("play", "Play", func(s *iconShape) { s.fill(8, 4.5, 19.5, 12, 8, 19.5) }),
	mkIcon("pause", "Pause", func(s *iconShape) {
		s.fill(6.5, 5, 10, 5, 10, 19, 6.5, 19)
		s.fill(14, 5, 17.5, 5, 17.5, 19, 14, 19)
	}),
	mkIcon("live", "Go live", func(s *iconShape) {
		s.dot(12, 12, 2.3)
		s.arc(12, 12, 5.5, 135, 225)
		s.arc(12, 12, 5.5, -45, 45)
		s.arc(12, 12, 9.5, 140, 220)
		s.arc(12, 12, 9.5, -40, 40)
	}),
	mkIcon("end", "End", func(s *iconShape) { s.line(5, 5, 19, 19); s.line(19, 5, 5, 19) }),
	mkIcon("scene", "Scene", func(s *iconShape) { s.rect(3, 5, 21, 19, 2); s.line(3, 9, 21, 9) }),
	mkIcon("music", "Music", func(s *iconShape) {
		s.line(9.5, 17.5, 9.5, 5.5, 19.5, 3.5, 19.5, 15.5)
		s.dot(7, 17.5, 2.8)
		s.dot(17, 15.5, 2.8)
	}),
	mkIcon("volume", "Volume", func(s *iconShape) {
		speakerShape(s)
		s.arc(12.5, 12, 4.5, -45, 45)
		s.arc(12.5, 12, 8, -45, 45)
	}),
	mkIcon("mute", "Mute", func(s *iconShape) { speakerShape(s); s.line(15.5, 9, 21, 15); s.line(21, 9, 15.5, 15) }),
	mkIcon("next", "Next", func(s *iconShape) { s.fill(5, 5, 15, 12, 5, 19); s.fill(16, 5, 18.8, 5, 18.8, 19, 16, 19) }),
	mkIcon("prev", "Previous", func(s *iconShape) { s.fill(19, 5, 9, 12, 19, 19); s.fill(5.2, 5, 8, 5, 8, 19, 5.2, 19) }),
	mkIcon("chat", "Chat", func(s *iconShape) {
		s.closed(4, 5, 20, 5, 20, 16, 11, 16, 6.5, 20, 7, 16, 4, 16)
	}),
	mkIcon("game", "Game", func(s *iconShape) {
		s.rect(2.5, 7, 21.5, 17.5, 5)
		s.line(7.5, 10.5, 7.5, 14.5)
		s.line(5.5, 12.5, 9.5, 12.5)
		s.dot(15.5, 11, 1.3)
		s.dot(18, 13.8, 1.3)
	}),
	mkIcon("timer", "Timer", func(s *iconShape) { s.ring(12, 13.5, 7.5); s.line(12, 13.5, 12, 9.5); s.line(10, 2.8, 14, 2.8) }),
	mkIcon("star", "Star", func(s *iconShape) {
		pts := []float32{}
		for i := 0; i < 10; i++ {
			r := float64(9.5)
			if i%2 == 1 {
				r = 4
			}
			a := (float64(i)*36 - 90) * math.Pi / 180
			pts = append(pts, 12+float32(r*math.Cos(a)), 12.8+float32(r*math.Sin(a)))
		}
		s.fill(pts...)
	}),
	mkIcon("heart", "Heart", func(s *iconShape) {
		s.dot(8.3, 9.3, 4.5)
		s.dot(15.7, 9.3, 4.5)
		s.fill(4.2, 11.2, 12, 20, 19.8, 11.2, 12, 8)
	}),
	mkIcon("bolt", "Bolt", func(s *iconShape) { s.fill(scaled(boltFull, 0.22, 1, 1)...) }),
	mkIcon("light", "Light", func(s *iconShape) {
		s.arc(12, 9.5, 6, 135, 405)
		s.line(7.8, 13.7, 9.5, 16.5, 14.5, 16.5, 16.2, 13.7)
		s.line(9.5, 19.5, 14.5, 19.5)
	}),
	mkIcon("home", "Home", func(s *iconShape) { s.closed(4, 11, 12, 4, 20, 11, 20, 20, 4, 20) }),
	mkIcon("folder", "Folder", func(s *iconShape) { s.closed(3, 6, 9.5, 6, 11.5, 8.5, 21, 8.5, 21, 19, 3, 19) }),
	mkIcon("web", "Website", func(s *iconShape) {
		s.ring(12, 12, 9)
		s.line(3, 12, 21, 12)
		pts := []float32{}
		for i := 0; i <= 24; i++ {
			a := float64(i) / 24 * 2 * math.Pi
			pts = append(pts, 12+4.2*float32(math.Cos(a)), 12+9*float32(math.Sin(a)))
		}
		s.line(pts...)
	}),
	mkIcon("text", "Text", func(s *iconShape) { s.line(5, 6, 19, 6); s.line(12, 6, 12, 19) }),
	mkIcon("page", "Pages", func(s *iconShape) { s.rect(4, 7, 16, 21, 2); s.line(8, 3.5, 18, 3.5, 20, 5.5, 20, 17) }),
}

// FindKeyIcon returns the icon with this ID.
func FindKeyIcon(id string) (KeyIcon, bool) {
	for _, ic := range KeyIcons {
		if ic.ID == id {
			return ic, true
		}
	}
	return KeyIcon{}, false
}

// IconMask is the icon's anti-aliased alpha mask at size×size pixels.
func (ic KeyIcon) IconMask(size int) []byte { return rasterizeNZ(ic.polys, 24, size) }

// rasterizeNZ is rasterize with the non-zero winding rule (overlapping shapes join, reversed shapes cut holes).
func rasterizeNZ(polys [][]float32, box float32, size int) []byte {
	const ss = 4
	out := make([]byte, size*size)
	scale := float32(size) / box
	acc := make([]int, size)
	type cross struct {
		x float32
		w int
	}
	xs := []cross{}
	for py := 0; py < size; py++ {
		for i := range acc {
			acc[i] = 0
		}
		for sy := 0; sy < ss; sy++ {
			y := (float32(py) + (float32(sy)+0.5)/ss) / scale
			xs = xs[:0]
			for _, pl := range polys {
				n := len(pl) / 2
				for i := 0; i < n; i++ {
					x0, y0 := pl[2*i], pl[2*i+1]
					j := (i + 1) % n
					x1, y1 := pl[2*j], pl[2*j+1]
					if y0 <= y && y1 > y {
						xs = append(xs, cross{(x0 + (y-y0)/(y1-y0)*(x1-x0)) * scale, 1})
					} else if y1 <= y && y0 > y {
						xs = append(xs, cross{(x0 + (y-y0)/(y1-y0)*(x1-x0)) * scale, -1})
					}
				}
			}
			sort.Slice(xs, func(a, b int) bool { return xs[a].x < xs[b].x })
			wind := 0
			for k := 0; k+1 < len(xs); k++ {
				wind += xs[k].w
				if wind == 0 {
					continue
				}
				x0, x1 := xs[k].x, xs[k+1].x
				for sx := int(x0 * ss); sx < size*ss && float32(sx) < x1*ss+1; sx++ {
					if sx < 0 {
						continue
					}
					x := (float32(sx) + 0.5) / ss
					if x >= x0 && x < x1 {
						acc[sx/ss]++
					}
				}
			}
		}
		for px := 0; px < size; px++ {
			v := acc[px] * 255 / (ss * ss)
			if v > 255 {
				v = 255
			}
			out[py*size+px] = byte(v)
		}
	}
	return out
}
