package main

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"strings"
	"time"
)

const defaultWeatherURL = "https://api.open-meteo.com/v1/forecast?latitude=51.1079&longitude=17.0385&current=temperature_2m,apparent_temperature,wind_speed_10m,weather_code&hourly=precipitation_probability&wind_speed_unit=ms&forecast_hours=4&timezone=Europe%2FWarsaw"
const defaultCAFile = "/mnt/us/apps/certs/cacert.pem"

type openMeteoResponse struct {
	Current struct {
		Time                string  `json:"time"`
		Temperature2m       float64 `json:"temperature_2m"`
		ApparentTemperature float64 `json:"apparent_temperature"`
		WindSpeed10m        float64 `json:"wind_speed_10m"`
		WeatherCode         int     `json:"weather_code"`
	} `json:"current"`
	Hourly struct {
		Time                     []string `json:"time"`
		PrecipitationProbability []int    `json:"precipitation_probability"`
	} `json:"hourly"`
}

// WeatherSummary holds user-facing rounded weather metrics in Polish.
type WeatherSummary struct {
	City          string
	TempC         int
	ApparentC     int
	WindMS        int
	RainChance2h  int
	Description   string
	UpdatedAtText string
	Signature     string
}

func wmoPolish(code int) string {
	switch code {
	case 0:
		return "Bezchmurnie"
	case 1:
		return "Prawie bezchmurnie"
	case 2:
		return "Częściowe zachmurzenie"
	case 3:
		return "Pochmurno"
	case 45, 48:
		return "Mgła"
	case 51, 53, 55:
		return "Mżawka"
	case 56, 57:
		return "Marznąca mżawka"
	case 61, 63, 65:
		return "Deszcz"
	case 66, 67:
		return "Marznący deszcz"
	case 71, 73, 75, 77:
		return "Śnieg"
	case 80, 81, 82:
		return "Przelotny deszcz"
	case 85, 86:
		return "Przelotny śnieg"
	case 95:
		return "Burza"
	case 96, 99:
		return "Burza z gradem"
	default:
		return fmt.Sprintf("Pogoda (%d)", code)
	}
}

// maxPrecipNext2h computes the highest precipitation probability across the next 2 upcoming hours.
func maxPrecipNext2h(currentTime string, hourlyTimes []string, probs []int) int {
	n := len(hourlyTimes)
	if len(probs) < n {
		n = len(probs)
	}
	if n == 0 {
		return 0
	}

	// Open-Meteo timestamps share local ISO format "YYYY-MM-DDTHH:MM" so lexicographical comparison works cleanly.
	curHour := currentTime
	if len(curHour) >= 13 {
		curHour = curHour[:13] + ":00"
	}

	start := -1
	for i := 0; i < n; i++ {
		if hourlyTimes[i] > curHour {
			start = i
			break
		}
	}
	if start == -1 {
		start = 0
	}

	end := start + 2
	if end > n {
		end = n
	}
	maxProb := 0
	for i := start; i < end; i++ {
		if probs[i] > maxProb {
			maxProb = probs[i]
		}
	}
	return maxProb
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

func fetchWeather(client *http.Client, url, city string) (*WeatherSummary, error) {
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

	c := parsed.Current
	temp := int(math.Round(c.Temperature2m))
	apparent := int(math.Round(c.ApparentTemperature))
	wind := int(math.Round(c.WindSpeed10m))
	rain := maxPrecipNext2h(c.Time, parsed.Hourly.Time, parsed.Hourly.PrecipitationProbability)
	desc := wmoPolish(c.WeatherCode)

	updated := c.Time
	if idx := strings.Index(updated, "T"); idx != -1 && len(updated) >= idx+6 {
		updated = updated[idx+1 : idx+6]
	}

	sig := fmt.Sprintf("%s|%d|%d|%d|%d|%s|%s", city, temp, apparent, wind, rain, desc, updated)
	return &WeatherSummary{
		City:          city,
		TempC:         temp,
		ApparentC:     apparent,
		WindMS:        wind,
		RainChance2h:  rain,
		Description:   desc,
		UpdatedAtText: updated,
		Signature:     sig,
	}, nil
}

func formatShortErr(err error) string {
	s := err.Error()
	if idx := strings.Index(s, `": `); idx != -1 {
		s = s[idx+3:]
	}
	if len(s) > 52 {
		return s[:49] + "..."
	}
	return s
}
