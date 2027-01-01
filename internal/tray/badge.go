//go:build (linux && !android) || windows

package tray

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strconv"
)

//go:embed tray.png
var trayIcon []byte

// Windows LoadImage expects an ICO directory. Its single frame contains the
// same 48x48 PNG used by the StatusNotifier host.
func ico(data []byte) []byte {
	const offset = 6 + 16
	header := make([]byte, offset, offset+len(data))
	header[2] = 1 // icon
	header[4] = 1 // one entry
	header[6], header[7] = 48, 48
	header[10] = 1  // planes
	header[12] = 32 // bits per pixel
	binary.LittleEndian.PutUint32(header[14:], uint32(len(data)))
	binary.LittleEndian.PutUint32(header[18:], offset)
	return append(header, data...)
}

// Five-row glyphs stay legible without depending on system fonts.
var digits = [...]string{
	"111101101101111", "010110010010111", "111001111100111", "111001111001111", "101101111001001",
	"111100111001111", "111100111101111", "111001010010010", "111101111101111", "111101111001111",
}

func badgeIcon(n int) []byte {
	if n <= 0 {
		return trayIcon
	}
	base, err := png.Decode(bytes.NewReader(trayIcon))
	if err != nil {
		return trayIcon
	}
	im := image.NewRGBA(base.Bounds())
	draw.Draw(im, im.Bounds(), base, image.Point{}, draw.Src)
	text := strconv.Itoa(n)
	if n > 99 {
		text = "99+"
	}
	scale := 3
	if len(text) > 2 {
		scale = 2
	}
	width := (4*len(text) - 1) * scale
	left := min(24, 48-width-12)
	for y := 0; y < 24; y++ {
		for x := left; x < 48; x++ {
			dx := x - clampBadge(x, left+11, 36)
			dy := y - 11
			if dx*dx+dy*dy <= 144 {
				im.SetRGBA(x, y, color.RGBA{210, 47, 26, 255})
			}
		}
	}
	for i, ch := range text {
		glyph := "000010111010000"
		if ch != '+' {
			glyph = digits[ch-'0']
		}
		for j, v := range glyph {
			if v == '1' {
				x := left + (48-left-width)/2 + (i*4+j%3)*scale
				y := (24-5*scale)/2 + j/3*scale
				draw.Draw(im, image.Rect(x, y, x+scale, y+scale), image.White, image.Point{}, draw.Src)
			}
		}
	}
	var b bytes.Buffer
	if png.Encode(&b, im) != nil {
		return trayIcon
	}
	return b.Bytes()
}
func clampBadge(x, lo, hi int) int { return max(lo, min(x, hi)) }
