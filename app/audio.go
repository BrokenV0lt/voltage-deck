package main

// Sound board audio: WAV decoding to 16-bit PCM, and MP3 frame-header parsing for the Windows MP3 decoder.

import (
	"encoding/binary"
	"errors"
	"math"
)

// Clip is decoded audio: interleaved signed 16-bit samples.
type Clip struct {
	Rate     int
	Channels int // 1 or 2
	PCM      []byte
}

// MaxClipBytes caps one decoded clip (about 5 minutes of 48 kHz stereo).
const MaxClipBytes = 60 << 20

func (c *Clip) Seconds() float64 {
	if c == nil || c.Rate <= 0 || c.Channels <= 0 {
		return 0
	}
	return float64(len(c.PCM)) / float64(c.Rate*c.Channels*2)
}

// DecodeWAV reads PCM (8/16/24/32-bit), 32-bit float and WAVE_FORMAT_EXTENSIBLE files into 16-bit PCM,
// keeping at most two channels.
func DecodeWAV(b []byte) (*Clip, error) {
	if len(b) < 12 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return nil, errors.New("not a WAV file")
	}
	var format, channels, bits int
	var rate int
	var data []byte
	for p := 12; p+8 <= len(b); {
		id := string(b[p : p+4])
		n := int(binary.LittleEndian.Uint32(b[p+4 : p+8]))
		body := p + 8
		if n < 0 || body+n > len(b) {
			if id == "data" { // some files claim more data than they hold
				n = len(b) - body
			} else {
				break
			}
		}
		switch id {
		case "fmt ":
			if n < 16 {
				return nil, errors.New("damaged WAV header")
			}
			f := b[body : body+n]
			format = int(binary.LittleEndian.Uint16(f[0:2]))
			channels = int(binary.LittleEndian.Uint16(f[2:4]))
			rate = int(binary.LittleEndian.Uint32(f[4:8]))
			bits = int(binary.LittleEndian.Uint16(f[14:16]))
			if format == 0xFFFE && n >= 26 { // extensible: the real format is in the sub-format GUID
				format = int(binary.LittleEndian.Uint16(f[24:26]))
			}
		case "data":
			data = b[body : body+n]
		}
		p = body + n + n&1
	}
	if channels < 1 || channels > 8 || rate < 4000 || rate > 384000 || data == nil {
		return nil, errors.New("unsupported WAV file")
	}
	bps := bits / 8
	if (format != 1 && format != 3) || bits%8 != 0 || bps < 1 || bps > 4 || (format == 3 && bits != 32) {
		return nil, errors.New("unsupported WAV encoding (use 8/16/24/32-bit PCM or 32-bit float)")
	}
	frame := bps * channels
	frames := len(data) / frame
	outCh := channels
	if outCh > 2 {
		outCh = 2
	}
	if frames*outCh*2 > MaxClipBytes {
		return nil, errors.New("that sound is too long (about 5 minutes is the most)")
	}
	out := make([]byte, frames*outCh*2)
	o := 0
	for i := 0; i < frames; i++ {
		for c := 0; c < outCh; c++ {
			s := data[i*frame+c*bps:]
			var v int32
			switch {
			case format == 3:
				f := math.Float32frombits(binary.LittleEndian.Uint32(s))
				if f > 1 {
					f = 1
				} else if f < -1 {
					f = -1
				}
				v = int32(f * 32767)
			case bps == 1:
				v = (int32(s[0]) - 128) << 8
			case bps == 2:
				v = int32(int16(binary.LittleEndian.Uint16(s)))
			case bps == 3:
				v = int32(int8(s[2]))<<8 | int32(s[1])
			case bps == 4:
				v = int32(binary.LittleEndian.Uint32(s)) >> 16
			}
			binary.LittleEndian.PutUint16(out[o:], uint16(int16(v)))
			o += 2
		}
	}
	return &Clip{Rate: rate, Channels: outCh, PCM: out}, nil
}

// ScaledPCM returns the clip's samples at a volume of 1..100 (100 = unchanged).
func ScaledPCM(pcm []byte, volume int) []byte {
	if volume <= 0 || volume > 100 {
		volume = 80
	}
	out := make([]byte, len(pcm))
	if volume == 100 {
		copy(out, pcm)
		return out
	}
	g := float64(volume) / 100
	g = g * g // closer to how loudness is heard
	for i := 0; i+1 < len(pcm); i += 2 {
		v := float64(int16(binary.LittleEndian.Uint16(pcm[i:]))) * g
		binary.LittleEndian.PutUint16(out[i:], uint16(int16(v)))
	}
	return out
}

// MP3Info is what the first MP3 frame says.
type MP3Info struct {
	Offset   int // where the first frame starts
	Version  int // 1, 2 (MPEG-2) or 25 (MPEG-2.5)
	Rate     int
	Channels int
	Bitrate  int // bits per second
}

var (
	mp3BitrateV1 = [16]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0}
	mp3BitrateV2 = [16]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0}
	mp3Rates     = map[int][3]int{1: {44100, 48000, 32000}, 2: {22050, 24000, 16000}, 25: {11025, 12000, 8000}}
)

// ParseMP3 finds the first layer III frame (after any ID3v2 tag) and reads its format.
func ParseMP3(b []byte) (MP3Info, error) {
	p := 0
	if len(b) >= 10 && string(b[0:3]) == "ID3" {
		sz := int(b[6]&0x7f)<<21 | int(b[7]&0x7f)<<14 | int(b[8]&0x7f)<<7 | int(b[9]&0x7f)
		p = 10 + sz
		if b[5]&0x10 != 0 {
			p += 10 // footer
		}
	}
	for limit := p + 64<<10; p+4 <= len(b) && p < limit; p++ {
		if b[p] != 0xFF || b[p+1]&0xE0 != 0xE0 {
			continue
		}
		var ver int
		switch (b[p+1] >> 3) & 3 {
		case 3:
			ver = 1
		case 2:
			ver = 2
		case 0:
			ver = 25
		default:
			continue
		}
		if (b[p+1]>>1)&3 != 1 { // layer III only
			continue
		}
		bi, ri := int(b[p+2]>>4), int((b[p+2]>>2)&3)
		if bi == 0 || bi == 15 || ri == 3 {
			continue
		}
		br := mp3BitrateV1[bi]
		if ver != 1 {
			br = mp3BitrateV2[bi]
		}
		ch := 2
		if b[p+3]>>6 == 3 {
			ch = 1
		}
		return MP3Info{Offset: p, Version: ver, Rate: mp3Rates[ver][ri], Channels: ch, Bitrate: br * 1000}, nil
	}
	return MP3Info{}, errors.New("no MP3 audio found in that file")
}

// MP3BlockSize is the nominal frame size the Windows decoder wants to be told.
func (m MP3Info) BlockSize() int {
	k := 144
	if m.Version != 1 {
		k = 72
	}
	if m.Rate == 0 {
		return 0
	}
	return k * m.Bitrate / m.Rate
}
