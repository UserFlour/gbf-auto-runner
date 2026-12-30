package vision

import (
	"image"
	"image/color"
	"testing"
)

func TestMatchTemplateExactAndOffset(t *testing.T) {
	// Create a synthetic 600x900 screen with a gradient background.
	screen := image.NewRGBA(image.Rect(0, 0, 600, 900))
	for y := 0; y < 900; y++ {
		for x := 0; x < 600; x++ {
			screen.SetRGBA(x, y, color.RGBA{
				R: uint8((x * 255) / 600),
				G: uint8((y * 255) / 900),
				B: 40,
				A: 255,
			})
		}
	}

	// Draw a distinctive 80x36 "button" at (237, 513).
	targetX, targetY := 237, 513
	bw, bh := 80, 36
	tmpl := image.NewRGBA(image.Rect(0, 0, bw, bh))
	for y := 0; y < bh; y++ {
		for x := 0; x < bw; x++ {
			c := color.RGBA{R: 220, G: 170, B: 30, A: 255}
			if x < 4 || x >= bw-4 || y < 4 || y >= bh-4 {
				c = color.RGBA{R: 90, G: 50, B: 10, A: 255}
			} else if (x+y)%9 == 0 {
				c = color.RGBA{R: 255, G: 255, B: 255, A: 255}
			}
			screen.SetRGBA(targetX+x, targetY+y, c)
			tmpl.SetRGBA(x, y, c)
		}
	}

	res, err := MatchTemplate(screen, tmpl, 0.95, image.Rectangle{})
	if err != nil {
		t.Fatalf("MatchTemplate error: %v", err)
	}
	if !res.Found {
		t.Fatalf("expected match to be found, got score=%.4f rect=%v", res.Score, res.Rect)
	}
	if res.Rect.Min.X != targetX || res.Rect.Min.Y != targetY {
		t.Fatalf("expected rect origin (%d,%d), got (%d,%d) score=%.4f",
			targetX, targetY, res.Rect.Min.X, res.Rect.Min.Y, res.Score)
	}
	if res.Score < 0.999 {
		t.Fatalf("expected near-1.0 score, got %.4f", res.Score)
	}
}
