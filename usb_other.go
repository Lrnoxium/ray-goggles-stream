//go:build !windows

// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"os"
	"time"
)

// Off Windows there is no DJI driver. RAY_TEST_USB=fake simulates goggles in Virtual Flight
// (development only) so the whole app can be exercised without hardware.

func openGogglesPlatform() (usbLink, string, error) {
	if os.Getenv("RAY_TEST_USB") == "fake" {
		return &devGoggles{replies: make(chan []byte, 64)}, "simulated", nil
	}
	return nil, "", &usbErr{"driver", "the cable route uses DJI's Windows USB driver"}
}

func gogglesStatePlatform() string {
	if os.Getenv("RAY_TEST_USB") == "fake" {
		return "present"
	}
	return "driver"
}

type devGoggles struct {
	in      v1Stream
	replies chan []byte
}

func (g *devGoggles) Read(ms int) ([]byte, error) {
	select {
	case d := <-g.replies:
		return d, nil
	case <-time.After(time.Duration(ms) * time.Millisecond):
		return nil, nil
	}
}

func (g *devGoggles) Write(p []byte) error {
	for _, q := range g.in.feed(p) {
		payload := []byte{0}
		switch q.command() {
		case cmdVideo:
			continue
		case cmdDeviceInfo:
			payload = append(payload, "E3T ZV900 AC"...)
		}
		r := &v1Packet{q.cmdSet, q.cmdID, q.receiverType, q.receiverID, q.senderType, q.senderID, 1, 0, q.seq, payload}
		g.replies <- r.serialize()
	}
	return nil
}

func (g *devGoggles) Close() {}
