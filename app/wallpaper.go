package main

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Custom wallpaper behind the app. The picture is copied into the settings folder as
// wallpaper-<time>.<ext>, so the setting only ever names a file there.

const (
	wallMaxFile   = 25 << 20 // bytes
	wallMaxSide   = 12000    // pixels
	wallMaxPixels = 60e6
	wallKeepSide  = 2560 // pictures are kept at most this big in memory
)

var WallFits = []struct{ ID, Name string }{{"fill", "Fill"}, {"fit", "Fit"}, {"center", "Center"}, {"tile", "Tile"}}

var wallNameRe = regexp.MustCompile(`^wallpaper-[0-9]{1,20}\.(jpg|jpeg|png|gif)$`)

// ValidWallpaperName says whether a settings value names one of our wallpaper copies.
func ValidWallpaperName(n string) bool { return wallNameRe.MatchString(n) }

// LoadWallpaper reads and checks a picture: size and dimensions are limited before it is decoded,
// and big pictures are shrunk so at most wallKeepSide pixels on their longest side stay in memory.
func LoadWallpaper(path string) (*image.RGBA, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if st.Size() > wallMaxFile {
		return nil, errors.New("that picture is bigger than 25 MB")
	}
	cfg, format, err := image.DecodeConfig(f)
	if err != nil {
		return nil, errors.New("that isn't a JPEG, PNG or GIF picture")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > wallMaxSide || cfg.Height > wallMaxSide || float64(cfg.Width)*float64(cfg.Height) > wallMaxPixels {
		return nil, fmt.Errorf("that picture is too large (%d × %d)", cfg.Width, cfg.Height)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("couldn't read that %s picture", format)
	}
	return shrinkTo(img, wallKeepSide), nil
}

// shrinkTo returns the picture as RGBA, scaled down (area average) so its longest side is at most max.
func shrinkTo(img image.Image, max int) *image.RGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	k := 1
	for w/k > max || h/k > max {
		k++
	}
	if k == 1 {
		out := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(out, out.Bounds(), img, b.Min, draw.Src)
		return out
	}
	full := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(full, full.Bounds(), img, b.Min, draw.Src)
	ow, oh := w/k, h/k
	out := image.NewRGBA(image.Rect(0, 0, ow, oh))
	for y := 0; y < oh; y++ {
		for x := 0; x < ow; x++ {
			var r, g, bl int
			for dy := 0; dy < k; dy++ {
				i := (y*k+dy)*full.Stride + x*k*4
				for dx := 0; dx < k; dx++ {
					r += int(full.Pix[i])
					g += int(full.Pix[i+1])
					bl += int(full.Pix[i+2])
					i += 4
				}
			}
			n := k * k
			o := y*out.Stride + x*4
			out.Pix[o], out.Pix[o+1], out.Pix[o+2], out.Pix[o+3] = uint8(r/n), uint8(g/n), uint8(bl/n), 255
		}
	}
	return out
}

// sampleBilinear reads the picture at a fractional position.
func sampleBilinear(src *image.RGBA, fx, fy float64) (float64, float64, float64) {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	if fx < 0 {
		fx = 0
	}
	if fy < 0 {
		fy = 0
	}
	if fx > float64(w-1) {
		fx = float64(w - 1)
	}
	if fy > float64(h-1) {
		fy = float64(h - 1)
	}
	x0, y0 := int(fx), int(fy)
	x1, y1 := x0+1, y0+1
	if x1 >= w {
		x1 = w - 1
	}
	if y1 >= h {
		y1 = h - 1
	}
	ax, ay := fx-float64(x0), fy-float64(y0)
	px := func(x, y int) (float64, float64, float64) {
		i := y*src.Stride + x*4
		return float64(src.Pix[i]), float64(src.Pix[i+1]), float64(src.Pix[i+2])
	}
	r00, g00, b00 := px(x0, y0)
	r10, g10, b10 := px(x1, y0)
	r01, g01, b01 := px(x0, y1)
	r11, g11, b11 := px(x1, y1)
	l := func(a, b, c, d float64) float64 { return (a*(1-ax)+b*ax)*(1-ay) + (c*(1-ax)+d*ax)*ay }
	return l(r00, r10, r01, r11), l(g00, g10, g01, g11), l(b00, b10, b01, b11)
}

// RenderWallpaper lays the picture out at w×h the way fit says, darkened by dim percent; bg shows where the picture doesn't.
func RenderWallpaper(src *image.RGBA, w, h int, fit string, dim int, bg color.RGBA) *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	sw, sh := float64(src.Rect.Dx()), float64(src.Rect.Dy())
	keep := 1 - float64(clampInt(dim, 0, 80))/100
	var scale, ox, oy float64
	switch fit {
	case "fit":
		scale = math.Min(float64(w)/sw, float64(h)/sh)
	case "center", "tile":
		scale = 1
	default: // fill
		scale = math.Max(float64(w)/sw, float64(h)/sh)
	}
	ox, oy = (float64(w)-sw*scale)/2, (float64(h)-sh*scale)/2
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var r, g, b float64
			fx, fy := (float64(x)-ox)/scale, (float64(y)-oy)/scale
			switch {
			case fit == "tile":
				tx, ty := math.Mod(float64(x), sw), math.Mod(float64(y), sh)
				r, g, b = sampleBilinear(src, tx, ty)
			case fx < 0 || fy < 0 || fx >= sw || fy >= sh:
				r, g, b = float64(bg.R), float64(bg.G), float64(bg.B)
			default:
				r, g, b = sampleBilinear(src, fx, fy)
			}
			i := y*out.Stride + x*4
			out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = uint8(r*keep), uint8(g*keep), uint8(b*keep), 255
		}
	}
	return out
}

// Blurred is a soft copy of the picture (shrunk, box-blurred, and read back with bilinear sampling).
func Blurred(img *image.RGBA, amount int) *image.RGBA {
	if amount < 2 {
		amount = 2
	}
	small := shrinkTo(img, maxInt(8, maxInt(img.Rect.Dx(), img.Rect.Dy())/amount))
	for pass := 0; pass < 3; pass++ {
		boxBlur(small, 2)
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	out := image.NewRGBA(img.Rect)
	kx, ky := float64(small.Rect.Dx())/float64(w), float64(small.Rect.Dy())/float64(h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, b := sampleBilinear(small, (float64(x)+0.5)*kx-0.5, (float64(y)+0.5)*ky-0.5)
			i := y*out.Stride + x*4
			out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = uint8(r), uint8(g), uint8(b), 255
		}
	}
	return out
}

func boxBlur(img *image.RGBA, r int) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	tmp := make([]int, 3*maxInt(w, h))
	blur1 := func(get func(i int) int, set func(i, v int), n int) {
		for c := 0; c < 3; c++ {
			for i := 0; i < n; i++ {
				tmp[i] = get(i*4 + c)
			}
			for i := 0; i < n; i++ {
				s, cnt := 0, 0
				for d := -r; d <= r; d++ {
					if j := i + d; j >= 0 && j < n {
						s += tmp[j]
						cnt++
					}
				}
				set(i*4+c, s/cnt)
			}
		}
	}
	for y := 0; y < h; y++ {
		row := img.Pix[y*img.Stride:]
		blur1(func(i int) int { return int(row[i]) }, func(i, v int) { row[i] = uint8(v) }, w)
	}
	for x := 0; x < w; x++ {
		blur1(func(i int) int { return int(img.Pix[(i/4)*img.Stride+x*4+i%4]) },
			func(i, v int) { img.Pix[(i/4)*img.Stride+x*4+i%4] = uint8(v) }, h)
	}
}

// GlassRect paints a see-through rounded panel: the soft picture behind it, washed with col at alpha.
func GlassRect(dst, soft *image.RGBA, r image.Rectangle, radius int, col color.RGBA, alpha float64) {
	r = r.Intersect(dst.Rect)
	rad := float64(radius)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			cov := cornerCoverage(float64(x-r.Min.X)+0.5, float64(y-r.Min.Y)+0.5, float64(r.Dx()), float64(r.Dy()), rad)
			if cov <= 0 {
				continue
			}
			i := y*dst.Stride + x*4
			s := soft
			if s == nil {
				s = dst
			}
			for c, v := range [3]uint8{col.R, col.G, col.B} {
				glass := float64(s.Pix[i+c])*(1-alpha) + float64(v)*alpha
				dst.Pix[i+c] = uint8(float64(dst.Pix[i+c])*(1-cov) + glass*cov)
			}
		}
	}
}

// cornerCoverage is how much of a pixel lies inside a rounded rectangle (0–1).
func cornerCoverage(x, y, w, h, r float64) float64 {
	cx, cy := x, y
	switch {
	case x < r:
		cx = r
	case x > w-r:
		cx = w - r
	}
	switch {
	case y < r:
		cy = r
	case y > h-r:
		cy = h - r
	}
	if cx == x && cy == y {
		return 1
	}
	d := math.Hypot(x-cx, y-cy)
	return math.Max(0, math.Min(1, r-d+0.5))
}

// PictureColors picks a main and a highlight color from the picture: its most common vivid hues.
func PictureColors(img *image.RGBA) (string, string, bool) {
	var bins [36]float64
	var sums [36][3]float64
	step := maxInt(1, img.Rect.Dx()*img.Rect.Dy()/40000)
	n := 0
	for i := 0; i+3 < len(img.Pix); i += 4 * step {
		r, g, b := float64(img.Pix[i]), float64(img.Pix[i+1]), float64(img.Pix[i+2])
		mx, mn := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
		if mx < 90 || mx-mn < 60 { // skip dark and greyish pixels
			continue
		}
		h := hueOf(fmt.Sprintf("#%02x%02x%02x", int(r), int(g), int(b)))
		k := int(h/10) % 36
		wgt := (mx - mn) / 255
		bins[k] += wgt
		sums[k][0] += r * wgt
		sums[k][1] += g * wgt
		sums[k][2] += b * wgt
		n++
	}
	if n < 20 {
		return "", "", false
	}
	idx := make([]int, 36)
	for i := range idx {
		idx[i] = i
	}
	sort.Slice(idx, func(a, b int) bool { return bins[idx[a]] > bins[idx[b]] })
	pick := func(k int) string {
		h := hueOf(fmt.Sprintf("#%02x%02x%02x", int(sums[k][0]/bins[k]), int(sums[k][1]/bins[k]), int(sums[k][2]/bins[k])))
		return hslHex(h, 0.95, 0.56)
	}
	main := idx[0]
	second := -1
	for _, k := range idx[1:] {
		d := (k - main + 36) % 36
		if d > 18 {
			d = 36 - d
		}
		if d >= 3 && bins[k] > bins[main]*0.08 {
			second = k
			break
		}
	}
	if second < 0 {
		h := math.Mod(float64(main*10+5)+28, 360)
		return pick(main), hslHex(h, 0.95, 0.56), true
	}
	return pick(main), pick(second), true
}

// CopyWallpaper checks a picture and copies it into dir as wallpaper-<time>.<ext>. It returns the new name.
func CopyWallpaper(src, dir string) (string, error) {
	if _, err := LoadWallpaper(src); err != nil {
		return "", err
	}
	ext := strings.ToLower(filepath.Ext(src))
	switch ext {
	case ".jpg", ".jpeg", ".png", ".gif":
	default:
		ext = ".jpg"
	}
	name := fmt.Sprintf("wallpaper-%d%s", time.Now().UnixNano(), ext)
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	out, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(out, io.LimitReader(in, wallMaxFile+1)); err != nil {
		out.Close()
		os.Remove(filepath.Join(dir, name))
		return "", err
	}
	return name, out.Close()
}

// CleanupWallpapers removes our wallpaper copies in dir except the one named keep.
func CleanupWallpapers(dir, keep string) {
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if n := e.Name(); !e.IsDir() && ValidWallpaperName(n) && n != keep {
			os.Remove(filepath.Join(dir, n))
		}
	}
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
