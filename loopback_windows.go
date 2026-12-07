//go:build windows

// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

// WASAPI loopback capture of the default playback device — the Windows counterpart of the
// phone's playback capture. Pure Go COM calls, no extra driver or software needed.

var (
	modole32             = syscall.NewLazyDLL("ole32.dll")
	procCoInitializeEx   = modole32.NewProc("CoInitializeEx")
	procCoUninitialize   = modole32.NewProc("CoUninitialize")
	procCoCreateInstance = modole32.NewProc("CoCreateInstance")
	procCoTaskMemFree    = modole32.NewProc("CoTaskMemFree")
)

type guid struct {
	d1     uint32
	d2, d3 uint16
	d4     [8]byte
}

var (
	clsidMMDeviceEnumerator = guid{0xBCDE0395, 0xE52F, 0x467C, [8]byte{0x8E, 0x3D, 0xC4, 0x57, 0x92, 0x91, 0x69, 0x2E}}
	iidIMMDeviceEnumerator  = guid{0xA95664D2, 0x9614, 0x4F35, [8]byte{0xA7, 0x46, 0xDE, 0x8D, 0xB6, 0x36, 0x17, 0xE6}}
	iidIAudioClient         = guid{0x1CB9AD4C, 0xDBFA, 0x4C32, [8]byte{0xB1, 0x78, 0xC2, 0xF5, 0x68, 0xA7, 0x03, 0xB2}}
	iidIAudioCaptureClient  = guid{0xC8ADBD64, 0xE71E, 0x48A0, [8]byte{0xA4, 0xDE, 0x18, 0x5C, 0x39, 0x5C, 0xD3, 0x17}}
	iidIAudioEndpointVolume = guid{0x5CDF2C82, 0x841E, 0x4546, [8]byte{0x97, 0x22, 0x0C, 0xF7, 0x40, 0x78, 0x22, 0x9A}}
	subtypeIEEEFloat        = guid{0x00000003, 0x0000, 0x0010, [8]byte{0x80, 0x00, 0x00, 0xAA, 0x00, 0x38, 0x9B, 0x71}}
)

const (
	clsctxAll               = 0x17
	eRender                 = 0
	eConsole                = 0
	audclntShareModeShared  = 0
	audclntStreamLoopback   = 0x00020000
	audclntBufferFlagSilent = 0x2
	waveFormatIEEEFloat     = 3
	waveFormatExtensible    = 0xFFFE
)

// com is a COM interface pointer; methods are called through its vtable.
type com struct{ p unsafe.Pointer }

func (c com) call(method int, args ...uintptr) error {
	vtbl := *(*unsafe.Pointer)(c.p)
	fn := *(*uintptr)(unsafe.Add(vtbl, method*int(unsafe.Sizeof(uintptr(0)))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{uintptr(c.p)}, args...)...)
	if int32(r) < 0 {
		return fmt.Errorf("HRESULT 0x%08X", uint32(r))
	}
	return nil
}

func (c com) release() {
	if c.p != nil {
		c.call(2)
	}
}

type wasapiLoopback struct {
	enumerator, device, client, capture com
	endpointVol                         com // IAudioEndpointVolume: the Windows master level
	f                                   lbFormat
	comInit                             bool
}

func openLoopbackPlatform() (loopback, error) {
	l := &wasapiLoopback{}
	r, _, _ := procCoInitializeEx.Call(0, 0) // COINIT_MULTITHREADED
	if int32(r) >= 0 {
		l.comInit = true
	}
	fail := func(step string, err error) (loopback, error) {
		l.Close()
		return nil, fmt.Errorf("%s: %v", step, err)
	}

	r, _, _ = procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidMMDeviceEnumerator)), 0, clsctxAll,
		uintptr(unsafe.Pointer(&iidIMMDeviceEnumerator)), uintptr(unsafe.Pointer(&l.enumerator.p)))
	if int32(r) < 0 {
		return fail("MMDeviceEnumerator", fmt.Errorf("HRESULT 0x%08X", uint32(r)))
	}
	// IMMDeviceEnumerator::GetDefaultAudioEndpoint (playback device the user hears)
	if err := l.enumerator.call(4, eRender, eConsole, uintptr(unsafe.Pointer(&l.device.p))); err != nil {
		return fail("default playback device", err)
	}
	// IMMDevice::Activate(IAudioEndpointVolume) — optional, only for following the Windows level
	if err := l.device.call(3, uintptr(unsafe.Pointer(&iidIAudioEndpointVolume)), clsctxAll, 0,
		uintptr(unsafe.Pointer(&l.endpointVol.p))); err != nil {
		l.endpointVol = com{}
	}
	// IMMDevice::Activate(IAudioClient)
	if err := l.device.call(3, uintptr(unsafe.Pointer(&iidIAudioClient)), clsctxAll, 0,
		uintptr(unsafe.Pointer(&l.client.p))); err != nil {
		return fail("activate audio client", err)
	}
	// IAudioClient::GetMixFormat
	var wf unsafe.Pointer
	if err := l.client.call(8, uintptr(unsafe.Pointer(&wf))); err != nil {
		return fail("mix format", err)
	}
	defer procCoTaskMemFree.Call(uintptr(wf))
	tag := *(*uint16)(wf)
	ch := int(*(*uint16)(unsafe.Add(wf, 2)))
	rate := int(*(*uint32)(unsafe.Add(wf, 4)))
	block := int(*(*uint16)(unsafe.Add(wf, 12)))
	bits := int(*(*uint16)(unsafe.Add(wf, 14)))
	cb := int(*(*uint16)(unsafe.Add(wf, 16)))
	isFloat := tag == waveFormatIEEEFloat
	if tag == waveFormatExtensible && cb >= 22 {
		isFloat = *(*guid)(unsafe.Add(wf, 24)) == subtypeIEEEFloat
	}
	ff := ""
	switch {
	case isFloat && bits == 32:
		ff = "f32le"
	case isFloat && bits == 64:
		ff = "f64le"
	case !isFloat && bits == 16:
		ff = "s16le"
	case !isFloat && bits == 24:
		ff = "s24le"
	case !isFloat && bits == 32:
		ff = "s32le"
	default:
		return fail("mix format", fmt.Errorf("unsupported %d-bit tag %#x", bits, tag))
	}
	l.f = lbFormat{rate: rate, channels: ch, blockAlign: block, ffFmt: ff}

	// IAudioClient::Initialize(shared, loopback, 200 ms buffer)
	if err := l.client.call(3, audclntShareModeShared, audclntStreamLoopback, 2000000, 0, uintptr(wf), 0); err != nil {
		return fail("initialize loopback", err)
	}
	// IAudioClient::GetService(IAudioCaptureClient)
	if err := l.client.call(14, uintptr(unsafe.Pointer(&iidIAudioCaptureClient)), uintptr(unsafe.Pointer(&l.capture.p))); err != nil {
		return fail("capture client", err)
	}
	// IAudioClient::Start
	if err := l.client.call(10); err != nil {
		return fail("start", err)
	}
	return l, nil
}

func (l *wasapiLoopback) Format() lbFormat { return l.f }

// readEndpointVolume: IAudioEndpointVolume GetMasterVolumeLevel (8, dB), GetMasterVolumeLevelScalar
// (9) and GetMute (15).
func readEndpointVolume(v com) (db, scalar float32, muted, haveDB, ok bool) {
	if v.p == nil {
		return
	}
	var m int32
	if v.call(9, uintptr(unsafe.Pointer(&scalar))) != nil || v.call(15, uintptr(unsafe.Pointer(&m))) != nil {
		return
	}
	haveDB = v.call(8, uintptr(unsafe.Pointer(&db))) == nil
	return db, scalar, m != 0, haveDB, true
}

// WindowsGain is the amplitude Windows would apply to what it plays (master level and mute).
func (l *wasapiLoopback) WindowsGain() (float64, bool) {
	db, scalar, muted, haveDB, ok := readEndpointVolume(l.endpointVol)
	if !ok {
		return 1, false
	}
	return windowsGain(db, scalar, muted, haveDB), true
}

// windowsVolumePlatform reads the default playback device's level (0..100) and mute for the panel.
func windowsVolumePlatform() (pct int, muted, ok bool) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if r, _, _ := procCoInitializeEx.Call(0, 0); int32(r) >= 0 {
			defer procCoUninitialize.Call()
		}
		var en, dev, v com
		r, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidMMDeviceEnumerator)), 0, clsctxAll,
			uintptr(unsafe.Pointer(&iidIMMDeviceEnumerator)), uintptr(unsafe.Pointer(&en.p)))
		if int32(r) < 0 {
			return
		}
		defer en.release()
		if en.call(4, eRender, eConsole, uintptr(unsafe.Pointer(&dev.p))) != nil {
			return
		}
		defer dev.release()
		if dev.call(3, uintptr(unsafe.Pointer(&iidIAudioEndpointVolume)), clsctxAll, 0, uintptr(unsafe.Pointer(&v.p))) != nil {
			return
		}
		defer v.release()
		_, scalar, m, _, good := readEndpointVolume(v)
		if good {
			pct, muted, ok = int(scalar*100+0.5), m, true
		}
	}()
	<-done
	return
}

// Read drains every packet the device has captured so far.
func (l *wasapiLoopback) Read() ([]byte, error) {
	var out []byte
	for {
		var next uint32
		// IAudioCaptureClient::GetNextPacketSize
		if err := l.capture.call(5, uintptr(unsafe.Pointer(&next))); err != nil {
			return out, err
		}
		if next == 0 {
			return out, nil
		}
		var data *byte
		var frames, flags uint32
		// IAudioCaptureClient::GetBuffer
		if err := l.capture.call(3, uintptr(unsafe.Pointer(&data)), uintptr(unsafe.Pointer(&frames)),
			uintptr(unsafe.Pointer(&flags)), 0, 0); err != nil {
			return out, err
		}
		n := int(frames) * l.f.blockAlign
		if flags&audclntBufferFlagSilent != 0 || data == nil {
			out = append(out, make([]byte, n)...)
		} else {
			out = append(out, unsafe.Slice(data, n)...)
		}
		// IAudioCaptureClient::ReleaseBuffer
		if err := l.capture.call(4, uintptr(frames)); err != nil {
			return out, err
		}
	}
}

func (l *wasapiLoopback) Close() {
	if l.client.p != nil {
		l.client.call(11) // Stop
	}
	l.capture.release()
	l.endpointVol.release()
	l.client.release()
	l.device.release()
	l.enumerator.release()
	l.capture, l.client, l.device, l.enumerator, l.endpointVol = com{}, com{}, com{}, com{}, com{}
	if l.comInit {
		procCoUninitialize.Call()
		l.comInit = false
	}
}
