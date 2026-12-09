package admin

import (
	"bytes"
	"image/png"
	"os"
	"strings"
	"testing"

	qrcode "github.com/skip2/go-qrcode"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

func TestDownloadSignPreservesQR(t *testing.T) {
	const url = "https://cleanops.example/q/wQAAAAAAQACAAAAAAAACCg"
	data, err := renderQRSign(url, "Кронверкский проспект, 49", "2", "Туалет мужской")
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 1600 || img.Bounds().Dy() != 1720 {
		t.Fatalf("unexpected size: %v", img.Bounds())
	}
	qr, err := qrcode.New(url, qrcode.Medium)
	if err != nil {
		t.Fatal(err)
	}
	code := qr.Image(-max(1, 820/len(qr.Bitmap())))
	ox, oy := (1600-code.Bounds().Dx())/2, 550+(820-code.Bounds().Dy())/2
	for y := 0; y < code.Bounds().Dy(); y++ {
		for x := 0; x < code.Bounds().Dx(); x++ {
			r, g, b, _ := img.At(ox+x, oy+y).RGBA()
			want, _, _, _ := code.At(x, y).RGBA()
			if r != want || g != want || b != want {
				t.Fatal("QR modules or quiet zone changed")
			}
		}
	}
	if path := os.Getenv("CLEANOPS_SIGN_PREVIEW"); path != "" {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSignAddressWrapsWithoutLosingText(t *testing.T) {
	ttf, err := opentype.Parse(gobold.TTF)
	if err != nil {
		t.Fatal(err)
	}
	face, err := opentype.NewFace(ttf, &opentype.FaceOptions{Size: 42, DPI: 72})
	if err != nil {
		t.Fatal(err)
	}
	defer face.Close()
	text := "тест театр " + strings.Repeat("ДлинноеИмя", 30)
	lines := signLines(face, text, 1360)
	if strings.ReplaceAll(strings.Join(lines, ""), " ", "") != strings.ReplaceAll(text, " ", "") {
		t.Fatal("address text lost or changed")
	}
	for _, line := range lines {
		if font.MeasureString(face, line) > fixed.I(1360) {
			t.Fatal("address overflows")
		}
	}
	for _, r := range "Нужна уборка? Кронверкский Туалет мужской" {
		_, ok := face.GlyphAdvance(r)
		if !ok {
			t.Fatalf("missing glyph: %c", r)
		}
	}
}
