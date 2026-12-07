// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"bufio"
	"io"
	"log"
	"math"
	"os/exec"
	"runtime"
	"strconv"
	"time"
)

// System audio, like the phone's playback capture: everything the PC plays is captured (Windows
// WASAPI loopback, no extra driver), encoded to AAC-LC 48 kHz stereo and muxed on the video clock.
// Loopback delivers nothing while the PC is silent, so the gaps are filled with silence — the TS
// audio track must never stop, the goggles' player times playback from it.

type lbFormat struct {
	rate, channels, blockAlign int
	ffFmt                      string // ffmpeg raw sample format, e.g. f32le
}

type loopback interface {
	Format() lbFormat
	Read() ([]byte, error)        // everything captured since the last call (may be empty)
	WindowsGain() (float64, bool) // what the Windows volume and mute would do to the sound
	Close()
}

// windowsVolume reads the Windows playback level for the panel; tests can replace it.
var windowsVolume = windowsVolumePlatform

// openLoopback is platform specific (WASAPI on Windows); tests can replace it.
var openLoopback = openLoopbackPlatform

const audioPacing = 10 * time.Millisecond

// audioDelayUs: how much sound is in flight between capture and a finished AAC frame — only a
// fallback for the first moments, before both capture clocks have been measured
// (device packet + pacing tick + ffmpeg's resampler/AAC encoder delay).
const audioDelayUs = 130000

// setAudio turns system audio on/off — immediately, also while streaming.
func (e *Encoder) setAudio(a bool) {
	e.mu.Lock()
	changed := e.audio != a
	e.audio = a
	running := e.running
	e.mu.Unlock()
	if !running || !changed { // saving other settings must not restart the sound
		return
	}
	if a {
		go e.startAudio()
	} else {
		e.stopAudio()
	}
}

func (e *Encoder) audioAlive(gen, agen int) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.running && e.gen == gen && e.audioGen == agen && e.audio
}

// startAudio starts capture + AAC encoding; on success the real sound replaces the silence.
func (e *Encoder) startAudio() {
	e.mu.Lock()
	if !e.running || !e.audio {
		e.mu.Unlock()
		return
	}
	e.audioGen++
	gen, agen := e.gen, e.audioGen
	e.mu.Unlock()

	type result struct {
		out io.Reader
		err error
	}
	ch := make(chan result, 1)
	ref := &audioRef{}
	go e.captureLoop(gen, agen, ref, func(out io.Reader, err error) { ch <- result{out, err} })
	r := <-ch
	if r.err != nil {
		log.Printf("system audio unavailable (%v); keeping silence", r.err)
		return
	}
	br := bufio.NewReaderSize(r.out, 64*1024)
	got := make(chan bool, 1)
	go func() { _, err := br.Peek(7); got <- err == nil }()
	ok := false
	select {
	case ok = <-got:
	case <-time.After(3 * time.Second):
	}
	if !ok || !e.audioAlive(gen, agen) {
		log.Printf("system audio produced nothing; keeping silence")
		e.mu.Lock()
		if e.audioGen == agen {
			e.audioGen++ // stops the capture goroutine
		}
		e.mu.Unlock()
		return
	}
	e.muxMu.Lock()
	e.realAudio = true // continues the connection's audio timeline where the silence was
	e.muxMu.Unlock()
	log.Printf("system audio on")
	began := time.Now()
	e.audioLoop(gen, agen, br, ref)
	// it was working and broke (e.g. headphones plugged in, default device changed): start again
	if e.audioAlive(gen, agen) && time.Since(began) > 2*time.Second {
		log.Printf("system audio interrupted; restarting capture")
		time.Sleep(time.Second)
		e.startAudio()
	}
}

func (e *Encoder) stopAudio() {
	e.mu.Lock()
	e.audioGen++
	e.mu.Unlock()
	e.muxMu.Lock()
	e.realAudio = false // silence continues the same audio timeline
	e.muxMu.Unlock()
}

// captureLoop runs on ONE locked OS thread (COM needs that): opens loopback capture, starts
// ffmpeg (raw PCM in, AAC/ADTS out) and feeds it in real time, padding silent stretches.
func (e *Encoder) captureLoop(gen, agen int, ref *audioRef, started func(io.Reader, error)) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	lb, err := openLoopback()
	if err != nil {
		started(nil, err)
		return
	}
	defer lb.Close()
	f := lb.Format()
	log.Printf("system audio: %d Hz, %d ch, %s", f.rate, f.channels, f.ffFmt)

	cmd := exec.Command(ffmpegPath(),
		"-hide_banner", "-nostats", "-loglevel", "error",
		// raw PCM with a known format: start encoding at once instead of buffering ~1 s to "probe".
		// (No -fflags nobuffer: it throws away what was read while probing — the first 1024 samples —
		// which shifts all the sound by one AAC frame and breaks lip sync.)
		"-probesize", "32", "-analyzeduration", "0",
		"-f", f.ffFmt, "-ar", strconv.Itoa(f.rate), "-ac", strconv.Itoa(f.channels), "-i", "pipe:0",
		"-ac", "2", "-ar", "48000", "-c:a", "aac", "-b:a", "128k",
		"-flush_packets", "1", "-f", "adts", "pipe:1")
	hideWindow(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		started(nil, err)
		return
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		started(nil, err)
		return
	}
	cmd.Stderr = log.Writer()
	if err := cmd.Start(); err != nil {
		started(nil, err)
		return
	}
	adoptChild(cmd)
	started(stdout, nil)
	defer func() {
		stdin.Close()
		done := make(chan struct{})
		go func() { cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			cmd.Process.Kill()
		}
	}()

	silence := make([]byte, f.blockAlign*f.rate/50) // 20 ms of zeros
	start := time.Now()
	gain, winG := -1.0, 1.0 // the level applied to the last buffer, the Windows level
	var winAt time.Time
	var delivered int64 // frames handed to ffmpeg (captured + padding)
	tick := time.NewTicker(audioPacing)
	defer tick.Stop()
	for e.audioAlive(gen, agen) {
		<-tick.C
		data, err := lb.Read()
		if err != nil {
			log.Printf("system audio capture stopped: %v", err)
			return
		}
		if len(data) > 0 {
			// the panel's level (Ray volume x Windows volume): applied here, Windows doesn't
			pct, muted, follow := vol.get()
			g := rayGain(pct, muted)
			if follow {
				if time.Since(winAt) >= 100*time.Millisecond {
					if wg, ok := lb.WindowsGain(); ok {
						winG = wg
					}
					winAt = time.Now()
				}
				g *= winG
			}
			if gain < 0 {
				gain = g
			}
			applyGain(data, f.ffFmt, f.channels, gain, g)
			gain = g
			if _, err := stdin.Write(data); err != nil {
				return
			}
			delivered += int64(len(data) / f.blockAlign)
			ref.mark(delivered, f.rate) // these samples were played just now
		}
		// nothing playing → loopback is quiet: keep the audio flowing in real time with zeros
		target := int64(time.Since(start).Seconds() * float64(f.rate))
		for behind := target - delivered; behind > int64(f.rate/20); behind = target - delivered {
			n := int64(len(silence) / f.blockAlign)
			if n > behind {
				n = behind
			}
			if _, err := stdin.Write(silence[:n*int64(f.blockAlign)]); err != nil {
				return
			}
			delivered += n
			ref.mark(delivered, f.rate)
		}
	}
}

// audioPlace is a connection's audio timeline: a continuous sample count (sound must flow without
// gaps), kept next to where each frame belongs by its capture time (ref).
type audioPlace struct {
	start   int64   // timeline µs of the first audio frame (-1: not yet)
	samples int64   // samples placed since start
	devAvg  float64 // running average of (timestamp − place), µs
}

const aacFrameUs = 1024 * 1000000 / 48000.0

func (p *audioPlace) reset()     { p.start, p.samples, p.devAvg = -1, 0, 0 }
func (p *audioPlace) pts() int64 { return p.start + p.samples*1000000/48000 }

// place gives an AAC frame its timestamp. When the sound drifts more than about half a frame from
// its place (on average, so timing jitter doesn't trigger it), it is corrected in whole frames:
// late sound loses a frame, early sound is held back by inserting silent frames (returned, with
// their timestamps) — real samples, so it works whatever the player does with timestamps.
// Timestamps never go backwards. minPts is the connection's first picture: nothing goes before it.
func (p *audioPlace) place(ref, minPts int64) (silent []int64, apts int64, ok bool) {
	const band = 13000.0 // a bit over half a frame, so one correction lands inside it
	if p.start < 0 {
		p.start, p.samples, p.devAvg = max(ref, minPts), 0, 0
	}
	apts = p.pts()
	dev := float64(apts - ref)
	p.devAvg = 0.8*p.devAvg + 0.2*dev
	switch {
	case dev > 100000: // far behind (sound queued up at start): drop until it is back
		p.devAvg = dev - aacFrameUs
		return nil, 0, false
	case p.devAvg > band: // a little late: drop one frame
		p.devAvg -= aacFrameUs
		return nil, 0, false
	case dev < -100000 || p.devAvg < -band: // early: hold the sound back with silence
		n := int(math.Round(-dev / aacFrameUs))
		if dev < -100000 && n > 50 { // a big jump (e.g. the PC stalled): skip ahead instead
			p.start, p.samples = ref, 0
			n = 0
		}
		for i := 0; i < n; i++ {
			if pt := p.pts(); pt >= minPts {
				silent = append(silent, pt)
			}
			p.samples += 1024
		}
		apts = p.pts()
		p.devAvg = float64(apts - ref)
	}
	if apts < minPts {
		return silent, 0, false
	}
	p.samples += 1024
	return silent, apts, true
}

// audioLoop muxes the AAC frames, timestamped on the video timeline (sample count from the
// picture where the sound started), so sound and picture stay together like on the phone.
func (e *Encoder) audioLoop(gen, agen int, r io.Reader, cref *audioRef) {
	br := bufio.NewReaderSize(r, 64*1024)
	hdr := make([]byte, 9)
	var frames int64 // AAC frames read: frame k holds the sound from sample (k-1)*1024 (encoder priming)
	logged := time.Now()
	defer func() {
		// sound ended (turned off or capture failed): silence takes over seamlessly
		e.muxMu.Lock()
		e.realAudio = false
		e.muxMu.Unlock()
	}()
	for e.audioAlive(gen, agen) {
		if _, err := io.ReadFull(br, hdr[:7]); err != nil {
			return
		}
		if hdr[0] != 0xFF || hdr[1]&0xF0 != 0xF0 {
			continue // lost sync
		}
		protAbsent := hdr[1]&1 == 1
		frameLen := (int(hdr[3]&3) << 11) | (int(hdr[4]) << 3) | (int(hdr[5]) >> 5)
		hl := 7
		if !protAbsent {
			hl = 9
			if _, err := io.ReadFull(br, hdr[7:9]); err != nil {
				return
			}
		}
		if frameLen < hl {
			continue
		}
		raw := make([]byte, frameLen-hl)
		if _, err := io.ReadFull(br, raw); err != nil {
			return
		}
		capWall, haveCap := cref.captureTime((frames - 1) * 1024)
		frames++
		if haveCap && time.Since(logged) > 30*time.Second {
			logged = time.Now()
			log.Printf("A/V sync: sound capture→stream %d ms", (wallUs()-capWall)/1000)
		}

		var ts []byte
		e.muxMu.Lock()
		if e.realAudio && e.ready && !e.waitKey && e.haveVideoPts {
			// where this sound belongs on the stream timeline: its capture time, moved by the same
			// amount as the pictures captured at that moment
			ref, measured := e.lastVideoPts-audioDelayUs, false // fallback if the clocks can't be read
			if off, ok := e.avOff.get(); haveCap && ok {
				ref, measured = capWall-e.t0.UnixMicro()+off, true
			}
			first := e.mux.firstPts(e.lastVideoPts)
			// start the connection's sound only once its place is measured (a moment after the first
			// picture), so it starts exactly in place; the fallback only after 2 s without it
			wait := e.ap.start < 0 && !measured && e.lastVideoPts-first < 2000000
			var silent []int64
			var apts int64
			ok := false
			if !wait {
				silent, apts, ok = e.ap.place(ref, first)
			}
			for _, p := range silent { // the sound was early: hold it back with real silence
				ts = append(ts, e.mux.MuxAudio(silentAAC, p)...)
			}
			if ok {
				ts = append(ts, e.mux.MuxAudio(raw, apts)...)
			}
		}
		e.muxMu.Unlock()
		if len(ts) > 0 {
			e.hub.publish(ts, false)
		}
	}
}
