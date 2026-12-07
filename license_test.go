// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"raywin/internal/lic"
)

func call(t *testing.T, h func(w *httptest.ResponseRecorder), want string) map[string]any {
	t.Helper()
	w := httptest.NewRecorder()
	h(w)
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("bad json %q", w.Body.String())
	}
	if want != "" && m["error"] != want {
		t.Fatalf("got %v, want error %q", m, want)
	}
	return m
}

// Without a license for this computer, nothing streams or records; a valid license file
// unlocks Ray, a license for another computer doesn't.
func TestLicenseGate(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	old := licensePublicKey
	licensePublicKey = pub
	defer func() { licensePublicKey = old; license = licState{} }()
	t.Setenv("RAY_TEST_MACHINE_ID", "gate-test-pc")
	license = licState{}
	loadLicense()
	app := &App{}
	app.hub = &Hub{}
	app.enc = &Encoder{hub: app.hub}
	app.cable = newCable()

	start := func(w *httptest.ResponseRecorder) {
		app.handleStart(w, httptest.NewRequest("POST", "/api/start?mode=cable", nil))
	}
	call(t, start, "license")
	call(t, func(w *httptest.ResponseRecorder) {
		app.handleRecord(w, httptest.NewRequest("POST", "/api/record?arm=1", nil))
	}, "license")

	post := func(body []byte) func(w *httptest.ResponseRecorder) {
		return func(w *httptest.ResponseRecorder) {
			app.handleLicense(w, httptest.NewRequest("POST", "/api/license", strings.NewReader(string(body))))
		}
	}
	other, _, _ := lic.Sign(priv, "Başkası", lic.MachineCode("another-pc"))
	call(t, post(other), "machine")
	call(t, post([]byte("hello")), "format")
	_, otherPriv, _ := ed25519.GenerateKey(rand.Reader)
	forged, _, _ := lic.Sign(otherPriv, "Sahte", lic.MachineCode("gate-test-pc"))
	call(t, post(forged), "signature")
	if license.licensed() {
		t.Fatal("licensed by a bad file")
	}

	good, _, _ := lic.Sign(priv, "Ahmet Yılmaz", lic.MachineCode("gate-test-pc"))
	if m := call(t, post(good), ""); m["ok"] != true || m["name"] != "Ahmet Yılmaz" {
		t.Fatalf("good license: %v", m)
	}
	if m := call(t, start, ""); m["error"] == "license" {
		t.Fatalf("still locked: %v", m)
	}
	app.cable.Stop()

	// it was saved: a fresh start finds it
	license = licState{}
	loadLicense()
	if !license.licensed() || license.name != "Ahmet Yılmaz" {
		t.Fatalf("not reloaded: %+v", license.status())
	}
}

// Installed from the Microsoft Store: Windows checks the purchase, Ray doesn't ask for a file.
func TestLicenseStorePackage(t *testing.T) {
	defer func() { license = licState{} }()
	t.Setenv("RAY_TEST_PACKAGED", "1")
	t.Setenv("RAY_TEST_MACHINE_ID", "store-pc")
	license = licState{}
	loadLicense()
	if !license.licensed() || license.source != "store" {
		t.Fatalf("store package not licensed: %+v", license.status())
	}
}

// Files an older Ray kept next to raywin.exe are copied into the data folder once.
func TestMoveOldDataFiles(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(filepath.Dir(exe), "raysettings.json")
	if err := os.WriteFile(old, []byte(`{"lang":"az"}`), 0644); err != nil {
		t.Skip("exe folder not writable")
	}
	defer os.Remove(old)
	os.Remove(dataPath("raysettings.json"))
	moveOldDataFiles()
	if b, err := os.ReadFile(dataPath("raysettings.json")); err != nil || string(b) != `{"lang":"az"}` {
		t.Fatalf("not moved: %q %v", b, err)
	}
	os.WriteFile(old, []byte(`{"lang":"tr"}`), 0644)
	moveOldDataFiles() // the data folder's copy wins from now on
	if b, _ := os.ReadFile(dataPath("raysettings.json")); string(b) != `{"lang":"az"}` {
		t.Fatalf("overwritten: %q", b)
	}
	os.Remove(dataPath("raysettings.json"))
}
