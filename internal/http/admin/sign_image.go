package admin

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"strings"

	qrcode "github.com/skip2/go-qrcode"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// Render the downloadable sign without a browser or host-installed fonts.
func renderQRSign(url, building, floor, room string) ([]byte, error) {
	regular, err := opentype.Parse(goregular.TTF)
	if err != nil {
		return nil, err
	}
	bold, err := opentype.Parse(gobold.TTF)
	if err != nil {
		return nil, err
	}
	faces := make([]font.Face, 0, 5)
	defer func() {
		for _, face := range faces {
			face.Close()
		}
	}()
	newFace := func(ttf *opentype.Font, size float64) (font.Face, error) {
		face, err := opentype.NewFace(ttf, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
		if err == nil {
			faces = append(faces, face)
		}
		return face, err
	}
	brand, err := newFace(bold, 52)
	if err != nil {
		return nil, err
	}
	title, err := newFace(bold, 120)
	if err != nil {
		return nil, err
	}
	caption, err := newFace(regular, 50)
	if err != nil {
		return nil, err
	}
	captionBold, err := newFace(bold, 50)
	if err != nil {
		return nil, err
	}
	address, err := newFace(bold, 42)
	if err != nil {
		return nil, err
	}
	floorFace, err := newFace(regular, 42)
	if err != nil {
		return nil, err
	}

	buildingLines := signLines(address, building, 1360)
	roomLines := signLines(address, room, 1360)
	floorLines := signLines(floorFace, "Этаж "+floor, 1360)
	height := max(1720, 1410+54*(len(buildingLines)+len(roomLines)+len(floorLines))+100)
	canvas := image.NewRGBA(image.Rect(0, 0, 1600, height))
	green := color.RGBA{24, 118, 68, 255}
	ink := color.RGBA{25, 38, 31, 255}
	muted := color.RGBA{78, 99, 85, 255}
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.RGBA{237, 242, 239, 255}), image.Point{}, draw.Src)
	roundedSignRect(canvas, image.Rect(18, 12, 1582, height-22), 34, green)
	roundedSignRect(canvas, image.Rect(22, 16, 1578, height-26), 30, color.White)
	center := func(face font.Face, text string, y int, c color.Color) {
		d := font.Drawer{Dst: canvas, Src: image.NewUniform(c), Face: face}
		d.Dot = fixed.Point26_6{X: (fixed.I(1600) - d.MeasureString(text)) / 2, Y: fixed.I(y)}
		d.DrawString(text)
	}
	center(brand, "CleanOps", 165, green)
	center(title, "Нужна уборка?", 365, ink)
	const first, last = "Сканируй QR и нажми ", "«Отправить»"
	left := (fixed.I(1600) - font.MeasureString(caption, first) - font.MeasureString(captionBold, last)) / 2
	d := font.Drawer{Dst: canvas, Src: image.NewUniform(ink), Face: caption, Dot: fixed.Point26_6{X: left, Y: fixed.I(480)}}
	d.DrawString(first)
	d.Face = captionBold
	d.DrawString(last)
	qr, err := qrcode.New(url, qrcode.Medium)
	if err != nil {
		return nil, err
	}
	// An integer number of pixels per QR module keeps every edge sharp.
	code := qr.Image(-max(1, 820/len(qr.Bitmap())))
	x, y := (1600-code.Bounds().Dx())/2, 550+(820-code.Bounds().Dy())/2
	draw.Draw(canvas, code.Bounds().Add(image.Pt(x, y)), code, image.Point{}, draw.Src)
	y = 1410
	for _, line := range buildingLines {
		center(address, line, y, ink)
		y += 54
	}
	for _, line := range floorLines {
		center(floorFace, line, y, muted)
		y += 54
	}
	for _, line := range roomLines {
		center(address, line, y, ink)
		y += 54
	}
	var output bytes.Buffer
	err = png.Encode(&output, canvas)
	return output.Bytes(), err
}

func signLines(face font.Face, text string, width int) []string {
	var lines []string
	line := ""
	for _, word := range strings.Fields(text) {
		candidate := strings.TrimSpace(line + " " + word)
		if font.MeasureString(face, candidate) <= fixed.I(width) {
			line = candidate
			continue
		}
		if line != "" {
			lines = append(lines, line)
			line = ""
		}
		for _, r := range word {
			candidate = line + string(r)
			if font.MeasureString(face, candidate) > fixed.I(width) && line != "" {
				lines = append(lines, line)
				line = string(r)
			} else {
				line = candidate
			}
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}

func roundedSignRect(dst draw.Image, rect image.Rectangle, radius int, fill color.Color) {
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		inset := 0
		if distance := min(y-rect.Min.Y, rect.Max.Y-1-y); distance < radius {
			dy := float64(radius-distance) - .5
			inset = int(math.Ceil(float64(radius) - math.Sqrt(float64(radius*radius)-dy*dy)))
		}
		draw.Draw(dst, image.Rect(rect.Min.X+inset, y, rect.Max.X-inset, y+1), image.NewUniform(fill), image.Point{}, draw.Src)
	}
}
