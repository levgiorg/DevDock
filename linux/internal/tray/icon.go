package tray

import "math"

// Pixmap encodes an ARGB32 icon in big-endian byte order per StatusNotifierItem spec.
type Pixmap struct {
	Width  int32
	Height int32
	Pixels []byte
}

// DotGlyph defines a 5x5 DevDock matrix glyph.
var (
	ColonGlyph = [5]string{
		".....",
		"..#..",
		".....",
		"..#..",
		".....",
	}
	AlertGlyph = [5]string{
		"..a..",
		"..a..",
		"..a..",
		".....",
		"..a..",
	}
)

// RenderIcon renders a 5x5 dot-matrix glyph as a size x size ARGB32 pixmap.
func RenderIcon(glyph [5]string, size int, attention bool) Pixmap {
	if size <= 0 {
		size = 24
	}
	pixels := make([]byte, size*size*4)
	pitch := float64(size) / 5.0
	radius := pitch * 0.34
	for row := 0; row < 5; row++ {
		for col := 0; col < 5; col++ {
			ch := glyph[row][col]
			if ch == '.' {
				continue
			}
			cx := (float64(col) + 0.5) * pitch
			cy := (float64(row) + 0.5) * pitch
			r, g, b := uint8(0xF5), uint8(0xF5), uint8(0xF7)
			if ch == 'a' || attention {
				r, g, b = 0xFF, 0xB2, 0x24
			}
			drawCircle(pixels, size, cx, cy, radius, r, g, b)
		}
	}
	return Pixmap{
		Width:  int32(size),
		Height: int32(size),
		Pixels: pixels,
	}
}

func drawCircle(pixels []byte, size int, cx, cy, radius float64, r, g, b uint8) {
	minX := max(int(math.Floor(cx-radius-1)), 0)
	maxX := min(int(math.Ceil(cx+radius+1)), size-1)
	minY := max(int(math.Floor(cy-radius-1)), 0)
	maxY := min(int(math.Ceil(cy+radius+1)), size-1)
	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			dx := float64(x) + 0.5 - cx
			dy := float64(y) + 0.5 - cy
			dist := math.Hypot(dx, dy)
			cov := clamp01(radius + 0.5 - dist)
			if cov <= 0 {
				continue
			}
			a := uint8(math.Round(cov * 255))
			off := (y*size + x) * 4
			// Premultiplied-friendly ARGB32 big-endian expected by SNI hosts.
			pixels[off] = a
			pixels[off+1] = uint8(math.Round(float64(r) * cov))
			pixels[off+2] = uint8(math.Round(float64(g) * cov))
			pixels[off+3] = uint8(math.Round(float64(b) * cov))
		}
	}
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
