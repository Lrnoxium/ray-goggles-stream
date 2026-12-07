// SPDX-License-Identifier: GPL-3.0-only
// The cable route: the PC is the USB host, the goggles show the stream in More > DJI Virtual
// Flight. Session handling follows Goggles Bridge (goggles_bridge/engine.py, GPL-3.0) and Ray's
// Android BridgeService: connect, handshake, stream, and reconnect by itself after unplugging.
package main

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"
)

// frameLimit is the largest picture sent (tests lower it)
var frameLimit = maxFrameBytes

type cableFrame struct {
	gen int
	au  []byte
	key bool
}

type Cable struct {
	enc    *cableEncoder
	frames chan cableFrame

	mu       sync.Mutex
	active   bool
	gen      int
	phase    string // waiting, connecting, vf, speed, claim, driver, live, encoder
	detail   string // raw English detail for the log line under the status
	model    string
	errCode  string // set when the engine stopped by itself (rejected, model, encoder)
	liveAt   time.Time
	streamOn atomic.Bool // a session is ready to take pictures

	statMu    sync.Mutex
	stFrames  int64
	stBytes   int64
	stMax     int
	stOver    int64
	stSendMax time.Duration
	statsLine string
	live      liveStats

	rec cableRecorder

	onLive  func(model string)
	onEnded func(model string, since time.Time)
}

func newCable() *Cable {
	c := &Cable{frames: make(chan cableFrame, 1), enc: newCableEncoder()}
	c.enc.onFrame = c.onFrame
	go c.statsLoop()
	c.enc.onFail = func() {
		c.mu.Lock()
		c.errCode = "encoder"
		c.active = false
		c.gen++
		c.mu.Unlock()
	}
	return c
}

func (c *Cable) alive(gen int) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.active && c.gen == gen
}

func (c *Cable) isActive() bool { c.mu.Lock(); defer c.mu.Unlock(); return c.active }

func (c *Cable) setPhase(p, detail string) {
	c.mu.Lock()
	changed := c.phase != p
	c.phase, c.detail = p, detail
	c.mu.Unlock()
	if changed {
		log.Printf("cable: %s %s", p, detail)
	}
}

// Start begins waiting for the goggles; it keeps reconnecting until Stop.
func (c *Cable) Start() {
	c.mu.Lock()
	if c.active {
		c.mu.Unlock()
		return
	}
	c.active = true
	c.gen++
	c.errCode = ""
	c.phase = "waiting"
	gen := c.gen
	c.mu.Unlock()
	go c.run(gen)
}

func (c *Cable) Stop() {
	c.mu.Lock()
	c.active = false
	c.gen++
	c.mu.Unlock()
}

// status returns what the UI shows.
func (c *Cable) status() (phase, model, errCode, stats string) {
	c.mu.Lock()
	phase, model, errCode = c.phase, c.model, c.errCode
	if !c.active {
		phase = ""
	}
	c.mu.Unlock()
	c.statMu.Lock()
	stats = c.statsLine
	c.statMu.Unlock()
	return
}

func (c *Cable) run(gen int) {
	for c.alive(gen) {
		err := c.session(gen)
		if !c.alive(gen) {
			break
		}
		wait := time.Second
		var ue *usbErr
		var sl *sessionLost
		var se *sessionError
		switch {
		case errors.As(err, &ue):
			switch ue.code {
			case "notfound", "io":
				c.setPhase("waiting", ue.msg)
				wait = 500 * time.Millisecond
			case "speed", "claim", "driver":
				c.setPhase(ue.code, ue.msg)
			default:
				c.setPhase("claim", ue.msg)
			}
		case errors.As(err, &sl):
			if sl.code == "vf" {
				c.setPhase("vf", sl.msg)
			} else {
				c.setPhase("connecting", sl.msg)
			}
		case errors.As(err, &se):
			log.Printf("cable: stopped: %v", se)
			c.mu.Lock()
			c.errCode = se.code
			c.active = false
			c.mu.Unlock()
		case err != nil:
			c.setPhase("waiting", err.Error())
		}
		time.Sleep(wait)
	}
	if !c.rec.active() {
		c.enc.stop()
	}
	c.mu.Lock()
	if !c.active {
		c.phase = ""
	}
	c.mu.Unlock()
}

func (c *Cable) session(gen int) (err error) {
	link, name, err := openGoggles()
	if err != nil {
		return err
	}
	log.Printf("cable: goggles found (%s)", name)
	c.setPhase("connecting", "")

	incoming := make(chan []byte, 256)
	readErr := make(chan error, 1)
	stop := make(chan struct{})
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		for {
			select {
			case <-stop:
				return
			default:
			}
			d, err := link.Read(usbReadTimeMs)
			if err != nil {
				readErr <- err
				return
			}
			if len(d) > 0 {
				select {
				case incoming <- d:
				case <-stop:
					return
				}
			}
		}
	}()

	sess := newControlSession()
	dec := &v1Stream{}
	pk := &pcPacketizer{}
	streaming := false
	resync := true
	var model string
	lastFrame := time.Now()
	timer := time.NewTimer(time.Hour)

	defer func() {
		timer.Stop()
		c.streamOn.Store(false)
		close(stop)
		select {
		case <-readerDone:
		case <-time.After(1500 * time.Millisecond):
		}
		link.Close()
		if streaming {
			if !c.rec.active() {
				c.enc.stop()
			}
			c.mu.Lock()
			since := c.liveAt
			c.liveAt = time.Time{}
			c.mu.Unlock()
			if c.onEnded != nil {
				c.onEnded(model, since)
			}
		}
		log.Printf("cable: session ended (%v); %d bytes discarded", err, dec.discarded)
	}()

	send := func(ps []*v1Packet) error {
		for _, p := range ps {
			if err := link.Write(p.serialize()); err != nil {
				return err
			}
		}
		return nil
	}

	for {
		if !c.alive(gen) {
			return nil
		}
		select {
		case e := <-readErr:
			return e
		default:
		}
		now := time.Now()
		// accept queued replies before judging their deadlines
		for drained := false; !drained; {
			select {
			case d := <-incoming:
				for _, r := range dec.feed(d) {
					out, err := sess.receive(r, now)
					if err != nil {
						return err
					}
					if err := send(out); err != nil {
						return err
					}
				}
			default:
				drained = true
			}
		}
		out, err := sess.poll(now)
		if err != nil {
			return err
		}
		if err := send(out); err != nil {
			return err
		}
		if sess.state != stReady {
			time.Sleep(2 * time.Millisecond)
			continue
		}
		if !streaming {
			streaming = true
			model = sess.model
			log.Printf("cable: ready: %s (%s)", sess.model, sess.identity)
			for len(c.frames) > 0 {
				<-c.frames
			}
			c.streamOn.Store(true)
			c.enc.restart() // a fresh encoder opens with a keyframe
			lastFrame = time.Now()
			c.mu.Lock()
			c.model = sess.model
			c.liveAt = time.Now()
			c.mu.Unlock()
			c.setPhase("live", "")
			if c.onLive != nil {
				c.onLive(sess.model)
			}
		}
		timer.Reset(2 * time.Millisecond)
		var f cableFrame
		got := false
		select {
		case f = <-c.frames:
			got = true
		case <-timer.C:
		}
		if !got {
			if time.Since(lastFrame) > 5*time.Second && c.enc.isRunning() {
				// FFmpeg 9 delivers no pictures from a still screen; a new encoder starts with keyframes
				log.Printf("cable: no picture for 5 s; restarting the encoder")
				c.enc.restart()
				lastFrame = time.Now()
			}
			continue
		}
		if f.gen != c.enc.curGen() {
			continue // from an encoder that was already replaced
		}
		lastFrame = time.Now()
		if len(f.au) > frameLimit {
			c.statMu.Lock()
			c.stOver++
			c.statMu.Unlock()
			resync = true
			c.enc.oversize(len(f.au))
			continue
		}
		// later pictures reference a skipped one, so resume only at a keyframe
		if resync && !f.key {
			continue
		}
		resync = false
		wire := pk.packetize(f.au, sess.reserveSeq)
		t := time.Now()
		if err := link.Write(wire); err != nil {
			return err
		}
		d := time.Since(t)
		c.statMu.Lock()
		c.stFrames++
		c.stBytes += int64(len(wire))
		c.stMax = max(c.stMax, len(f.au))
		c.stSendMax = max(c.stSendMax, d)
		c.statMu.Unlock()
	}
}

// onFrame is called by the encoder's reader for every picture.
func (c *Cable) onFrame(gen int, au []byte, key bool) {
	c.rec.write(au, key)
	if !c.streamOn.Load() {
		return
	}
	f := cableFrame{gen, au, key}
	// a queue of one, filled with back-pressure like Goggles Bridge: no picture is dropped
	// here, because later pictures reference it
	for {
		select {
		case c.frames <- f:
			return
		case <-time.After(100 * time.Millisecond):
			if !c.streamOn.Load() || c.enc.curGen() != gen {
				return
			}
		}
	}
}

// statsLoop builds the line under the status once a second.
func (c *Cable) statsLoop() {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	n := 0
	for range t.C {
		c.statMu.Lock()
		f, b, mx, over, sm := c.stFrames, c.stBytes, c.stMax, c.stOver, c.stSendMax
		c.stFrames, c.stBytes, c.stMax, c.stSendMax = 0, 0, 0, 0
		line := ""
		if c.streamOn.Load() {
			line = fmt.Sprintf("%d fps · %.1f Mbit/s · max %d KB · usb %d ms · %s", f, float64(b)*8/1e6, mx/1000, sm.Milliseconds(), c.enc.label())
			if over > 0 {
				line += fmt.Sprintf(" · skipped %d", over)
			}
		}
		c.statsLine = line
		c.live = liveStats{}
		if c.streamOn.Load() {
			c.live = liveStats{Fps: int(f), Mbps: float64(b) * 8 / 1e6, MaxKB: mx / 1000, Over: over}
		}
		c.statMu.Unlock()
		if line != "" {
			if n++; n%5 == 1 {
				log.Printf("cable stats: %s", line)
			}
		}
	}
}

// ---------- recording: the same encoded pictures into an MP4, timed by when they were made ----------

type cableRecorder struct {
	mu      sync.Mutex
	cmd     *exec.Cmd
	in      io.WriteCloser
	mux     *TsMuxer
	t0      time.Time
	last    int64
	waitKey bool
	file    string
}

func (r *cableRecorder) active() bool { r.mu.Lock(); defer r.mu.Unlock(); return r.cmd != nil }

func (r *cableRecorder) since() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cmd == nil {
		return time.Time{}
	}
	return r.t0
}

func (c *Cable) liveNumbers() (liveStats, time.Time) {
	c.statMu.Lock()
	l := c.live
	c.statMu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	return l, c.liveAt
}

func (r *cableRecorder) start() (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cmd != nil {
		return r.file, nil
	}
	out := recordingsDir() + string(os.PathSeparator) + "Ray_" + time.Now().Format("20060102_150405") + ".mp4"
	cmd := exec.Command(ffmpegPath(), "-hide_banner", "-loglevel", "error",
		"-f", "mpegts", "-i", "pipe:0", "-c", "copy", "-movflags", "+frag_keyframe+empty_moov+default_base_moof", out)
	hideWindow(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		return "", err
	}
	cmd.Stderr = log.Writer()
	if err := cmd.Start(); err != nil {
		return "", err
	}
	adoptChild(cmd)
	r.cmd, r.in, r.mux, r.t0, r.last, r.waitKey, r.file = cmd, in, newTsMuxer(false), time.Now(), -1, true, out
	log.Printf("recording (cable) to %s", out)
	return out, nil
}

func (r *cableRecorder) write(au []byte, key bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.in == nil || (r.waitKey && !key) {
		return
	}
	r.waitKey = false
	pts := time.Since(r.t0).Microseconds()
	if pts <= r.last {
		pts = r.last + 1000
	}
	r.last = pts
	if _, err := r.in.Write(r.mux.Mux(au, pts, key)); err != nil {
		log.Printf("recording write failed: %v", err)
		r.in.Close()
		r.in = nil
	}
}

func (r *cableRecorder) stop() {
	r.mu.Lock()
	cmd, in := r.cmd, r.in
	r.cmd, r.in = nil, nil
	r.mu.Unlock()
	if in != nil {
		in.Close()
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

// startRecording also runs the encoder when the goggles aren't connected, so the screen can be
// recorded on its own.
func (c *Cable) startRecording() error {
	if _, err := c.rec.start(); err != nil {
		return err
	}
	// while streaming, the recording begins at the encoder's next keyframe
	c.enc.start()
	return nil
}

func (c *Cable) stopRecording() {
	c.rec.stop()
	if !c.streamOn.Load() {
		c.enc.stop()
	}
}
