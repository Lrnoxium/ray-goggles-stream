//go:build !windows

// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"errors"
	"os"
	"strings"
)

// machineID off Windows (tests): RAY_TEST_MACHINE_ID, else /etc/machine-id.
func machineID() (string, error) {
	if v := os.Getenv("RAY_TEST_MACHINE_ID"); v != "" {
		return v, nil
	}
	b, err := os.ReadFile("/etc/machine-id")
	if err != nil {
		return "", err
	}
	if s := strings.TrimSpace(string(b)); s != "" {
		return s, nil
	}
	return "", errors.New("no machine id")
}
