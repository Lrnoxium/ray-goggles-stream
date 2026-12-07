// SPDX-License-Identifier: GPL-3.0-only
// Ray for Windows — mirror the PC screen to DJI Goggles 2 over a USB cable (real-time, Virtual
// Flight) or over Wi-Fi (DLNA, the same streaming chain as the Android app).
package main

import (
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"sync"
	"time"
)

const (
	appVersion  = "1.1.2"
	controlAddr = "127.0.0.1:7777"
	streamPort  = "7780"
)

type App struct {
	enc   *Encoder
	hub   *Hub
	cable *Cable

	usbMu      sync.Mutex
	usbState   string // present, absent, speed, driver (cached for the idle screen)
	usbStateAt time.Time

	mu            sync.Mutex
	active        bool // the user pressed Start (streaming wanted)
	sessGen       int
	chosen        *Renderer
	streamURL     string
	lastErr       string
	firstStreamAt time.Time
	prefs         Prefs
	armRec        bool // "Kayıtla başlat": record as soon as the stream is live (like the phone)
}

// takeArm consumes an armed recording.
func (a *App) takeArm() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	armed := a.armRec
	a.armRec = false
	return armed
}

func main() {
	// One Ray at a time: a second start brings the running one's window to the front.
	panel := "http://" + controlAddr + "/"
	ln, err := net.Listen("tcp", controlAddr)
	if err != nil {
		for i := 0; i < 15; i++ { // it may still be opening its window
			if focusExistingWindow() {
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
		openBrowser(panel) // an older Ray that runs in the browser
		return
	}

	moveOldDataFiles()
	// Ray keeps no log file. Older versions wrote raywin.log to the data folder: remove it.
	log.SetOutput(io.Discard)
	os.Remove(dataPath("raywin.log"))
	log.Printf("Ray for Windows %s starting (Store package: %v)", appVersion, isPackaged())
	logInterfaces()
	loadLicense()

	app := &App{}
	app.hub = &Hub{}
	app.enc = &Encoder{hub: app.hub}
	app.prefs = loadPrefs()
	app.enc.setLevel(app.prefs.Quality)
	app.enc.setAudio(app.prefs.Audio)
	vol.set(app.prefs.Volume, app.prefs.Muted, app.prefs.Follow)
	app.cable = newCable()
	app.cable.onLive = func(model string) {
		if app.takeArm() {
			go func() { time.Sleep(700 * time.Millisecond); app.cable.startRecording() }()
		}
	}
	app.cable.onEnded = func(model string, since time.Time) {
		if !since.IsZero() {
			addHistory(HistEntry{Device: model, Kind: "cable", Start: since.UnixMilli(), Dur: int64(time.Since(since).Seconds())})
		}
	}

	app.hub.onClient = func(connected bool) {
		app.enc.clientChanged(connected)
		app.mu.Lock()
		if connected && app.firstStreamAt.IsZero() {
			app.firstStreamAt = time.Now()
		}
		app.mu.Unlock()
		if connected && app.takeArm() {
			go func() { time.Sleep(700 * time.Millisecond); app.enc.startRecording() }()
		}
		log.Printf("goggles connected=%v", connected)
	}

	go func() {
		mux := http.NewServeMux()
		mux.HandleFunc("/live.ts", app.hub.serve)
		mux.HandleFunc("/live", app.hub.serve)
		log.Printf("stream server on :%s", streamPort)
		ln, err := net.Listen("tcp", ":"+streamPort)
		if err != nil {
			log.Printf("stream server error: %v", err)
			return
		}
		if err := http.Serve(liveListener{ln}, mux); err != nil {
			log.Printf("stream server error: %v", err)
		}
	}()

	mux := http.NewServeMux()
	mux.HandleFunc("/", app.handleUI)
	mux.HandleFunc("/api/status", app.handleStatus)
	mux.HandleFunc("/api/start", app.handleStart)
	mux.HandleFunc("/api/stop", app.handleStop)
	mux.HandleFunc("/api/settings", app.handleSettings)
	mux.HandleFunc("/api/record", app.handleRecord)
	mux.HandleFunc("/api/recordings", app.handleRecordings)
	mux.HandleFunc("/api/openfolder", app.handleOpenFolder)
	mux.HandleFunc("/api/history", app.handleHistory)
	mux.HandleFunc("/api/license", app.handleLicense)
	mux.Handle("/rec/", http.StripPrefix("/rec/", http.FileServer(http.Dir(recordingsDir()))))

	go func() {
		if err := http.Serve(ln, mux); err != nil {
			log.Printf("control server error: %v", err)
		}
	}()
	log.Printf("control panel on %s", panel)

	// Ray's own window; closing it quits Ray. Without WebView2 the panel opens in the browser.
	if os.Getenv("RAY_BROWSER") == "" {
		app.mu.Lock()
		look, place := winLook{app.prefs.Theme, app.prefs.Icon}, app.prefs.Window
		app.mu.Unlock()
		ok, last := runWindow(panel, look, place, func(p *WinPlace) { app.savePlace(p); app.shutdown() })
		app.savePlace(last)
		if ok {
			log.Printf("window closed: quitting")
			app.shutdown()
			return
		}
	}
	openBrowser(panel)
	select {}
}

func (a *App) savePlace(p *WinPlace) {
	if p == nil {
		return
	}
	a.mu.Lock()
	a.prefs.Window = p
	pr := a.prefs
	a.mu.Unlock()
	savePrefs(pr)
}

// shutdown ends streaming like Stop does and finishes any recording before Ray quits; ffmpeg
// processes still running are ended with Ray (they're in its job object).
func (a *App) shutdown() {
	done := make(chan struct{})
	go func() {
		defer close(done)
		if a.cable.isActive() {
			a.cable.Stop()
		}
		a.cable.stopRecording()
		a.stopWifi()
	}()
	select {
	case <-done:
	case <-time.After(8 * time.Second):
		log.Printf("shutdown: timed out")
	}
	log.Printf("Ray stopped")
}

func openBrowser(url string) { _ = exec.Command("cmd", "/c", "start", "", url).Start() }

func (a *App) handleUI(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write([]byte(uiHTML))
}

func (a *App) deviceName() string {
	if a.chosen == nil {
		return ""
	}
	if a.chosen.FriendlyName != "" {
		return a.chosen.FriendlyName
	}
	return a.chosen.Addr
}

// usbPresence scans for the goggles at most every 1.5 s, and never during a cable session.
func (a *App) usbPresence() string {
	if a.cable.isActive() {
		return "present"
	}
	a.usbMu.Lock()
	defer a.usbMu.Unlock()
	if time.Since(a.usbStateAt) > 1500*time.Millisecond {
		a.usbState = gogglesState()
		a.usbStateAt = time.Now()
	}
	return a.usbState
}

func (a *App) handleStatus(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	dev := a.deviceName()
	errMsg := a.lastErr
	active := a.active
	p := a.prefs
	a.mu.Unlock()
	phase, model, cErr, cStats := a.cable.status()
	a.mu.Lock()
	since := a.firstStreamAt
	armed := a.armRec
	a.mu.Unlock()
	nums := a.enc.liveNumbers()
	cNums, cSince := a.cable.liveNumbers()
	if a.cable.isActive() {
		nums, since = cNums, cSince
	}
	recSince := a.enc.recordingSince()
	if t := a.cable.rec.since(); !t.IsZero() {
		recSince = t
	}
	ms := func(t time.Time) int64 {
		if t.IsZero() {
			return 0
		}
		return t.UnixMilli()
	}
	usb := ""
	if !active { // no USB scans while Wi-Fi streams
		usb = a.usbPresence()
	}
	writeJSON(w, map[string]any{
		"active":    active,
		"streaming": a.hub.hasClient(),
		"recording": a.enc.recording() || a.cable.rec.active(),
		"stats":     a.enc.stats(),
		"device":    dev,
		"error":     errMsg,
		"lang":      p.Lang, "theme": p.Theme, "palette": p.Palette,
		"quality": p.Quality, "audio": p.Audio, "mode": p.Mode,
		"icon": p.Icon, "prefDevice": p.Device, "seen": append([]string{}, p.Seen...),
		"vol": p.Volume, "muted": p.Muted, "follow": p.Follow, "win": winLevel(p.Mode),
		"license": license.status(), "version": appVersion,
		"live": nums, "since": ms(since), "recSince": ms(recSince), "armed": armed, "now": time.Now().UnixMilli(),
		"cable": map[string]any{
			"active": a.cable.isActive(), "phase": phase, "model": model,
			"error": cErr, "stats": cStats, "usb": usb,
		},
	})
}

func (a *App) handleStart(w http.ResponseWriter, r *http.Request) {
	if needLicense(w) {
		return
	}
	if r.URL.Query().Get("mode") == "cable" {
		a.startCable(w)
		return
	}
	a.mu.Lock()
	if a.active {
		a.mu.Unlock()
		writeJSON(w, map[string]any{"ok": true, "device": a.deviceName()})
		return
	}
	a.lastErr = ""
	a.mu.Unlock()

	level := atoiDefault(r.URL.Query().Get("level"), a.prefs.Quality)
	if !a.enc.isRunning() {
		a.enc.setLevel(level)
	}

	sc := scan(4 * time.Second)
	var pick *Renderer
	a.mu.Lock()
	want := a.prefs.Device
	a.mu.Unlock()
	for i := range sc.Renderers { // the device chosen in Settings, if it is there
		if want != "" && sc.Renderers[i].FriendlyName == want {
			pick = &sc.Renderers[i]
		}
	}
	for i := range sc.Renderers {
		if pick == nil && sc.Renderers[i].looksLikeGoggles() {
			pick = &sc.Renderers[i]
			break
		}
	}
	if pick == nil && len(sc.Renderers) > 0 {
		pick = &sc.Renderers[0]
	}
	if pick == nil {
		msg := "not_found"
		if len(sc.RawNames) == 0 && sc.Replies == 0 {
			msg = "firewall"
		}
		a.setErr(msg)
		writeJSON(w, map[string]any{"ok": false, "error": msg})
		return
	}
	localIP, err := localAddrFor(pick.Addr)
	if err != nil {
		a.setErr("localip")
		writeJSON(w, map[string]any{"ok": false, "error": "localip"})
		return
	}

	// like the phone: the encoder is already producing frames before the goggles are told to play
	a.enc.Start()
	url := "http://" + localIP + ":" + streamPort + "/live.ts"
	log.Printf("telling %q to play %s (via %s)", pick.FriendlyName, url, ifaceNameFor(localIP))
	if err := setURIAndPlay(pick.ControlURL, url); err != nil {
		log.Printf("SetAVTransportURI/Play failed: %v", err)
		if !a.enc.recording() {
			a.enc.Stop()
		}
		a.setErr("play")
		writeJSON(w, map[string]any{"ok": false, "error": "play"})
		return
	}

	a.mu.Lock()
	if n := pick.FriendlyName; n != "" { // remember it for the device picker, newest first
		seen := []string{n}
		for _, s := range a.prefs.Seen {
			if s != n && len(seen) < 6 {
				seen = append(seen, s)
			}
		}
		a.prefs.Seen = seen
		savePrefs(a.prefs)
	}
	a.chosen = pick
	a.streamURL = url
	a.active = true
	a.firstStreamAt = time.Time{}
	a.sessGen++
	gen := a.sessGen
	a.mu.Unlock()
	go a.keeper(gen)
	writeJSON(w, map[string]any{"ok": true, "device": pick.FriendlyName})
}

// keeper mirrors the phone's Wi-Fi loop: if the goggles aren't pulling the stream, tell them again.
func (a *App) keeper(gen int) {
	lastPush := time.Now()
	for {
		time.Sleep(500 * time.Millisecond)
		a.mu.Lock()
		alive := a.active && a.sessGen == gen
		r := a.chosen
		url := a.streamURL
		a.mu.Unlock()
		if !alive {
			return
		}
		if a.hub.hasClient() {
			lastPush = time.Now()
			continue
		}
		if time.Since(lastPush) < 8*time.Second || r == nil {
			continue
		}
		log.Printf("goggles not pulling; re-sending SetAVTransportURI")
		if err := setURIAndPlay(r.ControlURL, url); err != nil {
			log.Printf("re-push failed: %v", err)
		}
		lastPush = time.Now()
	}
}

// startCable mirrors the phone: no goggles on the cable means a "not found" popup, not a start.
func (a *App) startCable(w http.ResponseWriter) {
	if a.cable.isActive() {
		writeJSON(w, map[string]any{"ok": true})
		return
	}
	a.usbMu.Lock()
	st := gogglesState()
	a.usbState, a.usbStateAt = st, time.Now()
	a.usbMu.Unlock()
	log.Printf("cable start: goggles %s", st)
	switch st {
	case "driver":
		writeJSON(w, map[string]any{"ok": false, "error": "driver"})
		return
	case "absent":
		writeJSON(w, map[string]any{"ok": false, "error": "not_found"})
		return
	}
	a.cable.Start()
	writeJSON(w, map[string]any{"ok": true})
}

func (a *App) handleStop(w http.ResponseWriter, r *http.Request) {
	if a.cable.isActive() { // like the phone, Stop also ends a recording
		a.cable.Stop()
		a.cable.stopRecording()
		writeJSON(w, map[string]any{"ok": true})
		return
	}
	a.stopWifi()
	writeJSON(w, map[string]any{"ok": true})
}

// stopWifi ends a Wi-Fi session: tells the goggles to stop, finishes a recording, notes history.
func (a *App) stopWifi() {
	a.mu.Lock()
	c := a.chosen
	a.active = false
	a.sessGen++
	start := a.firstStreamAt
	dev := a.deviceName()
	a.firstStreamAt = time.Time{}
	a.mu.Unlock()
	stopped := make(chan struct{})
	if c != nil {
		go func() { stopRenderer(c.ControlURL); close(stopped) }()
	} else {
		close(stopped)
	}
	a.hub.dropClient()
	a.enc.stopRecording()
	a.enc.Stop()
	if !start.IsZero() {
		addHistory(HistEntry{Device: dev + " · Wi-Fi", Start: start.UnixMilli(), Dur: int64(time.Since(start).Seconds())})
	}
	select { // the goggles' Stop reply, briefly (it matters when Ray is quitting)
	case <-stopped:
	case <-time.After(1500 * time.Millisecond):
	}
}

func (a *App) handleSettings(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	a.mu.Lock()
	p := a.prefs
	if v := q.Get("lang"); v != "" {
		p.Lang = v
	}
	if v := q.Get("theme"); v != "" {
		p.Theme = v
	}
	if v := q.Get("palette"); v != "" {
		p.Palette = v
	}
	if v := q.Get("quality"); v != "" {
		p.Quality = atoiDefault(v, p.Quality)
	}
	if v := q.Get("audio"); v != "" {
		p.Audio = v == "1" || v == "true"
	}
	if v := q.Get("mode"); v == "cable" || v == "wifi" {
		p.Mode = v
	}
	if v := q.Get("icon"); v != "" {
		p.Icon = v
	}
	if q.Has("device") {
		p.Device = q.Get("device")
	}
	if v := q.Get("vol"); v != "" {
		p.Volume = max(0, min(100, atoiDefault(v, p.Volume)))
	}
	if v := q.Get("muted"); v != "" {
		p.Muted = v == "1"
	}
	if v := q.Get("follow"); v != "" {
		p.Follow = v == "1"
	}
	vol.set(p.Volume, p.Muted, p.Follow)
	lookChanged := p.Theme != a.prefs.Theme || p.Icon != a.prefs.Icon
	a.prefs = p
	a.mu.Unlock()
	savePrefs(p)
	if lookChanged {
		windowLook(winLook{p.Theme, p.Icon})
	}
	if !a.enc.isRunning() {
		a.enc.setLevel(p.Quality)
	}
	a.enc.setAudio(p.Audio)
	writeJSON(w, map[string]any{"ok": true})
}

func (a *App) handleRecord(w http.ResponseWriter, r *http.Request) {
	if q := r.URL.Query(); (q.Get("arm") == "1" || q.Get("on") == "1" || q.Get("on") == "true") && needLicense(w) {
		return
	}
	if arm := r.URL.Query().Get("arm"); arm != "" { // before Start: record once the stream is live
		a.mu.Lock()
		a.armRec = arm == "1"
		armed := a.armRec
		a.mu.Unlock()
		writeJSON(w, map[string]any{"ok": true, "armed": armed})
		return
	}
	on := r.URL.Query().Get("on")
	a.mu.Lock()
	mode := a.prefs.Mode
	a.mu.Unlock()
	if a.cable.rec.active() || (on == "1" && (a.cable.isActive() || mode == "cable") && !a.enc.recording()) {
		if on == "1" || on == "true" {
			err := a.cable.startRecording()
			writeJSON(w, map[string]any{"ok": err == nil, "recording": a.cable.rec.active()})
			return
		}
		a.cable.stopRecording()
		writeJSON(w, map[string]any{"ok": true, "recording": false})
		return
	}
	if on == "1" || on == "true" {
		if !a.enc.isRunning() {
			a.enc.setLevel(a.prefs.Quality)
			a.enc.Start()
		}
		_, err := a.enc.startRecording()
		writeJSON(w, map[string]any{"ok": err == nil, "recording": a.enc.recording()})
		return
	}
	a.enc.stopRecording()
	a.mu.Lock()
	active := a.active
	a.mu.Unlock()
	if !active {
		a.enc.Stop()
	}
	writeJSON(w, map[string]any{"ok": true, "recording": false})
}

func (a *App) handleRecordings(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if p, ok := recordingPath(q.Get("open")); ok {
		openRecording(p)
	}
	if p, ok := recordingPath(q.Get("reveal")); ok {
		revealRecording(p)
	}
	writeJSON(w, map[string]any{"files": recordingDetails()})
}

func (a *App) handleOpenFolder(w http.ResponseWriter, r *http.Request) {
	openRecordingsFolder()
	writeJSON(w, map[string]any{"ok": true})
}

func (a *App) handleHistory(w http.ResponseWriter, r *http.Request) {
	h := loadHistory()
	if h == nil {
		h = []HistEntry{}
	}
	writeJSON(w, map[string]any{"history": h})
}

// winLevel is the Windows playback level for the sound panel (Wi-Fi mode only); -1 when unknown.
func winLevel(mode string) map[string]any {
	if mode != "wifi" {
		return map[string]any{"pct": -1}
	}
	pct, muted, ok := windowsVolumeCached()
	if !ok {
		return map[string]any{"pct": -1}
	}
	return map[string]any{"pct": pct, "muted": muted}
}

func (a *App) setErr(s string) { a.mu.Lock(); a.lastErr = s; a.mu.Unlock(); log.Printf("error: %s", s) }

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func atoiDefault(s string, d int) int {
	if s == "" {
		return d
	}
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return d
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// logInterfaces records the network adapters (name + IPv4), so the log shows whether the PC
// streams over Wi-Fi or Ethernet.
func logInterfaces() {
	ifs, _ := net.Interfaces()
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil {
				log.Printf("adapter %q = %s", ifc.Name, ipn.IP)
			}
		}
	}
}

func ifaceNameFor(ip string) string {
	ifs, _ := net.Interfaces()
	for _, ifc := range ifs {
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && ipn.IP.String() == ip {
				return ifc.Name
			}
		}
	}
	return "?"
}
