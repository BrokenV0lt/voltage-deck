package main

// Some USB headsets and DACs (SteelSeries GameDAC and Arctis base stations, for example) hold the Windows
// volume at 100% and use their own dial, so volume keys do nothing. For those, the app turns the volume of
// the running apps up and down instead, keeping their balance.

const (
	volStep  = 0.05
	volFloor = 0.01 // never all the way to 0, or the balance between apps would be lost
)

// stepVolumes moves the loudest app one step up or down and scales the others with it.
// It returns the new volumes and the loudest one.
func stepVolumes(v []float32, up bool) ([]float32, float32) {
	var top float32
	for _, x := range v {
		if x > top {
			top = x
		}
	}
	if len(v) == 0 || top <= 0 {
		return v, top
	}
	want := top - volStep
	if up {
		if want = top + volStep; top < volStep {
			want = volStep
		}
	}
	if want > 1 {
		want = 1
	}
	if want < volFloor {
		want = volFloor
	}
	out := make([]float32, len(v))
	for i, x := range v {
		if out[i] = x * want / top; out[i] > 1 {
			out[i] = 1
		}
	}
	return out, want
}

// ---------- SteelSeries Arctis Nova Pro Wireless ----------
//
// The base station takes 64-byte reports that start with 0x06 on its 0xFFC0 collection. 06 20 asks for the
// audio status (volume in byte 3); 06 25 v sets the volume. v is 0 at the loudest and 56 at silent.

const (
	arctisReport = 64
	arctisQuiet  = 56
	arctisStep   = 2 // of 56, about 4%
)

// arctisLevel reads the volume out of a status reply. ok is false for anything that isn't a sane status.
func arctisLevel(r []byte) (v byte, ok bool) {
	if len(r) < 4 || r[0] != 0x06 || r[1] != 0x20 || r[3] > arctisQuiet {
		return 0, false
	}
	return r[3], true
}

// arctisNext is the level one press away.
func arctisNext(v byte, up bool) byte {
	if up {
		if v <= arctisStep {
			return 0
		}
		return v - arctisStep
	}
	if v+arctisStep >= arctisQuiet {
		return arctisQuiet
	}
	return v + arctisStep
}

func arctisPercent(v byte) int { return (int(arctisQuiet-v)*100 + arctisQuiet/2) / arctisQuiet }
