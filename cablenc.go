// SPDX-License-Identifier: GPL-3.0-only
// Capture + H.264 encoding for the cable route. The NVENC and AMF command lines are Goggles
// Bridge's (goggles_bridge/engine.py, GPL-3.0), which were tuned and checked on the goggles:
// 1920x1080, 100 fps, no B-frames, AUD before every picture, and a rate-control buffer that keeps
// every picture under the goggles' size limit. FFmpeg writes nonseekable AVI so each picture can
// be sent the moment it is encoded.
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

const (
	cableW, cableH = 1920, 1080
	// Goggles 2 displayed frames up to 49 KB, but keyframes of about 65 KB froze it or left it
	// black until a power cycle. Larger pictures are never sent.
	maxFrameBytes = 56_000
	maxVbvBits    = maxFrameBytes * 8
	// AMF treats its size cap as a soft limit; this cap and a QP floor kept it under the limit
	maxAmfVbvBits = 160_000
	amfQmin       = 29
	keySeconds    = 3
)

type cableCombo struct {
	enc     string // nvenc, amf, x264
	capture string // gfxcapture, ddagrab, gdigrab, test
	fps     int
	kbps    int
}

func (c cableCombo) label() string {
	n := map[string]string{"nvenc": "NVENC", "amf": "AMF", "x264": "x264"}[c.enc]
	return n + " · " + c.capture
}

// cableCombos lists what to try, best first: NVIDIA (Graphics Capture, then Desktop Duplication),
// AMD, then the CPU encoder so any PC works.
func cableCombos() []cableCombo {
	if os.Getenv("RAY_TEST_SRC") != "" {
		return []cableCombo{{"x264", "test", 60, 16000}}
	}
	var c []cableCombo
	if hasNvenc() {
		c = append(c, cableCombo{"nvenc", "gfxcapture", 100, 32000}, cableCombo{"nvenc", "ddagrab", 100, 32000})
	}
	if hasAmf() {
		c = append(c, cableCombo{"amf", "ddagrab", 100, 32000})
	}
	return append(c, cableCombo{"x264", "ddagrab", 60, 16000}, cableCombo{"x264", "gdigrab", 60, 16000})
}

func cableArgs(c cableCombo, scale float64) []string {
	fps := c.fps
	bitrate := int(float64(c.kbps)*scale) * 1000
	period := fps * keySeconds
	level := "5.1"
	if fps <= 60 {
		level = "4.2"
	}
	fit := fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease:flags=fast_bilinear:out_color_matrix=bt601,pad=%d:%d:(ow-iw)/2:(oh-ih)/2",
		cableW, cableH, cableW, cableH)
	a := []string{"-hide_banner", "-nostdin", "-nostats", "-loglevel", "warning"}
	switch c.capture {
	case "test":
		a = append(a, "-re", "-f", "lavfi", "-i", os.Getenv("RAY_TEST_SRC"), "-vf", fit+",format=yuv420p")
	case "gfxcapture":
		src := fmt.Sprintf("gfxcapture=monitor_idx=0:max_framerate=1000:width=%d:height=%d:resize_mode=scale_aspect:scale_mode=bicubic:capture_cursor=1", cableW, cableH)
		// at most one picture per frame interval with one frame of jitter credit; capture gaps are
		// compacted so constant frame rate doesn't replay stale pictures to catch up
		pacing := "select='if(isnan(prev_selected_pts),st(0,pts*TB);1," +
			"if(gte((pts+0.5)*TB,ld(0)),st(0,max(ld(0)+1/" + strconv.Itoa(fps) + ",pts*TB));1,0))'," +
			"setpts=N/(" + strconv.Itoa(fps) + "*TB):strip_fps=1"
		a = append(a, "-f", "lavfi", "-i", src, "-vf", pacing, "-r", strconv.Itoa(fps), "-fps_mode", "cfr")
	case "ddagrab":
		a = append(a, "-f", "lavfi", "-i", fmt.Sprintf("ddagrab=output_idx=0:framerate=%d:draw_mouse=1", fps), "-vf", "hwdownload,format=bgra,"+fit)
		if c.enc == "x264" {
			a[len(a)-1] += ",format=yuv420p"
		} else {
			a[len(a)-1] += ",format=nv12"
		}
	default: // gdigrab
		a = append(a, "-f", "gdigrab", "-framerate", strconv.Itoa(fps), "-draw_mouse", "1", "-i", "desktop",
			"-vf", fit+",format=yuv420p", "-r", strconv.Itoa(fps), "-fps_mode", "cfr")
	}
	br := strconv.Itoa(bitrate)
	switch c.enc {
	case "nvenc":
		// a bigger bitrate must not enlarge the 20 Mbps buffer budget that was checked on the goggles
		vbv := min(min(bitrate, 20_000_000)*2/fps, maxVbvBits)
		a = append(a, "-an", "-c:v", "h264_nvenc", "-preset", "p1", "-tune", "ull", "-rc", "cbr",
			"-zerolatency", "1", "-delay", "0", "-profile:v", "high",
			"-b:v", br, "-maxrate", br, "-bufsize", strconv.Itoa(vbv), "-bf", "0",
			"-g", strconv.Itoa(period), "-level:v", level, "-flush_packets", "1",
			"-aud", "1", "-forced-idr", "1", "-multipass", "qres", "-intra-refresh", "1",
			// single-slice refresh can exceed the receiver's picture-size limit
			"-single-slice-intra-refresh", "0",
			// intra refresh alone sends one IDR, and goggles that miss it stay black: the first
			// interval repeats it often, because a still screen can deliver only a few frames
			"-force_key_frames", fmt.Sprintf("expr:not(mod(n,%d))+lt(n,%d)*not(mod(n,%d))", period, period, fps/10))
	case "amf":
		// periodic IDRs, not intra refresh: with AMF's intra refresh Goggles 2 stayed black
		buf := strconv.Itoa(min(bitrate*2/fps, maxAmfVbvBits))
		a = append(a, "-an", "-c:v", "h264_amf", "-usage", "transcoding", "-latency", "1",
			"-quality", "speed", "-rc", "cbr", "-b:v", br, "-maxrate", br,
			"-bufsize", buf, "-max_au_size", buf, "-preencode", "1", "-qmin", strconv.Itoa(amfQmin),
			"-enforce_hrd", "1", "-filler_data", "0", "-async_depth", "1",
			"-bf", "0", "-g", strconv.Itoa(period), "-header_spacing", strconv.Itoa(period),
			"-profile:v", "high", "-level", level, "-aud", "1", "-forced_idr", "1", "-flush_packets", "1")
	default: // x264 on the CPU, for PCs without an NVIDIA or AMD encoder
		vbv := min(bitrate*2/fps, 400_000)
		key := fps * 2
		a = append(a, "-an", "-c:v", "libx264", "-preset", "ultrafast", "-tune", "zerolatency",
			"-b:v", br, "-maxrate", br, "-bufsize", strconv.Itoa(vbv), "-bf", "0",
			"-g", strconv.Itoa(key), "-keyint_min", strconv.Itoa(key), "-sc_threshold", "0",
			"-forced-idr", "1", "-level:v", level, "-x264-params", "aud=1:repeat-headers=1",
			"-flush_packets", "1")
	}
	return append(a, "-bsf:v", "filter_units=remove_types=12", "-thread_queue_size", "1", "-f", "avi", "pipe:1")
}

// tailWriter copies ffmpeg's messages to the log and keeps the last few KB for diagnostics.
type tailWriter struct {
	mu    sync.Mutex
	tail  []byte
	tag   string
	lines int
}

func (t *tailWriter) Write(p []byte) (int, error) {
	t.mu.Lock()
	t.tail = append(t.tail, p...)
	if len(t.tail) > 4096 {
		t.tail = t.tail[len(t.tail)-4096:]
	}
	defer t.mu.Unlock()
	for _, line := range strings.Split(strings.TrimRight(string(p), "\n"), "\n") {
		if line == "" {
			continue
		}
		// a repeating warning at 100 fps must not flood the log
		if t.lines++; t.lines <= 40 {
			log.Printf("ffmpeg[%s]: %s", t.tag, line)
		} else if t.lines == 41 {
			log.Printf("ffmpeg[%s]: (further messages not logged)", t.tag)
		}
	}
	return len(p), nil
}

// cableEncoder runs one ffmpeg at a time, falls back to the next encoder when one can't produce
// pictures on this PC, and restarts on request (a new encoder always opens with a keyframe).
type cableEncoder struct {
	mu       sync.Mutex
	running  bool
	gen      int
	cmd      *exec.Cmd
	combos   []cableCombo
	failed   map[int]bool
	current  int
	scale    float64 // bitrate scale, lowered when pictures keep exceeding the goggles' limit
	overN    int
	overLast time.Time
	produced atomic.Int64 // pictures from the current process

	onFrame func(gen int, au []byte, key bool) // may block (back-pressure from the USB writer)
	onFail  func()                             // no encoder works on this PC
}

func newCableEncoder() *cableEncoder {
	return &cableEncoder{combos: cableCombos(), failed: map[int]bool{}, scale: 1, current: -1}
}

func (e *cableEncoder) start() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.running {
		return
	}
	e.running = true
	e.gen++
	go e.loop(e.gen)
}

func (e *cableEncoder) stop() {
	e.mu.Lock()
	e.running = false
	e.gen++
	c := e.cmd
	e.cmd = nil
	e.mu.Unlock()
	if c != nil && c.Process != nil {
		c.Process.Kill()
	}
}

func (e *cableEncoder) restart() { e.stop(); e.start() }

func (e *cableEncoder) isRunning() bool { e.mu.Lock(); defer e.mu.Unlock(); return e.running }
func (e *cableEncoder) curGen() int     { e.mu.Lock(); defer e.mu.Unlock(); return e.gen }
func (e *cableEncoder) alive(gen int) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.running && e.gen == gen
}

// label names the encoder in use ("" until one has produced a picture).
func (e *cableEncoder) label() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.current < 0 {
		return ""
	}
	c := e.combos[e.current]
	s := fmt.Sprintf("%s · %d Mbit/s", c.label(), int(float64(c.kbps)*e.scale)/1000)
	return s
}

func (e *cableEncoder) fps() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.current >= 0 {
		return e.combos[e.current].fps
	}
	return 60
}

// oversize follows Goggles Bridge: restart at once (the next keyframe may be seconds away); when
// it keeps happening, lower the bitrate as well.
func (e *cableEncoder) oversize(size int) {
	e.mu.Lock()
	now := time.Now()
	if now.Sub(e.overLast) >= 5*time.Second {
		e.overN = 0
	}
	e.overN++
	e.overLast = now
	if e.overN >= 3 && e.scale > 0.4 {
		e.scale *= 0.75
		e.overN = 0
		log.Printf("cable: pictures keep exceeding %d bytes; bitrate lowered to %.0f%%", frameLimit, e.scale*100)
	}
	e.mu.Unlock()
	log.Printf("cable: %d-byte picture over the goggles' limit, not sent; restarting the encoder", size)
	e.restart()
}

func (e *cableEncoder) loop(gen int) {
	for e.alive(gen) {
		e.mu.Lock()
		idx := -1
		for i := range e.combos {
			if !e.failed[i] {
				idx = i
				break
			}
		}
		scale := e.scale
		e.mu.Unlock()
		if idx < 0 {
			log.Printf("cable: no encoder could capture the screen")
			e.mu.Lock()
			e.running = false
			e.mu.Unlock()
			if e.onFail != nil {
				e.onFail()
			}
			return
		}
		combo := e.combos[idx]
		args := cableArgs(combo, scale)
		cmd := exec.Command(ffmpegPath(), args...)
		hideWindow(cmd)
		tail := &tailWriter{tag: combo.enc}
		cmd.Stderr = tail
		out, err := cmd.StdoutPipe()
		if err == nil {
			if err = cmd.Start(); err == nil {
				adoptChild(cmd)
			}
		}
		if err != nil {
			log.Printf("cable: ffmpeg start failed: %v", err)
			e.mu.Lock()
			e.failed[idx] = true
			e.mu.Unlock()
			continue
		}
		e.mu.Lock()
		if e.gen != gen {
			e.mu.Unlock()
			cmd.Process.Kill()
			cmd.Wait()
			return
		}
		e.cmd = cmd
		e.mu.Unlock()
		log.Printf("cable: encoder %s at %d fps, %d kbit/s", combo.label(), combo.fps, int(float64(combo.kbps)*scale))
		e.produced.Store(0)
		// an encoder that delivers no picture in 8 s doesn't work here
		watchdog := time.AfterFunc(8*time.Second, func() {
			if e.produced.Load() == 0 {
				log.Printf("cable: %s produced no picture in 8 s", combo.label())
				cmd.Process.Kill()
			}
		})
		e.read(gen, idx, cmd.Process.Pid, out)
		watchdog.Stop()
		cmd.Process.Kill()
		cmd.Wait()
		if !e.alive(gen) {
			return
		}
		if e.produced.Load() == 0 {
			tail.mu.Lock()
			msg := strings.TrimSpace(string(tail.tail))
			tail.mu.Unlock()
			log.Printf("cable: %s does not work on this PC; trying the next one (%s)", combo.label(), lastLine(msg))
			e.mu.Lock()
			e.failed[idx] = true
			e.mu.Unlock()
			continue
		}
		log.Printf("cable: encoder exited; restarting")
		time.Sleep(300 * time.Millisecond)
	}
}

func lastLine(s string) string {
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		return s[i+1:]
	}
	return s
}

func (e *cableEncoder) read(gen, idx, pid int, r io.Reader) {
	var avi aviReader
	buf := make([]byte, 64*1024)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			frames, perr := avi.feed(buf[:n])
			for _, au := range frames {
				if e.produced.Add(1) == 1 {
					e.mu.Lock()
					e.current = idx
					e.mu.Unlock()
					log.Printf("cable: first picture (%d bytes); GPU realtime priority: %v", len(au), gpuRealtime(pid))
				}
				if !e.alive(gen) {
					return
				}
				if e.onFrame != nil {
					e.onFrame(gen, au, isIDR(au))
				}
			}
			if perr != nil {
				log.Printf("cable: encoder output: %v", perr)
				return
			}
		}
		if err != nil {
			return
		}
	}
}
