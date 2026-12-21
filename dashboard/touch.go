package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	evSyn = 0
	evKey = 1
	evAbs = 3

	synReport = 0
	btnTouch  = 330

	absMTSlot       = 47
	absMTPositionX  = 53
	absMTPositionY  = 54
	absMTTrackingID = 57

	// 32-bit ARM Linux struct input_event size:
	// timeval (uint32 sec, uint32 usec) + uint16 type + uint16 code + int32 value = 16 bytes
	inputEventSize = 16
	tapDebounce    = 350 * time.Millisecond
)

// Rect defines an inclusive pixel hit-box.
type Rect struct {
	X0, Y0, X1, Y1 int
}

func (r Rect) Contains(x, y int) bool {
	return x >= r.X0 && x <= r.X1 && y >= r.Y0 && y <= r.Y1
}

// TapEvent represents a single finger tap mapped to 600x800 screen pixels.
type TapEvent struct {
	X, Y int
}

func findTouchDevice(preferred string) string {
	if preferred != "" {
		if _, err := os.Stat(preferred); err == nil {
			return preferred
		}
	}

	// Scan sysfs for zforce/touch device names
	matches, _ := filepath.Glob("/sys/class/input/event*/device/name")
	for _, namePath := range matches {
		data, err := os.ReadFile(namePath)
		if err != nil {
			continue
		}
		name := strings.ToLower(strings.TrimSpace(string(data)))
		if strings.Contains(name, "zforce") || strings.Contains(name, "touch") {
			evName := filepath.Base(filepath.Dir(filepath.Dir(namePath)))
			devPath := filepath.Join("/dev/input", evName)
			if _, err := os.Stat(devPath); err == nil {
				return devPath
			}
		}
	}

	// Fallback order from KT2 hardware notes
	for _, fallback := range []string{"/dev/input/event1", "/dev/input/event0", "/dev/input/event2"} {
		if _, err := os.Stat(fallback); err == nil {
			return fallback
		}
	}
	return ""
}

// startTouchListener opens the evdev touch node and emits debounced TapEvents.
// Returns the resolved device path (or error if unavailable, e.g. on desktop host).
func startTouchListener(preferredDev string, out chan<- TapEvent) (string, error) {
	devPath := findTouchDevice(preferredDev)
	if devPath == "" {
		return "", fmt.Errorf("no touch input device found")
	}

	f, err := os.Open(devPath)
	if err != nil {
		return devPath, err
	}

	go func() {
		defer f.Close()

		buf := make([]byte, inputEventSize)
		slot := 0
		curX := 0
		curY := 0
		active := false
		pendingTap := false
		var lastEmit time.Time

		for {
			_, err := io.ReadFull(f, buf)
			if err != nil {
				fmt.Printf("touch reader stopped (%s): %v\n", devPath, err)
				return
			}

			evType := binary.LittleEndian.Uint16(buf[8:10])
			evCode := binary.LittleEndian.Uint16(buf[10:12])
			evVal := int32(binary.LittleEndian.Uint32(buf[12:16]))

			switch evType {
			case evAbs:
				switch evCode {
				case absMTSlot:
					slot = int(evVal)
				case absMTPositionX:
					if slot == 0 {
						curX = int(evVal)
					}
				case absMTPositionY:
					if slot == 0 {
						curY = int(evVal)
					}
				case absMTTrackingID:
					if slot == 0 {
						if evVal >= 0 {
							active = true
						} else if active {
							pendingTap = true
						}
					}
				}
			case evKey:
				if evCode == btnTouch {
					if evVal == 1 {
						active = true
					} else if evVal == 0 && active {
						pendingTap = true
					}
				}
			case evSyn:
				if evCode == synReport && pendingTap {
					pendingTap = false
					active = false
					now := time.Now()
					if now.Sub(lastEmit) >= tapDebounce {
						lastEmit = now
						x := curX
						y := curY
						if x < 0 {
							x = 0
						} else if x >= screenWidth {
							x = screenWidth - 1
						}
						if y < 0 {
							y = 0
						} else if y >= screenHeight {
							y = screenHeight - 1
						}
						select {
						case out <- TapEvent{X: x, Y: y}:
						default:
						}
					}
				}
			}
		}
	}()

	return devPath, nil
}
