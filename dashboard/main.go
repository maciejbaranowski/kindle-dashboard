package main

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const defaultWeatherURL = "https://api.open-meteo.com/v1/forecast?latitude=51.1079&longitude=17.0385&current=temperature_2m,relative_humidity_2m,wind_speed_10m,weather_code&timezone=Europe%2FWarsaw"
const defaultCAFile = "/mnt/us/apps/certs/cacert.pem"

var fbinkCandidates = []string{
	"/var/local/kmc/bin/fbink",
	"/tmp/fbink",
	"/mnt/us/usbnet/bin/fbink",
	"/mnt/us/apps/bin/fbink",
	"/mnt/us/libkh/bin/fbink",
	"fbink",
}

type openMeteoResponse struct {
	Current struct {
		Time               string  `json:"time"`
		Temperature2m      float64 `json:"temperature_2m"`
		RelativeHumidity2m int     `json:"relative_humidity_2m"`
		WindSpeed10m       float64 `json:"wind_speed_10m"`
		WeatherCode        int     `json:"weather_code"`
	} `json:"current"`
}

func wmoDescription(code int) string {
	switch code {
	case 0:
		return "Clear sky"
	case 1:
		return "Mainly clear"
	case 2:
		return "Partly cloudy"
	case 3:
		return "Overcast"
	case 45, 48:
		return "Fog"
	case 51, 53, 55:
		return "Drizzle"
	case 56, 57:
		return "Freezing drizzle"
	case 61, 63, 65:
		return "Rain"
	case 66, 67:
		return "Freezing rain"
	case 71, 73, 75, 77:
		return "Snow"
	case 80, 81, 82:
		return "Rain showers"
	case 85, 86:
		return "Snow showers"
	case 95:
		return "Thunderstorm"
	case 96, 99:
		return "Thunderstorm + hail"
	default:
		return fmt.Sprintf("Code %d", code)
	}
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
		// -c: clear, -f: full flashing refresh, -m: center horizontally, -M: center vertically, -S 2: scale x2
		if err := exec.Command(fbink, "-c", "-f", "-m", "-M", "-S", "2", msg).Run(); err != nil {
			return fbink, fmt.Errorf("fbink failed: %w", err)
		}
		return fbink, nil
	}

	if eips, err := exec.LookPath("eips"); err == nil {
		_ = exec.Command(eips, "-c").Run()
		for i, line := range strings.Split(msg, "\n") {
			if i > 35 {
				break
			}
			_ = exec.Command(eips, "2", strconv.Itoa(2+i), line).Run()
		}
		return eips, nil
	}

	return "", fmt.Errorf("neither fbink nor eips found")
}

func buildHTTPClient(caFile string) (*http.Client, string) {
	caStatus := "system pool"
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}

	if caFile != "" {
		pemData, err := os.ReadFile(caFile)
		if err == nil {
			pool := x509.NewCertPool()
			if pool.AppendCertsFromPEM(pemData) {
				tlsCfg.RootCAs = pool
				caStatus = caFile
			} else {
				caStatus = "invalid CA file (system pool)"
			}
		} else {
			caStatus = "CA missing (system pool)"
		}
	}

	transport := &http.Transport{
		TLSClientConfig:       tlsCfg,
		ResponseHeaderTimeout: 10 * time.Second,
		DisableKeepAlives:     true,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   15 * time.Second,
	}, caStatus
}

func fetchWeather(client *http.Client, url string) (*openMeteoResponse, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "kindle-dashboard/1.0")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	var parsed openMeteoResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("JSON error: %w", err)
	}
	return &parsed, nil
}

func truncateErr(err error) string {
	s := err.Error()
	if idx := strings.Index(s, `": `); idx != -1 {
		s = s[idx+3:]
	}
	if len(s) > 48 {
		return s[:45] + "..."
	}
	return s
}

func formatDisplay(city string, data *openMeteoResponse, err error, retryIn time.Duration) string {
	now := time.Now()
	clock := now.Format("2006-01-02 15:04:05")

	if err != nil {
		lines := []string{
			fmt.Sprintf("%s Weather", city),
			"--------------------",
			"STATUS: OFFLINE / ERR",
			truncateErr(err),
		}
		if now.Year() < 2025 {
			lines = append(lines, fmt.Sprintf("Clock: %d (need NTP)", now.Year()))
		} else {
			lines = append(lines, fmt.Sprintf("Clock: %s", clock))
		}
		lines = append(lines, "", fmt.Sprintf("Retry in %s", retryIn.String()))
		return strings.Join(lines, "\n")
	}

	c := data.Current
	apiTime := strings.ReplaceAll(c.Time, "T", " ")
	return strings.Join([]string{
		fmt.Sprintf("%s Weather", city),
		"--------------------",
		fmt.Sprintf("Temp: %.1f C", c.Temperature2m),
		wmoDescription(c.WeatherCode),
		fmt.Sprintf("Humid: %d%%", c.RelativeHumidity2m),
		fmt.Sprintf("Wind: %.1f km/h", c.WindSpeed10m),
		"--------------------",
		fmt.Sprintf("API: %s", apiTime),
		fmt.Sprintf("Next refresh: %s", retryIn.String()),
	}, "\n")
}

func main() {
	apiURL := flag.String("url", defaultWeatherURL, "Open-Meteo compatible HTTPS JSON endpoint")
	city := flag.String("city", "Wroclaw", "display label for location")
	caFile := flag.String("ca", defaultCAFile, "path to PEM CA bundle for TLS verification")
	interval := flag.Duration("interval", 5*time.Minute, "refresh interval after successful fetch")
	retryInterval := flag.Duration("retry", 15*time.Second, "retry interval while offline or failing")
	duration := flag.Duration("duration", 0, "total runtime before exiting (0 = persistent until signal)")
	once := flag.Bool("once", false, "fetch and render once, then exit")
	dryRun := flag.Bool("dry-run", false, "fetch API and print output without drawing to framebuffer")
	flag.Parse()

	client, caStatus := buildHTTPClient(*caFile)
	fmt.Printf("starting kindle-dashboard (city=%s, ca=%s, interval=%s, retry=%s)\n", *city, caStatus, interval.String(), retryInterval.String())

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)

	var endCh <-chan time.Time
	if *duration > 0 {
		endTimer := time.NewTimer(*duration)
		defer endTimer.Stop()
		endCh = endTimer.C
	}

	lastRendered := ""
	for {
		data, err := fetchWeather(client, *apiURL)
		nextWait := *interval
		if err != nil {
			nextWait = *retryInterval
			fmt.Printf("[%s] fetch error: %v (retry in %s)\n", time.Now().Format("15:04:05"), err, nextWait)
		} else {
			fmt.Printf("[%s] fetched: %.1fC %s humid=%d%% wind=%.1fkm/h\n",
				time.Now().Format("15:04:05"),
				data.Current.Temperature2m,
				wmoDescription(data.Current.WeatherCode),
				data.Current.RelativeHumidity2m,
				data.Current.WindSpeed10m,
			)
		}

		screenText := formatDisplay(*city, data, err, nextWait)
		if *dryRun {
			renderer, ok := findFBInk()
			if !ok {
				renderer = "none (would fallback to eips)"
			}
			fmt.Printf("[dry-run] fbink=%s\n%s\n", renderer, screenText)
			if *once {
				return
			}
		} else if screenText != lastRendered {
			renderer, derr := drawScreen(screenText)
			if derr != nil {
				fmt.Fprintf(os.Stderr, "draw error (%s): %v\n", renderer, derr)
			} else {
				fmt.Printf("rendered using %s\n", renderer)
				lastRendered = screenText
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
