//go:build windows

// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"errors"
	"syscall"
	"unsafe"
)

// machineID is Windows' own ID for this installation (MachineGuid). It stays the same until
// Windows is reinstalled.
func machineID() (string, error) {
	const keyWow64_64Key = 0x0100
	var k syscall.Handle
	path, _ := syscall.UTF16PtrFromString(`SOFTWARE\Microsoft\Cryptography`)
	if err := syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE, path, 0, syscall.KEY_READ|keyWow64_64Key, &k); err != nil {
		return "", err
	}
	defer syscall.RegCloseKey(k)
	name, _ := syscall.UTF16PtrFromString("MachineGuid")
	var buf [256]uint16
	n := uint32(len(buf) * 2)
	var typ uint32
	if err := syscall.RegQueryValueEx(k, name, nil, &typ, (*byte)(unsafe.Pointer(&buf[0])), &n); err != nil {
		return "", err
	}
	if typ != syscall.REG_SZ || n < 2 {
		return "", errors.New("MachineGuid missing")
	}
	return syscall.UTF16ToString(buf[:n/2]), nil
}
