package main

import (
	"encoding/binary"
	"math"
	"testing"
)

func wav(format, ch, rate, bits int, data []byte) []byte {
	b := []byte("RIFF\x00\x00\x00\x00WAVEfmt ")
	f := make([]byte, 4+16)
	binary.LittleEndian.PutUint32(f, 16)
	binary.LittleEndian.PutUint16(f[4:], uint16(format))
	binary.LittleEndian.PutUint16(f[6:], uint16(ch))
	binary.LittleEndian.PutUint32(f[8:], uint32(rate))
	binary.LittleEndian.PutUint16(f[18:], uint16(bits))
	b = append(b, f...)
	b = append(b, []byte("LIST\x02\x00\x00\x00ab")...)
	d := make([]byte, 8)
	copy(d, "data")
	binary.LittleEndian.PutUint32(d[4:], uint32(len(data)))
	return append(append(b, d...), data...)
}

func TestDecodeWAV(t *testing.T) {
	c, err := DecodeWAV(wav(1, 2, 48000, 16, []byte{1, 0, 0xff, 0x7f, 2, 0, 3, 0}))
	if err != nil || c.Channels != 2 || c.Rate != 48000 || len(c.PCM) != 8 || int16(binary.LittleEndian.Uint16(c.PCM[2:])) != 32767 {
		t.Fatal("16-bit", err, c)
	}
	c, err = DecodeWAV(wav(1, 1, 44100, 24, []byte{0, 0, 0x80})) // most negative 24-bit
	if err != nil || int16(binary.LittleEndian.Uint16(c.PCM)) != -32768 {
		t.Fatal("24-bit", err)
	}
	fl := make([]byte, 4)
	binary.LittleEndian.PutUint32(fl, math.Float32bits(0.5))
	c, err = DecodeWAV(wav(3, 1, 44100, 32, fl))
	if err != nil || int16(binary.LittleEndian.Uint16(c.PCM)) != 16383 {
		t.Fatal("float", err)
	}
	c, err = DecodeWAV(wav(1, 4, 44100, 8, []byte{255, 128, 0, 1}))
	if err != nil || c.Channels != 2 || len(c.PCM) != 4 {
		t.Fatal("8-bit 4ch", err, c)
	}
	// hostile and broken files must fail cleanly, never panic
	for _, b := range [][]byte{nil, []byte("RIFF"), wav(2, 1, 44100, 16, []byte{1, 2}), wav(1, 0, 44100, 16, nil), wav(1, 1, 44100, 12, []byte{1, 2}),
		[]byte("RIFF\x00\x00\x00\x00WAVEfmt \xff\xff\xff\xff")} {
		if _, err := DecodeWAV(b); err == nil {
			t.Fatalf("expected an error for %q", b)
		}
	}
	trunc := wav(1, 1, 44100, 16, []byte{1, 2, 3, 4})
	binary.LittleEndian.PutUint32(trunc[len(trunc)-8:], 1<<30) // data chunk claims 1 GB
	if c, err := DecodeWAV(trunc); err != nil || len(c.PCM) != 4 {
		t.Fatal("truncated data", err)
	}
	if v := ScaledPCM([]byte{0x00, 0x40}, 50); int16(binary.LittleEndian.Uint16(v)) != 4096 {
		t.Fatal("scale", v)
	}
}

func TestParseMP3(t *testing.T) {
	id3 := []byte{'I', 'D', '3', 4, 0, 0, 0, 0, 0, 5, 1, 2, 3, 4, 5}
	frame := []byte{0xFF, 0xFB, 0x90, 0x44, 0, 0} // MPEG-1 layer III, 128 kbps, 44.1 kHz, joint stereo
	m, err := ParseMP3(append(append(id3, 0, 0), frame...))
	if err != nil || m.Version != 1 || m.Rate != 44100 || m.Bitrate != 128000 || m.Channels != 2 || m.Offset != 17 || m.BlockSize() != 417 {
		t.Fatal(err, m)
	}
	mono := []byte{0xFF, 0xF3, 0x40, 0xC4} // MPEG-2 layer III, 32 kbps, 22.05 kHz, mono
	if m, err := ParseMP3(mono); err != nil || m.Version != 2 || m.Rate != 22050 || m.Channels != 1 || m.Bitrate != 32000 {
		t.Fatal(err, m)
	}
	for _, b := range [][]byte{nil, []byte("hello"), {'I', 'D', '3', 4, 0, 0, 0x7f, 0x7f, 0x7f, 0x7f}, {0xFF, 0xFD, 0x90, 0x44}} {
		if _, err := ParseMP3(b); err == nil {
			t.Fatal("expected an error")
		}
	}
}

func TestSoundBoardPage(t *testing.T) {
	if SoundLabel(`C:\s\airhorn_long-version.mp3`) != "AIRHORN LO" || SoundLabel("x/.wav") != "SOUND" || SoundLabel("bruh.wav") != "BRUH" {
		t.Fatal(SoundLabel(`C:\s\airhorn_long-version.mp3`))
	}
	files := []string{}
	for i := 0; i < 15; i++ {
		files = append(files, "s.wav")
	}
	p := SoundBoardPage("Sounds", files)
	if len(p.Keys) != NumKeys || p.Keys[10].Action.Type != "sound" || !p.Keys[10].Action.Restart || p.Keys[11].Action.Type != "sound_stop" {
		t.Fatal("page layout")
	}
	c := DefaultConfig()
	c.Profiles[0].Pages = append(c.Profiles[0].Pages, p)
	c.Normalize()
	last := c.Profiles[0].Pages[len(c.Profiles[0].Pages)-1]
	if last.Keys[0].Icon != "music" || last.Keys[11].Icon != "stop" {
		t.Fatal("icons dropped by Normalize")
	}
}
