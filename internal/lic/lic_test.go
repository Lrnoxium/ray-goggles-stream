// SPDX-License-Identifier: GPL-3.0-only
package lic

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func TestPublicKey(t *testing.T) { _ = PublicKey() }

func TestMachineCode(t *testing.T) {
	a := MachineCode("4c4c4544-0042-3510-8051-b4c04f4d3632")
	if a != MachineCode(" 4C4C4544-0042-3510-8051-B4C04F4D3632 ") {
		t.Error("case or spaces changed the code")
	}
	if a == MachineCode("4c4c4544-0042-3510-8051-b4c04f4d3633") {
		t.Error("different machines, same code")
	}
	if len(a) != 19 || strings.Count(a, "-") != 3 {
		t.Errorf("shape: %q", a)
	}
	if c, ok := NormalizeCode(a); !ok || c != a {
		t.Errorf("own code doesn't read back: %q %v", c, ok)
	}
	sloppy := strings.ToLower(strings.ReplaceAll(a, "-", " "))
	if c, ok := NormalizeCode(sloppy); !ok || c != a {
		t.Errorf("typed code %q read as %q %v", sloppy, c, ok)
	}
	// every single mistyped character is caught by the check character (or is invalid)
	raw := strings.ReplaceAll(a, "-", "")
	missed := 0
	for i := 0; i < len(raw); i++ {
		for _, r := range alphabet {
			if byte(r) == raw[i] {
				continue
			}
			bad := raw[:i] + string(r) + raw[i+1:]
			if _, ok := NormalizeCode(bad); ok {
				missed++
			}
		}
	}
	// a 1-in-32 check: ~15 of 496 single typos slip through on average
	if missed > 40 {
		t.Errorf("%d of %d typos accepted", missed, 16*31)
	}
	for _, bad := range []string{"", "ABCD", a + "X", "ÇÇÇÇ-ÇÇÇÇ-ÇÇÇÇ-ÇÇÇÇ", "UUUU-UUUU-UUUU-UUUU"} {
		if _, ok := NormalizeCode(bad); ok {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestSignAndCheck(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	code := MachineCode("machine-1")
	f, l, err := Sign(priv, "  Ahmet   Yılmaz ", strings.ToLower(code))
	if err != nil {
		t.Fatal(err)
	}
	if l.Name != "Ahmet Yılmaz" || l.Machine != code || l.Product != Product || len(l.ID) != 12 {
		t.Fatalf("license: %+v", l)
	}
	got, err := Check(pub, f, code)
	if err != nil || got != l {
		t.Fatalf("check: %+v %v", got, err)
	}
	// Notepad may add a BOM and change line ends
	crlf := append([]byte("\xEF\xBB\xBF"), bytes.ReplaceAll(f, []byte("\r\n"), []byte("\n"))...)
	if _, err := Check(pub, crlf, code); err != nil {
		t.Fatalf("BOM/LF: %v", err)
	}
	if _, err := Check(pub, f, MachineCode("machine-2")); !errors.Is(err, ErrMachine) {
		t.Errorf("other machine: %v", err)
	}
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	if _, err := Check(other, f, code); !errors.Is(err, ErrSignature) {
		t.Errorf("other key: %v", err)
	}
	// editing the human-readable lines changes nothing; editing the data breaks the signature
	edited := bytes.Replace(f, []byte("# Lisans sahibi / Licensed to: Ahmet Yılmaz"), []byte("# Lisans sahibi / Licensed to: Mehmet"), 1)
	if got, err := Check(pub, edited, code); err != nil || got.Name != "Ahmet Yılmaz" {
		t.Errorf("comment edit: %+v %v", got, err)
	}
	lines := strings.Split(string(f), "\r\n")
	for i, ln := range lines {
		if strings.HasPrefix(ln, "veri: ") {
			b := []byte(ln)
			b[len(b)-3] ^= 1
			lines[i] = string(b)
		}
	}
	if _, err := Check(pub, []byte(strings.Join(lines, "\r\n")), code); err == nil {
		t.Error("tampered data accepted")
	}
	for _, junk := range [][]byte{nil, []byte("hello"), []byte(header + "\nveri: x\nimza: y\n"), bytes.Repeat([]byte("a"), 20000)} {
		if _, err := Check(pub, junk, code); err == nil {
			t.Errorf("accepted junk %q", junk[:min(len(junk), 20)])
		}
	}
	if _, _, err := Sign(priv, "Ali", "1234"); err == nil {
		t.Error("signed a mistyped code")
	}
	if _, _, err := Sign(priv, "   ", code); err == nil {
		t.Error("signed without a name")
	}
}

func TestPrivateKeyFile(t *testing.T) {
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	data := []byte("RAY-PC-OZEL-ANAHTAR 1\r\n" + base64.StdEncoding.EncodeToString(priv.Seed()) + "\r\n")
	k, err := LoadPrivateKey(data)
	if err != nil || !k.Equal(priv) {
		t.Fatalf("load: %v", err)
	}
	if _, err := LoadPrivateKey([]byte("nope")); err == nil {
		t.Error("loaded junk")
	}
}
