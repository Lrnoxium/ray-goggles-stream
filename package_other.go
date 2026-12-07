//go:build !windows

// SPDX-License-Identifier: GPL-3.0-only
package main

import "os"

// isPackaged: only Windows has MSIX packages; RAY_TEST_PACKAGED stands in for one in tests.
func isPackaged() bool { return os.Getenv("RAY_TEST_PACKAGED") != "" }
