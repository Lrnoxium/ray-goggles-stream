// SPDX-License-Identifier: GPL-3.0-only

// Package lic is Ray PC's license file: the buyer's name and the code of the one computer it
// is for, signed with the seller's Ed25519 key. Ray checks the signature with the public key
// below; only the seller's license tool, which holds the private key, can make license files.
package lic

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

// Product is written into every license, so a license for another product doesn't open Ray PC.
const Product = "ray-pc"

// publicKey is the seller's key (the private half is ray-ozel-anahtar.key, only with the seller).
const publicKey = "D6cneOKahC2lquOjRrLKUZlb2kl1YETIapK8H57xqbA="

const header = "RAY-PC-LISANS 1"

// PublicKey returns the seller's public key.
func PublicKey() ed25519.PublicKey {
	k, err := base64.StdEncoding.DecodeString(publicKey)
	if err != nil || len(k) != ed25519.PublicKeySize {
		panic("lic: bad public key")
	}
	return ed25519.PublicKey(k)
}

// License is what a license file says.
type License struct {
	Product string `json:"p"`
	Name    string `json:"n"`  // buyer
	Machine string `json:"m"`  // machine code, XXXX-XXXX-XXXX-XXXX
	Issued  int64  `json:"t"`  // unix seconds
	ID      string `json:"id"` // random license number
}

var (
	ErrFormat    = errors.New("not a Ray license file")
	ErrSignature = errors.New("license signature is not valid")
	ErrProduct   = errors.New("license is for another product")
	ErrMachine   = errors.New("license is for another computer")
)

// ---- machine code -------------------------------------------------------------------------

// Crockford's base32: no I, L, O, U, so codes read out or typed by hand survive.
const alphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// MachineCode turns the computer's own ID (Windows' MachineGuid) into the code the buyer sends
// to the seller: 15 characters from a hash of the ID plus a check character, in groups of 4.
func MachineCode(machineID string) string {
	sum := sha256.Sum256([]byte("ray-pc machine|" + strings.ToLower(strings.TrimSpace(machineID))))
	var b strings.Builder
	acc, bits := uint32(0), 0
	i := 0
	for b.Len() < 15 {
		for bits < 5 {
			acc = acc<<8 | uint32(sum[i])
			i++
			bits += 8
		}
		bits -= 5
		b.WriteByte(alphabet[(acc>>bits)&31])
	}
	data := b.String()
	return group(data + string(checkChar(data)))
}

func checkChar(data string) byte {
	s := sha256.Sum256([]byte("ray-pc check|" + data))
	return alphabet[s[0]&31]
}

func group(s string) string {
	var parts []string
	for len(s) > 4 {
		parts = append(parts, s[:4])
		s = s[4:]
	}
	return strings.Join(append(parts, s), "-")
}

// NormalizeCode reads a machine code as typed or pasted (any case, spaces, dashes, O for 0,
// I or L for 1). It returns the canonical form, or false when it is mistyped.
func NormalizeCode(s string) (string, bool) {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		switch {
		case r == '-' || r == ' ' || r == '\t' || r == '_' || r == '.':
			continue
		case r == 'O':
			r = '0'
		case r == 'I' || r == 'L':
			r = '1'
		}
		if r >= utf8.RuneSelf || strings.IndexRune(alphabet, r) < 0 {
			return "", false
		}
		b.WriteRune(r)
	}
	c := b.String()
	if len(c) != 16 || checkChar(c[:15]) != c[15] {
		return "", false
	}
	return group(c), true
}

// ---- license file -------------------------------------------------------------------------

// Sign makes a license file. The name and code lines are for people; Ray reads "veri".
func Sign(priv ed25519.PrivateKey, name, machineCode string) ([]byte, License, error) {
	code, ok := NormalizeCode(machineCode)
	if !ok {
		return nil, License{}, errors.New("machine code is mistyped")
	}
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return nil, License{}, errors.New("buyer name is empty")
	}
	id := make([]byte, 6)
	if _, err := rand.Read(id); err != nil {
		return nil, License{}, err
	}
	l := License{Product: Product, Name: name, Machine: code, Issued: time.Now().Unix(), ID: strings.ToUpper(hex.EncodeToString(id))}
	payload, err := json.Marshal(l)
	if err != nil {
		return nil, License{}, err
	}
	sig := ed25519.Sign(priv, payload)
	var f bytes.Buffer
	f.WriteString(header + "\r\n")
	f.WriteString("# Lisans sahibi / Licensed to: " + name + "\r\n")
	f.WriteString("# Makine kodu / Machine code: " + code + "\r\n")
	f.WriteString("# Lisans no / License no: " + l.ID + "\r\n")
	f.WriteString("veri: " + base64.RawURLEncoding.EncodeToString(payload) + "\r\n")
	f.WriteString("imza: " + base64.RawURLEncoding.EncodeToString(sig) + "\r\n")
	return f.Bytes(), l, nil
}

// Parse checks a license file's signature and product. It doesn't look at the machine.
func Parse(pub ed25519.PublicKey, data []byte) (License, error) {
	data = bytes.TrimPrefix(data, []byte("\xEF\xBB\xBF"))
	if len(data) > 16<<10 {
		return License{}, ErrFormat
	}
	var payloadB64, sigB64 string
	seenHeader := false
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == header:
			seenHeader = true
		case strings.HasPrefix(line, "veri:"):
			payloadB64 = strings.TrimSpace(line[len("veri:"):])
		case strings.HasPrefix(line, "imza:"):
			sigB64 = strings.TrimSpace(line[len("imza:"):])
		}
	}
	if !seenHeader || payloadB64 == "" || sigB64 == "" {
		return License{}, ErrFormat
	}
	payload, err1 := base64.RawURLEncoding.DecodeString(payloadB64)
	sig, err2 := base64.RawURLEncoding.DecodeString(sigB64)
	if err1 != nil || err2 != nil || len(sig) != ed25519.SignatureSize {
		return License{}, ErrSignature
	}
	if !ed25519.Verify(pub, payload, sig) {
		return License{}, ErrSignature
	}
	var l License
	if err := json.Unmarshal(payload, &l); err != nil {
		return License{}, ErrFormat
	}
	if l.Product != Product {
		return l, ErrProduct
	}
	return l, nil
}

// Check is Parse plus: the license must be for this computer's machine code.
func Check(pub ed25519.PublicKey, data []byte, machineCode string) (License, error) {
	l, err := Parse(pub, data)
	if err != nil {
		return l, err
	}
	if l.Machine != machineCode {
		return l, ErrMachine
	}
	return l, nil
}

// LoadPrivateKey reads the seller's ray-ozel-anahtar.key.
func LoadPrivateKey(data []byte) (ed25519.PrivateKey, error) {
	lines := strings.Fields(string(bytes.TrimPrefix(data, []byte("\xEF\xBB\xBF"))))
	if len(lines) < 3 || lines[0] != "RAY-PC-OZEL-ANAHTAR" || lines[1] != "1" {
		return nil, errors.New("not a Ray private key file")
	}
	seed, err := base64.StdEncoding.DecodeString(lines[2])
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("private key file is damaged")
	}
	return ed25519.NewKeyFromSeed(seed), nil
}
