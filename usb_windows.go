//go:build windows

// SPDX-License-Identifier: GPL-3.0-only
// USB access through DJI's driver (installed by DJI Assistant 2), the way Goggles Bridge does it
// (goggles_bridge/usb_transport.py, GPL-3.0): the driver puts a libusb-win32 (libusb0) DLL named
// libusb0_device.dll in System32. DJI's build adds a 512-byte "location" field to the device
// structure, so the device descriptor sits at offset 1048 instead of the standard 536.
// The DLL is called directly (x64 has one calling convention), no cgo.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

const djiDLLSHA256 = "d2c16bd7c7fb2344408259fd083c8fdbeda3b096b8c9d07e48848e99fc2c3743" // driver 5.0.0.7

type usb0Lib struct {
	path, sum                                        string
	descOff                                          uintptr // device descriptor offset in struct usb_device
	findBusses, findDevices, getBusses               *syscall.Proc
	open, close, claim, release, bulkRead, bulkWrite *syscall.Proc
	controlMsg, strerror                             *syscall.Proc
}

var (
	usbMu     sync.Mutex // the DLL keeps one global device list: enumerate and open one at a time
	usbLib    *usb0Lib
	usbLogged bool
)

func dllCandidates() []string {
	sys32 := filepath.Join(os.Getenv("SystemRoot"), "System32")
	if os.Getenv("SystemRoot") == "" {
		sys32 = `C:\Windows\System32`
	}
	var c []string
	if p := os.Getenv("RAY_USB_DLL"); p != "" {
		c = append(c, p)
	}
	return append(c, filepath.Join(sys32, "libusb0_device.dll"), filepath.Join(sys32, "libusb0.dll"))
}

// loadUsb0 loads the driver DLL once it exists (so installing DJI Assistant while Ray is open works).
func loadUsb0() (*usb0Lib, error) {
	if usbLib != nil {
		return usbLib, nil
	}
	var lastErr error
	for _, p := range dllCandidates() {
		if _, err := os.Stat(p); err != nil {
			continue
		}
		dll, err := syscall.LoadDLL(p)
		if err != nil {
			lastErr = err
			continue
		}
		l := &usb0Lib{path: p}
		procs := map[string]**syscall.Proc{
			"usb_find_busses": &l.findBusses, "usb_find_devices": &l.findDevices, "usb_get_busses": &l.getBusses,
			"usb_open": &l.open, "usb_close": &l.close, "usb_claim_interface": &l.claim,
			"usb_release_interface": &l.release, "usb_bulk_read": &l.bulkRead, "usb_bulk_write": &l.bulkWrite,
			"usb_control_msg": &l.controlMsg, "usb_strerror": &l.strerror,
		}
		ok := true
		for name, dst := range procs {
			if *dst, err = dll.FindProc(name); err != nil {
				lastErr, ok = err, false
				break
			}
		}
		initProc, err := dll.FindProc("usb_init")
		if !ok || err != nil {
			dll.Release()
			continue
		}
		initProc.Call()
		if b, err := os.ReadFile(p); err == nil {
			s := sha256.Sum256(b)
			l.sum = hex.EncodeToString(s[:])
		}
		// DJI's libusb0_device.dll carries the extra location field; a stock libusb0.dll does not
		l.descOff = 536
		if strings.EqualFold(filepath.Base(p), "libusb0_device.dll") || l.sum == djiDLLSHA256 {
			l.descOff = 1048
		}
		log.Printf("USB driver: %s (sha256 %s, verified=%v, descriptor offset %d)", p, l.sum, l.sum == djiDLLSHA256, l.descOff)
		usbLib = l
		return l, nil
	}
	if !usbLogged {
		usbLogged = true
		log.Printf("USB driver not found (DJI Assistant 2 installs it): %v", lastErr)
	}
	return nil, &usbErr{"driver", "DJI USB driver not found: install DJI Assistant 2 (Consumer Drones Series)"}
}

func ci(r uintptr) int { return int(int32(uint32(r))) }

// raw reads from the DLL's own (C heap) structures
func mem(p, off uintptr, n int) []byte { return unsafe.Slice((*byte)(unsafe.Pointer(p+off)), n) }
func rd8(p, off uintptr) int           { return int(mem(p, off, 1)[0]) }
func rd16(p, off uintptr) int          { b := mem(p, off, 2); return int(b[0]) | int(b[1])<<8 }
func rdPtr(p, off uintptr) uintptr {
	b := mem(p, off, 8)
	var v uintptr
	for i := 7; i >= 0; i-- {
		v = v<<8 | uintptr(b[i])
	}
	return v
}

func (l *usb0Lib) lastError() string {
	r, _, _ := l.strerror.Call()
	if r == 0 {
		return ""
	}
	var sb strings.Builder
	for i := uintptr(0); i < 256; i++ {
		c := *(*byte)(unsafe.Pointer(r + i))
		if c == 0 {
			break
		}
		sb.WriteByte(c)
	}
	return sb.String()
}

type candidate struct {
	dev      uintptr
	name     string
	maxPkt   int
	describe string
}

// scan walks the DLL's bus/device lists for the goggles' MI04 interface. Caller holds usbMu.
func (l *usb0Lib) scan() []candidate {
	l.findBusses.Call()
	l.findDevices.Call()
	var out []candidate
	bus, _, _ := l.getBusses.Call()
	for nb := 0; bus != 0 && nb < 64; nb++ {
		dev := rdPtr(bus, 528) // struct usb_bus: next, prev, dirname[512], devices
		for nd := 0; dev != 0 && nd < 256; nd++ {
			d := dev + l.descOff
			if rd8(d, 0) == 18 && rd8(d, 1) == 1 && rd16(d, 8) == gogglesVID && rd16(d, 10) == gogglesPID {
				if c, ok := l.inspect(dev); ok {
					out = append(out, c)
				}
			}
			dev = rdPtr(dev, 0)
		}
		bus = rdPtr(bus, 0)
	}
	return out
}

// inspect looks for interface 4, alt 0, ff/43/01 with bulk OUT 04 and bulk IN 85 of equal size.
// Packed libusb-win32 layouts: config 29 bytes, interface 12, interface descriptor 29, endpoint 21.
func (l *usb0Lib) inspect(dev uintptr) (candidate, bool) {
	d := dev + l.descOff
	name := strings.TrimRight(string(mem(dev, 16, 64)), "\x00")
	if i := strings.IndexByte(name, 0); i >= 0 {
		name = name[:i]
	}
	cfgs := rdPtr(d, 18)
	nCfg := rd8(d, 17)
	for c := 0; cfgs != 0 && c < nCfg && c < 8; c++ {
		cfg := cfgs + uintptr(c)*29
		ifs := rdPtr(cfg, 9)
		for i := 0; ifs != 0 && i < rd8(cfg, 4) && i < 32; i++ {
			itf := ifs + uintptr(i)*12
			alts := rdPtr(itf, 0)
			nAlt := int(int32(uint32(rd16(itf, 8)) | uint32(rd16(itf, 10))<<16))
			for a := 0; alts != 0 && a < nAlt && a < 16; a++ {
				alt := alts + uintptr(a)*29
				if rd8(alt, 2) != gogglesIface || rd8(alt, 3) != 0 || rd8(alt, 5) != 255 || rd8(alt, 6) != 67 || rd8(alt, 7) != 1 {
					continue
				}
				eps := rdPtr(alt, 9)
				nEp := rd8(alt, 4)
				if eps == 0 || nEp != 2 {
					continue
				}
				outPkt, inPkt := -1, -1
				for e := 0; e < nEp; e++ {
					ep := eps + uintptr(e)*21
					if rd8(ep, 3)&3 != 2 { // bulk
						continue
					}
					switch rd8(ep, 2) {
					case gogglesOutEP:
						outPkt = rd16(ep, 4)
					case gogglesInEP:
						inPkt = rd16(ep, 4)
					}
				}
				if outPkt > 0 && outPkt == inPkt && (outPkt == 64 || outPkt == 512) {
					return candidate{dev, name, outPkt, fmt.Sprintf("%s MI04 %d-byte packets", name, outPkt)}, true
				}
			}
		}
	}
	return candidate{}, false
}

func gogglesStatePlatform() string {
	usbMu.Lock()
	defer usbMu.Unlock()
	l, err := loadUsb0()
	if err != nil {
		return "driver"
	}
	cs := l.scan()
	if len(cs) == 0 {
		return "absent"
	}
	for _, c := range cs {
		if c.maxPkt == 512 {
			return "present"
		}
	}
	return "speed"
}

type usb0Link struct {
	l      *usb0Lib
	h      uintptr
	mu     sync.Mutex
	closed bool
}

func openGogglesPlatform() (usbLink, string, error) {
	usbMu.Lock()
	defer usbMu.Unlock()
	l, err := loadUsb0()
	if err != nil {
		return nil, "", err
	}
	cs := l.scan()
	if len(cs) == 0 {
		return nil, "", &usbErr{"notfound", "waiting for powered goggles in Virtual Flight mode"}
	}
	var lastErr error = &usbErr{"speed", "USB link is full-speed (12 Mbps), too slow for video"}
	for _, c := range cs {
		if c.maxPkt != 512 {
			continue
		}
		h, _, _ := l.open.Call(c.dev)
		if h == 0 {
			lastErr = &usbErr{"open", "could not open the goggles: " + l.lastError()}
			continue
		}
		if r, _, _ := l.claim.Call(h, gogglesIface); ci(r) < 0 {
			lastErr = &usbErr{"claim", fmt.Sprintf("could not claim the goggles' interface (%d %s); is Goggles Bridge running?", ci(r), l.lastError())}
			l.close.Call(h)
			continue
		}
		// what PyUSB does before its first transfer: read the active configuration
		var cfg [1]byte
		r, _, _ := l.controlMsg.Call(h, 0x80, 0x08, 0, 0, uintptr(unsafe.Pointer(&cfg[0])), 1, 100)
		log.Printf("USB: opened %s (configuration %d, ret %d)", c.describe, cfg[0], ci(r))
		return &usb0Link{l: l, h: h}, c.name, nil
	}
	return nil, "", lastErr
}

func (u *usb0Link) Read(timeoutMs int) ([]byte, error) {
	buf := make([]byte, 4096)
	r, _, _ := u.l.bulkRead.Call(u.h, gogglesInEP, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(timeoutMs))
	n := ci(r)
	if n == -116 { // libusb-win32 reports read timeouts as -116
		return nil, nil
	}
	if n < 0 {
		return nil, &usbErr{"io", fmt.Sprintf("USB read error %d: %s", n, u.l.lastError())}
	}
	return buf[:n], nil
}

func (u *usb0Link) Write(p []byte) error {
	for off := 0; off < len(p); off += usbWriteSize {
		n := min(usbWriteSize, len(p)-off)
		r, _, _ := u.l.bulkWrite.Call(u.h, gogglesOutEP, uintptr(unsafe.Pointer(&p[off])), uintptr(n), usbWriteTimeMs)
		if ci(r) != n {
			return &usbErr{"io", fmt.Sprintf("USB write error (%d/%d): %s", ci(r), n, u.l.lastError())}
		}
	}
	return nil
}

func (u *usb0Link) Close() {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.closed {
		return
	}
	u.closed = true
	usbMu.Lock()
	u.l.release.Call(u.h, gogglesIface)
	u.l.close.Call(u.h)
	usbMu.Unlock()
}
