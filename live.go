// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"log"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

// Port of the Android LiveServer: one endless MPEG-TS stream over chunked HTTP. Only the newest
// connection is served, it starts at a keyframe (PAT/PMT included), every access unit is sent as
// its own HTTP chunk, and when the renderer falls behind the OLDEST queued frame is dropped so the
// picture stays at the live edge.

const queueChunks = 15 // half a second at 30 fps: the sender adds almost no buffer of its own

type chunk struct {
	b   []byte
	key bool
}

type liveClient struct {
	ch      chan chunk
	needKey bool
	done    chan struct{}
	once    sync.Once
}

func (c *liveClient) close() { c.once.Do(func() { close(c.done) }) }

type Hub struct {
	sentBytes int64 // bytes written to the goggles (atomic)
	drops     int64 // frames dropped because the network fell behind (atomic)
	netMaxUs  int64 // longest time one write to the goggles waited on the network this second (atomic)
	mu        sync.Mutex
	cur       *liveClient
	onClient  func(connected bool)
	onDemand  func() // called when a client connects (to make sure the encoder runs)
}

func (h *Hub) hasClient() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.cur != nil
}

// publish queues muxed bytes for the current client.
func (h *Hub) publish(b []byte, key bool) {
	h.mu.Lock()
	c := h.cur
	if c != nil && c.needKey {
		if !key {
			h.mu.Unlock()
			return // joined mid-GOP: wait for a keyframe
		}
		c.needKey = false
	}
	h.mu.Unlock()
	if c == nil {
		return
	}
	ck := chunk{b, key}
	for {
		select {
		case c.ch <- ck:
			return
		default:
			// full: drop the oldest frame and keep the newest
			select {
			case <-c.ch:
				atomic.AddInt64(&h.drops, 1)
			default:
				return
			}
		}
	}
}

func (h *Hub) dropClient() {
	h.mu.Lock()
	c := h.cur
	h.mu.Unlock()
	if c != nil {
		c.close()
	}
}

func setLiveHeaders(w http.ResponseWriter) {
	hd := w.Header()
	hd.Set("Content-Type", "video/mp2t")
	hd.Set("Accept-Ranges", "none")
	hd.Set("Cache-Control", "no-cache")
	hd.Set("transferMode.dlna.org", "Streaming")
	// streaming + sN-increasing (live, growing); the sender-paced bit made this renderer worse on Android
	hd.Set("contentFeatures.dlna.org", "DLNA.ORG_OP=00;DLNA.ORG_CI=0;DLNA.ORG_FLAGS=05700000000000000000000000000000")
	hd.Set("Connection", "close")
}

func (h *Hub) serve(w http.ResponseWriter, r *http.Request) {
	log.Printf("HTTP %s %s (%s, %s)", r.Method, r.URL.Path, r.RemoteAddr, r.UserAgent())
	setLiveHeaders(w)
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	if flusher != nil {
		flusher.Flush()
	}

	c := &liveClient{ch: make(chan chunk, queueChunks), needKey: true, done: make(chan struct{})}
	h.mu.Lock()
	prev := h.cur
	h.cur = c
	h.mu.Unlock()
	if prev != nil {
		prev.close()
	}
	if h.onDemand != nil {
		h.onDemand()
	}
	if h.onClient != nil {
		h.onClient(true)
	}

	idle := time.NewTimer(60 * time.Second)
	defer idle.Stop()
loop:
	for {
		select {
		case ck := <-c.ch:
			t0 := time.Now()
			if _, err := w.Write(ck.b); err != nil {
				break loop
			}
			if flusher != nil {
				flusher.Flush()
			}
			atomic.AddInt64(&h.sentBytes, int64(len(ck.b)))
			// how long the network made us wait (blocks once the small send buffer is full)
			us := time.Since(t0).Microseconds()
			for {
				old := atomic.LoadInt64(&h.netMaxUs)
				if us <= old || atomic.CompareAndSwapInt64(&h.netMaxUs, old, us) {
					break
				}
			}
			if !idle.Stop() {
				select {
				case <-idle.C:
				default:
				}
			}
			idle.Reset(60 * time.Second)
		case <-c.done:
			break loop
		case <-r.Context().Done():
			break loop
		case <-idle.C:
			break loop
		}
	}

	h.mu.Lock()
	wasCur := h.cur == c
	if wasCur {
		h.cur = nil
	}
	h.mu.Unlock()
	if wasCur && h.onClient != nil {
		h.onClient(false)
	}
	log.Printf("client left (%s)", r.RemoteAddr)
}

// liveListener gives every goggles connection a small send buffer (like the phone): when Wi-Fi
// stalls, writes block quickly, we can see it, and old frames get dropped instead of piling up
// in a huge Windows buffer and arriving late.
type liveListener struct{ net.Listener }

func (l liveListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return c, err
	}
	if tc, ok := c.(*net.TCPConn); ok {
		tc.SetNoDelay(true)
		tc.SetWriteBuffer(256 * 1024)
	}
	return c, nil
}
