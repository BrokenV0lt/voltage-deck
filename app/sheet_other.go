//go:build !windows

package main

import (
	"image"
	"image/draw"
	"image/png"
	"os"
)

func writeSheet(path string, styles []IconStyle) {
	const s = 128
	img := image.NewRGBA(image.Rect(0, 0, len(styles)*(s+8), s+8+48))
	draw.Draw(img, img.Bounds(), image.NewUniform(image.Black), image.Point{}, draw.Src)
	for i, st := range styles {
		draw.Draw(img, image.Rect(i*(s+8), 0, i*(s+8)+s, s), RenderIcon(st, s), image.Point{}, draw.Over)
		x := i * (s + 8)
		for _, sz := range []int{16, 24, 32} {
			draw.Draw(img, image.Rect(x, s+8, x+sz, s+8+sz), RenderIcon(st, sz), image.Point{}, draw.Over)
			x += sz + 6
		}
	}
	f, _ := os.Create(path)
	png.Encode(f, img)
	f.Close()
}
