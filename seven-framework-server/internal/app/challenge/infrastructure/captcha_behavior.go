package infrastructure

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"math"
	"math/rand/v2"
	"strconv"
	"strings"

	audio "github.com/dchest/captcha"
	"github.com/google/uuid"
	"github.com/wenlng/go-captcha/v2/base/option"
	"github.com/wenlng/go-captcha/v2/slide"
)

const puzzleWidth, puzzleHeight, tileSize = 320, 144, 48

// GeneratePuzzle returns public drawing data separately from the private solution.
// Coordinates always refer to the original image, independent of display scaling.
func GeneratePuzzle() (map[string]any, string, error) {
	b := slide.NewBuilder(slide.WithImageSize(option.Size{Width: puzzleWidth, Height: puzzleHeight}),
		slide.WithRangeGraphSize(option.RangeVal{Min: tileSize, Max: tileSize}),
		slide.WithRangeDeadZoneDirections([]slide.DeadZoneDirectionType{slide.DeadZoneDirectionTypeLeft}))
	b.SetResources(slide.WithBackgrounds([]image.Image{landscape()}), slide.WithGraphImages([]*slide.GraphImage{puzzleMask()}))
	data, err := b.Make().Generate()
	if err != nil {
		return nil, "", err
	}
	bg, err := data.GetMasterImage().ToBase64()
	if err != nil {
		return nil, "", err
	}
	piece, err := data.GetTileImage().ToBase64()
	if err != nil {
		return nil, "", err
	}
	block := data.GetData()
	id := uuid.NewString()
	return map[string]any{"id": id, "background": bg, "piece": piece, "width": puzzleWidth, "height": puzzleHeight, "size": block.Width, "top": block.Y}, id + ":" + strconv.Itoa(block.X), nil
}

// VerifyPuzzle accepts a single canonical position for this issuance, with a small
// allowance for touch and keyboard input. Never trust client-reported success.
func VerifyPuzzle(expected, input string) bool {
	id, target, ok := strings.Cut(expected, ":")
	if !ok || id == "" || !strings.HasPrefix(input, "slide:"+id+":") {
		return false
	}
	raw := strings.TrimPrefix(input, "slide:"+id+":")
	pos, err := strconv.Atoi(raw)
	if err != nil || strconv.Itoa(pos) != raw || pos < 0 || pos > puzzleWidth-tileSize {
		return false
	}
	x, err := strconv.Atoi(target)
	return err == nil && slide.Validate(pos, 0, x, 0, 3)
}

// CaptchaAudio renders only the requested numeric challenge. No separate store
// or public lookup by captcha ID is involved.
func CaptchaAudio(code string) (string, error) {
	digits := []byte(code)
	for i := range digits {
		digits[i] -= '0'
	}
	var buf bytes.Buffer
	if _, err := audio.NewAudio(uuid.NewString(), digits, "zh").WriteTo(&buf); err != nil {
		return "", err
	}
	return "data:audio/wav;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

func puzzleMask() *slide.GraphImage {
	bounds := image.Rect(0, 0, tileSize, tileSize)
	mask, outline, shadow := image.NewAlpha(bounds), image.NewNRGBA(bounds), image.NewNRGBA(bounds)
	inside := func(x, y int) bool {
		return (x >= 3 && x < 40 && y >= 8 && y < 45 || (x-21)*(x-21)+(y-8)*(y-8) <= 36 || (x-40)*(x-40)+(y-26)*(y-26) <= 36) && (x-3)*(x-3)+(y-26)*(y-26) > 36
	}
	for y := range tileSize {
		for x := range tileSize {
			if !inside(x, y) {
				continue
			}
			mask.SetAlpha(x, y, color.Alpha{255})
			shadow.SetNRGBA(x, y, color.NRGBA{11, 29, 62, 180})
			if !inside(x-2, y) || !inside(x+2, y) || !inside(x, y-2) || !inside(x, y+2) {
				outline.SetNRGBA(x, y, color.NRGBA{255, 255, 255, 255})
				shadow.SetNRGBA(x, y, color.NRGBA{255, 255, 255, 215})
			}
		}
	}
	return &slide.GraphImage{MaskImage: mask, OverlayImage: outline, ShadowImage: shadow}
}

// Generate a fresh layered mountain landscape locally without network assets.
func landscape() image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, puzzleWidth, puzzleHeight))
	sunX, sunY := rand.IntN(240)+40, rand.IntN(30)+24
	phase := rand.Float64() * math.Pi * 2
	palette := []color.NRGBA{{135, 187, 211, 255}, {82, 153, 190, 255}, {52, 114, 165, 255}, {32, 75, 128, 255}, {24, 52, 95, 255}}
	for x := range puzzleWidth {
		for y := range puzzleHeight {
			c := color.NRGBA{uint8(100 + y), uint8(177 + y/2), uint8(233 + y/7), 255}
			if (x-sunX)*(x-sunX)+(y-sunY)*(y-sunY) < 324 {
				c = color.NRGBA{255, 241, 189, 255}
			}
			img.SetNRGBA(x, y, c)
		}
		for i, c := range palette {
			u := float64(x)/float64(29+i*3) + phase + float64(i)*2.6
			ridge := 57 + i*18 + int(15*math.Sin(u)+8*math.Cos(2.7*u)+3*math.Sin(8*u)) + jitter(1)
			for y := ridge; y < puzzleHeight; y++ {
				shade := c
				shade.G += uint8((y - ridge) / 3)
				img.SetNRGBA(x, y, shade)
			}
		}
	}
	return img
}
