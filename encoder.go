// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Preset struct {
	Label string
	W, H  int
	Kbps  int
}

// same tiers as the Android app; keyframe every 500 ms (15 frames at 30 fps) like WifiPreset.keyMs
var presets = []Preset{
	{"1080p", 1920, 1080, 6000},
	{"720p", 1280, 720, 4000},
	{"540p", 960, 540, 2500},
}

const (
	fps       = 30
	frameUs   = 1000000 / fps
	gopFrames = 15
)

// Encoder runs ONE ffmpeg (desktop capture -> H.264 Annex-B), cuts the output into access units,
// muxes them with TsMuxer and publishes to the Hub — the same chain as the phone.
type Encoder struct {
	mu      sync.Mutex
	hub     *Hub
	level   int
	audio   bool
	running bool
	gen     int // bumps on every start/stop so stale goroutines exit
	cmd     *exec.Cmd
	muxMu   sync.Mutex
	mux     *TsMuxer
	t0      time.Time

	// like the phone: a stream only flows while the goggles are connected; every connection gets a
	// fresh muxer that starts at a keyframe, and the stream ALWAYS carries an AAC audio track
	// (system sound if we can capture it, otherwise continuous silence — the phone also sent
	// silence when nothing was playing). The goggles' player times playback from that track.
	ready        bool       // goggles connected
	waitKey      bool       // new connection: start at the next keyframe
	realAudio    bool       // system audio is being captured (else silence is generated)
	ap           audioPlace // the connection's audio timeline (silence or real sound)
	avOff        avOffset   // measured picture timeline − capture time, for lip sync
	lastVideoPts int64      // timeline position of the last muxed picture
	haveVideoPts bool
	audioGen     int // bumps to stop the system-audio goroutines (guarded by mu)

	ddaFailed bool   // GPU capture didn't work on this PC: use GDI
	capMode   string // "ddagrab" or "gdigrab" (for the diagnostics line)

	statMu    sync.Mutex
	stFrames  int64
	stMaxAU   int
	live      liveStats
	stLagSum  int64
	stLagMax  int64
	statsLine string

	recMu   sync.Mutex
	rec     *exec.Cmd
	recIn   io.WriteCloser
	recKey  bool // waiting for a keyframe before writing to the recorder
	recFile string
	recAt   time.Time
}

func (e *Encoder) setLevel(l int) {
	e.mu.Lock()
	if l >= 0 && l < len(presets) {
		e.level = l
	}
	e.mu.Unlock()
}
func (e *Encoder) preset() Preset  { e.mu.Lock(); defer e.mu.Unlock(); return presets[e.level] }
func (e *Encoder) isRunning() bool { e.mu.Lock(); defer e.mu.Unlock(); return e.running }

func videoArgs(p Preset, mode string) []string {
	br := strconv.Itoa(p.Kbps) + "k"
	buf := strconv.Itoa(p.Kbps/2) + "k"
	scale := fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease:flags=bilinear,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,format=yuv420p",
		p.W, p.H, p.W, p.H)
	// For lip sync every frame carries the wall clock of the moment it was captured: stamped right
	// after the capture filter (setpts=RTCTIME) and kept as is (-copyts). Stamping later, in -vf,
	// would read ~40 ms late, the time a frame spends getting there.
	const stamp = "settb=AVTB,setpts=RTCTIME"
	var input []string
	vf := scale
	switch {
	case os.Getenv("RAY_TEST_SRC") != "": // test hook only (lavfi source instead of the desktop)
		src := os.Getenv("RAY_TEST_SRC")
		if !strings.Contains(src, "realtime") { // paced like a screen (-re can't, with wall-clock stamps)
			src += ",realtime"
		}
		input = []string{"-f", "lavfi", "-i", src + "," + stamp}
	case mode == "ddagrab":
		// GPU desktop duplication (like the phone, which took the screen from the GPU): primary
		// monitor only, a steady 30 fps even on a still screen (dup_frames), little CPU.
		input = []string{"-f", "lavfi", "-i",
			fmt.Sprintf("ddagrab=output_idx=0:framerate=%d:draw_mouse=1:dup_frames=1,hwdownload,format=bgra,%s", fps, stamp)}
	default:
		// GDI capture: the frame gets the wall clock the moment it is read
		input = []string{"-use_wallclock_as_timestamps", "1",
			"-f", "gdigrab", "-framerate", strconv.Itoa(fps), "-draw_mouse", "1", "-i", "desktop"}
	}
	return append(append([]string{"-hide_banner", "-nostats", "-loglevel", "error"}, input...), []string{
		// a constant 30 fps grid like the phone's encoder (it repeats frames on a still screen),
		// laid on the capture clock
		"-copyts", "-vf", vf + ",fps=" + strconv.Itoa(fps), "-fps_mode", "passthrough",
		// ONE slice per picture, like the phone's hardware encoder: zerolatency would otherwise cut
		// every frame into as many slices as CPU threads, which the goggles' old decoder stutters on.
		"-c:v", "libx264", "-threads", "1", "-preset", "ultrafast", "-tune", "zerolatency", "-profile:v", "main",
		"-b:v", br, "-maxrate", br, "-bufsize", buf,
		"-g", strconv.Itoa(gopFrames), "-keyint_min", strconv.Itoa(gopFrames), "-sc_threshold", "0", "-bf", "0",
		// AUD before every picture (clean frame boundaries) and SPS/PPS before every keyframe
		// CABAC (Main profile) like the phone; AUD before every picture; SPS/PPS before every keyframe
		"-x264-params", "sliced-threads=0:slices=1:cabac=1:aud=1:repeat-headers=1",
		"-flush_packets", "1",
		// each encoded frame's capture time, for the sound to be placed next to it
		// (ptsi: the capture stamp itself; pts: the same rounded to the 30 fps grid)
		"-stats_enc_post", "pipe:2", "-stats_enc_post_fmt", "RAYV {n} {pts} {tb} {ptsi} {tbi}",
		"-f", "h264", "pipe:1",
	}...)
}

// Start launches the capture/encode chain if it isn't running.
func (e *Encoder) Start() {
	e.mu.Lock()
	if e.running {
		e.mu.Unlock()
		return
	}
	e.running = true
	e.gen++
	gen := e.gen
	p := presets[e.level]
	wantAudio := e.audio
	e.t0 = time.Now()
	e.mu.Unlock()
	e.avOff.reset() // the picture/capture offset is measured anew on this clock

	e.muxMu.Lock()
	e.mux = newTsMuxer(true)
	e.realAudio = false // silence until system audio is confirmed
	e.haveVideoPts = false
	e.ready = e.hub.hasClient()
	e.waitKey = true
	e.ap.reset()
	e.muxMu.Unlock()

	go e.videoLoop(gen, p)
	go e.statsLoop(gen)
	if wantAudio {
		go e.startAudio()
	}
	log.Printf("encoder started (%s, system audio=%v)", p.Label, wantAudio)
}

func (e *Encoder) Stop() {
	e.mu.Lock()
	e.running = false
	e.gen++
	e.audioGen++
	c := e.cmd
	e.cmd = nil
	e.mu.Unlock()
	if c != nil && c.Process != nil {
		c.Process.Kill()
	}
	log.Printf("encoder stopped")
}

func (e *Encoder) alive(gen int) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.running && e.gen == gen
}

func (e *Encoder) videoLoop(gen int, p Preset) {
	for e.alive(gen) {
		e.mu.Lock()
		mode := "ddagrab"
		if e.ddaFailed {
			mode = "gdigrab"
		}
		e.capMode = mode
		e.mu.Unlock()

		cmd := exec.Command(ffmpegPath(), videoArgs(p, mode)...)
		hideWindow(cmd)
		out, err := cmd.StdoutPipe()
		if err != nil {
			return
		}
		match := newAVMatch(e.t0, &e.avOff, func() bool { return e.alive(gen) })
		cmd.Stderr = &statsWriter{m: match} // capture times; ffmpeg errors go to the log
		if err := cmd.Start(); err != nil {
			log.Printf("ffmpeg start failed: %v", err)
			time.Sleep(time.Second)
			continue
		}
		adoptChild(cmd)
		e.mu.Lock()
		if e.gen != gen {
			e.mu.Unlock()
			cmd.Process.Kill()
			cmd.Wait()
			return
		}
		e.cmd = cmd
		e.mu.Unlock()
		log.Printf("capture: %s", mode)

		// watchdog: a capture that produces nothing within 5 s is treated as not working
		var produced int64
		go func() {
			time.Sleep(5 * time.Second)
			if atomic.LoadInt64(&produced) == 0 {
				log.Printf("capture %s produced no frames in 5 s", mode)
				cmd.Process.Kill()
			}
		}()
		e.readAccessUnits(gen, out, &produced, match)
		cmd.Process.Kill()
		cmd.Wait()
		if atomic.LoadInt64(&produced) == 0 && mode == "ddagrab" {
			e.mu.Lock()
			e.ddaFailed = true
			e.mu.Unlock()
			log.Printf("GPU capture (ddagrab) not available here; falling back to GDI capture")
			continue
		}
		if e.alive(gen) {
			log.Printf("ffmpeg exited; restarting")
			time.Sleep(500 * time.Millisecond)
		}
	}
}

// readAccessUnits splits the Annex-B stream at AUD NAL units and publishes each picture.
func (e *Encoder) readAccessUnits(gen int, r io.Reader, produced *int64, match *avMatch) {
	buf := make([]byte, 256*1024)
	var pending []byte
	pendingAt := time.Now()
	var frameIdx int64
	var anchorUs int64
	var lastPts int64

	emit := func(au []byte, at time.Time) {
		arrival := at.Sub(e.t0).Microseconds()
		if frameIdx == 0 {
			anchorUs = arrival
		}
		expected := anchorUs + frameIdx*frameUs
		// Even 30 fps timeline from the frame count. ffmpeg's constant-frame-rate output already
		// fills any capture hiccup with repeated frames, so the count tracks real time exactly like
		// the phone's capture timestamps; frames that arrive together (a burst) stay on the timeline.
		// Only a gross break (>2 s, e.g. the PC froze) moves it forward. Timestamps never go
		// backwards — that is what makes the goggles' player stop and show "kb/s".
		if d := arrival - expected; d > 2000000 {
			log.Printf("capture fell %d ms behind real time; timeline moved forward", d/1000)
			anchorUs = arrival - frameIdx*frameUs
			expected = arrival
		}
		if frameIdx > 0 && expected <= lastPts {
			expected = lastPts + 1000
		}
		lastPts = expected
		match.emitted(frameIdx, expected, at.UnixMicro())
		frameIdx++
		atomic.AddInt64(produced, 1)
		lag := arrival - expected // >0: this picture reached us later than its slot on the timeline
		e.statMu.Lock()
		e.stFrames++
		e.stMaxAU = max(e.stMaxAU, len(au))
		e.stLagSum += lag
		if lag > e.stLagMax {
			e.stLagMax = lag
		}
		e.statMu.Unlock()
		key := hasIDR(au)
		au = stripSEI(au) // the phone's encoder sends no SEI; x264 adds an info note we don't need
		var ts []byte
		e.muxMu.Lock()
		if e.ready && (!e.waitKey || key) {
			e.waitKey = false
			ts = e.mux.Mux(au, expected, key)
			e.lastVideoPts = expected
			e.haveVideoPts = true
			if !e.realAudio {
				// continuous silent AAC up to this picture's time, on the same clock
				if e.ap.start < 0 {
					e.ap.start = expected
				}
				for {
					apts := e.ap.pts()
					if apts > expected {
						break
					}
					ts = append(ts, e.mux.MuxAudio(silentAAC, apts)...)
					e.ap.samples += 1024
				}
			}
		}
		e.muxMu.Unlock()
		if ts != nil {
			e.hub.publish(ts, key)
		}
		e.recordAU(au, key)
	}

	for e.alive(gen) {
		n, err := r.Read(buf)
		now := time.Now()
		if n > 0 {
			if len(pending) == 0 {
				pendingAt = now
			}
			pending = append(pending, buf[:n]...)
			// cut at every AUD that is not the one this access unit starts with
			for {
				idx := findNextAUD(pending)
				if idx < 0 {
					break
				}
				au := make([]byte, idx)
				copy(au, pending[:idx])
				if startsWithAud(au) {
					emit(au, pendingAt)
				}
				pending = append(pending[:0], pending[idx:]...)
				pendingAt = now
			}
		}
		if err != nil {
			return
		}
	}
}

// findNextAUD returns where the NEXT access unit starts (the start code of the next AUD NAL),
// skipping the AUD the buffer itself begins with. -1 if the next AUD hasn't arrived yet.
func findNextAUD(b []byte) int {
	start := 0
	if len(b) >= 5 && b[0] == 0 && b[1] == 0 && b[2] == 0 && b[3] == 1 && b[4]&0x1F == 9 {
		start = 5
	} else if len(b) >= 4 && b[0] == 0 && b[1] == 0 && b[2] == 1 && b[3]&0x1F == 9 {
		start = 4
	}
	for i := start; i+3 < len(b); i++ {
		if b[i] == 0 && b[i+1] == 0 && b[i+2] == 1 && b[i+3]&0x1F == 9 {
			if i > start && b[i-1] == 0 {
				return i - 1 // 4-byte start code
			}
			return i
		}
	}
	return -1
}

func hasIDR(au []byte) bool {
	for i := 0; i+3 < len(au); i++ {
		if au[i] == 0 && au[i+1] == 0 && au[i+2] == 1 && au[i+3]&0x1F == 5 {
			return true
		}
	}
	return false
}

// ---------- recording: a copy of the SAME encoded stream into an MP4 (no second capture) ----------

func (e *Encoder) startRecording() (string, error) {
	e.recMu.Lock()
	defer e.recMu.Unlock()
	if e.rec != nil {
		return e.recFile, nil
	}
	name := "Ray_" + time.Now().Format("20060102_150405") + ".mp4"
	out := recordingsDir() + string(os.PathSeparator) + name
	cmd := exec.Command(ffmpegPath(),
		"-hide_banner", "-loglevel", "error",
		"-f", "h264", "-framerate", strconv.Itoa(fps), "-i", "pipe:0",
		"-c", "copy", "-movflags", "+frag_keyframe+empty_moov+default_base_moof", out)
	hideWindow(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		return "", err
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return "", err
	}
	adoptChild(cmd)
	e.rec, e.recIn, e.recKey, e.recFile, e.recAt = cmd, in, true, out, time.Now()
	log.Printf("recording to %s", out)
	return out, nil
}

func (e *Encoder) recordAU(au []byte, key bool) {
	e.recMu.Lock()
	defer e.recMu.Unlock()
	if e.recIn == nil {
		return
	}
	if e.recKey {
		if !key {
			return
		}
		e.recKey = false
	}
	if _, err := e.recIn.Write(au); err != nil {
		log.Printf("recording write failed: %v", err)
		e.recIn.Close()
		e.recIn = nil
	}
}

func (e *Encoder) stopRecording() {
	e.recMu.Lock()
	cmd, in := e.rec, e.recIn
	e.rec, e.recIn = nil, nil
	e.recMu.Unlock()
	if in != nil {
		in.Close() // ffmpeg finishes the file when its input ends
	}
	if cmd != nil {
		done := make(chan struct{})
		go func() { cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			cmd.Process.Kill()
		}
	}
}

func (e *Encoder) recording() bool { e.recMu.Lock(); defer e.recMu.Unlock(); return e.rec != nil }

// statsLoop computes a once-a-second diagnostics line: frames produced, megabits actually
// delivered to the goggles, how late pictures are vs real time, frames dropped because the
// network couldn't keep up, and which capture is in use.
func (e *Encoder) statsLoop(gen int) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	lastSent := atomic.LoadInt64(&e.hub.sentBytes)
	lastDrops := atomic.LoadInt64(&e.hub.drops)
	n := 0
	for e.alive(gen) {
		<-t.C
		e.statMu.Lock()
		f, ls, lm, mx := e.stFrames, e.stLagSum, e.stLagMax, e.stMaxAU
		e.stFrames, e.stLagSum, e.stLagMax, e.stMaxAU = 0, 0, 0, 0
		e.statMu.Unlock()
		sent := atomic.LoadInt64(&e.hub.sentBytes)
		drops := atomic.LoadInt64(&e.hub.drops)
		dSent, dDrops := sent-lastSent, drops-lastDrops
		lastSent, lastDrops = sent, drops
		avg := int64(0)
		if f > 0 {
			avg = ls / f
		}
		e.mu.Lock()
		mode := e.capMode
		e.mu.Unlock()
		netMax := atomic.SwapInt64(&e.hub.netMaxUs, 0)
		line := fmt.Sprintf("%d fps · %.1f Mbit/s · lag %d/%d ms · net %d ms · drop %d · %s",
			f, float64(dSent)*8/1e6, avg/1000, lm/1000, netMax/1000, dDrops, mode)
		e.statMu.Lock()
		e.statsLine = line
		e.live = liveStats{Fps: int(f), Mbps: float64(dSent) * 8 / 1e6, MaxKB: mx / 1000}
		e.statMu.Unlock()
		if n++; e.hub.hasClient() || n%10 == 0 {
			log.Printf("stats: %s", line)
		}
	}
	e.statMu.Lock()
	e.statsLine = ""
	e.live = liveStats{}
	e.statMu.Unlock()
}

func (e *Encoder) stats() string { e.statMu.Lock(); defer e.statMu.Unlock(); return e.statsLine }

// liveStats is the phone's status line: frame rate, megabits sent, largest frame.
type liveStats struct {
	Fps   int     `json:"fps"`
	Mbps  float64 `json:"mbps"`
	MaxKB int     `json:"maxKB"`
	Over  int64   `json:"over,omitempty"`
}

func (e *Encoder) liveNumbers() liveStats { e.statMu.Lock(); defer e.statMu.Unlock(); return e.live }

func (e *Encoder) recordingSince() time.Time {
	e.recMu.Lock()
	defer e.recMu.Unlock()
	if e.rec == nil {
		return time.Time{}
	}
	return e.recAt
}

// stripSEI removes SEI NAL units (type 6) from an Annex-B access unit.
func stripSEI(au []byte) []byte {
	var starts, scStart []int
	hasSEI := false
	for i := 0; i+2 < len(au); i++ {
		if au[i] == 0 && au[i+1] == 0 && au[i+2] == 1 {
			b := i
			if i > 0 && au[i-1] == 0 {
				b = i - 1
			}
			scStart = append(scStart, b)
			starts = append(starts, i+3)
			if i+3 < len(au) && au[i+3]&0x1F == 6 {
				hasSEI = true
			}
			i += 2
		}
	}
	if !hasSEI {
		return au
	}
	out := make([]byte, 0, len(au))
	for k, st := range starts {
		end := len(au)
		if k+1 < len(starts) {
			end = scStart[k+1]
		}
		if st < len(au) && au[st]&0x1F == 6 {
			continue
		}
		out = append(out, 0, 0, 0, 1)
		out = append(out, au[st:end]...)
	}
	return out
}

// silentAAC is one AAC-LC frame of silence (48 kHz, stereo, 1024 samples) — what the phone's
// encoder produced when nothing was playing.
var silentAAC = []byte{0x21, 0x10, 0x04, 0x60, 0x8c, 0x1c}

// clientChanged mirrors the phone's onWifiClient: a fresh muxer for every connection.
func (e *Encoder) clientChanged(connected bool) {
	e.muxMu.Lock()
	defer e.muxMu.Unlock()
	if connected {
		e.mux = newTsMuxer(true)
		e.waitKey = true
		e.haveVideoPts = false
		e.ap.reset()
	}
	e.ready = connected
}
