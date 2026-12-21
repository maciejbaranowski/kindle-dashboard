package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"syscall"
	"time"
)

var fbinkCandidates = []string{
	"/tmp/fbink",
	"/var/local/kmc/bin/fbink",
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

func drawScreen(msg string) (string, error) {
	if fbink, ok := findFBInk(); ok {
		// -c: clear screen, -f: flashing full refresh, -m: center text, -S 3: scale x3
		if err := exec.Command(fbink, "-c", "-f", "-m", "-S", "3", msg).Run(); err != nil {
			return fbink, fmt.Errorf("fbink failed: %w", err)
		}
		return fbink, nil
	}

	// Fallback to stock Kindle eips utility (limited formatting)
	if eips, err := exec.LookPath("eips"); err == nil {
		_ = exec.Command(eips, "-c").Run()
		if err := exec.Command(eips, "4", "10", "Hello, Kindle!").Run(); err != nil {
			return eips, fmt.Errorf("eips failed: %w", err)
		}
		_ = exec.Command(eips, "4", "12", "KT2 Go static (fallback eips)").Run()
		return eips, nil
	}

	return "", fmt.Errorf("neither fbink nor eips found")
}

func main() {
	duration := flag.Duration("duration", 15*time.Second, "how long to display message before exiting cleanly")
	dryRun := flag.Bool("dry-run", false, "print message and detected renderer without drawing to framebuffer")
	flag.Parse()

	host, _ := os.Hostname()
	now := time.Now().Format("2006-01-02 15:04:05")
	msg := fmt.Sprintf(
		"Hello, Kindle!\nKT2 | %s/%s | %s\nHost: %s\n%s\nAuto-exit: %s",
		runtime.GOOS, runtime.GOARCH, runtime.Version(),
		host, now, duration.String(),
	)

	if *dryRun {
		renderer, ok := findFBInk()
		if !ok {
			renderer = "none (would fallback to eips)"
		}
		fmt.Printf("[dry-run] fbink=%s\n%s\n", renderer, msg)
		return
	}

	renderer, err := drawScreen(msg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "draw error (%s): %v\n", renderer, err)
		os.Exit(1)
	}
	fmt.Printf("rendered using %s; waiting %s (Ctrl+C to exit)\n", renderer, duration.String())

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	timer := time.NewTimer(*duration)
	defer timer.Stop()

	select {
	case sig := <-sigCh:
		fmt.Printf("received %s, exiting cleanly\n", sig)
	case <-timer.C:
		fmt.Println("timeout reached, exiting cleanly")
	}
}
