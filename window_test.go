// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"bytes"
	"image/png"
	"os"
	"testing"
	"time"
)

func TestWindowIcons(t *testing.T) {
	for _, c := range []string{"blue", "cyan", "green", "purple", "pink", "orange", "red"} {
		ico, err := os.ReadFile("res/icons/" + c + ".ico")
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct{ want, got int }{{16, 16}, {20, 20}, {24, 24}, {30, 32}, {32, 32}, {48, 48}, {72, 96}, {256, 256}, {400, 256}} {
			img := iconPick(ico, tc.want)
			cfg, err := png.DecodeConfig(bytes.NewReader(img))
			if err != nil {
				t.Fatalf("%s %d: %v", c, tc.want, err)
			}
			if cfg.Width != tc.got || cfg.Height != tc.got {
				t.Errorf("%s: asked %d, got %dx%d, want %d", c, tc.want, cfg.Width, cfg.Height, tc.got)
			}
		}
	}
	if iconPick([]byte{0, 0, 1}, 32) != nil {
		t.Error("short file should give nothing")
	}
}

func TestPanelURL(t *testing.T) {
	base := "http://127.0.0.1:7777/"
	for u, want := range map[string]bool{
		"http://127.0.0.1:7777/":              true,
		"http://127.0.0.1:7777":               true,
		"http://127.0.0.1:7777/?x=1":          true,
		"about:blank":                         true,
		"http://127.0.0.1:7777/rec/a.mp4":     false,
		"https://www.dji.com/downloads":       false,
		"http://127.0.0.1:77770/":             false,
		"http://127.0.0.1:7777.evil.example/": false,
	} {
		if got := panelURL(base, u); got != want {
			t.Errorf("panelURL(%q) = %v, want %v", u, got, want)
		}
	}
}

// Closing the window quits Ray through shutdown: with nothing running it must be quick.
func TestShutdownIdle(t *testing.T) {
	app := &App{}
	app.hub = &Hub{}
	app.enc = &Encoder{hub: app.hub}
	app.cable = newCable()
	start := time.Now()
	app.shutdown()
	if d := time.Since(start); d > time.Second {
		t.Fatalf("idle shutdown took %v", d)
	}
}
