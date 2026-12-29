package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"io"
	"sort"

	"github.com/tc-hib/winres"
)

// wailsIconID is where Wails looks for the window's icon in the program.
// Explorer shows the first icon it finds, and this is the only one.
const wailsIconID = 3

// icoPNG is the size stored as PNG. The others are 32-bit bitmaps, which
// every program that reads icons understands.
const icoPNG = 256

type icoEntry struct {
	Width, Height, Colours, Reserved uint8
	Planes, Bits                     uint16
	Bytes, Offset                    uint32
}

type bitmapHeader struct {
	Size                 uint32
	Width, Height        int32
	Planes, Bits         uint16
	Compression          uint32
	ImageBytes           uint32
	PerMetreX, PerMetreY int32
	Used, Important      uint32
}

// writeICO packs square pictures of up to 256 px, largest first.
func writeICO(pictures []*image.NRGBA) ([]byte, error) {
	pictures = append([]*image.NRGBA(nil), pictures...)
	sort.SliceStable(pictures, func(i, j int) bool { return pictures[i].Bounds().Dx() > pictures[j].Bounds().Dx() })
	var entries []icoEntry
	var body bytes.Buffer
	offset := 6 + 16*len(pictures)
	for _, img := range pictures {
		size := img.Bounds().Dx()
		if size != img.Bounds().Dy() || size < 1 || size > 256 {
			return nil, fmt.Errorf("ico: a picture is %d×%d; it must be square and 256 px at most", size, img.Bounds().Dy())
		}
		var data []byte
		if size == icoPNG {
			var err error
			if data, err = pngBytes(img); err != nil {
				return nil, err
			}
		} else {
			data = icoBitmap(img)
		}
		// 256 does not fit in a byte: 0 stands for it.
		entries = append(entries, icoEntry{Width: uint8(size), Height: uint8(size), Planes: 1, Bits: 32, Bytes: uint32(len(data)), Offset: uint32(offset + body.Len())})
		body.Write(data)
	}
	var out bytes.Buffer
	binary.Write(&out, binary.LittleEndian, [3]uint16{0, 1, uint16(len(entries))})
	binary.Write(&out, binary.LittleEndian, entries)
	out.Write(body.Bytes())
	return out.Bytes(), nil
}

// icoBitmap is a picture as an icon holds it: a header that claims twice
// the height, the pixels from the bottom row up as blue, green, red, alpha,
// then one bit per pixel that is set where the pixel is fully clear.
func icoBitmap(img *image.NRGBA) []byte {
	size := img.Bounds().Dx()
	maskRow := (size + 31) / 32 * 4
	var out bytes.Buffer
	binary.Write(&out, binary.LittleEndian, bitmapHeader{
		Size: 40, Width: int32(size), Height: int32(2 * size), Planes: 1, Bits: 32,
		ImageBytes: uint32(size*size*4 + size*maskRow),
	})
	for y := size - 1; y >= 0; y-- {
		for x := 0; x < size; x++ {
			p := img.Pix[(y*size+x)*4:]
			out.Write([]byte{p[2], p[1], p[0], p[3]})
		}
	}
	for y := size - 1; y >= 0; y-- {
		row := make([]byte, maskRow)
		for x := 0; x < size; x++ {
			if img.Pix[(y*size+x)*4+3] == 0 {
				row[x/8] |= 0x80 >> (x % 8)
			}
		}
		out.Write(row)
	}
	return out.Bytes()
}

// icoPicture is one picture read back from an icon.
type icoPicture struct {
	Pixels int
	PNG    bool
	Image  *image.NRGBA
}

// readICO returns the pictures of an .ico file in the file's order.
func readICO(data []byte) ([]icoPicture, error) {
	var head [3]uint16
	r := bytes.NewReader(data)
	if err := binary.Read(r, binary.LittleEndian, &head); err != nil || head[0] != 0 || head[1] != 1 {
		return nil, fmt.Errorf("ico: not an .ico file")
	}
	entries := make([]icoEntry, head[2])
	if err := binary.Read(r, binary.LittleEndian, entries); err != nil {
		return nil, fmt.Errorf("ico: cut short")
	}
	var found []icoPicture
	for _, e := range entries {
		size := int(e.Width)
		if size == 0 {
			size = 256
		}
		if e.Planes != 1 || e.Bits != 32 || int64(e.Offset)+int64(e.Bytes) > int64(len(data)) {
			return nil, fmt.Errorf("ico: the %d px entry is not a 32-bit picture inside the file", size)
		}
		content := data[e.Offset : e.Offset+e.Bytes]
		pic := icoPicture{Pixels: size}
		if bytes.HasPrefix(content, []byte("\x89PNG\r\n\x1a\n")) {
			decoded, err := png.Decode(bytes.NewReader(content))
			if err != nil {
				return nil, fmt.Errorf("ico: %d px: %w", size, err)
			}
			pic.PNG, pic.Image = true, toNRGBA(decoded)
		} else {
			var h bitmapHeader
			if err := binary.Read(bytes.NewReader(content), binary.LittleEndian, &h); err != nil || h.Size != 40 ||
				h.Bits != 32 || h.Compression != 0 || int(h.Width) != size || int(h.Height) != 2*size ||
				len(content) != 40+size*size*4+size*((size+31)/32*4) {
				return nil, fmt.Errorf("ico: the %d px entry is not a 32-bit bitmap of that size", size)
			}
			pic.Image = image.NewNRGBA(image.Rect(0, 0, size, size))
			for y := 0; y < size; y++ {
				for x := 0; x < size; x++ {
					p := content[40+((size-1-y)*size+x)*4:]
					copy(pic.Image.Pix[(y*size+x)*4:], []byte{p[2], p[1], p[0], p[3]})
				}
			}
		}
		if got := pic.Image.Bounds().Size(); got.X != size || got.Y != size {
			return nil, fmt.Errorf("ico: the %d px entry holds a %d×%d picture", size, got.X, got.Y)
		}
		found = append(found, pic)
	}
	return found, nil
}

// writeSyso wraps an icon as an object file. `go build` links any .syso it
// finds in a program's folder, which is how the Windows programs get their icon.
func writeSyso(ico []byte, arch winres.Arch) ([]byte, error) {
	icon, err := winres.LoadICO(bytes.NewReader(ico))
	if err != nil {
		return nil, err
	}
	var resources winres.ResourceSet
	if err := resources.SetIcon(winres.ID(wailsIconID), icon); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := resources.WriteObject(&out, arch); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// programIcon returns the pictures of the icon a Windows program carries.
func programIcon(exe io.ReadSeeker) ([]icoPicture, error) {
	resources, err := winres.LoadFromEXE(exe)
	if err != nil {
		return nil, err
	}
	icon, err := resources.GetIcon(winres.ID(wailsIconID))
	if err != nil {
		return nil, fmt.Errorf("no icon under id %d: %w", wailsIconID, err)
	}
	var ico bytes.Buffer
	if err := icon.SaveICO(&ico); err != nil {
		return nil, err
	}
	return readICO(ico.Bytes())
}
