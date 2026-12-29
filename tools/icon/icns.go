package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
)

// An .icns file is a list of pictures. A four-letter type on each says how
// large it is. This writes the ten that Apple's iconutil writes, in its
// order: 16 to 512 points, each at 1x and 2x. It is written here so the
// icons can be rebuilt on any system, and inside a sandbox, where iconutil
// fails.
type icnsKind struct {
	code   string
	pixels int
	argb   bool   // the two smallest 1x pictures are not PNG: see packARGB
	file   string // its name in an .iconset folder, as iconutil reads and writes
}

var icnsKinds = []icnsKind{
	{"ic12", 64, false, "icon_32x32@2x.png"},
	{"ic07", 128, false, "icon_128x128.png"},
	{"ic13", 256, false, "icon_128x128@2x.png"},
	{"ic08", 256, false, "icon_256x256.png"},
	{"ic04", 16, true, "icon_16x16.png"},
	{"ic14", 512, false, "icon_256x256@2x.png"},
	{"ic09", 512, false, "icon_512x512.png"},
	{"ic05", 32, true, "icon_32x32.png"},
	{"ic10", 1024, false, "icon_512x512@2x.png"},
	{"ic11", 32, false, "icon_16x16@2x.png"},
}

// writeICNS packs square pictures, keyed by their width in pixels.
func writeICNS(pictures map[int]*image.NRGBA) ([]byte, error) {
	body := &bytes.Buffer{}
	for _, kind := range icnsKinds {
		img := pictures[kind.pixels]
		if img == nil {
			return nil, fmt.Errorf("icns: no %d px picture", kind.pixels)
		}
		var data []byte
		if kind.argb {
			data = packARGB(img)
		} else {
			var err error
			if data, err = pngBytes(img); err != nil {
				return nil, err
			}
		}
		body.WriteString(kind.code)
		binary.Write(body, binary.BigEndian, uint32(8+len(data)))
		body.Write(data)
	}
	out := &bytes.Buffer{}
	out.WriteString("icns")
	binary.Write(out, binary.BigEndian, uint32(8+body.Len()))
	out.Write(body.Bytes())
	return out.Bytes(), nil
}

// readICNS returns the pictures of an .icns file by type. It fails on a
// picture that is not the size its type promises. Types that are not
// pictures, such as iconutil's "info", are left out.
func readICNS(data []byte) (map[string]*image.NRGBA, error) {
	if len(data) < 8 || string(data[:4]) != "icns" || int(binary.BigEndian.Uint32(data[4:])) != len(data) {
		return nil, fmt.Errorf("icns: not an .icns file, or cut short")
	}
	kinds := map[string]icnsKind{}
	for _, kind := range icnsKinds {
		kinds[kind.code] = kind
	}
	found := map[string]*image.NRGBA{}
	for at := 8; at < len(data); {
		if at+8 > len(data) {
			return nil, fmt.Errorf("icns: cut short at byte %d", at)
		}
		code, length := string(data[at:at+4]), int(binary.BigEndian.Uint32(data[at+4:]))
		if length < 8 || at+length > len(data) {
			return nil, fmt.Errorf("icns: %s has an impossible length", code)
		}
		content := data[at+8 : at+length]
		at += length
		kind, known := kinds[code]
		if !known {
			continue
		}
		var img *image.NRGBA
		if kind.argb {
			var err error
			if img, err = unpackARGB(content, kind.pixels); err != nil {
				return nil, fmt.Errorf("icns: %s: %w", code, err)
			}
		} else {
			decoded, err := png.Decode(bytes.NewReader(content))
			if err != nil {
				return nil, fmt.Errorf("icns: %s: %w", code, err)
			}
			img = toNRGBA(decoded)
		}
		if size := img.Bounds().Size(); size.X != kind.pixels || size.Y != kind.pixels {
			return nil, fmt.Errorf("icns: %s is %d×%d, not %d×%d", code, size.X, size.Y, kind.pixels, kind.pixels)
		}
		found[code] = img
	}
	return found, nil
}

// packARGB stores a picture the way the two smallest types want it: the
// letters ARGB, then the alpha of every pixel, then the red, the green and
// the blue, each of the four run-length packed on its own.
func packARGB(img *image.NRGBA) []byte {
	out := []byte("ARGB")
	plane := make([]byte, len(img.Pix)/4)
	for _, channel := range []int{3, 0, 1, 2} {
		for i := range plane {
			plane[i] = img.Pix[i*4+channel]
		}
		out = packRuns(out, plane)
	}
	return out
}

// packRuns appends plane. A byte under 128 says that many bytes plus one
// follow as they are. A byte from 128 says the next byte repeats: 3 times
// for 128, up to 130 times for 255.
func packRuns(out, plane []byte) []byte {
	same := func(i int) int { // how many bytes from i on are equal, up to 130
		n := 1
		for i+n < len(plane) && n < 130 && plane[i+n] == plane[i] {
			n++
		}
		return n
	}
	for i := 0; i < len(plane); {
		if n := same(i); n >= 3 {
			out = append(out, byte(n+125), plane[i])
			i += n
			continue
		}
		start := i
		for i < len(plane) && i-start < 128 && same(i) < 3 {
			i++
		}
		out = append(out, byte(i-start-1))
		out = append(out, plane[start:i]...)
	}
	return out
}

func unpackARGB(data []byte, pixels int) (*image.NRGBA, error) {
	if len(data) < 4 || string(data[:4]) != "ARGB" {
		return nil, fmt.Errorf("does not start with ARGB")
	}
	data = data[4:]
	img := image.NewNRGBA(image.Rect(0, 0, pixels, pixels))
	for _, channel := range []int{3, 0, 1, 2} {
		for i := 0; i < pixels*pixels; {
			if len(data) < 2 {
				return nil, fmt.Errorf("cut short")
			}
			count, repeat := int(data[0])+1, false
			if data[0] >= 128 {
				count, repeat = int(data[0])-125, true
			}
			if i+count > pixels*pixels || (!repeat && len(data) < 1+count) {
				return nil, fmt.Errorf("a run overflows the picture")
			}
			for n := 0; n < count; n++ {
				value := data[1]
				if !repeat {
					value = data[1+n]
				}
				img.Pix[(i+n)*4+channel] = value
			}
			i += count
			if repeat {
				data = data[2:]
			} else {
				data = data[1+count:]
			}
		}
	}
	return img, nil
}
