//go:build windows

package main

// Sound board playback: clips decoded once (WAV here, MP3 through Windows' own MP3 decoder) and played with
// waveOut on the output you choose, e.g. a virtual cable that only your stream hears.

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	msacm                     = syscall.NewLazyDLL("msacm32.dll")
	pWaveOutGetNumDevs        = winmm.NewProc("waveOutGetNumDevs")
	pWaveOutGetDevCapsW       = winmm.NewProc("waveOutGetDevCapsW")
	pWaveOutOpen              = winmm.NewProc("waveOutOpen")
	pWaveOutPrepareHeader     = winmm.NewProc("waveOutPrepareHeader")
	pWaveOutUnprepareHeader   = winmm.NewProc("waveOutUnprepareHeader")
	pWaveOutWrite             = winmm.NewProc("waveOutWrite")
	pWaveOutReset             = winmm.NewProc("waveOutReset")
	pWaveOutClose             = winmm.NewProc("waveOutClose")
	pAcmStreamOpen            = msacm.NewProc("acmStreamOpen")
	pAcmStreamSize            = msacm.NewProc("acmStreamSize")
	pAcmStreamPrepareHeader   = msacm.NewProc("acmStreamPrepareHeader")
	pAcmStreamConvert         = msacm.NewProc("acmStreamConvert")
	pAcmStreamUnprepareHeader = msacm.NewProc("acmStreamUnprepareHeader")
	pAcmStreamClose           = msacm.NewProc("acmStreamClose")
)

const waveMapper = 0xFFFFFFFF

type waveFormatEx struct {
	FormatTag      uint16
	Channels       uint16
	SamplesPerSec  uint32
	AvgBytesPerSec uint32
	BlockAlign     uint16
	BitsPerSample  uint16
	CbSize         uint16
}

type waveHdr struct {
	Data          uintptr
	BufferLength  uint32
	BytesRecorded uint32
	User          uintptr
	Flags         uint32
	Loops         uint32
	Next          uintptr
	Reserved      uintptr
}

// SoundOutputs lists the playback devices Windows offers (names as Windows shows them, up to 31 characters).
func SoundOutputs() []string {
	n := int(call(pWaveOutGetNumDevs))
	out := []string{}
	for i := 0; i < n && i < 64; i++ {
		var caps struct {
			Mid, Pid uint16
			Driver   uint32
			Name     [32]uint16
			Formats  uint32
			Channels uint16
			_        uint16
			Support  uint32
		}
		if call(pWaveOutGetDevCapsW, uintptr(i), uintptr(unsafe.Pointer(&caps)), unsafe.Sizeof(caps)) == 0 {
			out = append(out, syscall.UTF16ToString(caps.Name[:]))
		}
	}
	return out
}

// soundDevice finds a device by name; "" or a missing device means the Windows default.
func soundDevice(name string) uintptr {
	if name == "" {
		return waveMapper
	}
	for i, n := range SoundOutputs() {
		if strings.EqualFold(n, name) {
			return uintptr(i)
		}
	}
	return waveMapper
}

// ---------- clip cache ----------

type cachedClip struct {
	mod  time.Time
	size int64
	clip *Clip
}

var (
	clipMu    sync.Mutex
	clipCache = map[string]*cachedClip{}
	clipBytes int
)

func loadClip(path string) (*Clip, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, errors.New("can't find " + base(path))
	}
	if st.Size() > 100<<20 {
		return nil, errors.New(base(path) + " is bigger than 100 MB")
	}
	key := strings.ToLower(filepath.Clean(path))
	clipMu.Lock()
	if c := clipCache[key]; c != nil && c.mod.Equal(st.ModTime()) && c.size == st.Size() {
		clipMu.Unlock()
		return c.clip, nil
	}
	clipMu.Unlock()
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var clip *Clip
	switch strings.ToLower(filepath.Ext(path)) {
	case ".wav":
		clip, err = DecodeWAV(b)
	case ".mp3":
		clip, err = decodeMP3(b)
	default:
		return nil, errUseMCI
	}
	if err != nil {
		return nil, err
	}
	clipMu.Lock()
	defer clipMu.Unlock()
	if clipBytes+len(clip.PCM) > 200<<20 { // keep the cache under ~200 MB
		clipCache, clipBytes = map[string]*cachedClip{}, 0
	}
	clipCache[key] = &cachedClip{st.ModTime(), st.Size(), clip}
	clipBytes += len(clip.PCM)
	return clip, nil
}

var errUseMCI = errors.New("use MCI")

// ---------- MP3 through the Windows MP3 decoder (ACM) ----------

func decodeMP3(b []byte) (*Clip, error) {
	info, err := ParseMP3(b)
	if err != nil {
		return nil, err
	}
	// MPEGLAYER3WAVEFORMAT, packed
	src := make([]byte, 30)
	le := binary.LittleEndian
	le.PutUint16(src[0:], 0x55) // WAVE_FORMAT_MPEGLAYER3
	le.PutUint16(src[2:], uint16(info.Channels))
	le.PutUint32(src[4:], uint32(info.Rate))
	le.PutUint32(src[8:], uint32(info.Bitrate/8))
	le.PutUint16(src[12:], 1)
	le.PutUint16(src[14:], 0)
	le.PutUint16(src[16:], 12)
	le.PutUint16(src[18:], 1)                        // MPEGLAYER3_ID_MPEG
	le.PutUint32(src[20:], 2)                        // MPEGLAYER3_FLAG_PADDING_OFF
	le.PutUint16(src[24:], uint16(info.BlockSize())) // nBlockSize
	le.PutUint16(src[26:], 1)                        // nFramesPerBlock
	le.PutUint16(src[28:], 1393)                     // nCodecDelay
	dst := waveFormatEx{FormatTag: 1, Channels: uint16(info.Channels), SamplesPerSec: uint32(info.Rate),
		AvgBytesPerSec: uint32(info.Rate * info.Channels * 2), BlockAlign: uint16(info.Channels * 2), BitsPerSample: 16}
	var has uintptr
	if r := call(pAcmStreamOpen, uintptr(unsafe.Pointer(&has)), 0, uintptr(unsafe.Pointer(&src[0])), uintptr(unsafe.Pointer(&dst)), 0, 0, 0, 0x4 /*NONREALTIME*/); r != 0 {
		return nil, errors.New("Windows' MP3 decoder isn't available")
	}
	defer call(pAcmStreamClose, has, 0)

	type acmHdr struct {
		Struct, Status  uint32
		User            uintptr
		Src             uintptr
		SrcLen, SrcUsed uint32
		SrcUser         uintptr
		Dst             uintptr
		DstLen, DstUsed uint32
		DstUser         uintptr
		Reserved        [15]uint32
	}
	const chunk = 32 << 10
	var dstLen uint32
	call(pAcmStreamSize, has, chunk, uintptr(unsafe.Pointer(&dstLen)), 0 /*SOURCE*/)
	if dstLen == 0 || dstLen > 4<<20 {
		dstLen = chunk * 16
	}
	inBuf := make([]byte, chunk)
	outBuf := make([]byte, dstLen)
	data := b[info.Offset:]
	pcm := make([]byte, 0, len(data)*10)
	first := true
	for len(data) > 0 || first {
		n := copy(inBuf, data)
		h := acmHdr{Src: uintptr(unsafe.Pointer(&inBuf[0])), SrcLen: uint32(n), Dst: uintptr(unsafe.Pointer(&outBuf[0])), DstLen: dstLen}
		h.Struct = uint32(unsafe.Sizeof(h))
		if call(pAcmStreamPrepareHeader, has, uintptr(unsafe.Pointer(&h)), 0) != 0 {
			return nil, errors.New("the MP3 decoder refused the file")
		}
		flags := uintptr(0x4) // BLOCKALIGN
		if first {
			flags |= 0x10 // START
		}
		if n == len(data) {
			flags = 0x20 // END: flush what's left
			if first {
				flags |= 0x10
			}
		}
		r := call(pAcmStreamConvert, has, uintptr(unsafe.Pointer(&h)), flags)
		h.SrcLen = chunk
		h.DstLen = dstLen
		call(pAcmStreamUnprepareHeader, has, uintptr(unsafe.Pointer(&h)), 0)
		if r != 0 {
			return nil, errors.New("couldn't decode that MP3")
		}
		pcm = append(pcm, outBuf[:h.DstUsed]...)
		if len(pcm) > MaxClipBytes {
			return nil, errors.New("that sound is too long (about 5 minutes is the most)")
		}
		used := int(h.SrcUsed)
		if n == len(data) && (used == 0 || flags&0x20 != 0) {
			break
		}
		if used == 0 { // the decoder needs more than one chunk at once: give up rather than spin
			return nil, errors.New("couldn't decode that MP3")
		}
		data = data[used:]
		first = false
	}
	if len(pcm) == 0 {
		return nil, errors.New("that MP3 has no sound in it")
	}
	return &Clip{Rate: info.Rate, Channels: info.Channels, PCM: pcm}, nil
}

// ---------- playback ----------

type voice struct {
	h    uintptr
	key  string
	done chan struct{}
}

var (
	voiceMu sync.Mutex
	voices  = map[*voice]bool{}
)

// playClip plays a decoded clip on a device in the background. key names the key that started it, for "press
// again to stop".
func playClip(clip *Clip, device uintptr, volume int, key string) error {
	f := waveFormatEx{FormatTag: 1, Channels: uint16(clip.Channels), SamplesPerSec: uint32(clip.Rate),
		AvgBytesPerSec: uint32(clip.Rate * clip.Channels * 2), BlockAlign: uint16(clip.Channels * 2), BitsPerSample: 16}
	var h uintptr
	if r := call(pWaveOutOpen, uintptr(unsafe.Pointer(&h)), device, uintptr(unsafe.Pointer(&f)), 0, 0, 0); r != 0 {
		return errors.New("couldn't open that sound output — is it still connected?")
	}
	pcm := ScaledPCM(clip.PCM, volume)
	hdr := &waveHdr{Data: uintptr(unsafe.Pointer(&pcm[0])), BufferLength: uint32(len(pcm))}
	if call(pWaveOutPrepareHeader, h, uintptr(unsafe.Pointer(hdr)), unsafe.Sizeof(*hdr)) != 0 {
		call(pWaveOutClose, h)
		return errors.New("couldn't play that sound")
	}
	if call(pWaveOutWrite, h, uintptr(unsafe.Pointer(hdr)), unsafe.Sizeof(*hdr)) != 0 {
		call(pWaveOutUnprepareHeader, h, uintptr(unsafe.Pointer(hdr)), unsafe.Sizeof(*hdr))
		call(pWaveOutClose, h)
		return errors.New("couldn't play that sound")
	}
	v := &voice{h: h, key: key, done: make(chan struct{})}
	voiceMu.Lock()
	voices[v] = true
	voiceMu.Unlock()
	go func() {
		for {
			flags := *(*uint32)(unsafe.Pointer(&hdr.Flags))
			if flags&1 != 0 { // WHDR_DONE: finished, or stopped by waveOutReset
				break
			}
			select {
			case <-v.done:
				call(pWaveOutReset, h)
			case <-time.After(30 * time.Millisecond):
			}
		}
		call(pWaveOutUnprepareHeader, h, uintptr(unsafe.Pointer(hdr)), unsafe.Sizeof(*hdr))
		call(pWaveOutClose, h)
		voiceMu.Lock()
		delete(voices, v)
		voiceMu.Unlock()
		_ = pcm // keep the samples alive until Windows is done with them
	}()
	return nil
}

// stopVoices stops sounds started by key (all sounds when key is "").
func stopVoices(key string) int {
	voiceMu.Lock()
	defer voiceMu.Unlock()
	n := 0
	for v := range voices {
		if key == "" || v.key == key {
			select {
			case <-v.done:
			default:
				close(v.done)
				n++
			}
		}
	}
	return n
}

// soundKeyPlaying says whether a key's sound is still playing.
func soundKeyPlaying(key string) bool {
	voiceMu.Lock()
	defer voiceMu.Unlock()
	for v := range voices {
		if v.key == key {
			select {
			case <-v.done:
			default:
				return true
			}
		}
	}
	return false
}

// runSound plays a sound action: on its chosen output when the file can be decoded here, otherwise through
// Windows' default player.
func runSound(a *Action, where string) error {
	if a.Restart && soundKeyPlaying(where) {
		stopVoices(where)
		return nil
	}
	dev := a.Device
	if dev == "" {
		dev = app.cfg.Settings.SoundOutput
	}
	clip, err := loadClip(a.Path)
	if err == nil {
		return playClip(clip, soundDevice(dev), a.Volume, where)
	}
	if err != errUseMCI && dev == "" {
		// a format we couldn't decode, going to the default output anyway: let Windows try
		return app.uiDoErr(func() error { return playSound(a.Path, a.Volume) })
	}
	if err == errUseMCI {
		if dev != "" {
			return errors.New("only WAV and MP3 files can go to a chosen sound output")
		}
		return app.uiDoErr(func() error { return playSound(a.Path, a.Volume) })
	}
	return err
}

func stopEverySound() {
	stopVoices("")
	app.uiDo(stopAllSounds)
}
