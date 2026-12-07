// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"encoding/json"
	"os"
	"sync"
)

// HistEntry is one successful connection (device, start time in ms, duration in seconds).
type HistEntry struct {
	Device string `json:"device"`
	Start  int64  `json:"start"`
	Dur    int64  `json:"dur"`
	Kind   string `json:"kind,omitempty"` // "cable" for the USB route
}

var histMu sync.Mutex

func histPath() string { return dataPath("rayhistory.json") }

func loadHistory() []HistEntry {
	var h []HistEntry
	if b, err := os.ReadFile(histPath()); err == nil {
		json.Unmarshal(b, &h)
	}
	return h
}

func addHistory(e HistEntry) {
	if e.Dur < 1 {
		return // ignore sub-second blips
	}
	histMu.Lock()
	defer histMu.Unlock()
	h := loadHistory()
	h = append([]HistEntry{e}, h...)
	if len(h) > 12 {
		h = h[:12]
	}
	if b, err := json.MarshalIndent(h, "", "  "); err == nil {
		os.WriteFile(histPath(), b, 0644)
	}
}
