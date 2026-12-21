package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"strings"
	"time"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

const (
	screenWidth  = 600
	screenHeight = 800
	weatherBandH = 160 // top 20% of 800px screen
	dpi          = 167 // Kindle 7 (KT2) panel DPI

	// Outer delicate weather frame inside top 20%
	frameX0 = 12
	frameY0 = 12
	frameX1 = screenWidth - 13
	frameY1 = weatherBandH - 13

	// Visual "Odśwież" pill button in top-right of weather card
	refreshBtnX0 = 466
	refreshBtnY0 = 24
	refreshBtnX1 = 572
	refreshBtnY1 = 56
)

// refreshButtonHitBox is intentionally wider/taller than the visual button for comfortable IR touch.
var refreshButtonHitBox = Rect{
	X0: 448,
	Y0: 12,
	X1: 588,
	Y1: 72,
}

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

func drawRefreshButton(img *image.Gray, fs *fontSet, busy bool) error {
	btnFace, err := newFace(fs.bold, 6.8)
	if err != nil {
		return err
	}
	defer btnFace.Close()

	centerX := (refreshBtnX0 + refreshBtnX1) / 2
	baselineY := (refreshBtnY0+refreshBtnY1)/2 + 5

	if busy {
		fillRoundedRect(img, refreshBtnX0, refreshBtnY0, refreshBtnX1, refreshBtnY1, 8, color.Gray{Y: 35})
		drawTextCentered(img, btnFace, color.Gray{Y: 255}, centerX, baselineY, "Ładuję...")
	} else {
		fillRoundedRect(img, refreshBtnX0, refreshBtnY0, refreshBtnX1, refreshBtnY1, 8, color.Gray{Y: 250})
		drawRoundedRect(img, refreshBtnX0, refreshBtnY0, refreshBtnX1, refreshBtnY1, 8, 1, color.Gray{Y: 95})
		drawTextCentered(img, btnFace, color.Gray{Y: 25}, centerX, baselineY, "Odśwież")
	}
	return nil
}

func renderWeatherImage(fs *fontSet, w *WeatherSummary, fetchErr error, retryIn time.Duration, checkedAt string, refreshing bool, fullScreen bool) (*image.Gray, error) {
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

	if err := drawRefreshButton(img, fs, refreshing); err != nil {
		return nil, err
	}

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

	descFace, err := newFace(fs.bold, 9.8)
	if err != nil {
		return nil, err
	}
	defer descFace.Close()

	detailFace, err := newFace(fs.regular, 8.5)
	if err != nil {
		return nil, err
	}
	defer detailFace.Close()

	// Left column
	leftCenter := (frameX0 + dividerX) / 2
	drawTextCentered(img, cityFace, mid, leftCenter, 42, strings.ToUpper(w.City))
	drawTextCentered(img, tempFace, black, leftCenter, 102, fmt.Sprintf("%d°C", w.TempC))
	if w.UpdatedAtText != "" {
		drawTextCentered(img, metaFace, mid, leftCenter, 130, fmt.Sprintf("dane z %s", w.UpdatedAtText))
	}

	// Right column: condition (fits left of refresh button), then details below button row
	rightX := dividerX + 20
	descSize := 9.8
	if len([]rune(w.Description)) > 17 {
		descSize = 7.9
	} else if len([]rune(w.Description)) > 13 {
		descSize = 8.8
	}
	if descSize != 9.8 {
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

	drawTextLeft(img, detailFace, dark, rightX, 78, fmt.Sprintf("Odczuwalna:  %d°C", w.ApparentC))
	drawTextLeft(img, detailFace, dark, rightX, 104, fmt.Sprintf("Wiatr:  %d m/s", w.WindMS))
	drawTextLeft(img, detailFace, dark, rightX, 130, fmt.Sprintf("Szansa opadów (2h):  %d%%", w.RainChance2h))

	// Tiny last-check timestamp right below the refresh button for clear on-demand verification
	if checkedAt != "" {
		drawTextRight(img, metaFace, muted, refreshBtnX1, 130, checkedAt)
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
