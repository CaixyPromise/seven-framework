package infrastructure

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"math/rand/v2"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gobolditalic"
	"golang.org/x/image/font/gofont/gomedium"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

const captchaWidth, captchaHeight = 240, 96

// Parsed fonts are immutable. Faces have mutable rasterizers and belong to one draw.
var captchaFonts = sync.OnceValues(func() ([]*opentype.Font, error) {
	var fonts []*opentype.Font
	for _, data := range [][]byte{gobold.TTF, gomedium.TTF, gobolditalic.TTF} {
		f, err := opentype.Parse(data)
		if err != nil {
			return nil, err
		}
		fonts = append(fonts, f)
	}
	return fonts, nil
})

var captchaInk = []color.RGBA{{25, 61, 122, 255}, {17, 93, 119, 255}, {63, 58, 134, 255}, {27, 49, 89, 255}, {24, 79, 148, 255}}
var captchaPaper = []color.RGBA{{236, 244, 255, 255}, {231, 247, 247, 255}, {242, 240, 255, 255}}

// Only visual variation uses math/rand. Answers come from crypto/rand.
func jitter(radius int) int { return rand.IntN(2*radius+1) - radius }

func renderCaptcha(text string, enhanced bool) (string, error) {
	fonts, err := captchaFonts()
	if err != nil {
		return "", err
	}
	img := image.NewRGBA(image.Rect(0, 0, captchaWidth, captchaHeight))
	draw.Draw(img, img.Bounds(), image.NewUniform(captchaPaper[rand.IntN(len(captchaPaper))]), image.Point{}, draw.Src)
	level := 0
	if enhanced {
		level = 1
	}
	for range 4 + level {
		captchaCurve(img, 38, 2)
	}
	for i, c := range text {
		face, err := opentype.NewFace(fonts[rand.IntN(len(fonts))], &opentype.FaceOptions{Size: float64(65 + jitter(5)), DPI: 72})
		if err != nil {
			return "", err
		}
		err = paintGlyph(img, face, c, i, len(text), level)
		face.Close()
		if err != nil {
			return "", err
		}
	}
	for range 1 + level {
		captchaCurve(img, uint8(138+level*18), 2+rand.IntN(2))
	}
	for range 95 + level*65 {
		x, y := rand.IntN(captchaWidth), rand.IntN(captchaHeight)
		size := 1 + rand.IntN(3)
		draw.Draw(img, image.Rect(x, y, x+size, y+size), captchaTint(uint8(42+rand.IntN(80))), image.Point{}, draw.Over)
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, img); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

func captchaTint(a uint8) *image.Uniform {
	c := captchaInk[rand.IntN(len(captchaInk))]
	return image.NewUniform(color.NRGBA{R: c.R, G: c.G, B: c.B, A: a})
}

func captchaCurve(img *image.RGBA, alpha uint8, width int) {
	ink := captchaTint(alpha)
	phase := rand.Float64() * 2 * math.Pi
	period := float64(30 + jitter(10))
	mid := float64(48 + jitter(16))
	amplitude := float64(16 + jitter(9))
	for x := range captchaWidth {
		y := int(mid + amplitude*math.Sin(float64(x)/period+phase))
		draw.Draw(img, image.Rect(x, y, x+1, y+width), ink, image.Point{}, draw.Over)
	}
}

// Fit the rotated ink bounds inside each cell before adding local wave displacement.
func paintGlyph(img *image.RGBA, face font.Face, c rune, index, count, level int) error {
	bounds, mask, at, _, ok := face.Glyph(fixed.Point26_6{}, c)
	if !ok || bounds.Empty() {
		return fmt.Errorf("missing captcha glyph")
	}
	w, h := float64(bounds.Dx()), float64(bounds.Dy())
	angle := float64(jitter(11+level*7)) * math.Pi / 180
	sn, cs := math.Sincos(angle)
	cell := (captchaWidth - 12) / count
	amp := 1.1 + float64(level)*1.4
	phase := rand.Float64() * 2 * math.Pi
	scale := min(1.0, (float64(cell)-2*amp-4)/(w*cs+h*math.Abs(sn)), 60/(h*cs+w*math.Abs(sn)))
	cx := 6 + cell*index + cell/2 + jitter(2)
	cy := captchaHeight/2 + jitter(6+level*3)
	ink := captchaInk[rand.IntN(len(captchaInk))]
	warped := image.NewAlpha(image.Rect(0, 0, cell, 72))
	for y := range 72 {
		dy := float64(y - 36)
		shift := amp * math.Sin(dy/9+phase)
		for x := range cell {
			dx := float64(x-cell/2) - shift
			u := int(math.Floor((dx*cs+dy*sn)/scale + w/2))
			v := int(math.Floor((dy*cs-dx*sn)/scale + h/2))
			if u >= 0 && u < bounds.Dx() && v >= 0 && v < bounds.Dy() {
				_, _, _, a := mask.At(at.X+u, at.Y+v).RGBA()
				warped.SetAlpha(x, y, color.Alpha{A: uint8(a >> 8)})
			}
		}
	}
	draw.DrawMask(img, warped.Bounds().Add(image.Pt(cx-cell/2, cy-36)), image.NewUniform(ink), image.Point{}, warped, image.Point{}, draw.Over)
	return nil
}
