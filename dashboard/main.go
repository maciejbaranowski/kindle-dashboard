package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"
)

const (
	weatherPNGPath = "/tmp/dashboard_weather.png"
	tramPNGPath    = "/tmp/dashboard_tram.png"
	fullPNGPath    = "/tmp/dashboard_full.png"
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

func main() {
	apiURL := flag.String("url", defaultWeatherURL, "Open-Meteo HTTPS JSON endpoint")
	city := flag.String("city", "Wrocław", "city label shown on weather card")
	caFile := flag.String("ca", defaultCAFile, "path to PEM CA bundle for TLS verification")
	mpkCachePath := flag.String("mpk-cache", defaultMPKCache, "path to filtered GTFS cache JSON for Kępińska 23018")
	touchDev := flag.String("touch", "/dev/input/event1", "evdev touch device path")
	interval := flag.Duration("interval", 30*time.Minute, "automatic weather refresh interval")
	mpkInterval := flag.Duration("mpk-interval", 60*time.Second, "automatic live tram position refresh interval")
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
	fmt.Printf("starting kindle-dashboard (city=%s, ca=%s, fonts=[%s], weather=%s, mpk=%s, retry=%s)\n",
		*city, caStatus, fontInfo, interval.String(), mpkInterval.String(), retryInterval.String())

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)

	tapCh := make(chan TapEvent, 8)
	if !*once && !*dryRun {
		if dev, terr := startTouchListener(*touchDev, tapCh); terr != nil {
			fmt.Printf("touch disabled: %v\n", terr)
		} else {
			fmt.Printf("touch enabled on %s (refresh hitbox: %+v)\n", dev, refreshButtonHitBox)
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
	lastTramLiveOK := false
	lastTramAt := ""

	drawWeatherBand := func(refreshing bool) {
		if *dryRun {
			return
		}
		img, rerr := renderWeatherImage(fonts, lastWeather, lastWeatherErr, *retryInterval, lastWeatherAt, refreshing, false)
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
		img, rerr := renderTramBandImage(fonts, lastTramRows, lastTramErr, lastTramLiveOK, lastTramAt)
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

	drawFull := func(fullClear bool) {
		img, rerr := renderFullDashboardImage(
			fonts,
			lastWeather, lastWeatherErr, *retryInterval, lastWeatherAt, false,
			lastTramRows, lastTramErr, lastTramLiveOK, lastTramAt,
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
		fmt.Printf("[%s] weather(%s): %dC (odcz. %dC) %s, wiatr %d m/s, opady2h %d%%\n",
			lastWeatherAt, reason, w.TempC, w.ApparentC, w.Description, w.WindMS, w.RainChance2h)
		return *interval
	}

	doFetchMPK := func(reason string) time.Duration {
		nowLocal := time.Now().In(loc)
		today := nowLocal.Format("20060102")
		if mpkCache == nil || mpkCache.FeedDate != today {
			c, err := ensureMPKSchedule(client, *mpkCachePath, nowLocal)
			if err != nil {
				lastTramErr = err
				lastTramLiveOK = false
				fmt.Printf("[%s] mpk(%s) schedule error: %v (retry in %s)\n", nowLocal.Format("15:04:05"), reason, err, *retryInterval)
				return *retryInterval
			}
			mpkCache = c
			fmt.Printf("[%s] mpk(%s) schedule loaded: feed=%s src=%s lines=%v deps=%d\n",
				nowLocal.Format("15:04:05"), reason, c.FeedDate, c.SourceName, c.Lines, len(c.Departures))
		}

		vehicles, vErr := fetchLiveTrams(client, mpkCache.Lines)
		if vErr != nil {
			lastTramLiveOK = false
			fmt.Printf("[%s] mpk(%s) live GPS error: %v\n", nowLocal.Format("15:04:05"), reason, vErr)
		} else {
			lastTramLiveOK = true
		}

		lastTramErr = nil
		lastTramRows = buildTramRows(mpkCache, vehicles, nowLocal, 4)
		lastTramAt = nowLocal.Format("15:04")

		var summary []string
		for _, r := range lastTramRows {
			pos := r.Position
			if pos == "" {
				pos = "-"
			}
			summary = append(summary, fmt.Sprintf("%s %s %s [%s]", r.Line, r.Headsign, r.TimeText, pos))
		}
		fmt.Printf("[%s] mpk(%s) rows(live=%t): %v\n", nowLocal.Format("15:04:05"), reason, lastTramLiveOK, summary)
		return *mpkInterval
	}

	nextWeatherWait := doFetchWeather("startup")
	nextMPKWait := doFetchMPK("startup")
	drawFull(true)

	if *once {
		return
	}

	weatherTimer := time.NewTimer(nextWeatherWait)
	defer weatherTimer.Stop()
	mpkTimer := time.NewTimer(nextMPKWait)
	defer mpkTimer.Stop()

	resetTimer := func(t *time.Timer, d time.Duration) {
		if !t.Stop() {
			select {
			case <-t.C:
			default:
			}
		}
		t.Reset(d)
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
			if refreshButtonHitBox.Contains(tap.X, tap.Y) {
				fmt.Printf("[%s] tap (%d,%d) -> refresh button\n", time.Now().In(loc).Format("15:04:05"), tap.X, tap.Y)
				drawWeatherBand(true)
				nextWeatherWait = doFetchWeather("touch")
				drawWeatherBand(false)
				resetTimer(weatherTimer, nextWeatherWait)

				nextMPKWait = doFetchMPK("touch")
				drawTramBand()
				resetTimer(mpkTimer, nextMPKWait)
			} else {
				fmt.Printf("[%s] tap (%d,%d)\n", time.Now().In(loc).Format("15:04:05"), tap.X, tap.Y)
			}
		case <-weatherTimer.C:
			nextWeatherWait = doFetchWeather("timer")
			drawWeatherBand(false)
			resetTimer(weatherTimer, nextWeatherWait)
		case <-mpkTimer.C:
			nextMPKWait = doFetchMPK("timer")
			drawTramBand()
			resetTimer(mpkTimer, nextMPKWait)
		}
	}
}
