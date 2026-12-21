package main

import (
	"testing"
)

func TestBuildWeatherSummaryRemainingDayIgnoresPastAndTomorrow(t *testing.T) {
	var parsed openMeteoResponse
	parsed.Current.Time = "2026-12-21T15:15"
	parsed.Current.Temperature2m = -1.2
	parsed.Current.ApparentTemperature = -5.4
	parsed.Current.WindSpeed10m = 3.6
	parsed.Current.WeatherCode = 3
	parsed.Hourly.Time = []string{
		"2026-12-21T02:00", // past: must be ignored
		"2026-12-21T14:00", // past: must be ignored
		"2026-12-21T15:00", // current hour: included
		"2026-12-21T16:00",
		"2026-12-21T17:00",
		"2026-12-21T19:00",
		"2026-12-22T02:00", // tomorrow: must be ignored
	}
	parsed.Hourly.PrecipitationProbability = []int{90, 40, 0, 0, 0, 0, 80}
	parsed.Hourly.ApparentTemperature = []float64{5.0, 1.0, -5.0, -3.4, -4.0, -4.5, 12.0}
	parsed.Hourly.WindSpeed10m = []float64{12.0, 9.0, 3.0, 4.0, 5.6, 3.2, 18.0}

	got := buildWeatherSummary("Wrocław", parsed)
	if got.HideDailyMax {
		t.Fatalf("expected HideDailyMax=false at 15:15")
	}
	if got.MaxApparentC != -3 || got.MaxApparentTime != "16:00" {
		t.Fatalf("unexpected max apparent: %d°C @ %s", got.MaxApparentC, got.MaxApparentTime)
	}
	if got.MaxWindMS != 6 || got.MaxWindTime != "17:00" {
		t.Fatalf("unexpected max wind: %d m/s @ %s", got.MaxWindMS, got.MaxWindTime)
	}
	if got.MaxRainToday != 0 || got.RainChance2h != 0 {
		t.Fatalf("expected 0%% rain remaining & 2h, got remaining=%d 2h=%d", got.MaxRainToday, got.RainChance2h)
	}

	appLine, windLine, rainLine := formatWeatherDetailLines(got)
	if appLine != "Odczuwalna: -5°C (max -3°C o 16:00)" {
		t.Fatalf("unexpected apparent line: %q", appLine)
	}
	if windLine != "Wiatr: 4 m/s (max 6 m/s o 17:00)" {
		t.Fatalf("unexpected wind line: %q", windLine)
	}
	if rainLine != "Opady (2h): 0% (dziś bez opadów)" {
		t.Fatalf("unexpected rain line: %q", rainLine)
	}
}

func TestBuildWeatherSummaryWithRemainingRain(t *testing.T) {
	var parsed openMeteoResponse
	parsed.Current.Time = "2026-12-21T15:10"
	parsed.Current.Temperature2m = 4.2
	parsed.Current.ApparentTemperature = 1.8
	parsed.Current.WindSpeed10m = 2.1
	parsed.Current.WeatherCode = 61
	parsed.Hourly.Time = []string{
		"2026-12-21T02:00", // past
		"2026-12-21T15:00",
		"2026-12-21T16:00",
		"2026-12-21T17:00",
		"2026-12-21T20:00",
	}
	parsed.Hourly.PrecipitationProbability = []int{95, 10, 25, 15, 60}
	parsed.Hourly.ApparentTemperature = []float64{10.0, 1.8, 2.2, 1.5, 0.5}
	parsed.Hourly.WindSpeed10m = []float64{8.0, 2.1, 3.3, 2.8, 1.9}

	got := buildWeatherSummary("Wrocław", parsed)
	if got.MaxRainToday != 60 || got.MaxRainTodayTime != "20:00" {
		t.Fatalf("unexpected max rain remaining: %d%% @ %s", got.MaxRainToday, got.MaxRainTodayTime)
	}
	if got.RainChance2h != 25 {
		t.Fatalf("expected 2h rain=25%%, got %d%%", got.RainChance2h)
	}
	_, _, rainLine := formatWeatherDetailLines(got)
	if rainLine != "Opady (2h): 25% (max 60% o 20:00)" {
		t.Fatalf("unexpected rain line: %q", rainLine)
	}
}

func TestBuildWeatherSummaryHidesMaxAfter22(t *testing.T) {
	var parsed openMeteoResponse
	parsed.Current.Time = "2026-12-21T22:00"
	parsed.Current.Temperature2m = 4.2
	parsed.Current.ApparentTemperature = 1.8
	parsed.Current.WindSpeed10m = 2.1
	parsed.Current.WeatherCode = 61
	parsed.Hourly.Time = []string{
		"2026-12-21T22:00",
		"2026-12-21T23:00",
		"2026-12-22T00:00",
	}
	parsed.Hourly.PrecipitationProbability = []int{20, 45, 70}
	parsed.Hourly.ApparentTemperature = []float64{1.8, 1.5, 0.5}
	parsed.Hourly.WindSpeed10m = []float64{2.1, 3.9, 1.2}

	got := buildWeatherSummary("Wrocław", parsed)
	if !got.HideDailyMax {
		t.Fatalf("expected HideDailyMax=true at 22:00")
	}
	if got.RainChance2h != 70 {
		t.Fatalf("expected 2h rain=70%% across midnight, got %d%%", got.RainChance2h)
	}
	appLine, windLine, rainLine := formatWeatherDetailLines(got)
	if appLine != "Odczuwalna: 2°C" {
		t.Fatalf("unexpected apparent line: %q", appLine)
	}
	if windLine != "Wiatr: 2 m/s" {
		t.Fatalf("unexpected wind line: %q", windLine)
	}
	if rainLine != "Opady (2h): 70%" {
		t.Fatalf("unexpected rain line: %q", rainLine)
	}
}
