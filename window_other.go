//go:build !(windows && amd64)

// SPDX-License-Identifier: GPL-3.0-only
package main

// Elsewhere (tests, other platforms) there is no app window: the control panel opens in the
// browser as before.

func runWindow(url string, look winLook, place *WinPlace, onEnd func(*WinPlace)) (bool, *WinPlace) {
	return false, place
}

func windowLook(l winLook) {}

func focusExistingWindow() bool { return false }
