package domain

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"math"
	"net/http"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	maxDecodedDimension = 1600
	cutoutCanvasSize    = 960
)

// ProcessedImages holds normalized original JPEG/PNG bytes and the instant boutique cutout PNG.
type ProcessedImages struct {
	OriginalBytes []byte
	OriginalExt   string
	OriginalMIME  string
	CutoutPNG     []byte
}

// ProcessUploadedGarment decodes an uploaded/imported image, fixes EXIF orientation,
// resizes overly huge camera images, and generates a clean boutique Instant Cutout PNG.
// Never fails on difficult photos — falls back gracefully to a centered studio frame.
func ProcessUploadedGarment(raw []byte) (*ProcessedImages, error) {
	if len(raw) == 0 {
		return nil, errors.New("empty image payload")
	}
	mime := http.DetectContentType(raw)
	switch mime {
	case "image/jpeg", "image/png", "image/webp", "image/gif":
	default:
		return nil, errors.New("unsupported image format; please upload JPEG, PNG, or WebP")
	}

	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, errors.New("could not decode image file")
	}

	if mime == "image/jpeg" {
		if orient := readJPEGOrientation(raw); orient > 1 {
			img = applyEXIFOrientation(img, orient)
		}
	}

	normalized := resizeToMax(img, maxDecodedDimension)

	var origBuf bytes.Buffer
	origExt := ".jpg"
	origMIME := "image/jpeg"
	if mime == "image/png" {
		if err := png.Encode(&origBuf, normalized); err != nil {
			return nil, err
		}
		origExt = ".png"
		origMIME = "image/png"
	} else {
		if err := jpeg.Encode(&origBuf, normalized, &jpeg.Options{Quality: 88}); err != nil {
			return nil, err
		}
	}

	cutoutImg := GenerateInstantCutout(normalized)
	var cutoutBuf bytes.Buffer
	if err := png.Encode(&cutoutBuf, cutoutImg); err != nil {
		return nil, err
	}

	return &ProcessedImages{
		OriginalBytes: origBuf.Bytes(),
		OriginalExt:   origExt,
		OriginalMIME:  origMIME,
		CutoutPNG:     cutoutBuf.Bytes(),
	}, nil
}

// GenerateInstantCutout removes uniform/semi-uniform backgrounds using border-sampled
// perceptual color clustering + Sobel edge-barrier floodfill + feathered alpha matting,
// then frames the garment cleanly centered on a transparent square studio canvas.
// If the scene has heavy clutter and removal would clip too much or too little, it
// gracefully creates a softly trimmed centered boutique card so import never fails.
func GenerateInstantCutout(src image.Image) *image.NRGBA {
	work := toNRGBA(resizeToMax(src, 800))
	b := work.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 16 || h < 16 {
		return centerOnCanvas(work, cutoutCanvasSize, 0.08)
	}

	// 1. Sample border pixels to estimate up to 3 background color clusters.
	bgSeeds := sampleBorderSeeds(work)

	// 2. Compute grayscale Sobel gradient magnitude to preserve crisp garment edges.
	grad := computeGradient(work)

	// 3. BFS floodfill from all 4 borders where pixels are perceptually close to border seeds
	//    or neighboring background pixels without crossing a strong edge.
	n := w * h
	visited := make([]bool, n)
	bgMask := make([]bool, n)
	queue := make([]int, 0, (w+h)*4)

	const (
		seedThreshold     = 34.0 // perceptual RGB weighted distance to border palette
		neighborThreshold = 22.0 // smooth transition distance from adjacent bg pixel
		edgeBarrier       = 44.0 // Sobel magnitude that halts floodfill
	)

	enqueueIfBg := func(x, y int) {
		idx := y*w + x
		if visited[idx] {
			return
		}
		visited[idx] = true
		c := nrgbaAt(work, x, y)
		if c.A < 25 || minSeedDist(c, bgSeeds) <= seedThreshold*1.15 {
			bgMask[idx] = true
			queue = append(queue, idx)
		}
	}

	for x := 0; x < w; x++ {
		enqueueIfBg(x, 0)
		enqueueIfBg(x, h-1)
	}
	for y := 0; y < h; y++ {
		enqueueIfBg(0, y)
		enqueueIfBg(w-1, y)
	}

	dirs := [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}
	for head := 0; head < len(queue); head++ {
		cur := queue[head]
		cx, cy := cur%w, cur/w
		curCol := nrgbaAt(work, cx, cy)
		for _, d := range dirs {
			nx, ny := cx+d[0], cy+d[1]
			if nx < 0 || nx >= w || ny < 0 || ny >= h {
				continue
			}
			nIdx := ny*w + nx
			if visited[nIdx] {
				continue
			}
			nc := nrgbaAt(work, nx, ny)
			if nc.A < 25 {
				visited[nIdx] = true
				bgMask[nIdx] = true
				queue = append(queue, nIdx)
				continue
			}
			g := grad[nIdx]
			if g > edgeBarrier {
				continue
			}
			dSeed := minSeedDist(nc, bgSeeds)
			dNeigh := colorDist(curCol, nc)
			// Allow pixel if close to border background palette OR smooth gradient continuation
			if dSeed <= seedThreshold || (dNeigh <= neighborThreshold && dSeed <= seedThreshold*1.55) {
				visited[nIdx] = true
				bgMask[nIdx] = true
				queue = append(queue, nIdx)
			}
		}
	}

	bgCount := 0
	for _, isBg := range bgMask {
		if isBg {
			bgCount++
		}
	}
	bgFrac := float64(bgCount) / float64(n)

	// Sanity guard: if removal stripped < 6% or > 88% of image, gracefully render a clean
	// auto-centered soft-rounded studio card instead of a mangled mask.
	if bgFrac < 0.06 || bgFrac > 0.88 {
		return renderRoundedBoutiqueFallback(work, cutoutCanvasSize)
	}

	// 4. Build feathered alpha matte (1px soft anti-aliased edge) & locate tight foreground bounds.
	cut := image.NewNRGBA(image.Rect(0, 0, w, h))
	minX, minY, maxX, maxY := w, h, -1, -1

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			idx := y*w + x
			c := nrgbaAt(work, x, y)
			if bgMask[idx] {
				continue
			}
			// Count immediate 8-neighbors that are background for soft feathering
			bgNeighbors := 0
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					if dx == 0 && dy == 0 {
						continue
					}
					nx, ny := x+dx, y+dy
					if nx < 0 || nx >= w || ny < 0 || ny >= h || bgMask[ny*w+nx] {
						bgNeighbors++
					}
				}
			}
			alpha := c.A
			if bgNeighbors >= 6 {
				// Isolated 1px noise speck
				continue
			} else if bgNeighbors >= 4 {
				alpha = uint8(float64(alpha) * 0.45)
			} else if bgNeighbors >= 2 {
				alpha = uint8(float64(alpha) * 0.82)
			}
			if alpha < 16 {
				continue
			}
			cut.SetNRGBA(x, y, color.NRGBA{R: c.R, G: c.G, B: c.B, A: alpha})
			if x < minX {
				minX = x
			}
			if x > maxX {
				maxX = x
			}
			if y < minY {
				minY = y
			}
			if y > maxY {
				maxY = y
			}
		}
	}

	if maxX <= minX+8 || maxY <= minY+8 {
		return renderRoundedBoutiqueFallback(work, cutoutCanvasSize)
	}

	cropped := cut.SubImage(image.Rect(minX, minY, maxX+1, maxY+1))
	return centerOnCanvas(cropped, cutoutCanvasSize, 0.10)
}

func renderRoundedBoutiqueFallback(src *image.NRGBA, size int) *image.NRGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	// Gently trim 4% margin and apply subtle rounded corners so the item sits cleanly on parchment cards.
	padX := w / 25
	padY := h / 25
	if w-2*padX > 32 && h-2*padY > 32 {
		src = toNRGBA(src.SubImage(image.Rect(b.Min.X+padX, b.Min.Y+padY, b.Max.X-padX, b.Max.Y-padY)))
	}
	w, h = src.Bounds().Dx(), src.Bounds().Dy()
	rad := float64(minInt(w, h)) * 0.06
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := nrgbaAt(src, x, y)
			alpha := cornerAlpha(x, y, w, h, rad)
			c.A = uint8(float64(c.A) * alpha)
			out.SetNRGBA(x, y, c)
		}
	}
	return centerOnCanvas(out, size, 0.07)
}

func cornerAlpha(x, y, w, h int, r float64) float64 {
	if r <= 0 {
		return 1
	}
	fx, fy := float64(x)+0.5, float64(y)+0.5
	fw, fh := float64(w), float64(h)
	var cx, cy float64
	inCorner := false
	if fx < r && fy < r {
		cx, cy, inCorner = r, r, true
	} else if fx > fw-r && fy < r {
		cx, cy, inCorner = fw-r, r, true
	} else if fx < r && fy > fh-r {
		cx, cy, inCorner = r, fh-r, true
	} else if fx > fw-r && fy > fh-r {
		cx, cy, inCorner = fw-r, fh-r, true
	}
	if !inCorner {
		return 1
	}
	dist := math.Hypot(fx-cx, fy-cy)
	if dist <= r-0.75 {
		return 1
	}
	if dist >= r+0.75 {
		return 0
	}
	return (r + 0.75 - dist) / 1.5
}

func centerOnCanvas(src image.Image, canvasSize int, marginFrac float64) *image.NRGBA {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	if sw <= 0 || sh <= 0 {
		return image.NewNRGBA(image.Rect(0, 0, canvasSize, canvasSize))
	}
	maxInner := float64(canvasSize) * (1.0 - 2*marginFrac)
	scale := math.Min(maxInner/float64(sw), maxInner/float64(sh))
	if scale > 2.2 {
		scale = 2.2
	}
	tw := maxInt(1, int(math.Round(float64(sw)*scale)))
	th := maxInt(1, int(math.Round(float64(sh)*scale)))

	dst := image.NewNRGBA(image.Rect(0, 0, canvasSize, canvasSize))
	ox := (canvasSize - tw) / 2
	oy := (canvasSize - th) / 2
	draw.CatmullRom.Scale(dst, image.Rect(ox, oy, ox+tw, oy+th), src, sb, draw.Over, nil)
	return dst
}

func sampleBorderSeeds(img *image.NRGBA) []color.NRGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	stepX := maxInt(1, w/24)
	stepY := maxInt(1, h/24)
	samples := make([]color.NRGBA, 0, 128)
	for x := 0; x < w; x += stepX {
		samples = append(samples, nrgbaAt(img, x, 0), nrgbaAt(img, x, h-1))
		if h > 6 {
			samples = append(samples, nrgbaAt(img, x, 2), nrgbaAt(img, x, h-3))
		}
	}
	for y := 0; y < h; y += stepY {
		samples = append(samples, nrgbaAt(img, 0, y), nrgbaAt(img, w-1, y))
	}
	if len(samples) == 0 {
		return []color.NRGBA{{R: 245, G: 245, B: 245, A: 255}}
	}

	// Greedy cluster into up to 4 representative border colors.
	type bucket struct {
		rSum, gSum, bSum int64
		count            int64
		rep              color.NRGBA
	}
	var buckets []bucket
	for _, s := range samples {
		if s.A < 30 {
			continue
		}
		placed := false
		for i := range buckets {
			if colorDist(s, buckets[i].rep) <= 26 {
				buckets[i].rSum += int64(s.R)
				buckets[i].gSum += int64(s.G)
				buckets[i].bSum += int64(s.B)
				buckets[i].count++
				buckets[i].rep = color.NRGBA{
					R: uint8(buckets[i].rSum / buckets[i].count),
					G: uint8(buckets[i].gSum / buckets[i].count),
					B: uint8(buckets[i].bSum / buckets[i].count),
					A: 255,
				}
				placed = true
				break
			}
		}
		if !placed && len(buckets) < 6 {
			buckets = append(buckets, bucket{
				rSum: int64(s.R), gSum: int64(s.G), bSum: int64(s.B), count: 1, rep: s,
			})
		}
	}
	// Keep clusters representing >= 8% of border samples (top 3).
	seeds := make([]color.NRGBA, 0, 3)
	minCount := int64(len(samples) / 14)
	if minCount < 1 {
		minCount = 1
	}
	for _, bk := range buckets {
		if bk.count >= minCount {
			seeds = append(seeds, bk.rep)
		}
	}
	if len(seeds) == 0 && len(buckets) > 0 {
		seeds = append(seeds, buckets[0].rep)
	}
	return seeds
}

func computeGradient(img *image.NRGBA) []float64 {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	gray := make([]float64, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := nrgbaAt(img, x, y)
			gray[y*w+x] = 0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)
		}
	}
	grad := make([]float64, w*h)
	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			gx := -gray[(y-1)*w+(x-1)] + gray[(y-1)*w+(x+1)] -
				2*gray[y*w+(x-1)] + 2*gray[y*w+(x+1)] -
				gray[(y+1)*w+(x-1)] + gray[(y+1)*w+(x+1)]
			gy := -gray[(y-1)*w+(x-1)] - 2*gray[(y-1)*w+x] - gray[(y-1)*w+(x+1)] +
				gray[(y+1)*w+(x-1)] + 2*gray[(y+1)*w+x] + gray[(y+1)*w+(x+1)]
			grad[y*w+x] = math.Hypot(gx, gy) / 4.0
		}
	}
	return grad
}

// Perceptual redmean color distance (0..~765, scaled to ~0..255 equivalent).
func colorDist(a, b color.NRGBA) float64 {
	rmean := (float64(a.R) + float64(b.R)) / 2.0
	dr := float64(a.R) - float64(b.R)
	dg := float64(a.G) - float64(b.G)
	db := float64(a.B) - float64(b.B)
	return math.Sqrt((2.0+rmean/256.0)*dr*dr+4.0*dg*dg+(2.0+(255.0-rmean)/256.0)*db*db) / 3.0
}

func minSeedDist(c color.NRGBA, seeds []color.NRGBA) float64 {
	best := 999.0
	for _, s := range seeds {
		if d := colorDist(c, s); d < best {
			best = d
		}
	}
	return best
}

func nrgbaAt(img *image.NRGBA, x, y int) color.NRGBA {
	off := img.PixOffset(img.Bounds().Min.X+x, img.Bounds().Min.Y+y)
	return color.NRGBA{
		R: img.Pix[off],
		G: img.Pix[off+1],
		B: img.Pix[off+2],
		A: img.Pix[off+3],
	}
}

func toNRGBA(src image.Image) *image.NRGBA {
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return dst
}

func resizeToMax(src image.Image, maxDim int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxDim && h <= maxDim {
		return src
	}
	scale := float64(maxDim) / float64(maxInt(w, h))
	tw := maxInt(1, int(math.Round(float64(w)*scale)))
	th := maxInt(1, int(math.Round(float64(h)*scale)))
	dst := image.NewNRGBA(image.Rect(0, 0, tw, th))
	draw.BiLinear.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
	return dst
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// readJPEGOrientation extracts EXIF Orientation tag (1..8) from JPEG bytes without external deps.
func readJPEGOrientation(data []byte) int {
	if len(data) < 12 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	i := 2
	for i+4 < len(data) {
		if data[i] != 0xFF {
			return 1
		}
		marker := data[i+1]
		if marker == 0xDA || marker == 0xD9 {
			break
		}
		segLen := int(binary.BigEndian.Uint16(data[i+2 : i+4]))
		if segLen < 2 || i+2+segLen > len(data) {
			break
		}
		if marker == 0xE1 && segLen > 14 && string(data[i+4:i+10]) == "Exif\x00\x00" {
			tiff := data[i+10 : i+2+segLen]
			if len(tiff) < 8 {
				return 1
			}
			var bo binary.ByteOrder
			if string(tiff[0:2]) == "II" {
				bo = binary.LittleEndian
			} else if string(tiff[0:2]) == "MM" {
				bo = binary.BigEndian
			} else {
				return 1
			}
			ifdOff := int(bo.Uint32(tiff[4:8]))
			if ifdOff < 0 || ifdOff+2 > len(tiff) {
				return 1
			}
			numEntries := int(bo.Uint16(tiff[ifdOff : ifdOff+2]))
			for e := 0; e < numEntries; e++ {
				ent := ifdOff + 2 + e*12
				if ent+12 > len(tiff) {
					break
				}
				tag := bo.Uint16(tiff[ent : ent+2])
				if tag == 0x0112 {
					return int(bo.Uint16(tiff[ent+8 : ent+10]))
				}
			}
			return 1
		}
		i += 2 + segLen
	}
	return 1
}

func applyEXIFOrientation(img image.Image, orient int) image.Image {
	src := toNRGBA(img)
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	switch orient {
	case 3: // 180 deg
		dst := image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.SetNRGBA(w-1-x, h-1-y, nrgbaAt(src, x, y))
			}
		}
		return dst
	case 6: // 90 deg CW
		dst := image.NewNRGBA(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.SetNRGBA(h-1-y, x, nrgbaAt(src, x, y))
			}
		}
		return dst
	case 8: // 270 deg CW (90 CCW)
		dst := image.NewNRGBA(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.SetNRGBA(y, w-1-x, nrgbaAt(src, x, y))
			}
		}
		return dst
	default:
		return src
	}
}
