// SPDX-License-Identifier: GPL-3.0-only
// DUML V1 packets and the Virtual Flight video fragment header for the Goggles 2 PC USB route,
// ported from Goggles Bridge by Ammaar-Alam (https://github.com/Ammaar-Alam/goggles-bridge,
// GPL-3.0: goggles_bridge/duml.py, control.py, pc_video.py) via Ray's Android port (Duml.kt, Video.kt).
package main

import (
	"encoding/binary"
	"errors"
	"time"
)

const (
	v1Overhead  = 13
	v1MaxLength = 1023

	// the computer's address on the PC USB route, and the goggles' device type
	pcType      = 10
	pcID        = 1
	gogglesType = 0x1C

	videoHeaderSize = 32
	// 1,023-byte V1 limit minus framing (13) and metadata (32): 978 encoded bytes per packet
	maxPcVideoChunk = v1MaxLength - v1Overhead - videoHeaderSize

	cmdHeartbeat  = 0x0000
	cmdDeviceInfo = 0x00FF
	cmdSimMode    = 0x0B1A
	cmdVideo      = 0x0B53
)

var crc8Table, crc16Table [256]uint16

func init() {
	for i := 0; i < 256; i++ {
		a, b := uint16(i), uint16(i)
		for k := 0; k < 8; k++ {
			if a&1 != 0 {
				a = a>>1 ^ 0x8C
			} else {
				a >>= 1
			}
			if b&1 != 0 {
				b = b>>1 ^ 0x8408
			} else {
				b >>= 1
			}
		}
		crc8Table[i], crc16Table[i] = a, b
	}
}

// crc8 uses seed 0x77 and the reflected polynomial 0x8C.
func crc8(d []byte) byte {
	v := uint16(0x77)
	for _, x := range d {
		v = crc8Table[v^uint16(x)]
	}
	return byte(v)
}

// crc16 uses seed 0x3692 and the reflected polynomial 0x8408, with no final XOR.
func crc16(d []byte) uint16 {
	v := uint16(0x3692)
	for _, x := range d {
		v = v>>8 ^ crc16Table[(v^uint16(x))&0xFF]
	}
	return v
}

type v1Packet struct {
	cmdSet, cmdID            int
	senderType, senderID     int
	receiverType, receiverID int
	isResponse, ack          int
	seq                      int
	payload                  []byte
}

func (p *v1Packet) command() int { return p.cmdSet<<8 | p.cmdID }

func (p *v1Packet) serialize() []byte {
	n := len(p.payload) + v1Overhead
	if n > v1MaxLength {
		panic("V1 packet exceeds its 10-bit length field")
	}
	out := make([]byte, n)
	lv := n | 0x400
	out[0] = 0x55
	out[1] = byte(lv)
	out[2] = byte(lv >> 8)
	out[3] = crc8(out[:3])
	out[4] = byte(p.senderType | p.senderID<<5)
	out[5] = byte(p.receiverType | p.receiverID<<5)
	out[6] = byte(p.seq)
	out[7] = byte(p.seq >> 8)
	out[8] = byte(p.isResponse<<7 | p.ack<<5)
	out[9] = byte(p.cmdSet)
	out[10] = byte(p.cmdID)
	copy(out[11:], p.payload)
	binary.LittleEndian.PutUint16(out[n-2:], crc16(out[:n-2]))
	return out
}

// parseV1 validates one complete packet.
func parseV1(d []byte) (*v1Packet, error) {
	if len(d) < v1Overhead || d[0] != 0x55 {
		return nil, errors.New("missing V1 header")
	}
	sv := int(binary.LittleEndian.Uint16(d[1:]))
	if sv>>10 != 1 || sv&v1MaxLength != len(d) {
		return nil, errors.New("V1 version or length mismatch")
	}
	if crc8(d[:3]) != d[3] || crc16(d[:len(d)-2]) != binary.LittleEndian.Uint16(d[len(d)-2:]) {
		return nil, errors.New("V1 CRC mismatch")
	}
	if d[8]&31 != 0 {
		return nil, errors.New("unsupported V1 encryption/reserved bits")
	}
	return &v1Packet{
		cmdSet: int(d[9]), cmdID: int(d[10]),
		senderType: int(d[4] & 31), senderID: int(d[4] >> 5),
		receiverType: int(d[5] & 31), receiverID: int(d[5] >> 5),
		isResponse: int(d[8] >> 7), ack: int(d[8]>>5) & 3,
		seq:     int(binary.LittleEndian.Uint16(d[6:])),
		payload: append([]byte(nil), d[11:len(d)-2]...),
	}, nil
}

// v1Stream reassembles V1 packets across USB reads, discarding bytes that fail their checksums.
type v1Stream struct {
	buf       []byte
	discarded int
}

func (s *v1Stream) feed(data []byte) []*v1Packet {
	s.buf = append(s.buf, data...)
	var out []*v1Packet
	for len(s.buf) >= 4 {
		sv := int(binary.LittleEndian.Uint16(s.buf[1:]))
		size := sv & v1MaxLength
		if s.buf[0] != 0x55 || sv>>10 != 1 || size < v1Overhead || crc8(s.buf[:3]) != s.buf[3] {
			s.buf = s.buf[1:]
			s.discarded++
			continue
		}
		if len(s.buf) < size {
			break
		}
		p, err := parseV1(s.buf[:size])
		if err != nil {
			s.buf = s.buf[1:]
			s.discarded++
			continue
		}
		out = append(out, p)
		s.buf = s.buf[size:]
	}
	if len(s.buf) == 0 {
		s.buf = nil // let the backing array go
	}
	return out
}

func heartbeatPacket(seq int) *v1Packet {
	return &v1Packet{0x00, 0x00, pcType, pcID, gogglesType, 0, 0, 2, seq, []byte{0, 0, 0x20, 0, 0, 0}}
}

func deviceInfoPacket(seq int) *v1Packet {
	return &v1Packet{0x00, 0xFF, pcType, pcID, gogglesType, 1, 0, 2, seq, []byte{0}}
}

func simModePacket(seq int) *v1Packet {
	return &v1Packet{0x0B, 0x1A, pcType, pcID, gogglesType, 0, 0, 2, seq, []byte{1, 1, 0, 0}}
}

// nowMs is the fragment clock (Unix milliseconds); tests replace it.
var nowMs = func() int64 { return time.Now().UnixMilli() }

// videoPayload is the 32-byte metadata plus one chunk of the access unit, as in video_fragments.
func videoPayload(frame []byte, off, n int, chunkID uint32, ms int64, chunkLimit int) []byte {
	p := make([]byte, videoHeaderSize+n)
	if len(frame) > chunkLimit {
		p[1] = 1
	}
	if off+n == len(frame) {
		p[2] = 1
	}
	binary.LittleEndian.PutUint32(p[4:], chunkID)
	// low 32 bits as signed, sign-extended to 64
	binary.LittleEndian.PutUint64(p[8:], uint64(int64(int32(uint32(ms)))))
	binary.LittleEndian.PutUint32(p[16:], videoHeaderSize)
	binary.LittleEndian.PutUint32(p[20:], uint32(n))
	if off == 0 {
		p[24] = 1
	}
	copy(p[videoHeaderSize:], frame[off:off+n])
	return p
}

// pcPacketizer cuts one H.264 access unit into V1 0b/53 packets of 978 encoded bytes, numbered
// by the control session's shared sequence allocator, and returns them as one write.
type pcPacketizer struct{ chunkID uint32 }

func (z *pcPacketizer) packetize(frame []byte, nextSeq func() int) []byte {
	count := (len(frame) + maxPcVideoChunk - 1) / maxPcVideoChunk
	wire := make([]byte, 0, len(frame)+count*(v1Overhead+videoHeaderSize))
	for off := 0; off < len(frame); off += maxPcVideoChunk {
		n := min(maxPcVideoChunk, len(frame)-off)
		payload := videoPayload(frame, off, n, z.chunkID, nowMs(), maxPcVideoChunk)
		p := v1Packet{0x0B, 0x53, pcType, pcID, gogglesType, 1, 0, 0, nextSeq(), payload}
		wire = append(wire, p.serialize()...)
		z.chunkID++
	}
	return wire
}
