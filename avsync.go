// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"bytes"
	"log"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Automatic lip sync, the way the phone does it: sound and picture are timestamped by when they
// were CAPTURED, on one clock (the PC's wall clock), so the goggles play them together — with no
// guessed delays and nothing to adjust.
//
// Picture: ffmpeg stamps every frame with the wall clock right after capture (setpts=RTCTIME),
// puts it on the 30 fps grid (fps filter) and reports each encoded frame's time on stderr
// (-stats_enc_post). The stream keeps its smooth frame-count timeline; what is measured is how far
// that timeline is from capture time.
// Sound: the capture loop notes the wall clock as it takes samples from Windows, so every AAC frame
// can be traced back to the moment its first sample was played.

func wallUs() int64 { return time.Now().UnixMicro() }

// avMatch pairs ffmpeg's capture times with the stream timeline, per ffmpeg process.
type avMatch struct {
	mu      sync.Mutex
	sink    *avOffset       // where the measured offset goes (the encoder's)
	alive   func() bool     // false once this ffmpeg process belongs to a stopped stream
	t0Wall  int64           // the encoder clock's zero, in wall µs
	capture map[int64]int64 // frame number -> capture time (wall µs)
	stream  map[int64][2]int64
	offs    []int64 // recent (stream timeline − capture time), µs
	delays  []int64 // recent (arrival − capture), µs: the picture path's latency
	logged  time.Time
}

func newAVMatch(t0 time.Time, sink *avOffset, alive func() bool) *avMatch {
	return &avMatch{sink: sink, alive: alive, t0Wall: t0.UnixMicro(), capture: map[int64]int64{}, stream: map[int64][2]int64{}}
}

// avOffset is the stream timeline minus capture time of the pictures, per encoder. It survives an
// ffmpeg restart until the new process has measured its own.
type avOffset struct {
	v  atomic.Int64
	ok atomic.Bool
}

func (o *avOffset) get() (int64, bool) { return o.v.Load(), o.ok.Load() }
func (o *avOffset) reset()             { o.ok.Store(false) }

func (m *avMatch) pair(n int64) {
	c, ok1 := m.capture[n]
	s, ok2 := m.stream[n]
	if !ok1 || !ok2 {
		return
	}
	delete(m.capture, n)
	delete(m.stream, n)
	m.offs = append(m.offs, s[0]-(c-m.t0Wall))
	m.delays = append(m.delays, s[1]-c)
	if len(m.offs) > 31 {
		m.offs = m.offs[1:]
		m.delays = m.delays[1:]
	}
	if len(m.offs) >= 5 && m.alive() {
		m.sink.v.Store(median(m.offs))
		m.sink.ok.Store(true)
	}
	for k := range m.capture { // forget frames that never got a partner
		if k < n-120 {
			delete(m.capture, k)
		}
	}
	for k := range m.stream {
		if k < n-120 {
			delete(m.stream, k)
		}
	}
	if time.Since(m.logged) > 30*time.Second && len(m.delays) >= 5 {
		m.logged = time.Now()
		log.Printf("A/V sync: picture capture→stream %d ms", median(m.delays)/1000)
	}
}

// captured: ffmpeg encoded frame n, captured at wall µs c.
func (m *avMatch) captured(n, c int64) {
	m.mu.Lock()
	m.capture[n] = c
	m.pair(n)
	m.mu.Unlock()
}

// emitted: frame n entered the stream at timeline µs pts, arriving at wall µs arrival.
func (m *avMatch) emitted(n, pts, arrival int64) {
	m.mu.Lock()
	m.stream[n] = [2]int64{pts, arrival}
	m.pair(n)
	m.mu.Unlock()
}

func median(v []int64) int64 {
	s := append([]int64(nil), v...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	return s[len(s)/2]
}

// statsWriter takes ffmpeg's stderr: "RAYV <n> <pts> <tb> <ptsi> <tbi>" lines feed the matcher, the
// rest is logged. ptsi is the frame's own capture stamp; pts is rounded to the 30 fps grid (up to
// 17 ms off), so it is only used when ptsi isn't available.
type statsWriter struct {
	m   *avMatch
	buf []byte
}

func (w *statsWriter) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	for {
		i := bytes.IndexByte(w.buf, '\n')
		if i < 0 {
			break
		}
		line := strings.TrimSpace(string(w.buf[:i]))
		w.buf = w.buf[i+1:]
		if f := strings.Fields(line); len(f) >= 4 && f[0] == "RAYV" {
			n, e1 := strconv.ParseInt(f[1], 10, 64)
			us, ok := statsTime(f[2], f[3])
			if len(f) >= 6 {
				if exact, ok2 := statsTime(f[4], f[5]); ok2 {
					us, ok = exact, true
				}
			}
			if e1 == nil && ok {
				w.m.captured(n, us)
			}
			continue
		}
		if line != "" {
			log.Printf("ffmpeg: %s", line)
		}
	}
	if len(w.buf) > 4096 {
		w.buf = nil
	}
	return len(p), nil
}

// statsTime turns an ffmpeg timestamp and its "num/den" time base into µs.
func statsTime(ts, tb string) (int64, bool) {
	v, err := strconv.ParseInt(ts, 10, 64)
	num, den, ok := strings.Cut(tb, "/")
	a, e1 := strconv.ParseInt(num, 10, 64)
	b, e2 := strconv.ParseInt(den, 10, 64)
	if err != nil || !ok || e1 != nil || e2 != nil || a <= 0 || b <= 0 || v <= 0 || v == 1<<63-1 {
		return 0, false
	}
	if b == 1000000 && a == 1 {
		return v, true
	}
	return int64(float64(v) * float64(a) * 1e6 / float64(b)), true
}

// audioRef maps the sound's sample count to the wall clock at capture, for one capture session.
type audioRef struct {
	mu      sync.Mutex
	samples int64 // input samples handed to ffmpeg so far
	at      int64 // wall µs when the last of them was captured
	rate    int64
	ok      bool
}

func (r *audioRef) mark(samples int64, rate int) {
	r.mu.Lock()
	r.samples, r.at, r.rate, r.ok = samples, wallUs(), int64(rate), true
	r.mu.Unlock()
}

// captureTime of output sample s (48 kHz, after ffmpeg's resampling), in wall µs.
func (r *audioRef) captureTime(s int64) (int64, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.ok || r.rate <= 0 {
		return 0, false
	}
	in := s * r.rate / 48000
	return r.at - (r.samples-in)*1000000/r.rate, true
}
