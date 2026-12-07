//go:build !windows

// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"errors"
	"os"
)

// RAY_TEST_WINVOL=40 pretends the Windows level is 40% (development only)
func windowsVolumePlatform() (int, bool, bool) {
	if v := os.Getenv("RAY_TEST_WINVOL"); v != "" {
		return atoiDefault(v, 0), false, true
	}
	return 0, false, false
}

func openLoopbackPlatform() (loopback, error) {
	return nil, errors.New("system audio capture is only available on Windows")
}
