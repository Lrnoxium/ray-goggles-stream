// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeGoggles answers the control handshake like Goggles 2 in Virtual Flight and reassembles the
// video it receives, so the whole cable chain can run without hardware.
type fakeGoggles struct {
	mu        sync.Mutex
	in        v1Stream
	replies   chan []byte
	frames    [][]byte
	cur       []byte
	chunkNext uint32
	chunkErr  int
	seqs      []int
	simAfter  time.Time // ignore simulator mode before this (Virtual Flight not open yet)
	closed    bool
	lastVideo time.Time
}

func newFakeGoggles() *fakeGoggles { return &fakeGoggles{replies: make(chan []byte, 256)} }

func (g *fakeGoggles) Read(timeoutMs int) ([]byte, error) {
	select {
	case d := <-g.replies:
		return d, nil
	case <-time.After(time.Duration(timeoutMs) * time.Millisecond):
		return nil, nil
	}
}

func (g *fakeGoggles) Write(p []byte) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return &usbErr{"io", "closed"}
	}
	for _, q := range g.in.feed(p) {
		answer := func(payload []byte) {
			r := &v1Packet{q.cmdSet, q.cmdID, q.receiverType, q.receiverID, q.senderType, q.senderID, 1, 0, q.seq, payload}
			g.replies <- r.serialize()
		}
		switch q.command() {
		case cmdHeartbeat:
			answer([]byte{0})
		case cmdDeviceInfo:
			answer(append([]byte{0}, "E3T ZV900 AC 2026-11-01\x00"...))
		case cmdSimMode:
			if time.Now().After(g.simAfter) {
				answer([]byte{0})
			}
		case cmdVideo:
			h := q.payload
			n := int(binary.LittleEndian.Uint32(h[20:]))
			id := binary.LittleEndian.Uint32(h[4:])
			if g.chunkNext != 0 && id != g.chunkNext {
				g.chunkErr++
			}
			g.chunkNext = id + 1
			g.seqs = append(g.seqs, q.seq)
			if h[24] == 1 {
				g.cur = nil
			}
			g.cur = append(g.cur, h[videoHeaderSize:videoHeaderSize+n]...)
			if h[2] == 1 {
				g.frames = append(g.frames, g.cur)
				g.cur = nil
				g.lastVideo = time.Now()
			}
		}
	}
	return nil
}

func (g *fakeGoggles) Close() { g.mu.Lock(); g.closed = true; g.mu.Unlock() }

func (g *fakeGoggles) snapshot() [][]byte {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([][]byte(nil), g.frames...)
}

func needFFmpeg(t *testing.T) {
	if os.Getenv("RAY_FFMPEG") == "" {
		t.Skip("set RAY_FFMPEG=ffmpeg to run")
	}
	if os.Getenv("RAY_TEST_SRC") == "" {
		os.Setenv("RAY_TEST_SRC", "testsrc2=size=1920x1080:rate=60")
	}
}

// decodeErrors decodes the reassembled Annex-B pictures and returns FFmpeg's complaints.
func decodeErrors(t *testing.T, frames [][]byte) (int, string) {
	var all bytes.Buffer
	for _, f := range frames {
		all.Write(f)
	}
	path := t.TempDir() + "/got.h264"
	os.WriteFile(path, all.Bytes(), 0644)
	out, _ := exec.Command("ffprobe", "-v", "error", "-count_frames", "-select_streams", "v:0",
		"-show_entries", "stream=nb_read_frames,width,height", "-of", "csv=p=0", path).CombinedOutput()
	errs, _ := exec.Command("ffmpeg", "-v", "error", "-i", path, "-f", "null", "-").CombinedOutput()
	t.Logf("decoded: %s", strings.TrimSpace(string(out)))
	return len(frames), strings.TrimSpace(string(errs))
}

func TestCableEndToEnd(t *testing.T) {
	needFFmpeg(t)
	g := newFakeGoggles()
	g.simAfter = time.Now().Add(2500 * time.Millisecond) // Virtual Flight opened a bit later
	opens := 0
	defer func(f func() (usbLink, string, error)) { openGoggles = f }(openGoggles)
	openGoggles = func() (usbLink, string, error) {
		opens++
		g.mu.Lock()
		g.closed = false
		g.mu.Unlock()
		return g, "fake", nil
	}
	c := newCable()
	var sawVF bool
	c.Start()
	deadline := time.Now().Add(14 * time.Second)
	for time.Now().Before(deadline) {
		p, _, _, _ := c.status()
		if p == "vf" {
			sawVF = true
		}
		time.Sleep(50 * time.Millisecond)
	}
	p, model, cerr, stats := c.status()
	t.Logf("phase=%s model=%s err=%s stats=%s opens=%d", p, model, cerr, stats, opens)
	c.Stop()
	time.Sleep(1500 * time.Millisecond)
	frames := g.snapshot()
	if !sawVF || p != "live" || model != "DJI Goggles 2" {
		t.Fatalf("phases: sawVF=%v final=%s model=%s", sawVF, p, model)
	}
	if len(frames) < 300 {
		t.Fatalf("only %d pictures reached the goggles", len(frames))
	}
	if !isIDR(frames[0]) {
		t.Fatal("the stream must open with a keyframe")
	}
	biggest := 0
	for _, f := range frames {
		biggest = max(biggest, len(f))
	}
	if biggest > maxFrameBytes || g.chunkErr != 0 {
		t.Fatalf("biggest %d, chunk gaps %d", biggest, g.chunkErr)
	}
	n, errs := decodeErrors(t, frames)
	if errs != "" {
		t.Fatalf("decode errors: %s", errs)
	}
	t.Logf("%d pictures, biggest %d bytes, ok", n, biggest)
}

func TestCableReconnectAndRecord(t *testing.T) {
	needFFmpeg(t)
	g := newFakeGoggles()
	defer func(f func() (usbLink, string, error)) { openGoggles = f }(openGoggles)
	unplugged := false
	var mu sync.Mutex
	openGoggles = func() (usbLink, string, error) {
		mu.Lock()
		defer mu.Unlock()
		if unplugged {
			return nil, "", &usbErr{"notfound", "no goggles"}
		}
		g.mu.Lock()
		g.closed = false
		g.mu.Unlock()
		return g, "fake", nil
	}
	dir := t.TempDir()
	os.Setenv("HOME", dir)
	os.Setenv("USERPROFILE", dir)
	c := newCable()
	c.Start()
	time.Sleep(3 * time.Second)
	if err := c.startRecording(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Second)
	// unplug: writes fail, the session ends, and it comes back by itself
	mu.Lock()
	unplugged = true
	mu.Unlock()
	g.Close()
	time.Sleep(1500 * time.Millisecond)
	p, _, _, _ := c.status()
	if p != "waiting" {
		t.Fatalf("after unplug phase=%s", p)
	}
	before := len(g.snapshot())
	mu.Lock()
	unplugged = false
	mu.Unlock()
	time.Sleep(4 * time.Second)
	p, _, _, _ = c.status()
	after := len(g.snapshot())
	c.stopRecording()
	c.Stop()
	time.Sleep(time.Second)
	if p != "live" || after-before < 100 {
		t.Fatalf("after replug phase=%s, %d new pictures", p, after-before)
	}
	files := listRecordings()
	if len(files) != 1 {
		t.Fatalf("recordings: %v", files)
	}
	out, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "format=duration:stream=nb_frames,codec_name",
		"-of", "default=nw=1", recordingsDir()+"/"+files[0]).CombinedOutput()
	t.Logf("recording %s: %s", files[0], strings.ReplaceAll(string(out), "\n", " "))
	if err != nil || !strings.Contains(string(out), "h264") {
		t.Fatalf("bad recording: %v", err)
	}
}

func TestCableOversizeGuard(t *testing.T) {
	needFFmpeg(t)
	defer func(v int) { frameLimit = v }(frameLimit)
	frameLimit = 26_000 // smaller than the 16 Mbit/s x264 average, so pictures overflow it
	g := newFakeGoggles()
	defer func(f func() (usbLink, string, error)) { openGoggles = f }(openGoggles)
	openGoggles = func() (usbLink, string, error) { return g, "fake", nil }
	c := newCable()
	c.Start()
	time.Sleep(12 * time.Second)
	_, _, _, stats := c.status()
	c.Stop()
	time.Sleep(time.Second)
	frames := g.snapshot()
	biggest := 0
	for _, f := range frames {
		biggest = max(biggest, len(f))
	}
	t.Logf("%d pictures, biggest %d, scale %.2f, stats %s", len(frames), biggest, c.enc.scale, stats)
	if biggest > frameLimit || c.enc.scale >= 1 || len(frames) < 60 {
		t.Fatalf("guard failed: biggest %d, scale %.2f, %d pictures", biggest, c.enc.scale, len(frames))
	}
	if _, errs := decodeErrors(t, frames); errs != "" {
		t.Fatalf("decode errors after skipped pictures: %s", errs)
	}
}
