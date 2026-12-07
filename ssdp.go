// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Renderer is a discovered UPnP/DLNA media renderer (the goggles' built-in player).
type Renderer struct {
	FriendlyName string
	Location     string // device description URL
	ControlURL   string // absolute AVTransport control URL
	Addr         string // renderer IP (host only)
}

func (r Renderer) looksLikeGoggles() bool {
	n := strings.ToLower(r.FriendlyName)
	return strings.Contains(n, "goggle") || strings.Contains(n, "dji") || strings.Contains(n, "fpv")
}

var reLocation = regexp.MustCompile(`(?i)LOCATION:\s*(\S+)`)

var searchTargets = []string{
	"urn:schemas-upnp-org:service:AVTransport:1",
	"urn:schemas-upnp-org:device:MediaRenderer:1",
	"ssdp:all",
}

// localIPv4s lists this machine's usable IPv4 addresses (one per interface), so we can
// send the SSDP search out EVERY network (Wi-Fi, Ethernet, mobile hotspot) — the goggles
// may be on any of them.
func localIPv4s() []net.IP {
	var ips []net.IP
	ifaces, _ := net.Interfaces()
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip4 := ip.To4(); ip4 != nil && !ip4.IsLoopback() {
				ips = append(ips, ip4)
			}
		}
	}
	return ips
}

// ScanResult is a diagnostic snapshot of everything SSDP found.
type ScanResult struct {
	Renderers []Renderer // devices that expose AVTransport (controllable)
	RawNames  []string   // friendlyName of every UPnP device that answered (even non-renderers)
	Replies   int        // total SSDP replies seen
}

// discover runs an SSDP M-SEARCH on every interface and returns renderers with AVTransport.
func discover(timeout time.Duration) ([]Renderer, error) {
	sc := scan(timeout)
	return sc.Renderers, nil
}

// scan is the full, logged discovery used by both start and the diagnostics button.
func scan(timeout time.Duration) ScanResult {
	ips := localIPv4s()
	log.Printf("scan: interfaces = %v", ips)
	dst := &net.UDPAddr{IP: net.IPv4(239, 255, 255, 250), Port: 1900}

	var mu sync.Mutex
	seenLoc := map[string]bool{}
	seenName := map[string]bool{}
	res := ScanResult{}

	var wg sync.WaitGroup
	searchOne := func(bind string) {
		defer wg.Done()
		conn, err := net.ListenPacket("udp4", bind)
		if err != nil {
			log.Printf("scan: bind %s failed: %v", bind, err)
			return
		}
		defer conn.Close()
		// fire the search a few times (UDP can drop)
		for round := 0; round < 2; round++ {
			for _, st := range searchTargets {
				msg := "M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\n" +
					"MAN: \"ssdp:discover\"\r\nMX: 2\r\nST: " + st + "\r\n\r\n"
				conn.WriteTo([]byte(msg), dst)
			}
			time.Sleep(150 * time.Millisecond)
		}
		deadline := time.Now().Add(timeout)
		conn.SetReadDeadline(deadline)
		buf := make([]byte, 8192)
		for time.Now().Before(deadline) {
			n, src, err := conn.ReadFrom(buf)
			if err != nil {
				break
			}
			mu.Lock()
			res.Replies++
			mu.Unlock()
			m := reLocation.FindStringSubmatch(string(buf[:n]))
			if m == nil {
				conn.SetReadDeadline(deadline)
				continue
			}
			loc := strings.TrimSpace(m[1])
			mu.Lock()
			dup := seenLoc[loc]
			seenLoc[loc] = true
			mu.Unlock()
			if dup {
				conn.SetReadDeadline(deadline)
				continue
			}
			log.Printf("scan: reply from %v LOCATION=%s", src, loc)
			r, hasAV := fetchDeviceInfo(loc)
			mu.Lock()
			if r.FriendlyName != "" && !seenName[r.FriendlyName] {
				seenName[r.FriendlyName] = true
				res.RawNames = append(res.RawNames, r.FriendlyName)
			}
			if hasAV {
				res.Renderers = append(res.Renderers, r)
				log.Printf("scan: RENDERER name=%q ctrl=%s", r.FriendlyName, r.ControlURL)
			} else {
				log.Printf("scan: device (no AVTransport) name=%q", r.FriendlyName)
			}
			mu.Unlock()
			conn.SetReadDeadline(deadline)
		}
	}

	// one socket per interface IP, plus a default-route socket
	binds := []string{":0"}
	for _, ip := range ips {
		binds = append(binds, net.JoinHostPort(ip.String(), "0"))
	}
	for _, b := range binds {
		wg.Add(1)
		go searchOne(b)
	}
	wg.Wait()
	log.Printf("scan done: %d replies, %d named devices, %d renderers",
		res.Replies, len(res.RawNames), len(res.Renderers))
	return res
}

// fetchDeviceInfo loads the device description. The bool reports whether it exposes
// AVTransport (i.e. it is a controllable renderer). The Renderer (name/addr) is filled
// in either way, so diagnostics can list every device that answered.
func fetchDeviceInfo(loc string) (Renderer, bool) {
	host := ""
	if u, err := url.Parse(loc); err == nil {
		host = u.Hostname()
	}
	r := Renderer{Location: loc, Addr: host}
	client := &http.Client{Timeout: 4 * time.Second}
	resp, err := client.Get(loc)
	if err != nil {
		log.Printf("fetchDevice %s: %v", loc, err)
		return r, false
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	xml := string(body)

	r.FriendlyName = strings.TrimSpace(firstGroup(`(?is)<friendlyName>(.*?)</friendlyName>`, xml))
	if r.FriendlyName == "" {
		r.FriendlyName = host
	}
	// find the AVTransport service block and its controlURL
	ctrl := ""
	for _, svc := range splitServices(xml) {
		if strings.Contains(strings.ToLower(svc), "avtransport") {
			ctrl = firstGroup(`(?is)<controlURL>(.*?)</controlURL>`, svc)
			if ctrl != "" {
				break
			}
		}
	}
	if ctrl == "" {
		return r, false
	}
	base := firstGroup(`(?is)<URLBase>(.*?)</URLBase>`, xml)
	r.ControlURL = resolveURL(loc, base, ctrl)
	return r, true
}

func splitServices(xml string) []string {
	re := regexp.MustCompile(`(?is)<service>.*?</service>`)
	return re.FindAllString(xml, -1)
}

func firstGroup(pat, s string) string {
	m := regexp.MustCompile(pat).FindStringSubmatch(s)
	if m == nil {
		return ""
	}
	return m[1]
}

func resolveURL(loc, base, ref string) string {
	ref = strings.TrimSpace(ref)
	if strings.HasPrefix(strings.ToLower(ref), "http") {
		return ref
	}
	b := strings.TrimSpace(base)
	if b == "" {
		b = loc
	}
	bu, err := url.Parse(b)
	if err != nil {
		return ref
	}
	ru, err := url.Parse(ref)
	if err != nil {
		return ref
	}
	return bu.ResolveReference(ru).String()
}

//

// localAddrFor returns this machine's IPv4 that routes to the given remote host.
func localAddrFor(remote string) (string, error) {
	c, err := net.Dial("udp4", net.JoinHostPort(remote, "1900"))
	if err != nil {
		return "", err
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).IP.String(), nil
}
