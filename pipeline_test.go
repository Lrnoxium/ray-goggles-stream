// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

// End-to-end check of the streaming chain with a synthetic source instead of the desktop:
// ffmpeg (x264, same args) -> AU splitter -> TsMuxer -> Hub -> HTTP. Saves what a renderer receives.
func TestPipeline(t *testing.T) {
	if os.Getenv("RAY_TEST_SRC") == "" {
		t.Skip("set RAY_TEST_SRC / RAY_FFMPEG to run")
	}
	hub := &Hub{}
	enc := &Encoder{hub: hub}
	hub.onClient = enc.clientChanged
	enc.setLevel(lvl())
	enc.Start()
	defer enc.Stop()

	srv := httptest.NewServer(http.HandlerFunc(hub.serve))
	defer srv.Close()

	// HEAD first, like many DLNA players
	if resp, err := http.Head(srv.URL + "/live.ts"); err == nil {
		t.Logf("HEAD %d %v", resp.StatusCode, resp.Header.Get("contentFeatures.dlna.org"))
		resp.Body.Close()
	}

	resp, err := http.Get(srv.URL + "/live.ts")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("GET %d te=%v", resp.StatusCode, resp.TransferEncoding)
	out, _ := os.Create(os.Getenv("RAY_TEST_OUT"))
	defer out.Close()
	deadline := time.Now().Add(6 * time.Second)
	buf := make([]byte, 64*1024)
	total := 0
	firstByte := time.Duration(0)
	start := time.Now()
	for time.Now().Before(deadline) {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			if total == 0 {
				firstByte = time.Since(start)
			}
			total += n
			out.Write(buf[:n])
		}
		if err == io.EOF || err != nil {
			break
		}
	}
	resp.Body.Close()
	t.Logf("received %d bytes, first byte after %v", total, firstByte)
	if total < 100000 {
		t.Fatalf("too little data: %d", total)
	}
}

func lvl() int {
	if os.Getenv("RAY_TEST_LEVEL") == "0" {
		return 0
	}
	return 2
}
