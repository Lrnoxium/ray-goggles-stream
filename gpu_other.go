//go:build !windows

// SPDX-License-Identifier: GPL-3.0-only
package main

import "os"

// test hooks: RAY_TEST_GPU=nvenc|amf pretends that driver is installed
func hasNvenc() bool           { return os.Getenv("RAY_TEST_GPU") == "nvenc" }
func hasAmf() bool             { return os.Getenv("RAY_TEST_GPU") == "amf" }
func gpuRealtime(pid int) bool { return false }
