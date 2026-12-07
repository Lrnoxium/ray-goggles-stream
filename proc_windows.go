//go:build windows

// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"os/exec"
	"sync"
	"syscall"
	"unsafe"
)

// hideWindow keeps ffmpeg from opening a console window and runs it above normal priority,
// so desktop capture doesn't stall when the PC is busy (the phone used an urgent-display thread).
func hideWindow(c *exec.Cmd) {
	const createNoWindow = 0x08000000
	const aboveNormalPriority = 0x00008000
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow | aboveNormalPriority}
}

var (
	jobOnce   sync.Once
	jobHandle uintptr

	modKernel32Job            = syscall.NewLazyDLL("kernel32.dll")
	pCreateJobObjectW         = modKernel32Job.NewProc("CreateJobObjectW")
	pSetInformationJobObject  = modKernel32Job.NewProc("SetInformationJobObject")
	pAssignProcessToJobObject = modKernel32Job.NewProc("AssignProcessToJobObject")
)

// jobLimits is JOBOBJECT_EXTENDED_LIMIT_INFORMATION (x64 layout).
type jobLimits struct {
	perProcessUserTime, perJobUserTime int64
	limitFlags                         uint32
	minWorkingSet, maxWorkingSet       uintptr
	activeProcessLimit                 uint32
	affinity                           uintptr
	priorityClass, schedulingClass     uint32
	io                                 [6]uint64
	processMemory, jobMemory           uintptr
	peakProcessMemory, peakJobMemory   uintptr
}

// adoptChild puts an ffmpeg process into Ray's job object, so it ends together with Ray even if
// Ray is killed (Task Manager, crash) instead of keeping the screen capture running.
func adoptChild(c *exec.Cmd) {
	if c == nil || c.Process == nil {
		return
	}
	jobOnce.Do(func() {
		h, _, _ := pCreateJobObjectW.Call(0, 0)
		if h == 0 {
			return
		}
		lim := jobLimits{limitFlags: 0x2000} // JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
		if r, _, _ := pSetInformationJobObject.Call(h, 9, uintptr(unsafe.Pointer(&lim)), unsafe.Sizeof(lim)); r == 0 {
			syscall.CloseHandle(syscall.Handle(h))
			return
		}
		jobHandle = h
	})
	if jobHandle == 0 {
		return
	}
	const processSetQuota, processTerminate = 0x0100, 0x0001
	ph, err := syscall.OpenProcess(processSetQuota|processTerminate, false, uint32(c.Process.Pid))
	if err != nil {
		return
	}
	pAssignProcessToJobObject.Call(jobHandle, uintptr(ph))
	syscall.CloseHandle(ph)
}
