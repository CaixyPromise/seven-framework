package infrastructure

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	randominfra "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/security/random"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/config"
)

// Set CAPTCHA_SAMPLE_DIR to exercise 10,000 images and export two contact sheets.
func TestCaptchaPNG(t *testing.T) {
	service := NewCaptchaService(randominfra.New(config.RandomConfig{}))
	dir := os.Getenv("CAPTCHA_SAMPLE_DIR")
	for level, name := range []string{"normal", "enhanced"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			n := 8
			if dir != "" {
				n = 5000
			}
			sheet := image.NewRGBA(image.Rect(0, 0, 492, 420))
			total := 0
			for i := range n {
				numeric := i%4 == 3
				answer, data, err := service.Generate(t.Context(), level == 1, numeric)
				if err != nil {
					t.Fatal(err)
				}
				raw, err := base64.StdEncoding.DecodeString(data)
				if err != nil {
					t.Fatal(err)
				}
				total += len(raw)
				img, err := png.Decode(bytes.NewReader(raw))
				if err != nil || img.Bounds() != image.Rect(0, 0, 240, 96) {
					t.Fatalf("invalid png: %v", err)
				}
				cells := 4
				if numeric {
					cells = 5
				}
				if len(answer) != cells {
					t.Fatal("unexpected length")
				}
				for j := range cells {
					ink := 0
					for x := j * 240 / cells; x < (j+1)*240/cells; x += 2 {
						for y := 0; y < 96; y += 2 {
							r, g, _, _ := img.At(x, y).RGBA()
							if r < 0x5000 && g < 0x6800 {
								ink++
							}
						}
					}
					if ink < 12 {
						t.Fatalf("empty cell %d in sample %d", j, i)
					}
				}
				if i < 8 {
					draw.Draw(sheet, img.Bounds().Add(image.Pt(i%2*252, i/2*108)), img, image.Point{}, draw.Src)
				}
			}
			t.Logf("%d images, mean %d bytes", n, total/n)
			if dir != "" {
				f, err := os.Create(filepath.Join(dir, name+".png"))
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				if err := png.Encode(f, sheet); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
