// SPDX-License-Identifier: GPL-3.0-only
// Control handshake ported from Goggles Bridge (goggles_bridge/session.py, GPL-3.0) via Session.kt.
package main

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// sessionLost: control replies timed out; the connection can be retried.
type sessionLost struct{ code, msg string }

func (e *sessionLost) Error() string { return e.msg }

// sessionError: the goggles refused (unsupported model, rejected request); retrying won't help.
type sessionError struct{ code, msg string }

func (e *sessionError) Error() string { return e.msg }

var gogglesModels = []struct{ code, name string }{{"ZV900", "DJI Goggles 2"}, {"ZV901", "DJI Goggles Integra"}}

const (
	stNew = iota
	stHeartbeat
	stIdentity
	stSimulator
	stReady
	stFailed
)

type pendingReq struct {
	p        *v1Packet
	sentAt   time.Time
	attempts int
}

// controlSession: heartbeat -> identity -> simulator mode -> ready. Not thread-safe.
type controlSession struct {
	state      int
	identity   string
	model      string
	next       int
	pending    map[int]*pendingReq
	startedAt  time.Time
	unanswered int // -1 until the goggles answer a heartbeat
	nextBeat   time.Time
}

func newControlSession() *controlSession {
	return &controlSession{pending: map[int]*pendingReq{}, unanswered: -1}
}

var errSessionFailed = errors.New("session failed; reconnect")

// reserveSeq shares the V1 counter with video without reusing sequences of pending requests.
func (s *controlSession) reserveSeq() int {
	for i := 0; i < 65536; i++ {
		q := s.next
		s.next = (s.next + 1) & 0xFFFF
		if _, busy := s.pending[q]; !busy {
			return q
		}
	}
	return s.next
}

func (s *controlSession) request(f func(int) *v1Packet, now time.Time) *v1Packet {
	p := f(s.reserveSeq())
	s.pending[p.seq] = &pendingReq{p, now, 1}
	return p
}

func (s *controlSession) lost(code, msg string) error {
	s.state = stFailed
	s.pending = map[int]*pendingReq{}
	return &sessionLost{code, msg}
}

func (s *controlSession) fail(code, msg string) error {
	s.state = stFailed
	s.pending = map[int]*pendingReq{}
	return &sessionError{code, msg}
}

// poll returns the requests due now.
func (s *controlSession) poll(now time.Time) ([]*v1Packet, error) {
	if s.state == stFailed {
		return nil, errSessionFailed
	}
	if s.state == stNew {
		s.startedAt = now
		s.nextBeat = now
		s.state = stHeartbeat
	}
	if s.state != stReady && now.Sub(s.startedAt) >= 4*time.Second {
		if s.state == stSimulator {
			return nil, s.lost("vf", "the goggles answered but ignored simulator mode: open More > DJI Virtual Flight")
		}
		return nil, s.lost("handshake", "control handshake timed out")
	}
	var out []*v1Packet
	for seq, it := range s.pending {
		if now.Sub(it.sentAt) < 500*time.Millisecond {
			continue
		}
		switch {
		case it.p.command() == cmdHeartbeat:
			delete(s.pending, seq) // the next heartbeat replaces this expired request
			if s.unanswered >= 0 {
				s.unanswered++
				if s.unanswered >= 3 {
					return nil, s.lost("heartbeat", "three consecutive heartbeats got no reply")
				}
			}
		case it.attempts >= 3:
			if it.p.command() == cmdSimMode {
				// heartbeat and identity still answer outside Virtual Flight, simulator mode doesn't
				return nil, s.lost("vf", "the goggles answered but ignored simulator mode: open More > DJI Virtual Flight")
			}
			return nil, s.lost("handshake", "control request got no reply after three attempts")
		default:
			it.attempts++
			it.sentAt = now
			out = append(out, it.p)
		}
	}
	if !now.Before(s.nextBeat) {
		out = append(out, s.request(heartbeatPacket, now))
		s.nextBeat = now.Add(500 * time.Millisecond)
	}
	return out, nil
}

// receive accepts a CRC-validated packet and returns any next handshake request.
func (s *controlSession) receive(r *v1Packet, now time.Time) ([]*v1Packet, error) {
	if s.state == stFailed {
		return nil, nil
	}
	it, ok := s.pending[r.seq]
	if !ok || r.isResponse == 0 {
		return nil, nil
	}
	q := it.p
	if r.command() != q.command() || r.senderType != q.receiverType || r.senderID != q.receiverID ||
		r.receiverType != q.senderType || r.receiverID != q.senderID {
		return nil, nil
	}
	delete(s.pending, r.seq)
	if len(r.payload) == 0 || r.payload[0] != 0 {
		return nil, s.fail("rejected", fmt.Sprintf("the goggles rejected %02x/%02x: %x", q.cmdSet, q.cmdID, r.payload))
	}
	switch {
	case r.command() == cmdHeartbeat:
		s.unanswered = 0
		if s.state == stHeartbeat {
			s.state = stIdentity
			return []*v1Packet{s.request(deviceInfoPacket, now)}, nil
		}
	case r.command() == cmdDeviceInfo && s.state == stIdentity:
		s.identity = strings.TrimRight(string(r.payload[1:]), "\x00")
		for _, m := range gogglesModels {
			if strings.HasPrefix(strings.ToUpper(s.identity), "E3T "+m.code) {
				s.model = m.name
			}
		}
		if s.model == "" {
			return nil, s.fail("model", "unsupported goggles ("+s.identity+"); supported: DJI Goggles 2, DJI Goggles Integra")
		}
		s.state = stSimulator
		return []*v1Packet{s.request(simModePacket, now)}, nil
	case r.command() == cmdSimMode && s.state == stSimulator:
		s.state = stReady
	}
	return nil, nil
}
