// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// Recordings are written by the Encoder (a copy of the streamed H.264, no second capture).

func recordingsDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		home = "."
	}
	d := filepath.Join(home, "Videos", "Ray")
	os.MkdirAll(d, 0755)
	return d
}

type recInfo struct {
	Name string  `json:"name"`
	Ms   int64   `json:"ms"`
	MB   float64 `json:"mb"`
}

// recordingDetails is listRecordings with date and size, for the recordings page.
func recordingDetails() []recInfo {
	out := []recInfo{}
	for _, n := range listRecordings() {
		if info, err := os.Stat(filepath.Join(recordingsDir(), n)); err == nil {
			out = append(out, recInfo{n, info.ModTime().UnixMilli(), float64(info.Size()) / (1024 * 1024)})
		}
	}
	return out
}

// recordingPath resolves a file name from the UI to a recording, refusing anything else.
func recordingPath(name string) (string, bool) {
	if name == "" || name != filepath.Base(name) || filepath.Ext(name) != ".mp4" {
		return "", false
	}
	p := filepath.Join(recordingsDir(), name)
	if _, err := os.Stat(p); err != nil {
		return "", false
	}
	return p, true
}

func openRecording(p string)   { _ = exec.Command("explorer", p).Start() }
func revealRecording(p string) { _ = exec.Command("explorer", "/select,", p).Start() }

// listRecordings returns the MP4s in the recordings folder, newest first.
func listRecordings() []string {
	ents, err := os.ReadDir(recordingsDir())
	if err != nil {
		return nil
	}
	type f struct {
		name string
		mod  time.Time
	}
	var fs []f
	for _, e := range ents {
		if e.IsDir() || filepath.Ext(e.Name()) != ".mp4" {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		fs = append(fs, f{e.Name(), info.ModTime()})
	}
	for i := 1; i < len(fs); i++ {
		for j := i; j > 0 && fs[j].mod.After(fs[j-1].mod); j-- {
			fs[j], fs[j-1] = fs[j-1], fs[j]
		}
	}
	out := []string{}
	for _, x := range fs {
		out = append(out, x.name)
	}
	return out
}

func openRecordingsFolder() { _ = exec.Command("explorer", recordingsDir()).Start() }

// ffmpegPath returns the bundled ffmpeg.exe next to our own executable.
func ffmpegPath() string {
	if p := os.Getenv("RAY_FFMPEG"); p != "" { // test hook only
		return p
	}
	if exe, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(exe), "ffmpeg.exe")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "ffmpeg.exe"
}
