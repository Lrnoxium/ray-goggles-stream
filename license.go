// SPDX-License-Identifier: GPL-3.0-only
package main

// Ray PC runs only with a license file made for this computer (see internal/lic). Without one
// the panel shows the machine code to send to the seller and a button to load the file.

import (
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"raywin/internal/lic"
)

var licensePublicKey = lic.PublicKey()

const licenseFile = "ray.lisans"

type licState struct {
	mu      sync.Mutex
	ok      bool
	source  string // "store" (Microsoft Store purchase) or "file" (ray.lisans)
	name    string
	id      string
	machine string // this computer's code; empty when it couldn't be read
	err     string // "noid" when the machine code couldn't be read
}

var license licState

func (s *licState) licensed() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.ok }

func (s *licState) status() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return map[string]any{"ok": s.ok, "source": s.source, "name": s.name, "id": s.id, "machine": s.machine, "error": s.err}
}

// licenseDirs: Ray's data folder (%LocalAppData%\Ray), then the folder of raywin.exe, where a
// buyer may simply drop the .lisans file. New licenses are saved in the data folder.
func licenseDirs() []string {
	dirs := []string{rayDataDir()}
	if exe, err := os.Executable(); err == nil {
		dirs = append(dirs, filepath.Dir(exe))
	}
	return dirs
}

// licenseCandidates: ray.lisans first, then any other .lisans file put in those folders.
func licenseCandidates() []string {
	var out []string
	dirs := licenseDirs()
	for _, d := range dirs {
		out = append(out, filepath.Join(d, licenseFile))
	}
	for _, d := range dirs {
		m, _ := filepath.Glob(filepath.Join(d, "*.lisans"))
		for _, p := range m {
			if filepath.Base(p) != licenseFile {
				out = append(out, p)
			}
		}
	}
	return out
}

func loadLicense() {
	license.mu.Lock()
	defer license.mu.Unlock()
	if isPackaged() { // installed from the Microsoft Store: Windows checks the purchase
		license.ok, license.source = true, "store"
		log.Printf("license: Microsoft Store")
		return
	}
	id, err := machineID()
	if err != nil {
		log.Printf("license: machine code unavailable: %v", err)
		license.ok, license.err = false, "noid"
		return
	}
	license.machine = lic.MachineCode(id)
	for _, p := range licenseCandidates() {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		l, err := lic.Check(licensePublicKey, data, license.machine)
		if err != nil {
			log.Printf("license: %s: %v", filepath.Base(p), err)
			continue
		}
		license.ok, license.source, license.name, license.id = true, "file", l.Name, l.ID
		log.Printf("license: %s, no %s (%s)", l.Name, l.ID, filepath.Base(p))
		return
	}
	log.Printf("license: none for machine code %s", license.machine)
}

func saveLicense(data []byte) error {
	return os.WriteFile(dataPath(licenseFile), data, 0644)
}

func licenseErrCode(err error) string {
	switch {
	case errors.Is(err, lic.ErrMachine):
		return "machine"
	case errors.Is(err, lic.ErrSignature):
		return "signature"
	default:
		return "format"
	}
}

// handleLicense takes a license file the user chose or dropped on the window (POST body).
func (a *App) handleLicense(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, license.status())
		return
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, 32<<10))
	if err != nil {
		writeJSON(w, map[string]any{"ok": false, "error": "format"})
		return
	}
	license.mu.Lock()
	code := license.machine
	license.mu.Unlock()
	if code == "" {
		writeJSON(w, map[string]any{"ok": false, "error": "noid"})
		return
	}
	l, err := lic.Check(licensePublicKey, data, code)
	if err != nil {
		log.Printf("license: rejected: %v", err)
		writeJSON(w, map[string]any{"ok": false, "error": licenseErrCode(err)})
		return
	}
	if err := saveLicense(data); err != nil {
		log.Printf("license: save failed: %v", err)
		writeJSON(w, map[string]any{"ok": false, "error": "save"})
		return
	}
	license.mu.Lock()
	license.ok, license.source, license.name, license.id, license.err = true, "file", l.Name, l.ID, ""
	license.mu.Unlock()
	log.Printf("license: activated for %s, no %s", l.Name, l.ID)
	writeJSON(w, map[string]any{"ok": true, "name": l.Name})
}

// needLicense answers a start/record request when Ray isn't licensed.
func needLicense(w http.ResponseWriter) bool {
	if license.licensed() {
		return false
	}
	writeJSON(w, map[string]any{"ok": false, "error": "license"})
	return true
}
