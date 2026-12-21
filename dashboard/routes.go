package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"strings"
)

const (
	defaultRoutesConfigPath = "/mnt/us/apps/dashboard/routes.json"
	tomtomRouteURLFmt       = "https://api.tomtom.com/routing/1/calculateRoute/%.6f,%.6f:%.6f,%.6f/json?traffic=true&departAt=now&routeType=fastest&computeTravelTimeFor=all&key=%s"
	maxDisplayedRoutes      = 5
)

// RouteDestination defines a single target place for driving time estimates.
type RouteDestination struct {
	Name string  `json:"name"`
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
}

// RoutesConfig holds private API key, MPK stop settings, origin, and destinations (kept outside git).
type RoutesConfig struct {
	MPKStopCode  string             `json:"mpk_stop_code"`
	MPKStopLabel string             `json:"mpk_stop_label"`
	APIKey       string             `json:"api_key"`
	OriginLat    float64            `json:"origin_lat"`
	OriginLon    float64            `json:"origin_lon"`
	Destinations []RouteDestination `json:"destinations"`
}

// RouteResult holds rounded travel time and live traffic delay for display.
type RouteResult struct {
	Name      string
	TravelMin int
	DelayMin  int
	Err       string
}

type tomtomRouteResp struct {
	Routes []struct {
		Summary struct {
			TravelTimeInSeconds                   int `json:"travelTimeInSeconds"`
			NoTrafficTravelTimeInSeconds          int `json:"noTrafficTravelTimeInSeconds"`
			HistoricTrafficTravelTimeInSeconds    int `json:"historicTrafficTravelTimeInSeconds"`
			LiveTrafficIncidentsTravelTimeInSeconds int `json:"liveTrafficIncidentsTravelTimeInSeconds"`
			TrafficDelayInSeconds                 int `json:"trafficDelayInSeconds"`
		} `json:"summary"`
	} `json:"routes"`
}

func loadRoutesConfig(path string) (*RoutesConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg RoutesConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	cfg.APIKey = strings.TrimSpace(cfg.APIKey)
	cfg.MPKStopCode = strings.TrimSpace(cfg.MPKStopCode)
	cfg.MPKStopLabel = strings.TrimSpace(cfg.MPKStopLabel)
	if len(cfg.Destinations) > maxDisplayedRoutes {
		cfg.Destinations = cfg.Destinations[:maxDisplayedRoutes]
	}
	return &cfg, nil
}

func fetchTomTomRoute(client *http.Client, cfg *RoutesConfig, dest RouteDestination) RouteResult {
	res := RouteResult{Name: dest.Name}
	url := fmt.Sprintf(tomtomRouteURLFmt, cfg.OriginLat, cfg.OriginLon, dest.Lat, dest.Lon, cfg.APIKey)
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		res.Err = "błąd żądania"
		return res
	}
	req.Header.Set("User-Agent", "kindle-dashboard/1.0")

	resp, err := client.Do(req)
	if err != nil {
		res.Err = "offline"
		return res
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		res.Err = fmt.Sprintf("HTTP %d", resp.StatusCode)
		return res
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		res.Err = "błąd odczytu"
		return res
	}

	var parsed tomtomRouteResp
	if err := json.Unmarshal(body, &parsed); err != nil || len(parsed.Routes) == 0 {
		res.Err = "brak trasy"
		return res
	}

	s := parsed.Routes[0].Summary
	travelSec := s.TravelTimeInSeconds
	if s.LiveTrafficIncidentsTravelTimeInSeconds > 0 {
		travelSec = s.LiveTrafficIncidentsTravelTimeInSeconds
	}
	res.TravelMin = int(math.Round(float64(travelSec) / 60.0))
	if res.TravelMin < 1 && travelSec > 0 {
		res.TravelMin = 1
	}

	// Delay relative to free-flow (no-traffic) baseline, not TomTom's historic-traffic delta.
	delaySec := s.TrafficDelayInSeconds
	if s.NoTrafficTravelTimeInSeconds > 0 {
		delaySec = travelSec - s.NoTrafficTravelTimeInSeconds
	}
	if delaySec > 0 {
		res.DelayMin = int(math.Round(float64(delaySec) / 60.0))
	}
	return res
}

func fetchAllRoutes(client *http.Client, cfg *RoutesConfig) []RouteResult {
	if cfg == nil || cfg.APIKey == "" || len(cfg.Destinations) == 0 {
		return nil
	}
	results := make([]RouteResult, 0, len(cfg.Destinations))
	for _, dest := range cfg.Destinations {
		results = append(results, fetchTomTomRoute(client, cfg, dest))
	}
	return results
}
