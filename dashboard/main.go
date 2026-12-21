package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"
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

func main() {
	apiURL := flag.String("url", defaultWeatherURL, "Open-Meteo HTTPS JSON endpoint")
	city := flag.String("city", "Wrocław", "city label shown on weather card")
	caFile := flag.String("ca", defaultCAFile, "path to PEM CA bundle for TLS verification")
	interval := flag.Duration("interval", 5*time.Minute, "refresh interval after successful fetch")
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

	client, caStatus := buildHTTPClient(*caFile)
	fmt.Printf("starting kindle-dashboard (city=%s, ca=%s, fonts=[%s], interval=%s, retry=%s)\n",
		*city, caStatus, fontInfo, interval.String(), retryInterval.String())

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)

	var endCh <-chan time.Time
	if *duration > 0 {
		endTimer := time.NewTimer(*duration)
		defer endTimer.Stop()
		endCh = endTimer.C
	}

	firstDraw := true
	lastSig := ""

	for {
		w, ferr := fetchWeather(client, *apiURL, *city)
		nextWait := *interval
		curSig := ""
		if ferr != nil {
			nextWait = *retryInterval
			curSig = fmt.Sprintf("ERR|%s|%d", formatShortErr(ferr), time.Now().Year())
			fmt.Printf("[%s] fetch error: %v (retry in %s)\n", time.Now().Format("15:04:05"), ferr, nextWait)
		} else {
			curSig = w.Signature
			fmt.Printf("[%s] fetched: %dC (odcz. %dC) %s, wiatr %d m/s, opady2h %d%%\n",
				time.Now().Format("15:04:05"), w.TempC, w.ApparentC, w.Description, w.WindMS, w.RainChance2h)
		}

		if *previewPath != "" {
			img, rerr := renderWeatherImage(fonts, w, ferr, nextWait, true)
			if rerr != nil {
				fmt.Fprintf(os.Stderr, "render error: %v\n", rerr)
				os.Exit(1)
			}
			if serr := savePNG(*previewPath, img); serr != nil {
				fmt.Fprintf(os.Stderr, "save preview error: %v\n", serr)
				os.Exit(1)
			}
			fmt.Printf("saved preview PNG to %s\n", *previewPath)
		}

		if !*dryRun && (firstDraw || curSig != lastSig) {
			// Clear the whole 600x800 panel on the first draw; subsequent updates refresh only the top 20% band (600x160)
			img, rerr := renderWeatherImage(fonts, w, ferr, nextWait, firstDraw)
			if rerr != nil {
				fmt.Fprintf(os.Stderr, "render error: %v\n", rerr)
			} else if serr := savePNG(renderedPNGPath, img); serr != nil {
				fmt.Fprintf(os.Stderr, "save PNG error: %v\n", serr)
			} else {
				renderer, derr := drawPNG(renderedPNGPath, firstDraw)
				if derr != nil {
					fmt.Fprintf(os.Stderr, "draw error (%s): %v\n", renderer, derr)
				} else {
					fmt.Printf("rendered using %s (fullClear=%t)\n", renderer, firstDraw)
					firstDraw = false
					lastSig = curSig
				}
			}
		}

		if *once {
			return
		}

		waitTimer := time.NewTimer(nextWait)
		select {
		case sig := <-sigCh:
			waitTimer.Stop()
			fmt.Printf("received %s, exiting cleanly\n", sig)
			return
		case <-endCh:
			waitTimer.Stop()
			fmt.Println("duration reached, exiting cleanly")
			return
		case <-waitTimer.C:
		}
	}
}
