// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"os"
	"testing"
)

// Tests keep Ray's data folder (settings, history, license, log) in a temporary place.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "raytest-data")
	if err != nil {
		panic(err)
	}
	os.Setenv("XDG_CACHE_HOME", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
