package main

import (
	"archive/zip"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	cuiGTFSListURL  = "https://api.open-data.cui.wroclaw.pl/od2/6/"
	cuiFileMetaFmt  = "https://api.open-data.cui.wroclaw.pl/od2-files/%d/"
	defaultMPKCache = "/mnt/us/apps/dashboard/mpk_cache.json"
)

var gtfsDateRe = regexp.MustCompile(`(\d{2})(\d{2})(\d{4})`)

// ScheduledDeparture represents a single tram departure at the configured stop.
type ScheduledDeparture struct {
	Minutes  int    `json:"m"` // minutes since midnight (may exceed 1440 for >24:00 GTFS times)
	TimeText string `json:"t"` // HH:MM
	Line     string `json:"l"`
	Headsign string `json:"h"`
}

// MPKCache holds filtered daily tram departures for the configured stop (small JSON on disk).
type MPKCache struct {
	StopCode   string               `json:"stop_code"`
	FeedDate   string               `json:"feed_date"` // YYYYMMDD
	SourceName string               `json:"source_name"`
	Lines      []string             `json:"lines"`
	Departures []ScheduledDeparture `json:"departures"`
}

// TramRow is a single row rendered in the tram section.
type TramRow struct {
	Line     string
	Headsign string
	TimeText string
}

type cuiResourceResp struct {
	Pliki []int `json:"pliki"`
}

type cuiFileMetaResp struct {
	ID          int    `json:"id"`
	Name        string `json:"nazwa_pliku_bez_rozszerzenia"`
	DownloadURL string `json:"download_url"`
}

func formatHeadsign(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "Centrum"
	}
	words := strings.Fields(s)
	for i, w := range words {
		if w == strings.ToUpper(w) && len([]rune(w)) > 1 {
			rs := []rune(strings.ToLower(w))
			rs[0] = []rune(strings.ToUpper(string(rs[0])))[0]
			words[i] = string(rs)
		}
	}
	return strings.Join(words, " ")
}

func loadMPKCache(path string) (*MPKCache, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c MPKCache
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, err
	}
	if c.FeedDate == "" || len(c.Departures) == 0 {
		return nil, fmt.Errorf("empty cache")
	}
	return &c, nil
}

func saveMPKCache(path string, c *MPKCache) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func pickGTFSDownloadURL(client *http.Client, todayYYYYMMDD string) (string, string, error) {
	req, err := http.NewRequest(http.MethodGet, cuiGTFSListURL, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("User-Agent", "kindle-dashboard/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("od2/6 HTTP %d", resp.StatusCode)
	}
	var res cuiResourceResp
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return "", "", err
	}
	if len(res.Pliki) == 0 {
		return "", "", fmt.Errorf("no GTFS files listed")
	}

	limit := len(res.Pliki)
	if limit > 12 {
		limit = 12
	}

	var bestURL, bestName, bestDate string
	for _, id := range res.Pliki[:limit] {
		mReq, err := http.NewRequest(http.MethodGet, fmt.Sprintf(cuiFileMetaFmt, id), nil)
		if err != nil {
			continue
		}
		mReq.Header.Set("User-Agent", "kindle-dashboard/1.0")
		mResp, err := client.Do(mReq)
		if err != nil {
			continue
		}
		var meta cuiFileMetaResp
		dErr := json.NewDecoder(mResp.Body).Decode(&meta)
		mResp.Body.Close()
		if dErr != nil || meta.DownloadURL == "" {
			continue
		}

		// Parse DDMMYYYY from filename like OtwartyWroclaw_rozklad_jazdy_GTFS_21122026
		m := gtfsDateRe.FindStringSubmatch(meta.Name)
		if len(m) != 4 {
			continue
		}
		fileYYYYMMDD := m[3] + m[2] + m[1]
		if fileYYYYMMDD == todayYYYYMMDD {
			return meta.DownloadURL, meta.Name, nil
		}
		if fileYYYYMMDD <= todayYYYYMMDD && fileYYYYMMDD > bestDate {
			bestDate = fileYYYYMMDD
			bestURL = meta.DownloadURL
			bestName = meta.Name
		}
	}

	if bestURL != "" {
		return bestURL, bestName, nil
	}
	return "", "", fmt.Errorf("no matching GTFS zip for %s", todayYYYYMMDD)
}

func downloadFile(client *http.Client, fileURL, destPath string) error {
	req, err := http.NewRequest(http.MethodGet, fileURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "kindle-dashboard/1.0")
	// GTFS zip is ~6.7 MB; use a cloned client with longer timeout
	dlClient := *client
	dlClient.Timeout = 90 * time.Second

	resp, err := dlClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GTFS download HTTP %d", resp.StatusCode)
	}
	out, err := os.Create(destPath)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, resp.Body)
	return err
}

func openZipCSV(zf *zip.ReadCloser, name string) (*csv.Reader, []string, io.ReadCloser, error) {
	for _, f := range zf.File {
		if f.Name == name {
			rc, err := f.Open()
			if err != nil {
				return nil, nil, nil, err
			}
			r := csv.NewReader(rc)
			r.FieldsPerRecord = -1
			hdr, err := r.Read()
			if err != nil {
				rc.Close()
				return nil, nil, nil, err
			}
			if len(hdr) > 0 {
				hdr[0] = strings.TrimPrefix(hdr[0], "\ufeff")
			}
			return r, hdr, rc, nil
		}
	}
	return nil, nil, nil, fmt.Errorf("%s not found in GTFS zip", name)
}

func colIdx(hdr []string, name string) int {
	for i, h := range hdr {
		if h == name {
			return i
		}
	}
	return -1
}

func parseGTFSMinutes(s string) (int, string, bool) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) < 2 {
		return 0, "", false
	}
	hh, err1 := strconv.Atoi(parts[0])
	mm, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || hh < 0 || mm < 0 || mm > 59 {
		return 0, "", false
	}
	dispH := hh % 24
	return hh*60 + mm, fmt.Sprintf("%02d:%02d", dispH, mm), true
}

func parseGTFSForStop(zipPath, stopCode string, now time.Time) (*MPKCache, error) {
	zf, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, err
	}
	defer zf.Close()

	today := now.Format("20060102")
	weekdayCol := strings.ToLower(now.Weekday().String())

	// 1. Find stop_id(s) for configured stop_code
	targetStops := map[string]bool{}
	if r, hdr, rc, err := openZipCSV(zf, "stops.txt"); err == nil {
		iID, iCode := colIdx(hdr, "stop_id"), colIdx(hdr, "stop_code")
		for {
			rec, rErr := r.Read()
			if rErr != nil {
				break
			}
			if iID >= 0 && iCode >= 0 && iID < len(rec) && iCode < len(rec) && rec[iCode] == stopCode {
				targetStops[rec[iID]] = true
			}
		}
		rc.Close()
	} else {
		return nil, err
	}
	if len(targetStops) == 0 {
		return nil, fmt.Errorf("stop_code %s not found", stopCode)
	}

	// 2. Tram routes (route_type == "0")
	tramRoutes := map[string]string{} // route_id -> route_short_name
	if r, hdr, rc, err := openZipCSV(zf, "routes.txt"); err == nil {
		iID, iShort, iType := colIdx(hdr, "route_id"), colIdx(hdr, "route_short_name"), colIdx(hdr, "route_type")
		for {
			rec, rErr := r.Read()
			if rErr != nil {
				break
			}
			if iType >= 0 && iType < len(rec) && rec[iType] == "0" && iID < len(rec) && iShort < len(rec) {
				tramRoutes[rec[iID]] = rec[iShort]
			}
		}
		rc.Close()
	} else {
		return nil, err
	}

	// 3. Active service_ids for today
	activeServices := map[string]bool{}
	if r, hdr, rc, err := openZipCSV(zf, "calendar.txt"); err == nil {
		iSID := colIdx(hdr, "service_id")
		iDay := colIdx(hdr, weekdayCol)
		iStart := colIdx(hdr, "start_date")
		iEnd := colIdx(hdr, "end_date")
		for {
			rec, rErr := r.Read()
			if rErr != nil {
				break
			}
			if iSID >= 0 && iDay >= 0 && iStart >= 0 && iEnd >= 0 &&
				iEnd < len(rec) && rec[iStart] <= today && today <= rec[iEnd] && rec[iDay] == "1" {
				activeServices[rec[iSID]] = true
			}
		}
		rc.Close()
	}
	if r, hdr, rc, err := openZipCSV(zf, "calendar_dates.txt"); err == nil {
		iSID, iDate, iExc := colIdx(hdr, "service_id"), colIdx(hdr, "date"), colIdx(hdr, "exception_type")
		for {
			rec, rErr := r.Read()
			if rErr != nil {
				break
			}
			if iSID >= 0 && iDate >= 0 && iExc >= 0 && iExc < len(rec) && rec[iDate] == today {
				if rec[iExc] == "1" {
					activeServices[rec[iSID]] = true
				} else if rec[iExc] == "2" {
					delete(activeServices, rec[iSID])
				}
			}
		}
		rc.Close()
	}

	// 4. Filter active tram trips
	type tripInfo struct {
		line     string
		headsign string
	}
	trips := map[string]tripInfo{}
	if r, hdr, rc, err := openZipCSV(zf, "trips.txt"); err == nil {
		iTID, iRID, iSID, iHS := colIdx(hdr, "trip_id"), colIdx(hdr, "route_id"), colIdx(hdr, "service_id"), colIdx(hdr, "trip_headsign")
		for {
			rec, rErr := r.Read()
			if rErr != nil {
				break
			}
			if iTID < len(rec) && iRID < len(rec) && iSID < len(rec) {
				line, isTram := tramRoutes[rec[iRID]]
				if isTram && activeServices[rec[iSID]] {
					hs := ""
					if iHS >= 0 && iHS < len(rec) {
						hs = formatHeadsign(rec[iHS])
					}
					trips[rec[iTID]] = tripInfo{line: line, headsign: hs}
				}
			}
		}
		rc.Close()
	} else {
		return nil, err
	}

	// 5. Stream stop_times.txt strictly for target stop_id(s)
	var deps []ScheduledDeparture
	lineSet := map[string]bool{}
	if r, hdr, rc, err := openZipCSV(zf, "stop_times.txt"); err == nil {
		iTID, iDep, iStop := colIdx(hdr, "trip_id"), colIdx(hdr, "departure_time"), colIdx(hdr, "stop_id")
		for {
			rec, rErr := r.Read()
			if rErr != nil {
				break
			}
			if iStop >= len(rec) || !targetStops[rec[iStop]] {
				continue
			}
			ti, ok := trips[rec[iTID]]
			if !ok {
				continue
			}
			mins, text, ok := parseGTFSMinutes(rec[iDep])
			if !ok {
				continue
			}
			deps = append(deps, ScheduledDeparture{
				Minutes:  mins,
				TimeText: text,
				Line:     ti.line,
				Headsign: ti.headsign,
			})
			lineSet[ti.line] = true
		}
		rc.Close()
	} else {
		return nil, err
	}

	sort.Slice(deps, func(i, j int) bool {
		if deps[i].Minutes != deps[j].Minutes {
			return deps[i].Minutes < deps[j].Minutes
		}
		return deps[i].Line < deps[j].Line
	})

	lines := make([]string, 0, len(lineSet))
	for l := range lineSet {
		lines = append(lines, l)
	}
	sort.Strings(lines)

	return &MPKCache{
		StopCode:   stopCode,
		FeedDate:   today,
		Lines:      lines,
		Departures: deps,
	}, nil
}

func ensureMPKSchedule(client *http.Client, cachePath, stopCode string, now time.Time) (*MPKCache, error) {
	today := now.Format("20060102")
	if c, err := loadMPKCache(cachePath); err == nil && c.FeedDate == today && c.StopCode == stopCode {
		return c, nil
	}

	dlURL, name, err := pickGTFSDownloadURL(client, today)
	if err != nil {
		if c, cErr := loadMPKCache(cachePath); cErr == nil && c.StopCode == stopCode {
			return c, nil
		}
		return nil, err
	}
	tempZip := filepath.Join(os.TempDir(), "gtfs_wroclaw.zip")
	defer os.Remove(tempZip)
	if err := downloadFile(client, dlURL, tempZip); err != nil {
		if c, cErr := loadMPKCache(cachePath); cErr == nil && c.StopCode == stopCode {
			return c, nil
		}
		return nil, err
	}

	c, err := parseGTFSForStop(tempZip, stopCode, now)
	if err != nil {
		return nil, err
	}
	c.SourceName = name
	_ = saveMPKCache(cachePath, c)
	return c, nil
}

func buildTramRows(cache *MPKCache, now time.Time, maxRows int) ([]TramRow, string) {
	if cache == nil || len(cache.Departures) == 0 {
		return nil, ""
	}
	nowMins := now.Hour()*60 + now.Minute()

	var rows []TramRow
	var sig strings.Builder
	for _, dep := range cache.Departures {
		if dep.Minutes < nowMins {
			continue
		}
		rows = append(rows, TramRow{
			Line:     dep.Line,
			Headsign: dep.Headsign,
			TimeText: dep.TimeText,
		})
		sig.WriteString(dep.Line)
		sig.WriteByte('|')
		sig.WriteString(dep.Headsign)
		sig.WriteByte('|')
		sig.WriteString(dep.TimeText)
		sig.WriteByte(';')
		if len(rows) >= maxRows {
			break
		}
	}
	return rows, sig.String()
}
