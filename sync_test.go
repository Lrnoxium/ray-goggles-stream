// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"encoding/binary"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Sound flows as a continuous sample count and is kept within about half a frame of its place.
func TestAudioPlacement(t *testing.T) {
	var p audioPlace
	p.reset()
	prev := int64(-1 << 62)
	now := 2e6
	run := func(shift int64, frames int) (dev float64, dropped, silent int) {
		for i := 0; i < frames; i++ {
			now += aacFrameUs
			ref := int64(now) + shift
			s, apts, ok := p.place(ref, 0)
			for _, x := range s {
				if x <= prev {
					t.Fatalf("silence timestamp went backwards")
				}
				prev = x
			}
			silent += len(s)
			if !ok {
				dropped++
				continue
			}
			if apts <= prev {
				t.Fatalf("audio timestamp went backwards: %d after %d", apts, prev)
			}
			prev = apts
			dev = float64(apts - ref)
		}
		return
	}
	check := func(name string, dev float64, d, s, dMin, dMax, sMin, sMax int) {
		if math.Abs(dev) > 13000 || d < dMin || d > dMax || s < sMin || s > sMax {
			t.Fatalf("%s: off %.0f us, dropped %d, silent %d", name, dev, d, s)
		}
	}
	dev, d, s := run(0, 50)
	check("steady", dev, d, s, 0, 0, 0, 0)
	dev, d, s = run(-24000, 50) // its place moves 24 ms earlier: the sound is late, one frame goes
	check("late 24 ms", dev, d, s, 1, 1, 0, 0)
	dev, d, s = run(-24000+30000, 50) // 30 ms later: the sound is early, silence holds it back
	check("early 30 ms", dev, d, s, 0, 0, 1, 2)
	dev, d, s = run(6000-300000, 100) // a big step: dropped until back in place
	check("late 300 ms", dev, d, s, 13, 15, 0, 0)
	dev, d, s = run(-294000+5000, 50) // jitter-sized changes are left alone
	check("jitter", dev, d, s, 0, 0, 0, 0)
}

// clickLoop is a fake Windows loopback that plays a 20 ms tone at the start of every wall-clock
// second — the same moments the test picture flashes white.
type clickLoop struct {
	startWall int64
	start     time.Time
	sent      int64
}

func (c *clickLoop) Format() lbFormat { return lbFormat{48000, 2, 8, "f32le"} }
func (c *clickLoop) Read() ([]byte, error) {
	due := int64(time.Since(c.start).Seconds() * 48000)
	out := make([]byte, 0, (due-c.sent)*8)
	for ; c.sent < due; c.sent++ {
		w := c.startWall + c.sent*1000000/48000
		v := float32(0)
		if w%1000000 < 20000 {
			v = float32(0.8 * math.Sin(2*math.Pi*1000*float64(c.sent)/48000))
		}
		b := make([]byte, 8)
		binary.LittleEndian.PutUint32(b, math.Float32bits(v))
		binary.LittleEndian.PutUint32(b[4:], math.Float32bits(v))
		out = append(out, b...)
	}
	return out, nil
}
func (c *clickLoop) WindowsGain() (float64, bool) { return 1, true }
func (c *clickLoop) Close()                       {}

// The whole Wi-Fi chain, measured on every frame: each picture's brightness encodes when it was
// captured (black at the start of a wall-clock second, white at the end) and the sound clicks at the
// start of every second. In the stream that reaches the goggles, sound and picture captured at the
// same moment must carry the same timestamp — automatically, with nothing to adjust.
func TestLipSyncEndToEnd(t *testing.T) {
	if os.Getenv("RAY_FFMPEG") == "" {
		t.Skip("set RAY_FFMPEG=ffmpeg to run")
	}
	defer os.Setenv("RAY_TEST_SRC", os.Getenv("RAY_TEST_SRC"))
	// (a tiny frame: geq evaluates per pixel, and on a big one it takes long enough to show up as
	// a delay between the content's stamp and the capture stamp)
	os.Setenv("RAY_TEST_SRC", "color=c=black:size=32x18:rate=30,realtime,settb=AVTB,setpts=RTCTIME,"+
		"format=yuv420p,geq=lum='16+219*mod(T,1)':cb=128:cr=128")
	defer func(f func() (loopback, error)) { openLoopback = f }(openLoopback)
	openLoopback = func() (loopback, error) {
		return &clickLoop{startWall: wallUs(), start: time.Now()}, nil
	}

	hub := &Hub{}
	enc := &Encoder{hub: hub}
	hub.onClient = enc.clientChanged
	enc.setLevel(2)
	enc.audio = true
	enc.Start()
	defer enc.Stop()
	srv := httptest.NewServer(http.HandlerFunc(hub.serve))
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/live.ts")
	if err != nil {
		t.Fatal(err)
	}
	path := t.TempDir() + "/s.ts"
	if p := os.Getenv("RAY_KEEP_TS"); p != "" {
		path = p
	}
	f, _ := os.Create(path)
	go io.Copy(f, resp.Body)
	time.Sleep(10 * time.Second)
	resp.Body.Close()
	f.Close()

	errMs := lipSyncError(t, path)
	if math.Abs(errMs) > 15 {
		t.Fatalf("out of sync by %.0f ms", errMs)
	}
}

// lipSyncError analyses a stream whose picture brightness encodes the capture time within the second
// and whose sound clicks at whole seconds; it returns how far the sound is placed from the picture.
func lipSyncError(t *testing.T, path string) float64 {
	graph := "movie=" + path + ":s=dv+da[v][a];[v]signalstats[out0];[a]astats=metadata=1:reset=1[out1]"
	out, err := exec.Command("ffprobe", "-v", "error", "-f", "lavfi", "-i", graph, "-show_entries",
		"frame=stream_index,pts_time:frame_tags=lavfi.signalstats.YAVG,lavfi.astats.Overall.Peak_level",
		"-of", "csv=p=0").Output()
	if err != nil {
		t.Fatal(err)
	}
	wrap := func(x float64) float64 { return x - math.Floor(x+0.5) } // into [-0.5, 0.5)
	var vOff, aOff []float64
	var lastA bool
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		p := strings.Split(strings.TrimRight(line, ","), ",")
		if len(p) < 3 {
			continue
		}
		ts, err1 := strconv.ParseFloat(p[1], 64)
		v, err2 := strconv.ParseFloat(p[len(p)-1], 64)
		if err1 != nil || err2 != nil {
			continue
		}
		if p[0] == "0" {
			frac := (v - 16) / 219                    // capture time within its second
			if frac > 0.03 && frac < 0.97 && ts > 1 { // away from the black/white wrap, after start-up
				vOff = append(vOff, wrap(ts-frac))
			}
		} else {
			on := v > -20
			if on && !lastA && ts > 1 {
				aOff = append(aOff, wrap(ts)) // click captured at a whole second
			}
			lastA = on
		}
	}
	if len(vOff) < 100 || len(aOff) < 6 {
		t.Fatalf("too little to measure: %d frames, %d clicks", len(vOff), len(aOff))
	}
	mean := func(v []float64) float64 { // circular mean around the first value
		s := 0.0
		for _, x := range v {
			s += wrap(x - v[0])
		}
		return v[0] + s/float64(len(v))
	}
	// the click sits on average 10.7 ms into its 21.3 ms AAC frame, whose timestamp is its start
	errMs := wrap(mean(aOff)+0.0107-mean(vOff)) * 1000
	t.Logf("picture offset %.1f ms (%d frames), sound offset %.1f ms (%d clicks): sound %+.1f ms vs picture",
		mean(vOff)*1000, len(vOff), mean(aOff)*1000, len(aOff), errMs)
	return errMs
}

// The analysis itself, on a stream that is in sync by construction (ffmpeg makes it).
func TestLipSyncAnalysisOnTruth(t *testing.T) {
	if os.Getenv("RAY_FFMPEG") == "" {
		t.Skip("set RAY_FFMPEG=ffmpeg to run")
	}
	path := t.TempDir() + "/truth.ts"
	out, err := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "color=c=black:size=32x18:rate=30,format=yuv420p,geq=lum='16+219*mod(T,1)':cb=128:cr=128,scale=960:540",
		"-f", "lavfi", "-i", "aevalsrc='0.8*sin(2*PI*1000*t)*lt(mod(t,1),0.02)':s=48000:c=stereo",
		"-t", "10", "-c:v", "libx264", "-preset", "ultrafast", "-c:a", "aac", "-f", "mpegts", path).CombinedOutput()
	if err != nil {
		t.Fatalf("%v %s", err, out)
	}
	errMs := lipSyncError(t, path)
	if math.Abs(errMs) > 5 {
		t.Fatalf("the analysis reads %.1f ms on a stream that is in sync", errMs)
	}
}
