//go:build windows

// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"os"
	"path/filepath"
	"syscall"
)

func system32(name string) bool {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	_, err := os.Stat(filepath.Join(root, "System32", name))
	return err == nil
}

// GPU encoders the drivers installed: NVIDIA ships nvEncodeAPI64.dll, AMD ships amfrt64.dll.
func hasNvenc() bool { return system32("nvEncodeAPI64.dll") }
func hasAmf() bool   { return system32("amfrt64.dll") }

// gpuRealtime gives the encoder realtime GPU scheduling so a simulator saturating the GPU can't
// queue ahead of it (Goggles Bridge measured the capture-to-packet p95 dropping from ~6.7 to
// ~3.5 ms). It must be called after the process has created its graphics context; no elevation.
func gpuRealtime(pid int) bool {
	const processAllAccess = 0x1FFFFF
	h, err := syscall.OpenProcess(processAllAccess, false, uint32(pid))
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	gdi, err := syscall.LoadDLL("gdi32.dll")
	if err != nil {
		return false
	}
	p, err := gdi.FindProc("D3DKMTSetProcessSchedulingPriorityClass")
	if err != nil {
		return false
	}
	r, _, _ := p.Call(uintptr(h), 5) // D3DKMT_SCHEDULINGPRIORITYCLASS_REALTIME
	return r == 0
}
