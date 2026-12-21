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

const renderedPNGPath = "/tmp/dashboard.png"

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

func drawPNG(path string, fullClear bool) (string, error) {
	fbink, ok := findFBInk()
	if !ok {
		return "", fmt.Errorf("fbink not found")
	}

	args := []string{}
	if fullClear {
		args = append(args, "-c", "-f")
	}
	args = append(args, "-g", fmt.Sprintf("file=%s,x=0,y=0", path))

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
	touchDev := flag.String("touch", "/dev/input/event1", "evdev touch device path")
	interval := flag.Duration("interval", 30*time.Minute, "automatic refresh interval after successful fetch")
	retryInterval := flag.Duration("retry", 15*time.Second, "retry interval while offline or failing")
	duration := flag.Duration("duration", 0, "total runtime before exiting (0 = persistent until signal)")
	once := flag.Bool("once", false, "fetch and render once, then exit")
	dryRun := flag.Bool("dry-run", false, "fetch API and log output without calling fbink")
	previewPath := flag.String("preview", "", "optional path to write full 600x800 PNG preview")
	flag.Parse()

	fonts, fontInfo, err := loadFontSet()
	if err != nil {
		fmt.Fprintf(os.Stderr, "font load error: %v\n", err)
		os.Exit(1)
	}
	loc := loadLocalTZ()

	client, caStatus := buildHTTPClient(*caFile)
	fmt.Printf("starting kindle-dashboard (city=%s, ca=%s, fonts=[%s], interval=%s, retry=%s)\n",
		*city, caStatus, fontInfo, interval.String(), retryInterval.String())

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
	var lastErr error
	lastCheckedAt := ""
	firstDraw := true

	renderAndDraw := func(refreshing bool, full bool) {
		img, rerr := renderWeatherImage(fonts, lastWeather, lastErr, *retryInterval, lastCheckedAt, refreshing, full)
		if rerr != nil {
			fmt.Fprintf(os.Stderr, "render error: %v\n", rerr)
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
		if serr := savePNG(renderedPNGPath, img); serr != nil {
			fmt.Fprintf(os.Stderr, "save PNG error: %v\n", serr)
			return
		}
		renderer, derr := drawPNG(renderedPNGPath, full)
		if derr != nil {
			fmt.Fprintf(os.Stderr, "draw error (%s): %v\n", renderer, derr)
			return
		}
		fmt.Printf("rendered using %s (fullClear=%t, busy=%t)\n", renderer, full, refreshing)
	}

	doFetch := func(reason string) time.Duration {
		w, ferr := fetchWeather(client, *apiURL, *city)
		nowLocal := time.Now().In(loc)
		if ferr != nil {
			lastErr = ferr
			fmt.Printf("[%s] (%s) fetch error: %v (retry in %s)\n", nowLocal.Format("15:04:05"), reason, ferr, *retryInterval)
			return *retryInterval
		}
		lastWeather = w
		lastErr = nil
		lastCheckedAt = nowLocal.Format("15:04:05")
		fmt.Printf("[%s] (%s) fetched: %dC (odcz. %dC) %s, wiatr %d m/s, opady2h %d%%\n",
			lastCheckedAt, reason, w.TempC, w.ApparentC, w.Description, w.WindMS, w.RainChance2h)
		return *interval
	}

	nextWait := doFetch("startup")
	renderAndDraw(false, firstDraw || *previewPath != "")
	firstDraw = false

	if *once {
		return
	}

	waitTimer := time.NewTimer(nextWait)
	defer waitTimer.Stop()

	resetTimer := func(d time.Duration) {
		if !waitTimer.Stop() {
			select {
			case <-waitTimer.C:
			default:
			}
		}
		waitTimer.Reset(d)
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
				renderAndDraw(true, false)
				nextWait = doFetch("touch")
				renderAndDraw(false, false)
				resetTimer(nextWait)
			} else {
				fmt.Printf("[%s] tap (%d,%d)\n", time.Now().In(loc).Format("15:04:05"), tap.X, tap.Y)
			}
		case <-waitTimer.C:
			nextWait = doFetch("timer")
			renderAndDraw(false, false)
			resetTimer(nextWait)
		}
	}
}
