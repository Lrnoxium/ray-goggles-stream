// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math/rand"
	"os"
	"testing"
	"time"
)

// Vectors produced by upstream Goggles Bridge's Python (testdata/upstream-vectors.json).
type vectors struct {
	Crc []struct {
		Hex   string
		Crc8  int
		Crc16 int
	}
	Control []string
	Video   []struct {
		Frame     string
		Ts        int64
		WireSha   string `json:"wire_sha"`
		WireLen   int    `json:"wire_len"`
		Head      string
		NextChunk uint32 `json:"next_chunk"`
	}
	Stream struct {
		Blob      string
		Packets   []string
		Discarded int
	}
	Session struct {
		Steps    [][2]json.RawMessage
		State    string
		Model    string
		Identity string
		NextSeq  int `json:"next_seq"`
	}
}

func loadVectors(t *testing.T) vectors {
	b, err := os.ReadFile("testdata/upstream-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v vectors
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func unhex(t *testing.T, s string) []byte {
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestCRCMatchesUpstream(t *testing.T) {
	for _, c := range loadVectors(t).Crc {
		d := unhex(t, c.Hex)
		if int(crc8(d)) != c.Crc8 || int(crc16(d)) != c.Crc16 {
			t.Fatalf("crc(%s) = %02x/%04x, want %02x/%04x", c.Hex, crc8(d), crc16(d), c.Crc8, c.Crc16)
		}
	}
}

func TestControlPacketsMatchUpstream(t *testing.T) {
	v := loadVectors(t)
	got := []*v1Packet{heartbeatPacket(0), heartbeatPacket(65535), deviceInfoPacket(7), simModePacket(300)}
	for i, p := range got {
		if h := hex.EncodeToString(p.serialize()); h != v.Control[i] {
			t.Fatalf("control %d = %s, want %s", i, h, v.Control[i])
		}
		back, err := parseV1(p.serialize())
		if err != nil || hex.EncodeToString(back.serialize()) != v.Control[i] {
			t.Fatalf("round trip %d: %v", i, err)
		}
	}
}

func TestVideoPacketsMatchUpstream(t *testing.T) {
	defer func(f func() int64) { nowMs = f }(nowMs)
	for _, c := range loadVectors(t).Video {
		frame := unhex(t, c.Frame)
		nowMs = func() int64 { return c.Ts }
		seq := 100
		z := &pcPacketizer{chunkID: 4294967290}
		wire := z.packetize(frame, func() int { seq++; return seq - 1 })
		sum := sha256.Sum256(wire)
		if len(wire) != c.WireLen || hex.EncodeToString(sum[:]) != c.WireSha {
			t.Fatalf("frame %d bytes: wire %d bytes %x, want %d %s (head %s vs %x)",
				len(frame), len(wire), sum, c.WireLen, c.WireSha, c.Head, wire[:min(80, len(wire))])
		}
		if z.chunkID != c.NextChunk {
			t.Fatalf("next chunk %d, want %d", z.chunkID, c.NextChunk)
		}
	}
}

func TestV1StreamMatchesUpstream(t *testing.T) {
	v := loadVectors(t)
	blob := unhex(t, v.Stream.Blob)
	s := &v1Stream{}
	var got []string
	for i := 0; i < len(blob); i += 5 {
		for _, p := range s.feed(blob[i:min(i+5, len(blob))]) {
			got = append(got, hex.EncodeToString(p.serialize()))
		}
	}
	if len(got) != len(v.Stream.Packets) || s.discarded != v.Stream.Discarded {
		t.Fatalf("got %d packets/%d discarded, want %d/%d", len(got), s.discarded, len(v.Stream.Packets), v.Stream.Discarded)
	}
	for i := range got {
		if got[i] != v.Stream.Packets[i] {
			t.Fatalf("packet %d = %s, want %s", i, got[i], v.Stream.Packets[i])
		}
	}
}

func reply(q *v1Packet, payload []byte) *v1Packet {
	return &v1Packet{q.cmdSet, q.cmdID, q.receiverType, q.receiverID, q.senderType, q.senderID, 1, 0, q.seq, payload}
}

func TestSessionMatchesUpstream(t *testing.T) {
	v := loadVectors(t)
	var want [][]string
	for _, st := range v.Session.Steps {
		var pk []string
		json.Unmarshal(st[1], &pk)
		want = append(want, pk)
	}
	hexes := func(ps []*v1Packet) []string {
		var o []string
		for _, p := range ps {
			o = append(o, hex.EncodeToString(p.serialize()))
		}
		return o
	}
	check := func(i int, ps []*v1Packet, err error) {
		if err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
		if g := hexes(ps); len(g) != len(want[i]) || (len(g) > 0 && g[0] != want[i][0]) {
			t.Fatalf("step %d = %v, want %v", i, g, want[i])
		}
	}
	s := newControlSession()
	t0 := time.Now()
	p, err := s.poll(t0)
	check(0, p, err)
	r, err := s.receive(reply(p[0], []byte{0}), t0.Add(10*time.Millisecond))
	check(1, r, err)
	ident := append([]byte{0}, []byte("E3T ZV900 AC 2026-11-01\x00\x00")...)
	r2, err := s.receive(reply(r[0], ident), t0.Add(20*time.Millisecond))
	check(2, r2, err)
	r3, err := s.receive(reply(r2[0], []byte{0}), t0.Add(30*time.Millisecond))
	check(3, r3, err)
	p2, err := s.poll(t0.Add(600 * time.Millisecond))
	check(4, p2, err)
	if s.state != stReady || s.model != v.Session.Model || s.identity != v.Session.Identity {
		t.Fatalf("state %d model %q identity %q", s.state, s.model, s.identity)
	}
	if n := s.reserveSeq(); n != v.Session.NextSeq {
		t.Fatalf("next seq %d, want %d", n, v.Session.NextSeq)
	}
}

func TestSessionOutsideVirtualFlight(t *testing.T) {
	s := newControlSession()
	t0 := time.Now()
	p, _ := s.poll(t0)
	r, _ := s.receive(reply(p[0], []byte{0}), t0)
	ident := append([]byte{0}, []byte("E3T ZV900 AC")...)
	r2, _ := s.receive(reply(r[0], ident), t0)
	if len(r2) != 1 || r2[0].command() != cmdSimMode {
		t.Fatal("expected simulator mode request")
	}
	var err error
	for ms := 0; ms <= 3000 && err == nil; ms += 100 {
		now := t0.Add(time.Duration(ms) * time.Millisecond)
		var out []*v1Packet
		out, err = s.poll(now)
		for _, q := range out { // the goggles keep answering heartbeats, never simulator mode
			if q.command() == cmdHeartbeat {
				s.receive(reply(q, []byte{0}), now)
			}
		}
	}
	if l, ok := err.(*sessionLost); !ok || l.code != "vf" {
		t.Fatalf("want a Virtual Flight hint, got %v", err)
	}
}

func TestAviReaderMatchesUpstream(t *testing.T) {
	data, err := os.ReadFile("testdata/x264.avi")
	if err != nil {
		t.Fatal(err)
	}
	var want []struct {
		Sha string
		Len int
		Idr bool
	}
	b, _ := os.ReadFile("testdata/x264-avi-frames.json")
	json.Unmarshal(b, &want)
	r := &aviReader{}
	rnd := rand.New(rand.NewSource(1))
	var frames [][]byte
	for i := 0; i < len(data); {
		n := 1 + rnd.Intn(7000)
		f, err := r.feed(data[i:min(i+n, len(data))])
		if err != nil {
			t.Fatal(err)
		}
		frames = append(frames, f...)
		i += n
	}
	if len(frames) != len(want) {
		t.Fatalf("%d frames, want %d", len(frames), len(want))
	}
	for i, f := range frames {
		sum := sha256.Sum256(f)
		if hex.EncodeToString(sum[:]) != want[i].Sha || isIDR(f) != want[i].Idr {
			t.Fatalf("frame %d differs (len %d vs %d, idr %v vs %v)", i, len(f), want[i].Len, isIDR(f), want[i].Idr)
		}
	}
}
