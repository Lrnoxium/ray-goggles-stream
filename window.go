// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
)

// WinPlace is where Ray's window was when it was last closed: the normal (not maximised)
// rectangle in screen pixels, and whether it was maximised.
type WinPlace struct {
	X   int  `json:"x"`
	Y   int  `json:"y"`
	W   int  `json:"w"`
	H   int  `json:"h"`
	Max bool `json:"max"`
}

// winLook is what the window frame follows from the settings: the theme (caption colours)
// and the app icon colour (title bar, taskbar and Alt+Tab icon).
type winLook struct {
	Theme string // light/dark/system
	Icon  string // icon colour key
}

// iconPick chooses the image in an .ico file for a size: the smallest one at least that big,
// else the biggest. It returns the image bytes.
func iconPick(ico []byte, size int) []byte {
	if len(ico) < 6 {
		return nil
	}
	n := int(binary.LittleEndian.Uint16(ico[4:]))
	up, upSize, down, downSize := -1, 0, -1, 0
	for i := 0; i < n; i++ {
		e := 6 + 16*i
		if e+16 > len(ico) {
			break
		}
		s := int(ico[e])
		if s == 0 {
			s = 256
		}
		if s >= size && (up < 0 || s < upSize) {
			up, upSize = i, s
		}
		if down < 0 || s > downSize {
			down, downSize = i, s
		}
	}
	pick := up
	if pick < 0 {
		pick = down
	}
	if pick < 0 {
		return nil
	}
	e := 6 + 16*pick
	ln := int(binary.LittleEndian.Uint32(ico[e+8:]))
	off := int(binary.LittleEndian.Uint32(ico[e+12:]))
	if off < 0 || ln <= 0 || off+ln > len(ico) {
		return nil
	}
	return ico[off : off+ln]
}

// panelURL: pages of the control panel stay in the window; anything else opens in the browser.
func panelURL(base, u string) bool {
	if strings.HasPrefix(u, "about:") {
		return true
	}
	if strings.HasPrefix(u, base+"rec/") {
		return false
	}
	return u == strings.TrimSuffix(base, "/") || strings.HasPrefix(u, base)
}

// rayDataDir is %LocalAppData%\Ray: the WebView2 loader, the WebView2 profile and (when the
// exe's folder isn't writable) the license live there.
func rayDataDir() string {
	if d, err := os.UserCacheDir(); err == nil && d != "" {
		return filepath.Join(d, "Ray")
	}
	exe, _ := os.Executable()
	return filepath.Join(filepath.Dir(exe), "RayData")
}
