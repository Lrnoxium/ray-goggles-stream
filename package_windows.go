//go:build windows

// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"sync"
	"syscall"
	"unsafe"
)

var (
	packagedOnce sync.Once
	packaged     bool
)

// isPackaged reports whether Ray runs from its MSIX package, i.e. it was installed from the
// Microsoft Store. The Store then handles the purchase and the license.
func isPackaged() bool {
	packagedOnce.Do(func() {
		p := syscall.NewLazyDLL("kernel32.dll").NewProc("GetCurrentPackageFullName")
		if p.Find() != nil {
			return
		}
		var n uint32
		r, _, _ := p.Call(uintptr(unsafe.Pointer(&n)), 0)
		packaged = r == 122 // ERROR_INSUFFICIENT_BUFFER: there is a package name (15700 = no package)
	})
	return packaged
}
