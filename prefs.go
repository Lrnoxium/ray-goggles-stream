// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"encoding/json"
	"os"
	"sync"
)

// Prefs are the user settings, saved next to the exe so they persist between runs.
type Prefs struct {
	Lang    string    `json:"lang"`    // tr/en/zh/es/az
	Theme   string    `json:"theme"`   // light/dark/system
	Palette string    `json:"palette"` // palette key
	Quality int       `json:"quality"` // 0/1/2
	Audio   bool      `json:"audio"`
	Mode    string    `json:"mode"`   // cable/wifi
	Icon    string    `json:"icon"`   // app icon colour (window, taskbar)
	Device  string    `json:"device"` // preferred Wi-Fi goggles; empty = first found
	Seen    []string  `json:"seen"`   // goggles seen over Wi-Fi, newest first
	Volume  int       `json:"volume"` // sound panel: Ray's level 0..100
	Muted   bool      `json:"muted"`
	Follow  bool      `json:"followWindows"`    // also follow the Windows volume and mute
	Window  *WinPlace `json:"window,omitempty"` // where the app window was last
}

var prefsMu sync.Mutex

func prefsPath() string { return dataPath("raysettings.json") }

func loadPrefs() Prefs {
	p := Prefs{Lang: "tr", Theme: "dark", Palette: "blue", Quality: 2, Audio: true, Mode: "cable", Volume: 100, Follow: true} // sound on by default, like the phone
	if b, err := os.ReadFile(prefsPath()); err == nil {
		json.Unmarshal(b, &p)
	}
	if p.Quality < 0 || p.Quality > 2 {
		p.Quality = 2
	}
	if p.Lang == "" {
		p.Lang = "tr"
	}
	if p.Theme == "" {
		p.Theme = "dark"
	}
	if p.Icon == "" {
		p.Icon = "blue"
	}
	if p.Mode != "wifi" {
		p.Mode = "cable"
	}
	if p.Palette == "" {
		p.Palette = "blue"
	}
	return p
}

func savePrefs(p Prefs) {
	prefsMu.Lock()
	defer prefsMu.Unlock()
	if b, err := json.MarshalIndent(p, "", "  "); err == nil {
		os.WriteFile(prefsPath(), b, 0644)
	}
}
