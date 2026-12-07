// SPDX-License-Identifier: GPL-3.0-only
package main

// The goggles' PC USB interface: VID 2CA3, PID 0020, interface MI04 (class ff/43/01) with bulk OUT
// 0x04 and bulk IN 0x85, 512-byte packets on a high-speed link. Same checks as Goggles Bridge's
// usb_transport.py (GPL-3.0).
const (
	gogglesVID     = 0x2CA3
	gogglesPID     = 0x0020
	gogglesIface   = 4
	gogglesOutEP   = 0x04
	gogglesInEP    = 0x85
	usbWriteSize   = 16384 // the size verified on the goggles
	usbWriteTimeMs = 500
	// the DJI driver aborts the endpoint when a read times out and drops a reply that arrives
	// during the abort, so reads wait longer than the gap between the goggles' packets
	usbReadTimeMs = 500
)

// usbLink is a claimed MI04 interface.
type usbLink interface {
	// Read waits up to timeoutMs; it returns no data and no error on a timeout.
	Read(timeoutMs int) ([]byte, error)
	Write(p []byte) error
	Close()
}

// usbErr carries a code the UI translates: driver, notfound, speed, open, claim, io.
type usbErr struct{ code, msg string }

func (e *usbErr) Error() string { return e.msg }

// openGoggles finds and claims the goggles; tests replace it with a fake.
var openGoggles = openGogglesPlatform

// gogglesState reports "present", "absent", "speed" or "driver" without opening the device.
var gogglesState = gogglesStatePlatform
