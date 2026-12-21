package main

import (
	"flag"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"
)

const (
	weatherPNGPath  = "/tmp/dashboard_weather.png"
	tramPNGPath     = "/tmp/dashboard_tram.png"
	routesPNGPath   = "/tmp/dashboard_routes.png"
	controlsPNGPath = "/tmp/dashboard_controls.png"
	fullPNGPath     = "/tmp/dashboard_full.png"
)

var fbinkCandidates = []string{
	"/var/local/kmc/bin/fbink",
	"/tmp/fbink",
	"/mnt/us/usbnet/bin/fbink",
	"/mnt/us/apps/bin/fbink",
	"/mnt/us/libkh/bin/fbink",
	"fbink",
}

func findFBInk() (string, bool) {
	for _, candidate := range fbinkCandidates {
		if path, err := exec.LookPath(candidate); err == nil {
			return path, true
		}
	}
	return "", false
}

func drawPNGAt(path string, y int, fullClear bool) (string, error) {
	fbink, ok := findFBInk()
	if !ok {
		return "", fmt.Errorf("fbink not found")
	}

	args := []string{}
	if fullClear {
		args = append(args, "-c", "-f")
	}
	args = append(args, "-g", fmt.Sprintf("file=%s,x=0,y=%d", path, y))

	if err := exec.Command(fbink, args...).Run(); err != nil {
		return fbink, fmt.Errorf("fbink failed: %w", err)
	}
	return fbink, nil
}

func loadLocalTZ() *time.Location {
	loc, err := time.LoadLocation("Europe/Warsaw")
	if err != nil {
		return time.FixedZone("CET", 3600)
	}
	return loc
}

func setWiFiEnabled(enable bool) {
	val := "0"
	if enable {
		val = "1"
	}
	lipc, err := exec.LookPath("lipc-set-prop")
	if err != nil {
		fmt.Printf("wifi control skipped (lipc-set-prop not found, want=%s)\n", val)
		return
	}
	if err := exec.Command(lipc, "com.lab126.cmd", "wirelessEnable", val).Run(); err != nil {
		fmt.Printf("wifi control error (want=%s): %v\n", val, err)
		return
	}
	fmt.Printf("wifi wirelessEnable=%s\n", val)
}

func waitForWiFiIP(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		iface, err := net.InterfaceByName("wlan0")
		if err == nil && iface.Flags&net.FlagUp != 0 {
			addrs, err := iface.Addrs()
			if err == nil {
				for _, a := range addrs {
					if ipNet, ok := a.(*net.IPNet); ok && ipNet.IP.To4() != nil && !ipNet.IP.IsLoopback() {
						return true
					}
				}
			}
		}
		time.Sleep(1500 * time.Millisecond)
	}
	return false
}

func syncTimeIfNeeded() {
	if time.Now().Year() >= 2025 {
		return
	}
	if ntpdate, err := exec.LookPath("ntpdate"); err == nil {
		_ = exec.Command(ntpdate, "-u", "-t", "5", "pool.ntp.org", "0.pl.pool.ntp.org", "ntp-g7g.amazon.com").Run()
	}
}

func stopAndDrain(t *time.Timer) {
	if !t.Stop() {
		select {
		case <-t.C:
		default:
		}
	}
}

func main() {
	apiURL := flag.String("url", defaultWeatherURL, "Open-Meteo HTTPS JSON endpoint")
	city := flag.String("city", "Wrocław", "city label shown on weather card")
	caFile := flag.String("ca", defaultCAFile, "path to PEM CA bundle for TLS verification")
	mpkCachePath := flag.String("mpk-cache", defaultMPKCache, "path to filtered GTFS cache JSON for the configured MPK stop")
	routesCfgPath := flag.String("routes-config", defaultRoutesConfigPath, "path to TomTom routes JSON config (kept outside git)")
	touchDev := flag.String("touch", "/dev/input/event1", "evdev touch device path")
	interval := flag.Duration("interval", 30*time.Minute, "automatic weather refresh interval")
	routesInterval := flag.Duration("routes-interval", 15*time.Minute, "automatic TomTom car routes refresh interval")
	clockTick := flag.Duration("clock-tick", 60*time.Second, "local tick to advance displayed tram schedule (zero network)")
	retryInterval := flag.Duration("retry", 15*time.Second, "retry interval while offline or failing")
	duration := flag.Duration("duration", 0, "total runtime before exiting (0 = persistent until signal)")
	once := flag.Bool("once", false, "fetch and render once, then exit")
	dryRun := flag.Bool("dry-run", false, "fetch APIs and log output without calling fbink")
	previewPath := flag.String("preview", "", "optional path to write full 600x800 PNG preview")
	flag.Parse()

	fonts, fontInfo, err := loadFontSet()
	if err != nil {
		fmt.Fprintf(os.Stderr, "font load error: %v\n", err)
		os.Exit(1)
	}
	loc := loadLocalTZ()

	client, caStatus := buildHTTPClient(*caFile)
	fmt.Printf("starting kindle-dashboard (city=%s, ca=%s, fonts=[%s], weather=%s, routes=%s, clockTick=%s, retry=%s)\n",
		*city, caStatus, fontInfo, interval.String(), routesInterval.String(), clockTick.String(), retryInterval.String())

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)

	tapCh := make(chan TapEvent, 8)
	if !*once && !*dryRun {
		if dev, terr := startTouchListener(*touchDev, tapCh); terr != nil {
			fmt.Printf("touch disabled: %v\n", terr)
		} else {
			fmt.Printf("touch enabled on %s (refresh=%+v, power=%+v)\n", dev, controlRefreshHitBox, controlPowerHitBox)
		}
	}

	var endCh <-chan time.Time
	if *duration > 0 {
		endTimer := time.NewTimer(*duration)
		defer endTimer.Stop()
		endCh = endTimer.C
	}

	var lastWeather *WeatherSummary
	var lastWeatherErr error
	lastWeatherAt := ""

	var mpkCache *MPKCache
	var lastTramRows []TramRow
	var lastTramErr error
	lastTramSig := ""
	lastFeedDate := ""
	lastStopLabel := ""

	var lastRoutes []RouteResult
	lastRoutesCfgErr := ""
	lastRoutesAt := ""

	paused := false
	pausedNote := "TRYB OSZCZĘDNY\nWi-Fi wyłączone\nDotknij „Wznów”"

	drawWeatherBand := func() {
		if *dryRun {
			return
		}
		img, rerr := renderWeatherImage(fonts, lastWeather, lastWeatherErr, *retryInterval, lastWeatherAt, false)
		if rerr != nil {
			fmt.Fprintf(os.Stderr, "weather render error: %v\n", rerr)
			return
		}
		if serr := savePNG(weatherPNGPath, img); serr != nil {
			fmt.Fprintf(os.Stderr, "weather save error: %v\n", serr)
			return
		}
		if _, derr := drawPNGAt(weatherPNGPath, 0, false); derr != nil {
			fmt.Fprintf(os.Stderr, "weather draw error: %v\n", derr)
		}
	}

	drawTramBand := func() {
		if *dryRun {
			return
		}
		img, rerr := renderTramBandImage(fonts, lastStopLabel, lastTramRows, lastTramErr, lastFeedDate)
		if rerr != nil {
			fmt.Fprintf(os.Stderr, "tram render error: %v\n", rerr)
			return
		}
		if serr := savePNG(tramPNGPath, img); serr != nil {
			fmt.Fprintf(os.Stderr, "tram save error: %v\n", serr)
			return
		}
		if _, derr := drawPNGAt(tramPNGPath, tramBandY, false); derr != nil {
			fmt.Fprintf(os.Stderr, "tram draw error: %v\n", derr)
		}
	}

	drawRoutesBand := func() {
		if *dryRun {
			return
		}
		img, rerr := renderRoutesBandImage(fonts, lastRoutes, lastRoutesCfgErr, lastRoutesAt)
		if rerr != nil {
			fmt.Fprintf(os.Stderr, "routes render error: %v\n", rerr)
			return
		}
		if serr := savePNG(routesPNGPath, img); serr != nil {
			fmt.Fprintf(os.Stderr, "routes save error: %v\n", serr)
			return
		}
		if _, derr := drawPNGAt(routesPNGPath, routesBandY, false); derr != nil {
			fmt.Fprintf(os.Stderr, "routes draw error: %v\n", derr)
		}
	}

	drawControlsBand := func(isPaused, isRefreshing bool, note string) {
		if *dryRun {
			return
		}
		img, rerr := renderControlsBandImage(fonts, isPaused, isRefreshing, note)
		if rerr != nil {
			fmt.Fprintf(os.Stderr, "controls render error: %v\n", rerr)
			return
		}
		if serr := savePNG(controlsPNGPath, img); serr != nil {
			fmt.Fprintf(os.Stderr, "controls save error: %v\n", serr)
			return
		}
		if _, derr := drawPNGAt(controlsPNGPath, controlsBandY, false); derr != nil {
			fmt.Fprintf(os.Stderr, "controls draw error: %v\n", derr)
		}
	}

	drawFull := func(fullClear bool) {
		img, rerr := renderFullDashboardImage(
			fonts,
			lastWeather, lastWeatherErr, *retryInterval, lastWeatherAt,
			lastStopLabel, lastTramRows, lastTramErr, lastFeedDate,
			lastRoutes, lastRoutesCfgErr, lastRoutesAt,
			paused, false, "",
		)
		if rerr != nil {
			fmt.Fprintf(os.Stderr, "full render error: %v\n", rerr)
			return
		}
		if *previewPath != "" {
			if serr := savePNG(*previewPath, img); serr != nil {
				fmt.Fprintf(os.Stderr, "save preview error: %v\n", serr)
			} else {
				fmt.Printf("saved preview PNG to %s\n", *previewPath)
			}
		}
		if *dryRun {
			return
		}
		if serr := savePNG(fullPNGPath, img); serr != nil {
			fmt.Fprintf(os.Stderr, "full save error: %v\n", serr)
			return
		}
		if renderer, derr := drawPNGAt(fullPNGPath, 0, fullClear); derr != nil {
			fmt.Fprintf(os.Stderr, "full draw error (%s): %v\n", renderer, derr)
		} else {
			fmt.Printf("rendered full dashboard using %s (fullClear=%t)\n", renderer, fullClear)
		}
	}

	doFetchWeather := func(reason string) time.Duration {
		w, ferr := fetchWeather(client, *apiURL, *city)
		nowLocal := time.Now().In(loc)
		if ferr != nil {
			lastWeatherErr = ferr
			fmt.Printf("[%s] weather(%s) error: %v (retry in %s)\n", nowLocal.Format("15:04:05"), reason, ferr, *retryInterval)
			return *retryInterval
		}
		lastWeather = w
		lastWeatherErr = nil
		lastWeatherAt = nowLocal.Format("15:04:05")
		if w.HideDailyMax {
			fmt.Printf("[%s] weather(%s): %dC (odcz. %dC) %s, wiatr %d m/s, opady2h %d%% (max ukryte po 22:00)\n",
				lastWeatherAt, reason, w.TempC, w.ApparentC, w.Description, w.WindMS, w.RainChance2h)
		} else {
			fmt.Printf("[%s] weather(%s): %dC (odcz. %dC, max %dC@%s) %s, wiatr %d m/s (max %d@%s), opady2h %d%% (max %d%%@%s)\n",
				lastWeatherAt, reason, w.TempC, w.ApparentC, w.MaxApparentC, w.MaxApparentTime,
				w.Description, w.WindMS, w.MaxWindMS, w.MaxWindTime,
				w.RainChance2h, w.MaxRainToday, w.MaxRainTodayTime)
		}
		return *interval
	}

	// Daily GTFS schedule check only (zero network if FeedDate == today and StopCode matches).
	updateMPK := func(reason string) (changed bool) {
		nowLocal := time.Now().In(loc)
		cfg, cfgErr := loadRoutesConfig(*routesCfgPath)
		if cfgErr != nil || cfg.MPKStopCode == "" {
			lastTramRows = nil
			lastTramErr = fmt.Errorf("brak mpk_stop_code w routes.json")
			lastStopLabel = "TRAMWAJE · MPK"
			fmt.Printf("[%s] mpk(%s): missing mpk_stop_code in routes.json\n", nowLocal.Format("15:04:05"), reason)
			return lastTramSig != "NOCFG"
		}
		lastStopLabel = cfg.MPKStopLabel
		today := nowLocal.Format("20060102")
		if mpkCache == nil || mpkCache.FeedDate != today || mpkCache.StopCode != cfg.MPKStopCode {
			c, err := ensureMPKSchedule(client, *mpkCachePath, cfg.MPKStopCode, nowLocal)
			if err != nil {
				lastTramErr = err
				fmt.Printf("[%s] mpk(%s) schedule error: %v\n", nowLocal.Format("15:04:05"), reason, err)
				return lastTramSig != "ERR"
			}
			mpkCache = c
			lastFeedDate = c.FeedDate
			fmt.Printf("[%s] mpk(%s) schedule loaded: stop=%s feed=%s src=%s lines=%v deps=%d\n",
				nowLocal.Format("15:04:05"), reason, c.StopCode, c.FeedDate, c.SourceName, c.Lines, len(c.Departures))
		}

		lastTramErr = nil
		rows, sig := buildTramRows(mpkCache, nowLocal, 4)
		if sig == lastTramSig && reason == "tick" {
			return false
		}
		lastTramRows = rows
		lastTramSig = sig

		var summary []string
		for _, r := range lastTramRows {
			summary = append(summary, fmt.Sprintf("%s %s %s", r.Line, r.Headsign, r.TimeText))
		}
		fmt.Printf("[%s] mpk(%s) rows: %v\n", nowLocal.Format("15:04:05"), reason, summary)
		return true
	}

	doFetchRoutes := func(reason string) time.Duration {
		nowLocal := time.Now().In(loc)
		cfg, err := loadRoutesConfig(*routesCfgPath)
		if err != nil {
			lastRoutes = nil
			lastRoutesCfgErr = "Brak pliku routes.json (klucz TomTom)"
			lastRoutesAt = ""
			fmt.Printf("[%s] routes(%s): config missing/invalid: %v\n", nowLocal.Format("15:04:05"), reason, err)
			return *routesInterval
		}
		if cfg.APIKey == "" {
			lastRoutes = nil
			lastRoutesCfgErr = "Brak klucza API TomTom w routes.json"
			lastRoutesAt = ""
			fmt.Printf("[%s] routes(%s): empty api_key\n", nowLocal.Format("15:04:05"), reason)
			return *routesInterval
		}
		if len(cfg.Destinations) == 0 {
			lastRoutes = nil
			lastRoutesCfgErr = "Brak celów w routes.json"
			lastRoutesAt = ""
			fmt.Printf("[%s] routes(%s): no destinations configured\n", nowLocal.Format("15:04:05"), reason)
			return *routesInterval
		}

		lastRoutesCfgErr = ""
		lastRoutes = fetchAllRoutes(client, cfg)
		lastRoutesAt = nowLocal.Format("15:04")

		allErr := true
		var summary []string
		for _, r := range lastRoutes {
			if r.Err != "" {
				summary = append(summary, fmt.Sprintf("%s [%s]", r.Name, r.Err))
			} else {
				allErr = false
				summary = append(summary, fmt.Sprintf("%s %dmin (+%d)", r.Name, r.TravelMin, r.DelayMin))
			}
		}
		fmt.Printf("[%s] routes(%s): %v\n", nowLocal.Format("15:04:05"), reason, summary)
		if allErr {
			return *retryInterval
		}
		return *routesInterval
	}

	nextWeatherWait := doFetchWeather("startup")
	updateMPK("startup")
	nextRoutesWait := doFetchRoutes("startup")
	drawFull(true)

	if *once {
		return
	}

	weatherTimer := time.NewTimer(nextWeatherWait)
	defer weatherTimer.Stop()
	routesTimer := time.NewTimer(nextRoutesWait)
	defer routesTimer.Stop()
	tickTimer := time.NewTimer(*clockTick)
	defer tickTimer.Stop()

	resetTimer := func(t *time.Timer, d time.Duration) {
		stopAndDrain(t)
		t.Reset(d)
	}

	refreshWeatherAndRoutes := func(reason string) {
		drawControlsBand(false, true, "Odświeżam pogodę\ni ruch drogowy...")
		nextWeatherWait = doFetchWeather(reason)
		drawWeatherBand()
		resetTimer(weatherTimer, nextWeatherWait)

		nextRoutesWait = doFetchRoutes(reason)
		drawRoutesBand()
		resetTimer(routesTimer, nextRoutesWait)

		// Advance displayed tram rows strictly from local daily cache (no forced GTFS redownload)
		if updateMPK(reason) {
			drawTramBand()
		}
		drawControlsBand(false, false, "")
	}

	for {
		select {
		case sig := <-sigCh:
			fmt.Printf("received %s, exiting cleanly\n", sig)
			return
		case <-endCh:
			fmt.Println("duration reached, exiting cleanly")
			return
		case tap := <-tapCh:
			if controlPowerHitBox.Contains(tap.X, tap.Y) {
				if !paused {
					paused = true
					stopAndDrain(weatherTimer)
					stopAndDrain(routesTimer)
					stopAndDrain(tickTimer)
					fmt.Printf("[%s] tap (%d,%d) -> PAUSE (stopping timers, Wi-Fi OFF)\n", time.Now().In(loc).Format("15:04:05"), tap.X, tap.Y)
					setWiFiEnabled(false)
					drawControlsBand(true, false, pausedNote)
				} else {
					paused = false
					fmt.Printf("[%s] tap (%d,%d) -> RESUME (Wi-Fi ON, restoring schedule)\n", time.Now().In(loc).Format("15:04:05"), tap.X, tap.Y)
					drawControlsBand(false, true, "Łączenie z Wi-Fi...\nProszę czekać")
					setWiFiEnabled(true)
					if waitForWiFiIP(25 * time.Second) {
						fmt.Printf("[%s] wlan0 ready\n", time.Now().In(loc).Format("15:04:05"))
						syncTimeIfNeeded()
					} else {
						fmt.Printf("[%s] wlan0 wait timeout (will retry)\n", time.Now().In(loc).Format("15:04:05"))
					}
					refreshWeatherAndRoutes("resume")
					resetTimer(tickTimer, *clockTick)
				}
			} else if controlRefreshHitBox.Contains(tap.X, tap.Y) {
				if paused {
					fmt.Printf("[%s] tap (%d,%d) -> refresh ignored (paused)\n", time.Now().In(loc).Format("15:04:05"), tap.X, tap.Y)
				} else {
					fmt.Printf("[%s] tap (%d,%d) -> refresh (weather + routes)\n", time.Now().In(loc).Format("15:04:05"), tap.X, tap.Y)
					refreshWeatherAndRoutes("touch")
				}
			} else {
				fmt.Printf("[%s] tap (%d,%d)\n", time.Now().In(loc).Format("15:04:05"), tap.X, tap.Y)
			}
		case <-weatherTimer.C:
			if !paused {
				nextWeatherWait = doFetchWeather("timer")
				drawWeatherBand()
				resetTimer(weatherTimer, nextWeatherWait)
			}
		case <-routesTimer.C:
			if !paused {
				nextRoutesWait = doFetchRoutes("timer")
				drawRoutesBand()
				resetTimer(routesTimer, nextRoutesWait)
			}
		case <-tickTimer.C:
			if !paused {
				if updateMPK("tick") {
					drawTramBand()
				}
				resetTimer(tickTimer, *clockTick)
			}
		}
	}
}
