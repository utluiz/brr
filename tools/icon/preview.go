package main

import (
	"image"
	"image/color"
	"image/draw"
	"strconv"
)

// The sheet shows sizes up to this one; larger ones are the same drawing.
const previewUpTo = 256

// Small sizes are shown again this many times larger, pixel for pixel, so
// they can be judged however the sheet is scaled on screen.
const previewZoom = 4

type tile struct {
	img  *image.NRGBA
	zoom int
}

// preview lays every size out on a light and on a dark background. In each
// half: the macOS pictures, the edge-to-edge ones, then the small sizes of
// both enlarged (macOS first). A number under a picture is its width in
// pixels.
func preview(mac, edge map[int]*image.NRGBA) *image.NRGBA {
	var rows [3][]tile
	for i, pictures := range []map[int]*image.NRGBA{mac, edge} {
		for _, size := range merge(macSizes, merge(windowsSizes, linuxSizes)) {
			if img := pictures[size]; img != nil && size <= previewUpTo {
				rows[i] = append(rows[i], tile{img, 1})
				if size <= smallUpTo {
					rows[2] = append(rows[2], tile{img, previewZoom})
				}
			}
		}
	}

	const margin, gap, label = 20, 16, 16
	width, height := 0, margin
	for _, row := range rows {
		across, tallest := 2*margin-gap, 0
		for _, t := range row {
			side := t.img.Bounds().Dx() * t.zoom
			across += side + gap
			tallest = max(tallest, side)
		}
		width = max(width, across)
		height += tallest + label + gap
	}
	height += margin - gap

	sheet := image.NewNRGBA(image.Rect(0, 0, width, 2*height))
	grounds := []color.NRGBA{{0xf2, 0xf2, 0xf2, 0xff}, {0x1e, 0x1e, 0x1e, 0xff}}
	for half, ground := range grounds {
		top := half * height
		draw.Draw(sheet, image.Rect(0, top, width, top+height), image.NewUniform(ground), image.Point{}, draw.Src)
		y := top + margin
		for _, row := range rows {
			tallest := 0
			for _, t := range row {
				tallest = max(tallest, t.img.Bounds().Dx()*t.zoom)
			}
			x := margin
			for _, t := range row {
				side := t.img.Bounds().Dx() * t.zoom
				at := image.Pt(x, y+tallest-side) // stand them on one line
				for py := 0; py < side; py++ {
					for px := 0; px < side; px++ {
						over(sheet, at.X+px, at.Y+py, t.img.NRGBAAt(px/t.zoom, py/t.zoom))
					}
				}
				number(sheet, x, y+tallest+5, t.img.Bounds().Dx())
				x += side + gap
			}
			y += tallest + label + gap
		}
	}
	return sheet
}

// over blends one pixel onto the sheet, whose pixels are opaque.
func over(sheet *image.NRGBA, x, y int, c color.NRGBA) {
	p := sheet.Pix[sheet.PixOffset(x, y):]
	a := int(c.A)
	p[0] = uint8((int(c.R)*a + int(p[0])*(255-a) + 127) / 255)
	p[1] = uint8((int(c.G)*a + int(p[1])*(255-a) + 127) / 255)
	p[2] = uint8((int(c.B)*a + int(p[2])*(255-a) + 127) / 255)
}

// digits are 3 by 5 dots each, row by row from the top.
var digits = [10]uint16{
	0b111_101_101_101_111, 0b010_110_010_010_111, 0b111_001_111_100_111, 0b111_001_111_001_111, 0b101_101_111_001_001,
	0b111_100_111_001_111, 0b111_100_111_101_111, 0b111_001_001_001_001, 0b111_101_111_101_111, 0b111_101_111_001_111,
}

// number writes n in grey, with dots two pixels wide.
func number(sheet *image.NRGBA, x, y, n int) {
	grey := color.NRGBA{0x80, 0x80, 0x80, 0xff}
	for i, digit := range strconv.Itoa(n) {
		for dot := 0; dot < 15; dot++ {
			if digits[digit-'0']>>(14-dot)&1 == 1 {
				left, top := x+i*8+dot%3*2, y+dot/3*2
				draw.Draw(sheet, image.Rect(left, top, left+2, top+2), image.NewUniform(grey), image.Point{}, draw.Src)
			}
		}
	}
}
