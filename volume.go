// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"encoding/binary"
	"math"
	"sync"
	"time"
)

// Windows loopback capture hears the mix before the Windows volume and mute are applied, so
// turning Windows down didn't change the goggles. Ray applies the level itself: its own volume
// and mute, times (optionally) the Windows master volume — like the phone, whose volume keys
// set the level in the goggles.

type volumeState struct {
	mu     sync.Mutex
	pct    int  // Ray's own level, 0..100
	muted  bool // Ray's mute
	follow bool // also follow the Windows master volume and mute
}

var vol = &volumeState{pct: 100, follow: true}

func (v *volumeState) set(pct int, muted, follow bool) {
	v.mu.Lock()
	v.pct, v.muted, v.follow = max(0, min(100, pct)), muted, follow
	v.mu.Unlock()
}

func (v *volumeState) get() (int, bool, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.pct, v.muted, v.follow
}

// rayGain maps the slider to an amplitude: squared, so 50% sounds about half as loud
// (≈ -12 dB, close to what Windows does at 50%).
func rayGain(pct int, muted bool) float64 {
	if muted || pct <= 0 {
		return 0
	}
	x := float64(pct) / 100
	return x * x
}

// windowsGain turns the Windows master level (in dB) and mute into an amplitude.
func windowsGain(db float32, scalar float32, muted, haveDB bool) float64 {
	if muted {
		return 0
	}
	if haveDB {
		if db <= -96 {
			return 0
		}
		return math.Pow(10, float64(db)/20)
	}
	return float64(scalar) * float64(scalar)
}

// applyGain scales raw PCM in place, ramping from g0 to g1 across the buffer so a change of level
// never clicks. Formats are the ones the Windows mix uses.
func applyGain(b []byte, format string, channels int, g0, g1 float64) {
	if g0 == 1 && g1 == 1 {
		return
	}
	size := map[string]int{"f32le": 4, "f64le": 8, "s16le": 2, "s24le": 3, "s32le": 4}[format]
	if size == 0 || channels <= 0 {
		return
	}
	frame := size * channels
	frames := len(b) / frame
	if frames == 0 {
		return
	}
	for i := 0; i < frames; i++ {
		g := g0 + (g1-g0)*float64(i+1)/float64(frames)
		for c := 0; c < channels; c++ {
			p := b[i*frame+c*size:]
			switch format {
			case "f32le":
				x := math.Float32frombits(binary.LittleEndian.Uint32(p))
				binary.LittleEndian.PutUint32(p, math.Float32bits(float32(float64(x)*g)))
			case "f64le":
				x := math.Float64frombits(binary.LittleEndian.Uint64(p))
				binary.LittleEndian.PutUint64(p, math.Float64bits(x*g))
			case "s16le":
				x := int16(binary.LittleEndian.Uint16(p))
				binary.LittleEndian.PutUint16(p, uint16(int16(math.Round(float64(x)*g))))
			case "s24le":
				x := int32(uint32(p[0])|uint32(p[1])<<8|uint32(p[2])<<16) << 8 >> 8
				y := int32(math.Round(float64(x) * g))
				p[0], p[1], p[2] = byte(y), byte(y>>8), byte(y>>16)
			case "s32le":
				x := int32(binary.LittleEndian.Uint32(p))
				binary.LittleEndian.PutUint32(p, uint32(int32(math.Round(float64(x)*g))))
			}
		}
	}
}

// Windows level for the panel, read at most once a second.
var winVolCache struct {
	mu    sync.Mutex
	at    time.Time
	pct   int
	muted bool
	ok    bool
}

func windowsVolumeCached() (int, bool, bool) {
	winVolCache.mu.Lock()
	defer winVolCache.mu.Unlock()
	if time.Since(winVolCache.at) > time.Second {
		winVolCache.pct, winVolCache.muted, winVolCache.ok = windowsVolume()
		winVolCache.at = time.Now()
	}
	return winVolCache.pct, winVolCache.muted, winVolCache.ok
}
