package vision

import (
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"sort"
)

// MatchResult describes the best template match location and confidence score in [0, 1].
type MatchResult struct {
	Found   bool
	Score   float64
	CenterX int
	CenterY int
	Rect    image.Rectangle
}

type candidate struct {
	x   int
	y   int
	sad uint64
}

// LoadImage loads a PNG or JPEG image from disk.
func LoadImage(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("decode image %s: %w", path, err)
	}
	return img, nil
}

// toRGBA converts any image.Image into a normalized zero-origin *image.RGBA.
func toRGBA(src image.Image) *image.RGBA {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return dst
}

// MatchTemplate searches for tmpl inside screen using a fast 2-stage coarse-to-fine RGB SAD matcher.
// threshold should be in (0, 1], e.g. 0.90.
// If roi is empty, the entire screen is searched.
func MatchTemplate(screen, tmpl image.Image, threshold float64, roi image.Rectangle) (MatchResult, error) {
	if screen == nil || tmpl == nil {
		return MatchResult{}, errors.New("screen and template images must not be nil")
	}

	sRGBA := toRGBA(screen)
	tRGBA := toRGBA(tmpl)

	sw, sh := sRGBA.Bounds().Dx(), sRGBA.Bounds().Dy()
	tw, th := tRGBA.Bounds().Dx(), tRGBA.Bounds().Dy()
	if tw == 0 || th == 0 || tw > sw || th > sh {
		return MatchResult{}, fmt.Errorf("invalid template size %dx%d for screen %dx%d", tw, th, sw, sh)
	}

	searchRect := image.Rect(0, 0, sw, sh)
	if !roi.Empty() {
		searchRect = roi.Intersect(searchRect)
	}
	maxX := searchRect.Max.X - tw
	maxY := searchRect.Max.Y - th
	if maxX < searchRect.Min.X || maxY < searchRect.Min.Y {
		return MatchResult{}, fmt.Errorf("ROI %v is smaller than template %dx%d", searchRect, tw, th)
	}

	// Stage 1: coarse grid search.
	step := 4
	if tw < 16 || th < 16 {
		step = 2
	}
	if tw < 8 || th < 8 {
		step = 1
	}

	const maxCandidates = 12
	top := make([]candidate, 0, maxCandidates+1)

	for y := searchRect.Min.Y; y <= maxY; y += step {
		for x := searchRect.Min.X; x <= maxX; x += step {
			sad, count := computeSAD(sRGBA, tRGBA, x, y, step)
			if count == 0 {
				continue
			}
			// Insert into small top-K list.
			if len(top) < maxCandidates || sad < top[len(top)-1].sad {
				top = append(top, candidate{x: x, y: y, sad: sad})
				sort.Slice(top, func(i, j int) bool { return top[i].sad < top[j].sad })
				if len(top) > maxCandidates {
					top = top[:maxCandidates]
				}
			}
		}
	}

	if len(top) == 0 {
		return MatchResult{}, nil
	}

	// Stage 2: fine refinement around top coarse candidates.
	bestScore := -1.0
	bestX, bestY := 0, 0
	visited := make(map[int64]struct{}, len(top)*(2*step+1)*(2*step+1))

	for _, c := range top {
		yStart := max(searchRect.Min.Y, c.y-step)
		yEnd := min(maxY, c.y+step)
		xStart := max(searchRect.Min.X, c.x-step)
		xEnd := min(maxX, c.x+step)

		for y := yStart; y <= yEnd; y++ {
			for x := xStart; x <= xEnd; x++ {
				key := (int64(y) << 32) | int64(x)
				if _, ok := visited[key]; ok {
					continue
				}
				visited[key] = struct{}{}

				sad, count := computeSAD(sRGBA, tRGBA, x, y, 1)
				if count == 0 {
					continue
				}
				score := 1.0 - float64(sad)/float64(count*3*255)
				if score > bestScore {
					bestScore = score
					bestX = x
					bestY = y
				}
			}
		}
	}

	rect := image.Rect(bestX, bestY, bestX+tw, bestY+th)
	return MatchResult{
		Found:   bestScore >= threshold,
		Score:   bestScore,
		CenterX: bestX + tw/2,
		CenterY: bestY + th/2,
		Rect:    rect,
	}, nil
}

func computeSAD(screen, tmpl *image.RGBA, offsetX, offsetY, stride int) (uint64, uint64) {
	tw := tmpl.Bounds().Dx()
	th := tmpl.Bounds().Dy()
	sPix := screen.Pix
	tPix := tmpl.Pix
	sStride := screen.Stride
	tStride := tmpl.Stride

	var sad uint64
	var count uint64

	for ty := 0; ty < th; ty += stride {
		sRow := (offsetY+ty)*sStride + offsetX*4
		tRow := ty * tStride
		for tx := 0; tx < tw; tx += stride {
			ti := tRow + tx*4
			if tPix[ti+3] < 128 {
				// Treat transparent template pixels as wildcard mask.
				continue
			}
			si := sRow + tx*4
			dr := int(sPix[si]) - int(tPix[ti])
			if dr < 0 {
				dr = -dr
			}
			dg := int(sPix[si+1]) - int(tPix[ti+1])
			if dg < 0 {
				dg = -dg
			}
			db := int(sPix[si+2]) - int(tPix[ti+2])
			if db < 0 {
				db = -db
			}
			sad += uint64(dr + dg + db)
			count++
		}
	}
	return sad, count
}
