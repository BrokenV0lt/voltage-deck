package main

import (
	"bytes"
	"compress/zlib"
	"crypto/md5"
	_ "embed"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"time"
)

// The Voltage Screen on a USB cable. Windows shows the board as a serial port. The same 63-byte messages as over
// Bluetooth go through it in small frames (screen/fw/main/wire.c), and the chip's built-in loader takes new software.

const wireFrame = 2 + vsLen + 2

func crc16(d []byte) uint16 {
	c := uint16(0xFFFF)
	for _, b := range d {
		c ^= uint16(b) << 8
		for i := 0; i < 8; i++ {
			if c&0x8000 != 0 {
				c = c<<1 ^ 0x1021
			} else {
				c <<= 1
			}
		}
	}
	return c
}

func wirePack(m []byte) []byte {
	f := make([]byte, wireFrame)
	f[0], f[1] = 0xA5, 0x5A
	copy(f[2:2+vsLen], m)
	binary.LittleEndian.PutUint16(f[2+vsLen:], crc16(f[2:2+vsLen]))
	return f
}

// wireParser finds the messages in what comes in, skipping everything else.
type wireParser struct{ buf []byte }

func (p *wireParser) Feed(d []byte) (out [][]byte) {
	p.buf = append(p.buf, d...)
	for {
		i := bytes.IndexByte(p.buf, 0xA5)
		if i < 0 {
			p.buf = p.buf[:0]
			return
		}
		p.buf = p.buf[i:]
		if len(p.buf) >= 2 && p.buf[1] != 0x5A {
			p.buf = p.buf[1:]
			continue
		}
		if len(p.buf) < wireFrame {
			return
		}
		m := p.buf[2 : 2+vsLen]
		if binary.LittleEndian.Uint16(p.buf[2+vsLen:]) != crc16(m) {
			p.buf = p.buf[1:]
			continue
		}
		out = append(out, append([]byte(nil), m...))
		p.buf = p.buf[wireFrame:]
	}
}

// ---------- installing over USB, with the loader built into the chip ----------

// serialPort is a serial port. Read returns what came in within the time, possibly nothing.
type serialPort interface {
	Write(b []byte) error
	Read(wait time.Duration) ([]byte, error)
	Lines(dtr, rts bool) // the two control lines; the board uses them for "restart" and "start the loader"
}

//go:embed fw/voltage-screen-boot.z
var screenBoot []byte

const romBlock = 0x400

var errRomTimeout = errors.New("the screen didn't answer")

type romLoader struct {
	p   serialPort
	buf []byte // received, not yet used
}

func slip(d []byte) []byte {
	out := []byte{0xC0}
	for _, b := range d {
		switch b {
		case 0xC0:
			out = append(out, 0xDB, 0xDC)
		case 0xDB:
			out = append(out, 0xDB, 0xDD)
		default:
			out = append(out, b)
		}
	}
	return append(out, 0xC0)
}

// packet takes the next whole answer.
func (r *romLoader) packet(until time.Time) ([]byte, error) {
	for {
		if i := bytes.IndexByte(r.buf, 0xC0); i >= 0 {
			if j := bytes.IndexByte(r.buf[i+1:], 0xC0); j == 0 {
				r.buf = r.buf[i+1:] // two marks in a row: the end of one and the start of the next
				continue
			} else if j > 0 {
				raw := r.buf[i+1 : i+1+j]
				r.buf = r.buf[i+1+j+1:]
				raw = bytes.ReplaceAll(raw, []byte{0xDB, 0xDC}, []byte{0xC0})
				return bytes.ReplaceAll(raw, []byte{0xDB, 0xDD}, []byte{0xDB}), nil
			}
		}
		left := time.Until(until)
		if left <= 0 {
			return nil, errRomTimeout
		}
		d, err := r.p.Read(min(left, 200*time.Millisecond))
		if err != nil {
			return nil, err
		}
		r.buf = append(r.buf, d...)
	}
}

// command sends one request and waits for its answer.
func (r *romLoader) command(op byte, data []byte, check uint32, wait time.Duration) (val uint32, body []byte, err error) {
	h := make([]byte, 8, 8+len(data))
	h[1] = op
	binary.LittleEndian.PutUint16(h[2:], uint16(len(data)))
	binary.LittleEndian.PutUint32(h[4:], check)
	if err = r.p.Write(slip(append(h, data...))); err != nil {
		return
	}
	until := time.Now().Add(wait)
	for {
		p, e := r.packet(until)
		if e != nil {
			return 0, nil, e
		}
		if len(p) < 10 || p[0] != 1 || p[1] != op {
			continue
		}
		val, body = binary.LittleEndian.Uint32(p[4:]), p[8:]
		n := len(body) - 4 // the answer ends with two status bytes and two spare ones
		if n < 0 {
			n = len(body) - 2
		}
		if body[n] != 0 {
			return 0, nil, fmt.Errorf("the screen refused step %02x (code %02x)", op, body[n+1])
		}
		return val, body[:n], nil
	}
}

func words(v ...uint32) []byte {
	b := make([]byte, 0, 4*len(v))
	for _, x := range v {
		b = binary.LittleEndian.AppendUint32(b, x)
	}
	return b
}

func (r *romLoader) readReg(a uint32) (uint32, error) {
	v, _, err := r.command(0x0A, words(a), 0, 3*time.Second)
	return v, err
}

func (r *romLoader) writeReg(a, v uint32) error {
	_, _, err := r.command(0x09, words(a, v, 0xFFFFFFFF, 0), 0, 3*time.Second)
	return err
}

// connect restarts the chip into its loader and says hello.
func (r *romLoader) connect() error {
	hello := append([]byte{7, 7, 0x12, 0x20}, bytes.Repeat([]byte{0x55}, 32)...)
	for try := 0; try < 6; try++ {
		if try%3 != 2 { // now and then without a restart: it may be in the loader already (BOOT held while plugging in)
			r.p.Lines(false, false)
			time.Sleep(100 * time.Millisecond)
			r.p.Lines(true, false)
			time.Sleep(100 * time.Millisecond)
			r.p.Lines(true, true) // through on-on, never off-off: that would be a plain restart
			r.p.Lines(false, true)
			time.Sleep(100 * time.Millisecond)
			r.p.Lines(false, false)
			time.Sleep(200 * time.Millisecond)
		}
		for i := 0; i < 4; i++ {
			if d, err := r.p.Read(20 * time.Millisecond); err != nil {
				return err
			} else if len(d) == 0 {
				break
			}
		}
		r.buf = nil
		for i := 0; i < 4; i++ {
			if _, _, err := r.command(0x08, hello, 0, 300*time.Millisecond); err == nil {
				time.Sleep(50 * time.Millisecond) // it answers hello several times
				r.p.Read(50 * time.Millisecond)
				r.buf = nil
				return nil
			}
		}
	}
	return errors.New("couldn't start the screen's installer. Unplug it, hold its BOOT button while you plug it back in, and try again")
}

const (
	s3Chip      = 9
	s3WdtLock   = 0x60008000 + 0xB0
	s3WdtConf   = 0x60008000 + 0x98
	s3SwdLock   = 0x60008000 + 0xB8
	s3SwdConf   = 0x60008000 + 0xB4
	s3Option1   = 0x6000812C
	s3FlashSize = 16 << 20
)

// prepare checks that it's the right chip and gets its memory ready.
func (r *romLoader) prepare() error {
	_, info, err := r.command(0x14, nil, 0, 3*time.Second)
	if err != nil {
		return err
	}
	if len(info) < 16 || binary.LittleEndian.Uint32(info[12:]) != s3Chip {
		return errors.New("this isn't a Voltage Screen (it has a different chip)")
	}
	// over USB these two watchdogs keep running in the loader and would restart the chip halfway
	swd, err := r.readReg(s3SwdConf)
	if err != nil {
		return err
	}
	for _, w := range [][2]uint32{{s3WdtLock, 0x50D83AA1}, {s3WdtConf, 0}, {s3WdtLock, 0}, {s3SwdLock, 0x8F1D312A}, {s3SwdConf, swd | 1<<31}, {s3SwdLock, 0}} {
		if err := r.writeReg(w[0], w[1]); err != nil {
			return err
		}
	}
	if _, _, err := r.command(0x0D, words(0, 0), 0, 3*time.Second); err != nil { // attach the memory chip
		return err
	}
	_, _, err = r.command(0x0B, words(0, s3FlashSize, 64<<10, 4<<10, 256, 0xFFFF), 0, 3*time.Second)
	return err
}

func (r *romLoader) md5(at, size int) (string, error) {
	_, b, err := r.command(0x13, words(uint32(at), uint32(size), 0, 0), 0, 10*time.Second+time.Duration(size>>17)*time.Second)
	return string(b), err
}

// write puts d at an address unless it's there already, and checks it. z is d packed.
func (r *romLoader) write(at int, d, z []byte, progress func(done int)) error {
	sum := md5.Sum(d)
	want := hex.EncodeToString(sum[:])
	if have, err := r.md5(at, len(d)); err != nil {
		return err
	} else if have == want {
		progress(len(z))
		return nil
	}
	erase := (len(d) + romBlock - 1) / romBlock * romBlock
	blocks := (len(z) + romBlock - 1) / romBlock
	if _, _, err := r.command(0x10, words(uint32(erase), uint32(blocks), romBlock, uint32(at), 0), 0, 60*time.Second); err != nil {
		return err
	}
	for i := 0; i < blocks; i++ {
		b := z[i*romBlock : min(len(z), (i+1)*romBlock)]
		sum := uint32(0xEF)
		for _, c := range b {
			sum ^= uint32(c)
		}
		if _, _, err := r.command(0x11, append(words(uint32(len(b)), uint32(i), 0, 0), b...), sum, 15*time.Second); err != nil {
			return err
		}
		progress(i * romBlock)
	}
	have, err := r.md5(at, len(d))
	if err != nil {
		return err
	}
	if have != want {
		return errors.New("what was written didn't check out. Try again")
	}
	return nil
}

func unpack(z []byte) ([]byte, error) {
	r, err := zlib.NewReader(bytes.NewReader(z))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(r)
}

func pack(d []byte) []byte {
	var b bytes.Buffer
	w, _ := zlib.NewWriterLevel(&b, zlib.BestCompression)
	w.Write(d)
	w.Close()
	return b.Bytes()
}

// InstallScreenUSB puts the software on a screen (or a new board) and restarts it. Pairings and colors stay.
func InstallScreenUSB(p serialPort, progress func(percent int)) error {
	app, err := unpack(screenFw)
	if err != nil {
		return err
	}
	boot, err := unpack(screenBoot)
	if err != nil {
		return err
	}
	r := &romLoader{p: p}
	if err := r.connect(); err != nil {
		return err
	}
	if err := r.prepare(); err != nil {
		return err
	}
	// The big part first and the starter last, so a screen that's unplugged halfway is as likely as possible to still start.
	// (If it doesn't, the loader is part of the chip: installing again always works.)
	blank := bytes.Repeat([]byte{0xFF}, 0x2000)
	parts := []struct {
		at   int
		d, z []byte
	}{
		{0x10000, app, screenFw},
		{0x8000, boot[0x8000:], pack(boot[0x8000:])},
		{0x610000, blank, pack(blank)}, // which half to start: the first
		{0, boot[:0x8000], pack(boot[:0x8000])},
	}
	total, before := 0, 0
	for _, x := range parts {
		total += len(x.z)
	}
	for _, x := range parts {
		if err := r.write(x.at, x.d, x.z, func(n int) { progress((before + n) * 100 / total) }); err != nil {
			return err
		}
		before += len(x.z)
	}
	progress(100)
	r.writeReg2(s3Option1, 0, 1) // don't come back in the loader
	p.Lines(false, true)
	time.Sleep(200 * time.Millisecond)
	p.Lines(false, false)
	time.Sleep(200 * time.Millisecond)
	return nil
}

// writeReg2 changes only the bits in mask. Best effort.
func (r *romLoader) writeReg2(a, v, mask uint32) {
	r.command(0x09, words(a, v, mask, 0), 0, time.Second)
}
