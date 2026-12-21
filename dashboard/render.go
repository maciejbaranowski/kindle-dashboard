package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"strings"
	"time"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

const (
	screenWidth    = 600
	screenHeight   = 800
	weatherBandH   = 160 // top 20% of 800px screen
	tramBandY      = 160 // next 20% directly below weather (y=160..320)
	tramBandH      = 160
	routesBandY    = 320 // next 20% directly below trams (y=320..480)
	routesBandH    = 160
	controlsBandY  = 640 // bottom 20% reserved for control buttons (y=640..800)
	controlsBandH  = 160
	dpi            = 167 // Kindle 7 (KT2) panel DPI

	// Outer delicate weather frame inside top 20%
	frameX0 = 12
	frameY0 = 12
	frameX1 = screenWidth - 13
	frameY1 = weatherBandH - 13

	// Outer delicate tram frame inside y=160..320 (same style & 13px gap below weather frame)
	tramFrameX0 = 12
	tramFrameY0 = 0
	tramFrameX1 = screenWidth - 13
	tramFrameY1 = tramBandH - 13

	// Outer delicate car routes frame inside y=320..480 (same style & 13px gap below tram frame)
	routesFrameX0 = 12
	routesFrameY0 = 0
	routesFrameX1 = screenWidth - 13
	routesFrameY1 = routesBandH - 13

	// Outer delicate controls frame inside bottom 20% (y=640..800)
	ctrlFrameX0 = 12
	ctrlFrameY0 = 0
	ctrlFrameX1 = screenWidth - 13
	ctrlFrameY1 = controlsBandH - 13

	// 4-slot grid inside controls frame (currently 2 active buttons + 2 reserved slots)
	ctrlBtnY0 = 20
	ctrlBtnY1 = 126
	ctrlBtnW  = 126
	ctrlBtnG  = 12
	ctrlBtnX0 = 30 // slots: [30..156], [168..294], [306..432], [444..570]
)

// Full-screen (600x800) hit-boxes for the bottom control buttons.
var (
	controlRefreshHitBox = Rect{
		X0: 12,
		Y0: controlsBandY,
		X1: ctrlBtnX0 + ctrlBtnW + ctrlBtnG/2,
		Y1: screenHeight - 1,
	}
	controlPowerHitBox = Rect{
		X0: ctrlBtnX0 + ctrlBtnW + ctrlBtnG/2 + 1,
		Y0: controlsBandY,
		X1: ctrlBtnX0 + 2*ctrlBtnW + ctrlBtnG + ctrlBtnG/2,
		Y1: screenHeight - 1,
	}
)

var regularFontCandidates = []string{
	"/usr/java/lib/fonts/Helvetica_LT_65_Medium.ttf",
	"/usr/java/lib/fonts/Bookerly-Regular.ttf",
	"/usr/java/lib/fonts/Caecilia_LT_65_Medium.ttf",
	"/usr/java/lib/fonts/Futura-Medium.ttf",
	`C:\Windows\Fonts\arial.ttf`,
}

var boldFontCandidates = []string{
	"/usr/java/lib/fonts/Helvetica_LT_75_Bold.ttf",
	"/usr/java/lib/fonts/Bookerly-Bold.ttf",
	"/usr/java/lib/fonts/Caecilia_LT_75_Bold.ttf",
	"/usr/java/lib/fonts/Futura-Bold.ttf",
	`C:\Windows\Fonts\arialbd.ttf`,
}

type fontSet struct {
	regular *opentype.Font
	bold    *opentype.Font
}

func loadFirstFont(candidates []string) (*opentype.Font, string, error) {
	for _, p := range candidates {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		f, err := opentype.Parse(data)
		if err == nil {
			return f, p, nil
		}
	}
	return nil, "", fmt.Errorf("no usable TTF font found")
}

func loadFontSet() (*fontSet, string, error) {
	reg, regPath, err := loadFirstFont(regularFontCandidates)
	if err != nil {
		return nil, "", err
	}
	bold, boldPath, err := loadFirstFont(boldFontCandidates)
	if err != nil {
		bold = reg
		boldPath = regPath
	}
	return &fontSet{regular: reg, bold: bold}, fmt.Sprintf("reg=%s bold=%s", regPath, boldPath), nil
}

func newFace(f *opentype.Font, ptSize float64) (font.Face, error) {
	return opentype.NewFace(f, &opentype.FaceOptions{
		Size:    ptSize,
		DPI:     dpi,
		Hinting: font.HintingFull,
	})
}

func drawTextLeft(img *image.Gray, face font.Face, col color.Gray, x, baselineY int, text string) {
	d := &font.Drawer{
		Dst:  img,
		Src:  image.NewUniform(col),
		Face: face,
		Dot:  fixed.P(x, baselineY),
	}
	d.DrawString(text)
}

func drawTextRight(img *image.Gray, face font.Face, col color.Gray, rightX, baselineY int, text string) {
	d := &font.Drawer{
		Dst:  img,
		Src:  image.NewUniform(col),
		Face: face,
	}
	adv := d.MeasureString(text).Round()
	d.Dot = fixed.P(rightX-adv, baselineY)
	d.DrawString(text)
}

func drawTextCentered(img *image.Gray, face font.Face, col color.Gray, centerX, baselineY int, text string) {
	d := &font.Drawer{
		Dst:  img,
		Src:  image.NewUniform(col),
		Face: face,
	}
	adv := d.MeasureString(text).Round()
	d.Dot = fixed.P(centerX-adv/2, baselineY)
	d.DrawString(text)
}

func cornerDistSq(x, y, x0, y0, x1, y1, radius int) (int, bool) {
	if x < x0+radius && y < y0+radius {
		dx, dy := (x0+radius)-x, (y0+radius)-y
		return dx*dx + dy*dy, true
	}
	if x > x1-radius && y < y0+radius {
		dx, dy := x-(x1-radius), (y0+radius)-y
		return dx*dx + dy*dy, true
	}
	if x < x0+radius && y > y1-radius {
		dx, dy := (x0+radius)-x, y-(y1-radius)
		return dx*dx + dy*dy, true
	}
	if x > x1-radius && y > y1-radius {
		dx, dy := x-(x1-radius), y-(y1-radius)
		return dx*dx + dy*dy, true
	}
	return 0, false
}

func fillRoundedRect(img *image.Gray, x0, y0, x1, y1, radius int, col color.Gray) {
	rSq := radius * radius
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			if dSq, ok := cornerDistSq(x, y, x0, y0, x1, y1, radius); ok {
				if dSq <= rSq {
					img.SetGray(x, y, col)
				}
			} else {
				img.SetGray(x, y, col)
			}
		}
	}
}

func drawRoundedRect(img *image.Gray, x0, y0, x1, y1, radius, thickness int, col color.Gray) {
	innerR := radius - thickness
	if innerR < 0 {
		innerR = 0
	}
	rSq := radius * radius
	inSq := innerR * innerR
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			if dSq, ok := cornerDistSq(x, y, x0, y0, x1, y1, radius); ok {
				if dSq <= rSq && dSq >= inSq {
					img.SetGray(x, y, col)
				}
			} else if x < x0+thickness || x > x1-thickness || y < y0+thickness || y > y1-thickness {
				img.SetGray(x, y, col)
			}
		}
	}
}

func drawVerticalLine(img *image.Gray, x, y0, y1 int, col color.Gray) {
	for y := y0; y <= y1; y++ {
		img.SetGray(x, y, col)
	}
}

func blendGray(img *image.Gray, x, y int, fg color.Gray, alpha float64) {
	if alpha <= 0 || !image.Pt(x, y).In(img.Bounds()) {
		return
	}
	if alpha > 1 {
		alpha = 1
	}
	bg := float64(img.GrayAt(x, y).Y)
	out := bg*(1-alpha) + float64(fg.Y)*alpha
	img.SetGray(x, y, color.Gray{Y: uint8(math.Round(out))})
}

func distToSegment(px, py, x1, y1, x2, y2 float64) float64 {
	dx, dy := x2-x1, y2-y1
	lenSq := dx*dx + dy*dy
	if lenSq == 0 {
		return math.Hypot(px-x1, py-y1)
	}
	t := ((px-x1)*dx + (py-y1)*dy) / lenSq
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return math.Hypot(px-(x1+t*dx), py-(y1+t*dy))
}

func drawAntiAliasedArc(img *image.Gray, cx, cy, radius, stroke, startDeg, endDeg float64, fg color.Gray) {
	halfStroke := stroke / 2
	pad := int(math.Ceil(radius + halfStroke + 2))
	for y := int(math.Floor(cy)) - pad; y <= int(math.Ceil(cy))+pad; y++ {
		for x := int(math.Floor(cx)) - pad; x <= int(math.Ceil(cx))+pad; x++ {
			dx, dy := float64(x)-cx, float64(y)-cy
			r := math.Hypot(dx, dy)
			radialDist := math.Abs(r - radius)
			if radialDist > halfStroke+1.0 {
				continue
			}
			deg := math.Atan2(dy, dx) * 180 / math.Pi
			if deg < 0 {
				deg += 360
			}
			inAngle := false
			if startDeg <= endDeg {
				inAngle = deg >= startDeg && deg <= endDeg
			} else {
				inAngle = deg >= startDeg || deg <= endDeg
			}
			if !inAngle {
				// Round cap at both arc endpoints
				sx, sy := cx+radius*math.Cos(startDeg*math.Pi/180), cy+radius*math.Sin(startDeg*math.Pi/180)
				ex, ey := cx+radius*math.Cos(endDeg*math.Pi/180), cy+radius*math.Sin(endDeg*math.Pi/180)
				capDist := math.Min(math.Hypot(float64(x)-sx, float64(y)-sy), math.Hypot(float64(x)-ex, float64(y)-ey))
				if capDist <= halfStroke+1.0 {
					blendGray(img, x, y, fg, halfStroke+0.5-capDist)
				}
				continue
			}
			blendGray(img, x, y, fg, halfStroke+0.5-radialDist)
		}
	}
}

func fillTriangleAA(img *image.Gray, ax, ay, bx, by, cx, cy float64, fg color.Gray) {
	minX := int(math.Floor(math.Min(ax, math.Min(bx, cx)))) - 1
	maxX := int(math.Ceil(math.Max(ax, math.Max(bx, cx)))) + 1
	minY := int(math.Floor(math.Min(ay, math.Min(by, cy)))) - 1
	maxY := int(math.Ceil(math.Max(ay, math.Max(by, cy)))) + 1

	sign := func(px, py, x1, y1, x2, y2 float64) float64 {
		return (px-x2)*(y1-y2) - (x1-x2)*(py-y2)
	}

	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			px, py := float64(x), float64(y)
			d1 := sign(px, py, ax, ay, bx, by)
			d2 := sign(px, py, bx, by, cx, cy)
			d3 := sign(px, py, cx, cy, ax, ay)
			hasNeg := (d1 < 0) || (d2 < 0) || (d3 < 0)
			hasPos := (d1 > 0) || (d2 > 0) || (d3 > 0)
			if !(hasNeg && hasPos) {
				blendGray(img, x, y, fg, 1.0)
				continue
			}
			edgeDist := math.Min(
				distToSegment(px, py, ax, ay, bx, by),
				math.Min(distToSegment(px, py, bx, by, cx, cy), distToSegment(px, py, cx, cy, ax, ay)),
			)
			if edgeDist < 1.0 {
				blendGray(img, x, y, fg, 1.0-edgeDist)
			}
		}
	}
}

func drawRefreshIcon(img *image.Gray, cx, cy, radius, stroke float64, fg color.Gray) {
	// Classic two-arrow clockwise circular refresh icon
	drawAntiAliasedArc(img, cx, cy, radius, stroke, 200, 340, fg)
	drawAntiAliasedArc(img, cx, cy, radius, stroke, 20, 160, fg)

	headLen := 7.0
	headHalfW := 5.0
	drawHead := func(angleDeg float64) {
		rad := angleDeg * math.Pi / 180
		// Base of arrowhead sits slightly behind the arc end, tip points clockwise along tangent
		bx := cx + radius*math.Cos(rad)
		by := cy + radius*math.Sin(rad)
		tx, ty := -math.Sin(rad), math.Cos(rad) // clockwise unit tangent
		nx, ny := math.Cos(rad), math.Sin(rad)  // outward unit normal
		tipX, tipY := bx+tx*headLen, by+ty*headLen
		leftX, leftY := bx-tx*2.0+nx*headHalfW, by-ty*2.0+ny*headHalfW
		rightX, rightY := bx-tx*2.0-nx*headHalfW, by-ty*2.0-ny*headHalfW
		fillTriangleAA(img, tipX, tipY, leftX, leftY, rightX, rightY, fg)
	}

	drawHead(335)
	drawHead(155)
}

func drawPowerIcon(img *image.Gray, cx, cy, radius, stroke float64, fg color.Gray) {
	// Classic power icon: open circle (symmetric 80-deg gap centered at 270 deg / 12 o'clock) + vertical stem
	drawAntiAliasedArc(img, cx, cy, radius, stroke, 310, 230, fg)
	halfStroke := stroke / 2
	stemTop := cy - radius - 2.5
	stemBot := cy - 1.5
	for y := int(math.Floor(stemTop)) - 1; y <= int(math.Ceil(stemBot))+1; y++ {
		for x := int(math.Floor(cx-halfStroke)) - 1; x <= int(math.Ceil(cx+halfStroke))+1; x++ {
			d := distToSegment(float64(x), float64(y), cx, stemTop, cx, stemBot)
			if d <= halfStroke+0.8 {
				blendGray(img, x, y, fg, halfStroke+0.5-d)
			}
		}
	}
}

func formatWeatherDetailLines(w *WeatherSummary) (apparentLine, windLine, rainLine string) {
	apparentLine = fmt.Sprintf("Odczuwalna: %d°C", w.ApparentC)
	windLine = fmt.Sprintf("Wiatr: %d m/s", w.WindMS)
	rainLine = fmt.Sprintf("Opady (2h): %d%%", w.RainChance2h)
	if w.HideDailyMax {
		return apparentLine, windLine, rainLine
	}

	if w.MaxApparentTime != "" {
		apparentLine = fmt.Sprintf("Odczuwalna: %d°C (max %d°C o %s)", w.ApparentC, w.MaxApparentC, w.MaxApparentTime)
	}
	if w.MaxWindTime != "" {
		windLine = fmt.Sprintf("Wiatr: %d m/s (max %d m/s o %s)", w.WindMS, w.MaxWindMS, w.MaxWindTime)
	}
	if w.MaxRainToday <= 0 {
		rainLine = fmt.Sprintf("Opady (2h): %d%% (dziś bez opadów)", w.RainChance2h)
	} else if w.MaxRainTodayTime != "" {
		rainLine = fmt.Sprintf("Opady (2h): %d%% (max %d%% o %s)", w.RainChance2h, w.MaxRainToday, w.MaxRainTodayTime)
	} else {
		rainLine = fmt.Sprintf("Opady (2h): %d%% (max %d%%)", w.RainChance2h, w.MaxRainToday)
	}
	return apparentLine, windLine, rainLine
}

func fitUniformFace(f *opentype.Font, startPt, minPt float64, maxPx int, lines []string) (font.Face, error) {
	for pt := startPt; pt >= minPt; pt -= 0.2 {
		face, err := newFace(f, pt)
		if err != nil {
			return nil, err
		}
		d := &font.Drawer{Face: face}
		fits := true
		for _, s := range lines {
			if d.MeasureString(s).Round() > maxPx {
				fits = false
				break
			}
		}
		if fits || pt-0.2 < minPt {
			return face, nil
		}
		face.Close()
	}
	return newFace(f, minPt)
}

func renderWeatherImage(fs *fontSet, w *WeatherSummary, fetchErr error, retryIn time.Duration, checkedAt string, fullScreen bool) (*image.Gray, error) {
	h := weatherBandH
	if fullScreen {
		h = screenHeight
	}
	img := image.NewGray(image.Rect(0, 0, screenWidth, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.Gray{Y: 255}), image.Point{}, draw.Src)

	black := color.Gray{Y: 0}
	dark := color.Gray{Y: 55}
	mid := color.Gray{Y: 95}
	muted := color.Gray{Y: 120}
	borderCol := color.Gray{Y: 90}
	dividerCol := color.Gray{Y: 185}

	drawRoundedRect(img, frameX0, frameY0, frameX1, frameY1, 12, 2, borderCol)

	if fetchErr != nil || w == nil {
		titleFace, err := newFace(fs.bold, 10.5)
		if err != nil {
			return nil, err
		}
		defer titleFace.Close()
		bodyFace, err := newFace(fs.regular, 8.6)
		if err != nil {
			return nil, err
		}
		defer bodyFace.Close()

		drawTextLeft(img, titleFace, black, frameX0+24, 48, "Pogoda — brak połączenia")
		errLine := "Sprawdzam sieć..."
		if fetchErr != nil {
			errLine = formatShortErr(fetchErr)
		}
		drawTextLeft(img, bodyFace, dark, frameX0+24, 84, errLine)
		hint := fmt.Sprintf("Ponowna próba za %s", retryIn.String())
		if time.Now().Year() < 2025 {
			hint = fmt.Sprintf("Zegar niezsynchronizowany (%d) — czekam na NTP", time.Now().Year())
		}
		drawTextLeft(img, bodyFace, mid, frameX0+24, 114, hint)
		return img, nil
	}

	// Divider separating primary temperature (left) and details (right)
	const dividerX = 200
	drawVerticalLine(img, dividerX, frameY0+16, frameY1-16, dividerCol)

	cityFace, err := newFace(fs.bold, 7.6)
	if err != nil {
		return nil, err
	}
	defer cityFace.Close()

	tempFace, err := newFace(fs.bold, 25.0)
	if err != nil {
		return nil, err
	}
	defer tempFace.Close()

	metaFace, err := newFace(fs.regular, 6.2)
	if err != nil {
		return nil, err
	}
	defer metaFace.Close()

	descFace, err := newFace(fs.bold, 10.2)
	if err != nil {
		return nil, err
	}
	defer descFace.Close()

	// Left column
	leftCenter := (frameX0 + dividerX) / 2
	drawTextCentered(img, cityFace, mid, leftCenter, 42, strings.ToUpper(w.City))
	drawTextCentered(img, tempFace, black, leftCenter, 102, fmt.Sprintf("%d°C", w.TempC))
	if w.UpdatedAtText != "" {
		drawTextCentered(img, metaFace, mid, leftCenter, 130, fmt.Sprintf("dane z %s", w.UpdatedAtText))
	}

	// Right column: full width available now that controls live in the bottom bar
	rightX := dividerX + 20
	maxRightW := (frameX1 - 16) - rightX

	apparentLine, windLine, rainLine := formatWeatherDetailLines(w)
	detailFace, err := fitUniformFace(fs.regular, 8.0, 5.8, maxRightW, []string{apparentLine, windLine, rainLine})
	if err != nil {
		return nil, err
	}
	defer detailFace.Close()

	descSize := 10.2
	if len([]rune(w.Description)) > 20 {
		descSize = 8.8
	}
	if descSize != 10.2 {
		smallDesc, sErr := newFace(fs.bold, descSize)
		if sErr == nil {
			defer smallDesc.Close()
			drawTextLeft(img, smallDesc, black, rightX, 46, w.Description)
		} else {
			drawTextLeft(img, descFace, black, rightX, 46, w.Description)
		}
	} else {
		drawTextLeft(img, descFace, black, rightX, 46, w.Description)
	}

	drawTextLeft(img, detailFace, dark, rightX, 78, apparentLine)
	drawTextLeft(img, detailFace, dark, rightX, 104, windLine)
	drawTextLeft(img, detailFace, dark, rightX, 130, rainLine)

	if checkedAt != "" {
		drawTextRight(img, metaFace, muted, frameX1-18, 42, checkedAt)
	}

	return img, nil
}

func drawHorizontalLine(img *image.Gray, x0, x1, y int, col color.Gray) {
	for x := x0; x <= x1; x++ {
		img.SetGray(x, y, col)
	}
}

func truncateToWidth(face font.Face, s string, maxPx int) string {
	d := &font.Drawer{Face: face}
	if d.MeasureString(s).Round() <= maxPx {
		return s
	}
	rs := []rune(s)
	for len(rs) > 1 {
		rs = rs[:len(rs)-1]
		cand := string(rs) + "…"
		if d.MeasureString(cand).Round() <= maxPx {
			return cand
		}
	}
	return s
}

func drawTramCardOn(img *image.Gray, offsetY int, fs *fontSet, stopLabel string, rows []TramRow, tramErr error, feedDate string) error {
	black := color.Gray{Y: 0}
	dark := color.Gray{Y: 45}
	mid := color.Gray{Y: 95}
	muted := color.Gray{Y: 130}
	borderCol := color.Gray{Y: 90}
	dividerCol := color.Gray{Y: 195}

	fy0 := offsetY + tramFrameY0
	fy1 := offsetY + tramFrameY1
	drawRoundedRect(img, tramFrameX0, fy0, tramFrameX1, fy1, 12, 2, borderCol)

	hdrFace, err := newFace(fs.bold, 6.8)
	if err != nil {
		return err
	}
	defer hdrFace.Close()

	metaFace, err := newFace(fs.regular, 6.0)
	if err != nil {
		return err
	}
	defer metaFace.Close()

	lineFace, err := newFace(fs.bold, 9.0)
	if err != nil {
		return err
	}
	defer lineFace.Close()

	dirFace, err := newFace(fs.regular, 8.4)
	if err != nil {
		return err
	}
	defer dirFace.Close()

	timeFace, err := newFace(fs.bold, 8.6)
	if err != nil {
		return err
	}
	defer timeFace.Close()

	// Header row
	if stopLabel == "" {
		stopLabel = "TRAMWAJE · MPK"
	}
	drawTextLeft(img, hdrFace, mid, tramFrameX0+18, fy0+22, stopLabel)
	statusLabel := "rozkład"
	if len(feedDate) == 8 {
		statusLabel = fmt.Sprintf("rozkład · %s.%s", feedDate[6:8], feedDate[4:6])
	}
	drawTextRight(img, metaFace, muted, tramFrameX1-18, fy0+22, statusLabel)
	drawHorizontalLine(img, tramFrameX0+14, tramFrameX1-14, fy0+30, dividerCol)

	if len(rows) == 0 {
		msg := "Brak kolejnych odjazdów w rozkładzie"
		if tramErr != nil {
			msg = "MPK — " + formatShortErr(tramErr)
		}
		drawTextLeft(img, dirFace, dark, tramFrameX0+18, fy0+82, msg)
		return nil
	}

	// Spacious 3-column layout: line | headsign | planned departure time
	const (
		colLineCenter = tramFrameX0 + 42  // x=54
		pipe1X        = tramFrameX0 + 72  // x=84
		colDirX       = tramFrameX0 + 90  // x=102
		colDirMaxW    = 355               // generous room for full destination names
		pipe2X        = tramFrameX0 + 462 // x=474
		colTimeCenter = tramFrameX0 + 516 // x=528
	)

	rowStartY := fy0 + 54
	rowStep := 27
	for i := 0; i < len(rows) && i < 4; i++ {
		r := rows[i]
		baseY := rowStartY + i*rowStep

		if i > 0 {
			drawHorizontalLine(img, tramFrameX0+18, tramFrameX1-18, baseY-19, color.Gray{Y: 235})
		}

		drawVerticalLine(img, pipe1X, baseY-13, baseY+3, dividerCol)
		drawVerticalLine(img, pipe2X, baseY-13, baseY+3, dividerCol)

		drawTextCentered(img, lineFace, black, colLineCenter, baseY, r.Line)
		drawTextLeft(img, dirFace, dark, colDirX, baseY, truncateToWidth(dirFace, r.Headsign, colDirMaxW))
		drawTextCentered(img, timeFace, black, colTimeCenter, baseY, r.TimeText)
	}
	return nil
}

func renderTramBandImage(fs *fontSet, stopLabel string, rows []TramRow, tramErr error, feedDate string) (*image.Gray, error) {
	img := image.NewGray(image.Rect(0, 0, screenWidth, tramBandH))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.Gray{Y: 255}), image.Point{}, draw.Src)
	if err := drawTramCardOn(img, 0, fs, stopLabel, rows, tramErr, feedDate); err != nil {
		return nil, err
	}
	return img, nil
}

func drawRoutesCardOn(img *image.Gray, offsetY int, fs *fontSet, results []RouteResult, cfgErr string, checkedAt string) error {
	black := color.Gray{Y: 0}
	dark := color.Gray{Y: 45}
	mid := color.Gray{Y: 95}
	muted := color.Gray{Y: 130}
	borderCol := color.Gray{Y: 90}
	dividerCol := color.Gray{Y: 195}

	fy0 := offsetY + routesFrameY0
	fy1 := offsetY + routesFrameY1
	drawRoundedRect(img, routesFrameX0, fy0, routesFrameX1, fy1, 12, 2, borderCol)

	hdrFace, err := newFace(fs.bold, 6.8)
	if err != nil {
		return err
	}
	defer hdrFace.Close()

	metaFace, err := newFace(fs.regular, 6.0)
	if err != nil {
		return err
	}
	defer metaFace.Close()

	nameFace, err := newFace(fs.regular, 8.2)
	if err != nil {
		return err
	}
	defer nameFace.Close()

	timeFace, err := newFace(fs.bold, 8.4)
	if err != nil {
		return err
	}
	defer timeFace.Close()

	delayBoldFace, err := newFace(fs.bold, 7.6)
	if err != nil {
		return err
	}
	defer delayBoldFace.Close()

	delayFace, err := newFace(fs.regular, 7.6)
	if err != nil {
		return err
	}
	defer delayFace.Close()

	drawTextLeft(img, hdrFace, mid, routesFrameX0+18, fy0+22, "SAMOCHÓD · RUCH LIVE")
	statusLabel := "TomTom"
	if checkedAt != "" {
		statusLabel = fmt.Sprintf("TomTom · %s", checkedAt)
	} else if cfgErr != "" {
		statusLabel = "brak konfiguracji"
	}
	drawTextRight(img, metaFace, muted, routesFrameX1-18, fy0+22, statusLabel)
	drawHorizontalLine(img, routesFrameX0+14, routesFrameX1-14, fy0+30, dividerCol)

	if cfgErr != "" || len(results) == 0 {
		msg := "Brak tras — uzupełnij routes.json"
		if cfgErr != "" {
			msg = cfgErr
		}
		drawTextLeft(img, nameFace, dark, routesFrameX0+18, fy0+82, msg)
		return nil
	}

	// Column layout supporting up to 5 rows: destination | travel time | traffic delay
	const (
		colNameX      = routesFrameX0 + 18  // x=30
		colNameMaxW   = 300
		pipe1X        = routesFrameX0 + 328 // x=340
		colTimeCenter = routesFrameX0 + 392 // x=404
		pipe2X        = routesFrameX0 + 456 // x=468
		colDelayX     = routesFrameX0 + 468 // x=480
	)

	rowCount := len(results)
	if rowCount > maxDisplayedRoutes {
		rowCount = maxDisplayedRoutes
	}

	rowStep := 21
	rowStartY := fy0 + 49
	if rowCount <= 2 {
		rowStartY = fy0 + 62
		rowStep = 34
	} else if rowCount <= 4 {
		rowStartY = fy0 + 54
		rowStep = 27
	}

	for i := 0; i < rowCount; i++ {
		r := results[i]
		baseY := rowStartY + i*rowStep

		if i > 0 {
			sepOffset := 15
			if rowCount <= 2 {
				sepOffset = 22
			} else if rowCount <= 4 {
				sepOffset = 19
			}
			drawHorizontalLine(img, routesFrameX0+18, routesFrameX1-18, baseY-sepOffset, color.Gray{Y: 235})
		}

		drawVerticalLine(img, pipe1X, baseY-12, baseY+3, dividerCol)
		drawVerticalLine(img, pipe2X, baseY-12, baseY+3, dividerCol)

		drawTextLeft(img, nameFace, dark, colNameX, baseY, truncateToWidth(nameFace, r.Name, colNameMaxW))
		if r.Err != "" {
			drawTextCentered(img, delayFace, mid, colTimeCenter, baseY, r.Err)
			drawTextLeft(img, delayFace, color.Gray{Y: 165}, colDelayX, baseY, "—")
			continue
		}
		drawTextCentered(img, timeFace, black, colTimeCenter, baseY, fmt.Sprintf("%d min", r.TravelMin))
		if r.DelayMin > 0 {
			drawTextLeft(img, delayBoldFace, black, colDelayX, baseY, fmt.Sprintf("+%d min", r.DelayMin))
		} else {
			drawTextLeft(img, delayFace, mid, colDelayX, baseY, "płynnie")
		}
	}
	return nil
}

func renderRoutesBandImage(fs *fontSet, results []RouteResult, cfgErr string, checkedAt string) (*image.Gray, error) {
	img := image.NewGray(image.Rect(0, 0, screenWidth, routesBandH))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.Gray{Y: 255}), image.Point{}, draw.Src)
	if err := drawRoutesCardOn(img, 0, fs, results, cfgErr, checkedAt); err != nil {
		return nil, err
	}
	return img, nil
}

func drawControlsCardOn(img *image.Gray, offsetY int, fs *fontSet, paused, refreshing bool, statusNote string) error {
	fy0 := offsetY + ctrlFrameY0
	fy1 := offsetY + ctrlFrameY1
	drawRoundedRect(img, ctrlFrameX0, fy0, ctrlFrameX1, fy1, 12, 2, color.Gray{Y: 90})

	labelFace, err := newFace(fs.bold, 6.8)
	if err != nil {
		return err
	}
	defer labelFace.Close()

	noteFace, err := newFace(fs.regular, 6.5)
	if err != nil {
		return err
	}
	defer noteFace.Close()

	noteBoldFace, err := newFace(fs.bold, 6.8)
	if err != nil {
		return err
	}
	defer noteBoldFace.Close()

	by0 := offsetY + ctrlBtnY0
	by1 := offsetY + ctrlBtnY1
	iconCY := float64(by0) + 41.0
	labelY := by1 - 18

	// Slot 1: Refresh button (weather + traffic routes; GTFS schedule remains daily)
	rX0 := ctrlBtnX0
	rX1 := rX0 + ctrlBtnW
	rCX := float64(rX0+rX1) / 2.0
	if refreshing {
		fillRoundedRect(img, rX0, by0, rX1, by1, 12, color.Gray{Y: 30})
		drawRefreshIcon(img, rCX, iconCY, 18.0, 3.2, color.Gray{Y: 255})
		drawTextCentered(img, labelFace, color.Gray{Y: 255}, int(rCX), labelY, "Ładuję...")
	} else if paused {
		fillRoundedRect(img, rX0, by0, rX1, by1, 12, color.Gray{Y: 248})
		drawRoundedRect(img, rX0, by0, rX1, by1, 12, 1, color.Gray{Y: 190})
		drawRefreshIcon(img, rCX, iconCY, 18.0, 3.0, color.Gray{Y: 175})
		drawTextCentered(img, labelFace, color.Gray{Y: 165}, int(rCX), labelY, "Odśwież")
	} else {
		fillRoundedRect(img, rX0, by0, rX1, by1, 12, color.Gray{Y: 250})
		drawRoundedRect(img, rX0, by0, rX1, by1, 12, 2, color.Gray{Y: 60})
		drawRefreshIcon(img, rCX, iconCY, 18.0, 3.2, color.Gray{Y: 20})
		drawTextCentered(img, labelFace, color.Gray{Y: 20}, int(rCX), labelY, "Odśwież")
	}

	// Slot 2: Power / Pause toggle (turns off Wi-Fi & stops all timers when paused)
	pX0 := rX1 + ctrlBtnG
	pX1 := pX0 + ctrlBtnW
	pCX := float64(pX0+pX1) / 2.0
	if paused {
		fillRoundedRect(img, pX0, by0, pX1, by1, 12, color.Gray{Y: 30})
		drawPowerIcon(img, pCX, iconCY, 17.5, 3.2, color.Gray{Y: 255})
		drawTextCentered(img, labelFace, color.Gray{Y: 255}, int(pCX), labelY, "Wznów")
	} else {
		fillRoundedRect(img, pX0, by0, pX1, by1, 12, color.Gray{Y: 250})
		drawRoundedRect(img, pX0, by0, pX1, by1, 12, 2, color.Gray{Y: 60})
		drawPowerIcon(img, pCX, iconCY, 17.5, 3.2, color.Gray{Y: 20})
		drawTextCentered(img, labelFace, color.Gray{Y: 20}, int(pCX), labelY, "Wstrzymaj")
	}

	// Slots 3–4: Reserved space for future buttons (or compact status note when paused/reconnecting)
	s3X0 := pX1 + ctrlBtnG
	s4X1 := s3X0 + 2*ctrlBtnW + ctrlBtnG
	if statusNote != "" {
		fillRoundedRect(img, s3X0, by0, s4X1, by1, 12, color.Gray{Y: 245})
		drawRoundedRect(img, s3X0, by0, s4X1, by1, 12, 1, color.Gray{Y: 185})
		midX := (s3X0 + s4X1) / 2
		lines := strings.Split(statusNote, "\n")
		if len(lines) == 1 {
			drawTextCentered(img, noteBoldFace, color.Gray{Y: 50}, midX, (by0+by1)/2+5, lines[0])
		} else {
			drawTextCentered(img, noteBoldFace, color.Gray{Y: 35}, midX, by0+42, lines[0])
			drawTextCentered(img, noteFace, color.Gray{Y: 90}, midX, by0+68, lines[1])
			if len(lines) > 2 {
				drawTextCentered(img, noteFace, color.Gray{Y: 110}, midX, by0+90, lines[2])
			}
		}
	} else {
		drawRoundedRect(img, s3X0, by0, s3X0+ctrlBtnW, by1, 12, 1, color.Gray{Y: 215})
		drawRoundedRect(img, s3X0+ctrlBtnW+ctrlBtnG, by0, s4X1, by1, 12, 1, color.Gray{Y: 215})
	}
	return nil
}

func renderControlsBandImage(fs *fontSet, paused, refreshing bool, statusNote string) (*image.Gray, error) {
	img := image.NewGray(image.Rect(0, 0, screenWidth, controlsBandH))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.Gray{Y: 255}), image.Point{}, draw.Src)
	if err := drawControlsCardOn(img, 0, fs, paused, refreshing, statusNote); err != nil {
		return nil, err
	}
	return img, nil
}

func renderFullDashboardImage(fs *fontSet, w *WeatherSummary, wErr error, retryIn time.Duration, wCheckedAt string, stopLabel string, rows []TramRow, tErr error, feedDate string, routes []RouteResult, routesCfgErr string, routesAt string, paused, refreshing bool, ctrlNote string) (*image.Gray, error) {
	img, err := renderWeatherImage(fs, w, wErr, retryIn, wCheckedAt, true)
	if err != nil {
		return nil, err
	}
	if err := drawTramCardOn(img, tramBandY, fs, stopLabel, rows, tErr, feedDate); err != nil {
		return nil, err
	}
	if err := drawRoutesCardOn(img, routesBandY, fs, routes, routesCfgErr, routesAt); err != nil {
		return nil, err
	}
	if err := drawControlsCardOn(img, controlsBandY, fs, paused, refreshing, ctrlNote); err != nil {
		return nil, err
	}
	return img, nil
}

func savePNG(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}
