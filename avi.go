// SPDX-License-Identifier: GPL-3.0-only
// Reads complete H.264 access units, without their AUDs, from FFmpeg's nonseekable single-stream
// AVI — each picture is released the moment its chunk ends, with no wait for the next AUD.
// Ported from Goggles Bridge (goggles_bridge/avi.py, annexb.py, GPL-3.0).
package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
)

const (
	aviFrameLimit  = 2 * 1024 * 1024
	aviHeaderLimit = 1024 * 1024
)

type aviReader struct {
	buf        []byte
	phase      int // 0 riff, 1 header, 2 frames
	headerSeen bool
	padDue     bool
}

func le32(b []byte) uint32 { return binary.LittleEndian.Uint32(b) }

func aviCheckHeader(data []byte) error {
	found := map[string]int{}
	var walk func(body []byte, depth int) error
	walk = func(body []byte, depth int) error {
		if depth > 3 {
			return errors.New("AVI header nesting exceeds bound")
		}
		off := 0
		for off < len(body) {
			if len(body)-off < 8 {
				return errors.New("truncated AVI header chunk")
			}
			tag := string(body[off : off+4])
			size := int(le32(body[off+4:]))
			end := off + 8 + size
			next := end + size&1
			if size < 0 || next > len(body) {
				return errors.New("AVI header chunk exceeds parent")
			}
			payload := body[off+8 : end]
			switch tag {
			case "LIST":
				if size < 4 {
					return errors.New("missing AVI list type")
				}
				if string(payload[:4]) == "strl" {
					if err := walk(payload[4:], depth+1); err != nil {
						return err
					}
				}
			case "avih":
				found[tag]++
				if size < 56 || le32(payload[24:]) != 1 {
					return errors.New("expected one AVI video stream")
				}
			case "strh":
				found[tag]++
				if size < 56 || string(payload[:8]) != "vidsH264" {
					return errors.New("expected an H264 AVI stream")
				}
			case "strf":
				found[tag]++
				if size < 40 || string(payload[16:20]) != "H264" {
					return errors.New("expected an H264 AVI bitmap format")
				}
			}
			off = next
		}
		return nil
	}
	if err := walk(data, 0); err != nil {
		return err
	}
	for _, k := range []string{"avih", "strh", "strf"} {
		if found[k] != 1 {
			return errors.New("missing or duplicate AVI stream headers")
		}
	}
	return nil
}

func (r *aviReader) feed(data []byte) ([][]byte, error) {
	r.buf = append(r.buf, data...)
	var out [][]byte
	for {
		if r.phase == 0 {
			if len(r.buf) < 12 {
				break
			}
			if string(r.buf[:4]) != "RIFF" || string(r.buf[8:12]) != "AVI " {
				return out, errors.New("expected an AVI RIFF header")
			}
			if le32(r.buf[4:]) < 4 {
				return out, errors.New("invalid AVI RIFF length")
			}
			r.buf = r.buf[12:]
			r.phase = 1
		}
		if r.padDue {
			if len(r.buf) == 0 {
				break
			}
			r.buf = r.buf[1:]
			r.padDue = false
		}
		if len(r.buf) < 8 {
			break
		}
		tag := string(r.buf[:4])
		size := int(le32(r.buf[4:]))
		if r.phase == 1 {
			kind := ""
			if tag == "LIST" {
				if size < 4 {
					return out, errors.New("missing AVI list type")
				}
				if len(r.buf) < 12 {
					break
				}
				kind = string(r.buf[8:12])
				if kind == "movi" {
					if !r.headerSeen {
						return out, errors.New("AVI movie before stream header")
					}
					r.buf = r.buf[12:]
					r.phase = 2
					continue
				}
			}
			if size > aviHeaderLimit {
				return out, errors.New("AVI header exceeds bound")
			}
			if len(r.buf) < 8+size {
				break
			}
			if tag == "LIST" && kind == "hdrl" {
				if r.headerSeen {
					return out, errors.New("duplicate AVI header list")
				}
				if err := aviCheckHeader(r.buf[12 : 8+size]); err != nil {
					return out, err
				}
				r.headerSeen = true
			}
			r.buf = r.buf[8+size:]
			r.padDue = size&1 == 1
			continue
		}
		if tag != "00dc" && tag != "JUNK" && tag != "idx1" {
			return out, fmt.Errorf("unexpected AVI movie chunk %q", tag)
		}
		limit := aviHeaderLimit
		if tag == "00dc" {
			limit = aviFrameLimit
		}
		if size > limit {
			return out, errors.New("AVI chunk exceeds bound")
		}
		if len(r.buf) < 8+size {
			break
		}
		if tag == "00dc" && size > 0 {
			au, err := stripAUD(r.buf[8 : 8+size])
			if err != nil {
				return out, err
			}
			out = append(out, au)
		}
		r.buf = r.buf[8+size:]
		r.padDue = size&1 == 1
	}
	if len(r.buf) == 0 {
		r.buf = nil
	}
	return out, nil
}

// startCode returns the index of the next 00 00 01 / 00 00 00 01 at or after i and its length.
func startCode(d []byte, i int) (int, int) {
	for ; i+2 < len(d); i++ {
		if d[i] == 0 && d[i+1] == 0 {
			if d[i+2] == 1 {
				return i, 3
			}
			if d[i+2] == 0 && i+3 < len(d) && d[i+3] == 1 {
				return i, 4
			}
		}
	}
	return -1, 0
}

// stripAUD removes the delimiter from exactly one access unit (a copy is returned).
func stripAUD(d []byte) ([]byte, error) {
	s, n := startCode(d, 0)
	if s != 0 || n+1 > len(d) || d[n]&0x1F != 9 {
		return nil, errors.New("encoder output must begin each access unit with an AUD")
	}
	next, _ := startCode(d, n+1)
	if next < 0 {
		return nil, errors.New("empty H.264 access unit")
	}
	for i := next; ; {
		k, l := startCode(d, i)
		if k < 0 {
			break
		}
		if k+l < len(d) && d[k+l]&0x1F == 9 {
			return nil, errors.New("multiple access units in one encoder packet")
		}
		i = k + l
	}
	return bytes.Clone(d[next:]), nil
}

// isIDR reports whether an access unit holds an IDR picture (NAL type 5).
func isIDR(d []byte) bool {
	for i := 0; ; {
		k, l := startCode(d, i)
		if k < 0 {
			return false
		}
		if k+l < len(d) && d[k+l]&0x1F == 5 {
			return true
		}
		i = k + l
	}
}
