// SPDX-License-Identifier: GPL-3.0-only
package main

// TsMuxer is a direct port of the Android app's TsMuxer.kt — the muxer the goggles' DLNA player
// is known to play smoothly. One H.264 video stream (no B-frames, DTS = PTS) plus optional AAC.
// PAT/PMT are repeated at every keyframe (and at least every 100 ms); every picture carries a PCR.
// Timing: PTS base +300 ms, PCR 60 ms ahead of the picture (the known-good preroll values).

const (
	pmtPID   = 0x1000
	videoPID = 0x0100
	audioPID = 0x0101
)

type TsMuxer struct {
	audio      bool
	sampleRate int
	channels   int
	ccPat      int
	ccPmt      int
	ccVideo    int
	ccAudio    int
	basePtsUs  int64
	lastPsiUs  int64
	havePsi    bool
	haveBase   bool
}

func newTsMuxer(audio bool) *TsMuxer {
	return &TsMuxer{audio: audio, sampleRate: 48000, channels: 2}
}

func crc32mpeg(data []byte) uint32 {
	crc := uint32(0xFFFFFFFF)
	for _, b := range data {
		crc ^= uint32(b) << 24
		for i := 0; i < 8; i++ {
			if crc&0x80000000 != 0 {
				crc = (crc << 1) ^ 0x04C11DB7
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

func section(body []byte) []byte {
	sectionLength := len(body) - 3 + 4
	out := make([]byte, len(body)+4)
	copy(out, body)
	out[1] = byte(0xB0 | ((sectionLength >> 8) & 0x0F))
	out[2] = byte(sectionLength)
	crc := crc32mpeg(out[:len(body)])
	out[len(body)] = byte(crc >> 24)
	out[len(body)+1] = byte(crc >> 16)
	out[len(body)+2] = byte(crc >> 8)
	out[len(body)+3] = byte(crc)
	return out
}

func psiPacket(pid, cc int, sec []byte) []byte {
	p := make([]byte, 188)
	for i := range p {
		p[i] = 0xFF
	}
	p[0] = 0x47
	p[1] = byte(0x40 | (pid >> 8))
	p[2] = byte(pid)
	p[3] = byte(0x10 | (cc & 0x0F))
	p[4] = 0
	copy(p[5:], sec)
	return p
}

func (m *TsMuxer) pat() []byte {
	return section([]byte{
		0x00, 0, 0,
		0x00, 0x01,
		0xC1, 0x00, 0x00,
		0x00, 0x01,
		byte(0xE0 | (pmtPID >> 8)), byte(pmtPID & 0xFF),
	})
}

func (m *TsMuxer) pmt() []byte {
	b := []byte{
		0x02, 0, 0,
		0x00, 0x01,
		0xC1, 0x00, 0x00,
		byte(0xE0 | (videoPID >> 8)), byte(videoPID & 0xFF), // PCR PID
		0xF0, 0x00,
		0x1B, byte(0xE0 | (videoPID >> 8)), byte(videoPID & 0xFF), 0xF0, 0x00, // H.264
	}
	if m.audio {
		b = append(b, 0x0F, byte(0xE0|(audioPID>>8)), byte(audioPID&0xFF), 0xF0, 0x00) // ADTS AAC
	}
	return section(b)
}

func (m *TsMuxer) freqIndex() int {
	switch m.sampleRate {
	case 96000:
		return 0
	case 88200:
		return 1
	case 64000:
		return 2
	case 48000:
		return 3
	case 44100:
		return 4
	case 32000:
		return 5
	case 24000:
		return 6
	case 22050:
		return 7
	case 16000:
		return 8
	}
	return 3
}

func (m *TsMuxer) adtsHeader(aacLen int) []byte {
	frameLen := aacLen + 7
	profile := 1
	ch := m.channels
	fi := m.freqIndex()
	return []byte{
		0xFF, 0xF1,
		byte((profile << 6) | (fi << 2) | ((ch >> 2) & 1)),
		byte(((ch & 3) << 6) | ((frameLen >> 11) & 3)),
		byte((frameLen >> 3) & 0xFF),
		byte(((frameLen & 7) << 5) | 0x1F),
		0xFC,
	}
}

func startsWithAud(f []byte) bool {
	if len(f) >= 5 && f[0] == 0 && f[1] == 0 && f[2] == 1 {
		return f[3]&0x1F == 9
	}
	if len(f) >= 6 && f[0] == 0 && f[1] == 0 && f[2] == 0 && f[3] == 1 {
		return f[4]&0x1F == 9
	}
	return false
}

func putPTS(b []byte, pts90 int64) {
	b[0] = byte(0x20 | (int((pts90>>30)&7) << 1) | 1)
	b[1] = byte((pts90 >> 22) & 0xFF)
	b[2] = byte((int((pts90>>15)&0x7F) << 1) | 1)
	b[3] = byte((pts90 >> 7) & 0xFF)
	b[4] = byte((int(pts90&0x7F) << 1) | 1)
}

// firstPts is the time the stream's timestamps start from (fallback before the first picture).
func (m *TsMuxer) firstPts(fallback int64) int64 {
	if m.haveBase {
		return m.basePtsUs
	}
	return fallback
}

func (m *TsMuxer) pts90(ptsUs int64) int64 {
	if !m.haveBase {
		m.basePtsUs = ptsUs
		m.haveBase = true
	}
	return (((ptsUs - m.basePtsUs) * 9 / 100) + 27000) & 0x1FFFFFFFF
}

// Mux turns one Annex-B access unit into TS packets.
func (m *TsMuxer) Mux(frame []byte, ptsUs int64, key bool) []byte {
	pts90 := m.pts90(ptsUs)
	pcr90 := pts90 - 5400
	if pcr90 < 0 {
		pcr90 = 0
	}
	out := make([]byte, 0, len(frame)+len(frame)/40+1024)
	if key || !m.havePsi || ptsUs-m.lastPsiUs >= 100000 {
		m.havePsi = true
		m.lastPsiUs = ptsUs
		out = append(out, psiPacket(0, m.ccPat, m.pat())...)
		m.ccPat = (m.ccPat + 1) & 0x0F
		out = append(out, psiPacket(pmtPID, m.ccPmt, m.pmt())...)
		m.ccPmt = (m.ccPmt + 1) & 0x0F
	}
	var aud []byte
	if !startsWithAud(frame) {
		aud = []byte{0, 0, 0, 1, 0x09, 0xF0}
	}
	pes := make([]byte, 14)
	copy(pes, []byte{0x00, 0x00, 0x01, 0xE0, 0x00, 0x00, 0x84, 0x80, 0x05})
	putPTS(pes[9:], pts90)

	payload := make([]byte, 0, len(pes)+len(aud)+len(frame))
	payload = append(payload, pes...)
	payload = append(payload, aud...)
	payload = append(payload, frame...)
	total := len(payload)

	pos := 0
	first := true
	for pos < total {
		p := make([]byte, 188)
		p[0] = 0x47
		if first {
			p[1] = byte(0x40 | (videoPID >> 8))
		} else {
			p[1] = byte(videoPID >> 8)
		}
		p[2] = byte(videoPID & 0xFF)
		header := 4
		adaptation := 0
		if first {
			adaptation = 8
		}
		capacity := 188 - 4 - adaptation
		n := total - pos
		if n > capacity {
			n = capacity
		}
		if n < capacity {
			adaptation = 188 - 4 - n
		}
		if adaptation > 0 {
			p[3] = byte(0x30 | (m.ccVideo & 0x0F))
			p[4] = byte(adaptation - 1)
			if adaptation >= 2 {
				flags := 0
				if first {
					flags |= 0x10
					if key {
						flags |= 0x40
					}
				}
				p[5] = byte(flags)
				stuffFrom := 6
				if first {
					p[6] = byte(pcr90 >> 25)
					p[7] = byte(pcr90 >> 17)
					p[8] = byte(pcr90 >> 9)
					p[9] = byte(pcr90 >> 1)
					p[10] = byte((int(pcr90&1) << 7) | 0x7E)
					p[11] = 0
					stuffFrom = 12
				}
				for i := stuffFrom; i < 4+adaptation; i++ {
					p[i] = 0xFF
				}
			}
			header = 4 + adaptation
		} else {
			p[3] = byte(0x10 | (m.ccVideo & 0x0F))
		}
		copy(p[header:], payload[pos:pos+n])
		m.ccVideo = (m.ccVideo + 1) & 0x0F
		out = append(out, p...)
		pos += n
		first = false
	}
	return out
}

// MuxAudio wraps one raw AAC access unit (no ADTS) on the audio PID.
func (m *TsMuxer) MuxAudio(aac []byte, ptsUs int64) []byte {
	if !m.audio {
		return nil
	}
	pts90 := m.pts90(ptsUs)
	adts := m.adtsHeader(len(aac))
	payloadLen := len(adts) + len(aac)
	pesLen := 8 + payloadLen
	pes := make([]byte, 14)
	copy(pes, []byte{0x00, 0x00, 0x01, 0xC0, byte((pesLen >> 8) & 0xFF), byte(pesLen & 0xFF), 0x80, 0x80, 0x05})
	putPTS(pes[9:], pts90)
	payload := make([]byte, 0, len(pes)+payloadLen)
	payload = append(payload, pes...)
	payload = append(payload, adts...)
	payload = append(payload, aac...)
	total := len(payload)

	out := make([]byte, 0, total+188)
	pos := 0
	first := true
	for pos < total {
		p := make([]byte, 188)
		p[0] = 0x47
		if first {
			p[1] = byte(0x40 | (audioPID >> 8))
		} else {
			p[1] = byte(audioPID >> 8)
		}
		p[2] = byte(audioPID & 0xFF)
		n := total - pos
		if n > 184 {
			n = 184
		}
		header := 4
		if n < 184 {
			adaptation := 188 - 4 - n
			p[3] = byte(0x30 | (m.ccAudio & 0x0F))
			p[4] = byte(adaptation - 1)
			if adaptation >= 2 {
				p[5] = 0
				for i := 6; i < 4+adaptation; i++ {
					p[i] = 0xFF
				}
			}
			header = 4 + adaptation
		} else {
			p[3] = byte(0x10 | (m.ccAudio & 0x0F))
		}
		copy(p[header:], payload[pos:pos+n])
		m.ccAudio = (m.ccAudio + 1) & 0x0F
		out = append(out, p...)
		pos += n
		first = false
	}
	return out
}
