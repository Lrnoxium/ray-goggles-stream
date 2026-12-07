// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"testing"
	"time"
)

func TestApplyGainFormats(t *testing.T) {
	// one stereo frame per format, both channels at half scale
	f32 := make([]byte, 8)
	binary.LittleEndian.PutUint32(f32, math.Float32bits(0.5))
	binary.LittleEndian.PutUint32(f32[4:], math.Float32bits(-0.5))
	applyGain(f32, "f32le", 2, 0.25, 0.25)
	if a, b := math.Float32frombits(binary.LittleEndian.Uint32(f32)), math.Float32frombits(binary.LittleEndian.Uint32(f32[4:])); a != 0.125 || b != -0.125 {
		t.Fatalf("f32 %v %v", a, b)
	}
	s16 := []byte{0x00, 0x40, 0x00, 0xC0} // 16384, -16384
	applyGain(s16, "s16le", 2, 0.5, 0.5)
	if a, b := int16(binary.LittleEndian.Uint16(s16)), int16(binary.LittleEndian.Uint16(s16[2:])); a != 8192 || b != -8192 {
		t.Fatalf("s16 %d %d", a, b)
	}
	s24 := []byte{0x00, 0x00, 0x40, 0x00, 0x00, 0xC0} // 4194304, -4194304
	applyGain(s24, "s24le", 2, 0.5, 0.5)
	if !bytes.Equal(s24, []byte{0x00, 0x00, 0x20, 0x00, 0x00, 0xE0}) {
		t.Fatalf("s24 % x", s24)
	}
	s32 := make([]byte, 8)
	binary.LittleEndian.PutUint32(s32, uint32(1<<30))
	binary.LittleEndian.PutUint32(s32[4:], uint32(0xC0000000))
	applyGain(s32, "s32le", 2, 0, 0)
	if !bytes.Equal(s32, make([]byte, 8)) {
		t.Fatalf("s32 mute % x", s32)
	}
	// a ramp ends exactly on the new level
	ramp := make([]byte, 4*100)
	for i := 0; i < 100; i++ {
		binary.LittleEndian.PutUint32(ramp[i*4:], math.Float32bits(1))
	}
	applyGain(ramp, "f32le", 1, 1, 0)
	if last := math.Float32frombits(binary.LittleEndian.Uint32(ramp[396:])); last != 0 {
		t.Fatalf("ramp end %v", last)
	}
	if mid := math.Float32frombits(binary.LittleEndian.Uint32(ramp[196:])); mid < 0.45 || mid > 0.55 {
		t.Fatalf("ramp middle %v", mid)
	}
	if g := windowsGain(-6.0206, 0.5, false, true); math.Abs(g-0.5) > 0.001 {
		t.Fatalf("windows -6 dB = %v", g)
	}
	if windowsGain(0, 1, true, true) != 0 || rayGain(50, false) != 0.25 || rayGain(80, true) != 0 {
		t.Fatal("gain mapping")
	}
}

// sineLoop is a fake WASAPI loopback playing a 440 Hz tone, with a fixed Windows level.
type sineLoop struct {
	start time.Time
	sent  int64
	win   float64
}

func (s *sineLoop) Format() lbFormat { return lbFormat{48000, 2, 8, "f32le"} }
func (s *sineLoop) Read() ([]byte, error) {
	due := int64(time.Since(s.start).Seconds() * 48000)
	var out []byte
	for ; s.sent < due; s.sent++ {
		v := float32(0.5 * math.Sin(2*math.Pi*440*float64(s.sent)/48000))
		b := make([]byte, 8)
		binary.LittleEndian.PutUint32(b, math.Float32bits(v))
		binary.LittleEndian.PutUint32(b[4:], math.Float32bits(v))
		out = append(out, b...)
	}
	return out, nil
}
func (s *sineLoop) WindowsGain() (float64, bool) { return s.win, true }
func (s *sineLoop) Close()                       {}

// levelDB captures ~1.5 s through the real capture path (gain + ffmpeg AAC) and measures it.
func levelDB(t *testing.T, pct int, muted, follow bool, win float64) float64 {
	vol.set(pct, muted, follow)
	defer vol.set(100, false, true)
	defer func(f func() (loopback, error)) { openLoopback = f }(openLoopback)
	openLoopback = func() (loopback, error) { return &sineLoop{start: time.Now(), win: win}, nil }
	e := &Encoder{running: true, audio: true}
	outc := make(chan io.Reader, 1)
	go e.captureLoop(0, 0, &audioRef{}, func(r io.Reader, err error) { outc <- r })
	r := <-outc
	var buf bytes.Buffer
	done := make(chan struct{})
	go func() { io.Copy(&buf, r); close(done) }()
	time.Sleep(1600 * time.Millisecond)
	e.mu.Lock()
	e.running = false
	e.mu.Unlock()
	<-done
	path := t.TempDir() + "/a.aac"
	os.WriteFile(path, buf.Bytes(), 0644)
	out, _ := exec.Command("ffmpeg", "-hide_banner", "-i", path, "-ss", "0.5", "-af", "volumedetect", "-f", "null", "-").CombinedOutput()
	m := regexp.MustCompile(`mean_volume: (-?[0-9.]+|-inf) dB`).FindSubmatch(out)
	if m == nil {
		t.Fatalf("no level in %s", out)
	}
	if string(m[1]) == "-inf" {
		return -200
	}
	v, _ := strconv.ParseFloat(string(m[1]), 64)
	return v
}

func TestVolumeThroughCapture(t *testing.T) {
	if os.Getenv("RAY_FFMPEG") == "" {
		t.Skip("set RAY_FFMPEG=ffmpeg to run")
	}
	full := levelDB(t, 100, false, true, 1)
	half := levelDB(t, 50, false, true, 1)       // Ray at 50% = x0.25 = -12 dB
	winHalf := levelDB(t, 100, false, true, 0.5) // Windows at -6 dB
	ignore := levelDB(t, 100, false, false, 0)   // Windows muted, but not followed
	muted := levelDB(t, 100, true, true, 1)
	t.Logf("full %.1f, Ray 50%% %.1f, Windows -6 dB %.1f, not following %.1f, muted %.1f dB", full, half, winHalf, ignore, muted)
	if math.Abs((full-half)-12) > 1.5 || math.Abs((full-winHalf)-6) > 1.5 || math.Abs(full-ignore) > 1 || muted > -80 {
		t.Fatal("levels don't match the panel")
	}
}
