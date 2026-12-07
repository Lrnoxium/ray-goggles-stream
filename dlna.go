// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"time"
)

// soap sends one AVTransport SOAP action to the renderer's control URL.
func soap(controlURL, action, body string) error {
	env := `<?xml version="1.0" encoding="utf-8"?>` +
		`<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/">` +
		`<s:Body>` + body + `</s:Body></s:Envelope>`
	req, err := http.NewRequest("POST", controlURL, bytes.NewBufferString(env))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	req.Header.Set("SOAPAction", `"urn:schemas-upnp-org:service:AVTransport:1#`+action+`"`)
	req.Header.Set("Connection", "close")
	client := &http.Client{Timeout: 6 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("SOAP %s -> HTTP %d: %s", action, resp.StatusCode, string(data))
	}
	return nil
}

func didl(uri, title string) string {
	// minimal DIDL-Lite describing a live video stream
	meta := `<DIDL-Lite xmlns="urn:schemas-upnp-org:metadata-1-0/DIDL-Lite/" ` +
		`xmlns:dc="http://purl.org/dc/elements/1.1/" ` +
		`xmlns:upnp="urn:schemas-upnp-org:metadata-1-0/upnp/">` +
		`<item id="0" parentID="-1" restricted="1">` +
		`<dc:title>` + xmlEscape(title) + `</dc:title>` +
		`<upnp:class>object.item.videoItem</upnp:class>` +
		`<res protocolInfo="http-get:*:video/mp2t:DLNA.ORG_OP=00;DLNA.ORG_CI=0;DLNA.ORG_FLAGS=05700000000000000000000000000000">` +
		xmlEscape(uri) + `</res></item></DIDL-Lite>`
	return meta
}

func setURIAndPlay(controlURL, uri string) error {
	meta := xmlEscape(didl(uri, "Ray"))
	body := `<u:SetAVTransportURI xmlns:u="urn:schemas-upnp-org:service:AVTransport:1">` +
		`<InstanceID>0</InstanceID>` +
		`<CurrentURI>` + xmlEscape(uri) + `</CurrentURI>` +
		`<CurrentURIMetaData>` + meta + `</CurrentURIMetaData>` +
		`</u:SetAVTransportURI>`
	if err := soap(controlURL, "SetAVTransportURI", body); err != nil {
		return err
	}
	play := `<u:Play xmlns:u="urn:schemas-upnp-org:service:AVTransport:1">` +
		`<InstanceID>0</InstanceID><Speed>1</Speed></u:Play>`
	return soap(controlURL, "Play", play)
}

func stopRenderer(controlURL string) error {
	body := `<u:Stop xmlns:u="urn:schemas-upnp-org:service:AVTransport:1">` +
		`<InstanceID>0</InstanceID></u:Stop>`
	return soap(controlURL, "Stop", body)
}

func xmlEscape(s string) string {
	r := s
	repl := []struct{ a, b string }{
		{"&", "&amp;"}, {"<", "&lt;"}, {">", "&gt;"}, {"\"", "&quot;"}, {"'", "&apos;"},
	}
	for _, p := range repl {
		r = replaceAll(r, p.a, p.b)
	}
	return r
}

func replaceAll(s, a, b string) string {
	out := ""
	for {
		i := indexOf(s, a)
		if i < 0 {
			return out + s
		}
		out += s[:i] + b
		s = s[i+len(a):]
	}
}

func indexOf(s, sub string) int {
	return bytesIndex([]byte(s), []byte(sub))
}

func bytesIndex(s, sub []byte) int { return bytes.Index(s, sub) }
