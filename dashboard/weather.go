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

const defaultWeatherURL = "https://api.open-meteo.com/v1/forecast?latitude=51.1079&longitude=17.0385&current=temperature_2m,apparent_temperature,wind_speed_10m,weather_code&hourly=precipitation_probability,apparent_temperature,wind_speed_10m&wind_speed_unit=ms&forecast_days=2&timezone=Europe%2FWarsaw"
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
		Time                     []string  `json:"time"`
		PrecipitationProbability []int     `json:"precipitation_probability"`
		ApparentTemperature      []float64 `json:"apparent_temperature"`
		WindSpeed10m             []float64 `json:"wind_speed_10m"`
	} `json:"hourly"`
}

// WeatherSummary holds user-facing rounded weather metrics in Polish.
type WeatherSummary struct {
	City             string
	TempC            int
	ApparentC        int
	MaxApparentC     int
	MaxApparentTime  string
	WindMS           int
	MaxWindMS        int
	MaxWindTime      string
	RainChance2h     int
	MaxRainToday     int
	MaxRainTodayTime string
	HideDailyMax     bool
	Description      string
	UpdatedAtText    string
	Signature        string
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

func hourMinuteFromISO(ts string) string {
	if idx := strings.Index(ts, "T"); idx != -1 && len(ts) >= idx+6 {
		return ts[idx+1 : idx+6]
	}
	return ""
}

func hourFromISO(ts string) int {
	if idx := strings.Index(ts, "T"); idx != -1 && len(ts) >= idx+3 {
		h := ts[idx+1 : idx+3]
		if h[0] >= '0' && h[0] <= '9' && h[1] >= '0' && h[1] <= '9' {
			return int(h[0]-'0')*10 + int(h[1]-'0')
		}
	}
	return -1
}

func remainingDayMaxInt(currentTime string, hourlyTimes []string, vals []int) (int, string) {
	if len(currentTime) < 13 {
		return 0, ""
	}
	prefix := currentTime[:10] + "T"
	curHour := currentTime[:13] + ":00"
	n := len(hourlyTimes)
	if len(vals) < n {
		n = len(vals)
	}
	found := false
	maxVal := 0
	maxTime := ""
	for i := 0; i < n; i++ {
		ts := hourlyTimes[i]
		if !strings.HasPrefix(ts, prefix) || ts < curHour {
			continue
		}
		if !found || vals[i] > maxVal {
			found = true
			maxVal = vals[i]
			maxTime = hourMinuteFromISO(ts)
		}
	}
	return maxVal, maxTime
}

func remainingDayMaxRoundedFloat(currentTime string, hourlyTimes []string, vals []float64) (int, string) {
	if len(currentTime) < 13 {
		return 0, ""
	}
	prefix := currentTime[:10] + "T"
	curHour := currentTime[:13] + ":00"
	n := len(hourlyTimes)
	if len(vals) < n {
		n = len(vals)
	}
	found := false
	maxVal := 0.0
	maxTime := ""
	for i := 0; i < n; i++ {
		ts := hourlyTimes[i]
		if !strings.HasPrefix(ts, prefix) || ts < curHour {
			continue
		}
		if !found || vals[i] > maxVal {
			found = true
			maxVal = vals[i]
			maxTime = hourMinuteFromISO(ts)
		}
	}
	if !found {
		return 0, ""
	}
	return int(math.Round(maxVal)), maxTime
}

func buildWeatherSummary(city string, parsed openMeteoResponse) *WeatherSummary {
	c := parsed.Current
	temp := int(math.Round(c.Temperature2m))
	apparent := int(math.Round(c.ApparentTemperature))
	wind := int(math.Round(c.WindSpeed10m))
	rain := maxPrecipNext2h(c.Time, parsed.Hourly.Time, parsed.Hourly.PrecipitationProbability)

	hideMax := hourFromISO(c.Time) >= 22
	var (
		maxRain, maxApparent, maxWind             int
		maxRainTime, maxApparentTime, maxWindTime string
	)
	if !hideMax {
		maxRain, maxRainTime = remainingDayMaxInt(c.Time, parsed.Hourly.Time, parsed.Hourly.PrecipitationProbability)
		maxApparent, maxApparentTime = remainingDayMaxRoundedFloat(c.Time, parsed.Hourly.Time, parsed.Hourly.ApparentTemperature)
		maxWind, maxWindTime = remainingDayMaxRoundedFloat(c.Time, parsed.Hourly.Time, parsed.Hourly.WindSpeed10m)
	}

	desc := wmoPolish(c.WeatherCode)
	updated := hourMinuteFromISO(c.Time)

	sig := fmt.Sprintf("%s|%d|%d|%d@%s|%d|%d@%s|%d|%d@%s|hide=%t|%s|%s",
		city, temp, apparent, maxApparent, maxApparentTime,
		wind, maxWind, maxWindTime,
		rain, maxRain, maxRainTime,
		hideMax, desc, updated)
	return &WeatherSummary{
		City:             city,
		TempC:            temp,
		ApparentC:        apparent,
		MaxApparentC:     maxApparent,
		MaxApparentTime:  maxApparentTime,
		WindMS:           wind,
		MaxWindMS:        maxWind,
		MaxWindTime:      maxWindTime,
		RainChance2h:     rain,
		MaxRainToday:     maxRain,
		MaxRainTodayTime: maxRainTime,
		HideDailyMax:     hideMax,
		Description:      desc,
		UpdatedAtText:    updated,
		Signature:        sig,
	}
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

	return buildWeatherSummary(city, parsed), nil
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
