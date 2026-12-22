package main

import "sort"

// rasterize returns a size*size alpha mask (0..255) of polygons drawn in a box×box space,
// filled with the even-odd rule and 4×4 supersampled for smooth edges.
func rasterize(polys [][]float32, box float32, size int) []byte {
	const ss = 4
	out := make([]byte, size*size)
	scale := float32(size) / box
	acc := make([]int, size)
	xs := []float32{}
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
					if (y0 <= y && y1 > y) || (y1 <= y && y0 > y) {
						xs = append(xs, (x0+(y-y0)/(y1-y0)*(x1-x0))*scale)
					}
				}
			}
			sort.Slice(xs, func(a, b int) bool { return xs[a] < xs[b] })
			for k := 0; k+1 < len(xs); k += 2 {
				for sx := 0; sx < size*ss; sx++ {
					x := (float32(sx) + 0.5) / ss
					if x >= xs[k] && x < xs[k+1] {
						acc[sx/ss]++
					}
				}
			}
		}
		for px := 0; px < size; px++ {
			out[py*size+px] = byte(acc[px] * 255 / (ss * ss))
		}
	}
	return out
}
