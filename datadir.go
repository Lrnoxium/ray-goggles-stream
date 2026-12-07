// SPDX-License-Identifier: GPL-3.0-only
package main

// Ray keeps its own files — settings, connection history, license and log — in
// %LocalAppData%\Ray. The Microsoft Store installs Ray in a read-only folder; the zip versions up
// to 1.0.0 kept these files next to raywin.exe, and they are copied over once.

import (
	"os"
	"path/filepath"
)

// dataPath is the full path of one of Ray's own files.
func dataPath(name string) string {
	d := rayDataDir()
	os.MkdirAll(d, 0755)
	return filepath.Join(d, name)
}

var oldDataFiles = []string{"raysettings.json", "rayhistory.json", licenseFile}

// moveOldDataFiles copies files an older Ray wrote next to raywin.exe into the data folder,
// unless the data folder already has them. The old copies stay where they are.
func moveOldDataFiles() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	old := filepath.Dir(exe)
	if filepath.Clean(old) == filepath.Clean(rayDataDir()) {
		return
	}
	for _, n := range oldDataFiles {
		dst := dataPath(n)
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		if b, err := os.ReadFile(filepath.Join(old, n)); err == nil {
			os.WriteFile(dst, b, 0644)
		}
	}
}
