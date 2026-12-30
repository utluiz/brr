package core

import (
	"bytes"
	"encoding/binary"
	"strings"
	"time"
)

// ImageData is what a picture says about itself: its size, and what a
// camera or a photo program wrote in it. A value the file does not give
// is empty, or 0.
type ImageData struct {
	// Width and Height are those of the picture as it is shown, in pixels:
	// a photo taken with the camera on its side is taller than wide.
	Width, Height int
	// Taken is when the photo was taken: see clockTime.
	Taken time.Time
	// Make and Model name the camera, and Lens its lens.
	Make, Model, Lens string
	ISO               int
	// Aperture is the f-number, 2.8, and FocalLength is in millimetres.
	Aperture, FocalLength float64
	// The exposure time is ExposureTop/ExposureBottom seconds: 1/250.
	ExposureTop, ExposureBottom uint32
	// Latitude and Longitude are in degrees, south and west below zero.
	// Placed says that the photo gives them.
	Latitude, Longitude float64
	Placed              bool
	Title, Author       string
	// Keywords has commas between them.
	Keywords string
	// Rating is the number of stars, 1 to 5.
	Rating int

	err error // why the file could not be read
}

func (d *ImageData) failure() error { return d.err }

// hasImageData reports whether a file of this name is a picture that can
// be read: the kinds a camera, a phone or a drawing program writes, and
// the raw files that are built as a TIFF or hold a JPEG.
func hasImageData(name string) bool {
	return hasExtension(name, ".jpg", ".jpeg", ".jpe", ".jfif", ".png", ".gif", ".bmp", ".webp", ".tif", ".tiff",
		".heic", ".heif", ".hif", ".avif", ".psd",
		".dng", ".cr2", ".cr3", ".nef", ".nrw", ".arw", ".sr2", ".srf", ".orf", ".rw2", ".raf", ".pef", ".srw")
}

const (
	// maxImageParts is how many parts of a picture file are stepped over
	// to find the ones that are read: the segments of a JPEG, the chunks
	// of a PNG or a WebP.
	maxImageParts = 4096
	// maxHEIFItems is how many items of a HEIF file are looked at. A photo
	// of a phone has a hundred: it is cut in tiles.
	maxHEIFItems = 4096
)

// readImage reads what a picture says about itself. How the file starts
// says which kind it is, whatever its name.
func readImage(file *pieces) ImageData {
	var p imageParts
	head := file.at(0, int(min(16, file.size)))
	switch {
	case len(head) < 12:
	case head[0] == 0xFF && head[1] == 0xD8:
		p.readJPEG(file, 0, file.size)
	case string(head[:8]) == "\x89PNG\r\n\x1a\n":
		p.readPNG(file)
	case string(head[:4]) == "GIF8":
		p.width, p.height = int(binary.LittleEndian.Uint16(head[6:])), int(binary.LittleEndian.Uint16(head[8:]))
	case string(head[:4]) == "RIFF" && string(head[8:12]) == "WEBP":
		p.readWebP(file)
	case string(head[4:8]) == "ftyp":
		p.readHEIF(file)
	case string(head[:4]) == "8BPS":
		// A Photoshop file: its height and its width follow the count of
		// its channels.
		if size := file.at(14, 8); size != nil {
			p.height, p.width = int(binary.BigEndian.Uint32(size)), int(binary.BigEndian.Uint32(size[4:]))
		}
	case string(head[:2]) == "BM":
		p.readBMP(file)
	case len(head) == 16 && string(head[:15]) == "FUJIFILMCCD-RAW":
		p.readRAF(file)
	default:
		if t, first, ok := openTIFF(file, 0, file.size); ok {
			p.readTIFF(t, first, true)
		}
	}
	return p.settle()
}

// settle makes the picture's data of its parts. Where two parts give the
// same thing, the one a person is more likely to have written wins: a
// title typed into a photo program over one a camera left there.
func (p *imageParts) settle() ImageData {
	d := p.data
	if p.width > 0 && p.height > 0 && p.width <= maxImageSide && p.height <= maxImageSide {
		d.Width, d.Height = p.width, p.height
		if p.sideways {
			d.Width, d.Height = p.height, p.width
		}
	}
	for _, when := range []time.Time{p.digitized, p.xmp.taken} {
		if d.Taken.IsZero() {
			d.Taken = when
		}
	}
	words := p.xmp
	words.merge(p.iptc)
	words.merge(p.windows)
	d.Title = words.title
	fill(&d.Author, words.author)
	d.Keywords = strings.Join(words.keywords, ", ")
	d.Rating = words.rating
	return d
}

// A JPEG is a row of segments, each a mark and its length. A camera's
// data is in one that starts with "Exif", the words of a photo program
// in ones that start with Adobe's names, and the size of the picture in
// the one that says how it is packed. The picture itself comes last.
// The format: https://www.w3.org/Graphics/JPEG/itu-t81.pdf
func (p *imageParts) readJPEG(file *pieces, from, to int64) {
	const exif, xmp, photoshop = "Exif\x00\x00", "http://ns.adobe.com/xap/1.0/\x00", "Photoshop 3.0\x00"
	pos := from + 2
	for range maxImageParts {
		head := file.at(pos, 4)
		if head == nil || pos+4 > to || head[0] != 0xFF {
			return
		}
		mark := head[1]
		switch {
		case mark == 0xFF: // a filler before the mark
			pos++
			continue
		case mark == 0xD8, mark == 0x01, mark >= 0xD0 && mark <= 0xD7: // marks with nothing after them
			pos += 2
			continue
		case mark == 0xD9, mark == 0xDA: // the end, or the picture
			return
		}
		start, size := pos+4, int64(binary.BigEndian.Uint16(head[2:]))-2
		if size < 0 || start+size > to {
			return
		}
		pos = start + size
		starts := func(with string) bool {
			if size < int64(len(with)) {
				return false
			}
			b := file.at(start, len(with))
			return b != nil && string(b) == with
		}
		switch {
		case mark == 0xE1 && starts(exif):
			if t, first, ok := openTIFF(file, start+int64(len(exif)), size-int64(len(exif))); ok {
				p.readTIFF(t, first, false)
			}
		case mark == 0xE1 && starts(xmp):
			p.xmp.merge(readXMP(file.at(start+int64(len(xmp)), int(size)-len(xmp))))
		case mark == 0xED && starts(photoshop):
			p.iptc.merge(readPhotoshop(file.at(start+int64(len(photoshop)), int(size)-len(photoshop))))
		case mark >= 0xC0 && mark <= 0xCF && mark != 0xC4 && mark != 0xC8 && mark != 0xCC:
			// How the picture is packed: after one byte, its height and
			// its width.
			if b := file.at(start, 5); b != nil && size >= 5 {
				p.height, p.width = int(binary.BigEndian.Uint16(b[1:])), int(binary.BigEndian.Uint16(b[3:]))
			}
		}
	}
}

// A PNG is a row of chunks: a length, a name of four letters, the data
// and a check. The first gives the size of the picture. A camera's data
// is in the chunk eXIf, and the words of a photo program in a chunk of
// text that is named for XMP. Both may come after the picture.
// The format: https://www.w3.org/TR/png-3/
func (p *imageParts) readPNG(file *pieces) {
	const xmp = "XML:com.adobe.xmp\x00"
	pos := int64(8)
	for range maxImageParts {
		head := file.at(pos, 8)
		if head == nil {
			return
		}
		size, kind, start := int64(binary.BigEndian.Uint32(head)), string(head[4:8]), pos+8
		pos = start + size + 4
		switch kind {
		case "IHDR":
			if b := file.at(start, 8); b != nil && size >= 8 {
				p.width, p.height = int(binary.BigEndian.Uint32(b)), int(binary.BigEndian.Uint32(b[4:]))
			}
		case "eXIf":
			if t, first, ok := openTIFF(file, start, size); ok {
				p.readTIFF(t, first, false)
			}
		case "iTXt":
			if size <= int64(len(xmp)) || size > maxPhotoPacket {
				continue
			}
			text := file.at(start, int(size))
			if text == nil || !bytes.HasPrefix(text, []byte(xmp)) {
				continue
			}
			// After the name: whether the text is packed, how, and two
			// more names that each end in a zero.
			rest := text[len(xmp):]
			if len(rest) < 2 || rest[0] != 0 {
				continue
			}
			rest = rest[2:]
			for range 2 {
				end := bytes.IndexByte(rest, 0)
				if end < 0 {
					rest = nil
					break
				}
				rest = rest[end+1:]
			}
			p.xmp.merge(readXMP(rest))
		case "IEND":
			return
		}
	}
}

// A WebP is a RIFF file: chunks with a name of four letters and a
// length, the small end first, each padded to an even length. The size
// of the picture is in the first chunk, in one of three ways; a camera's
// data and the words of a photo program come after the picture.
// The format: https://developers.google.com/speed/webp/docs/riff_container
func (p *imageParts) readWebP(file *pieces) {
	pos := int64(12)
	for range maxImageParts {
		head := file.at(pos, 8)
		if head == nil {
			return
		}
		kind, size, start := string(head[:4]), int64(binary.LittleEndian.Uint32(head[4:])), pos+8
		pos = start + size + size&1
		switch kind {
		case "VP8X": // the size of the canvas, less one, in three bytes each
			if b := file.at(start, 10); b != nil && size >= 10 {
				p.width = 1 + int(b[4]) + int(b[5])<<8 + int(b[6])<<16
				p.height = 1 + int(b[7]) + int(b[8])<<8 + int(b[9])<<16
			}
		case "VP8 ": // a picture that loses detail: its size follows a mark of three bytes
			if b := file.at(start, 10); b != nil && size >= 10 && p.width == 0 && b[3] == 0x9D && b[4] == 0x01 && b[5] == 0x2A {
				p.width, p.height = int(binary.LittleEndian.Uint16(b[6:])&0x3FFF), int(binary.LittleEndian.Uint16(b[8:])&0x3FFF)
			}
		case "VP8L": // one that loses none: fourteen bits each, less one
			if b := file.at(start, 5); b != nil && size >= 5 && p.width == 0 && b[0] == 0x2F {
				bits := binary.LittleEndian.Uint32(b[1:])
				p.width, p.height = 1+int(bits&0x3FFF), 1+int(bits>>14&0x3FFF)
			}
		case "EXIF":
			// Some programs keep the six bytes that precede it in a JPEG.
			if b := file.at(start, 6); b != nil && size > 6 && string(b) == "Exif\x00\x00" {
				start, size = start+6, size-6
			}
			if t, first, ok := openTIFF(file, start, size); ok {
				p.readTIFF(t, first, false)
			}
		case "XMP ":
			if size <= maxPhotoPacket {
				p.xmp.merge(readXMP(file.at(start, int(size))))
			}
		}
	}
}

// A BMP gives its size after a header of fourteen bytes, in two or in
// four bytes each. A height below zero is a picture stored top down.
// The format: https://learn.microsoft.com/windows/win32/gdi/bitmap-storage
func (p *imageParts) readBMP(file *pieces) {
	b := file.at(14, 12)
	if b == nil {
		return
	}
	switch header := binary.LittleEndian.Uint32(b); {
	case header == 12:
		p.width, p.height = int(binary.LittleEndian.Uint16(b[4:])), int(binary.LittleEndian.Uint16(b[6:]))
	case header >= 16 && header <= 124:
		width, height := int32(binary.LittleEndian.Uint32(b[4:])), int32(binary.LittleEndian.Uint32(b[8:]))
		if height < 0 {
			height = -height
		}
		p.width, p.height = int(width), int(height)
	}
}

// A raw file of Fujifilm holds a whole JPEG, which has the camera's
// data: where it is and how long are at byte 84. Its size is that of a
// preview, not of the photo, and is left out.
func (p *imageParts) readRAF(file *pieces) {
	b := file.at(84, 8)
	if b == nil {
		return
	}
	from, size := int64(binary.BigEndian.Uint32(b)), int64(binary.BigEndian.Uint32(b[4:]))
	if mark := file.at(from, 2); mark == nil || mark[0] != 0xFF || mark[1] != 0xD8 || from+size > file.size {
		return
	}
	p.readJPEG(file, from, from+size)
	p.width, p.height = 0, 0
}

// A HEIF file (HEIC of a phone, AVIF) is made of boxes, as an MP4 is. Its
// box meta lists the items of the file: the picture, cut in tiles, a
// thumbnail, the camera's data. Three boxes inside it are read: iinf
// says what each item is, iloc where it is in the file, and iprp holds
// the properties of the pictures, their sizes among them.
// The format: ISO/IEC 23008-12; https://nokiatech.github.io/heif/technical.html
func (p *imageParts) readHEIF(file *pieces) {
	mp4Boxes(file, 0, file.size, func(kind string, start, end int64) bool {
		switch kind {
		case "meta":
			p.readHEIFMeta(file, start+4, end)
			return false
		case "moov":
			p.readCR3(file, start, end)
			return false
		}
		return true
	})
}

func (p *imageParts) readHEIFMeta(file *pieces, from, to int64) {
	var exif, xmp uint32 // the numbers of the items that hold them
	if start, end, ok := mp4Find(file, from, to, "iinf"); ok && end-start >= 6 {
		// Its first byte says how wide the count of its entries is.
		version, skip := file.at(start, 1), int64(6)
		if version != nil && version[0] != 0 {
			skip = 8
		}
		seen := 0
		mp4Boxes(file, start+skip, end, func(kind string, start, end int64) bool {
			if seen++; seen > maxHEIFItems {
				return false
			}
			b := file.at(start, int(min(end-start, 96)))
			if kind != "infe" || len(b) < 12 || b[0] < 2 {
				return true
			}
			// The item's number, in two or four bytes, two bytes more,
			// then its kind and its name, which ends in a zero.
			var item uint32
			at := 4
			if b[0] == 2 {
				item, at = uint32(binary.BigEndian.Uint16(b[at:])), at+2
			} else {
				item, at = binary.BigEndian.Uint32(b[at:]), at+4
			}
			if at += 2; at+4 > len(b) {
				return true
			}
			switch what, rest := string(b[at:at+4]), b[at+4:]; what {
			case "Exif":
				exif = item
			case "mime":
				if _, about, found := bytes.Cut(rest, []byte{0}); found && bytes.HasPrefix(about, []byte("application/rdf+xml")) {
					xmp = item
				}
			}
			return true
		})
	}
	if start, end, ok := mp4Find(file, from, to, "iprp"); ok {
		if start, end, ok = mp4Find(file, start, end, "ipco"); ok {
			turned := false
			mp4Boxes(file, start, end, func(kind string, start, end int64) bool {
				switch kind {
				case "ispe": // a size. The whole picture is the largest: tiles and thumbnails are smaller.
					if b := file.at(start, 12); b != nil && end-start >= 12 {
						width, height := int(binary.BigEndian.Uint32(b[4:])), int(binary.BigEndian.Uint32(b[8:]))
						if width <= maxImageSide && height <= maxImageSide && width*height > p.width*p.height {
							p.width, p.height = width, height
						}
					}
				case "irot": // quarter turns: one or three lay the picture on its side
					if b := file.at(start, 1); b != nil && !turned {
						p.sideways, turned = b[0]&1 == 1, true
					}
				}
				return true
			})
		}
	}
	if exif == 0 && xmp == 0 {
		return
	}
	places := heifPlaces(file, from, to, exif, xmp)
	if at := places[exif]; exif != 0 && at.size > 4 {
		// Four bytes say how far the TIFF is from them: over "Exif" and
		// two zeros, most often.
		if b := file.at(at.start, 4); b != nil {
			skip := 4 + int64(binary.BigEndian.Uint32(b))
			if t, first, ok := openTIFF(file, at.start+skip, at.size-skip); ok {
				// Which way up the picture is shown is in its properties,
				// whatever the camera's data says.
				sideways := p.sideways
				p.readTIFF(t, first, false)
				p.sideways = sideways
			}
		}
	}
	if at := places[xmp]; xmp != 0 && at.size > 0 && at.size <= maxPhotoPacket {
		p.xmp.merge(readXMP(file.at(at.start, int(at.size))))
	}
}

// heifPlace is where an item is in the file.
type heifPlace struct{ start, size int64 }

// heifPlaces reads the box iloc for the places of the wanted items. Each
// number in it is 0, 4 or 8 bytes wide, as the box says at its start.
func heifPlaces(file *pieces, from, to int64, wanted ...uint32) map[uint32]heifPlace {
	places := map[uint32]heifPlace{}
	start, end, ok := mp4Find(file, from, to, "iloc")
	if !ok || end-start < 8 || end-start > maxPhotoPacket {
		return places
	}
	b := file.at(start, int(end-start))
	if b == nil {
		return places
	}
	version := b[0]
	offsetSize, lengthSize, baseSize, indexSize := int(b[4]>>4), int(b[4]&0xF), int(b[5]>>4), int(b[5]&0xF)
	at := 6
	// number reads the next number of a width, the large end first.
	number := func(width int) (uint64, bool) {
		if width > 8 || at+width > len(b) {
			return 0, false
		}
		var n uint64
		for _, digit := range b[at : at+width] {
			n = n<<8 | uint64(digit)
		}
		at += width
		return n, true
	}
	wide := 2
	if version >= 2 {
		wide = 4
	}
	count, ok := number(wide)
	steps := 0 // a run may take no bytes at all, so the bytes of the box do not bound the work
	for ; ok && count > 0 && steps < maxHEIFItems; count-- {
		item, ok1 := number(wide)
		method := uint64(0)
		if version >= 1 {
			method, ok = number(2)
		}
		_, ok2 := number(2)
		base, ok3 := number(baseSize)
		extents, ok4 := number(2)
		if steps++; !ok || !ok1 || !ok2 || !ok3 || !ok4 {
			break
		}
		for i := uint64(0); i < extents; i++ {
			if steps++; steps > maxHEIFItems {
				return places
			}
			if version >= 1 {
				if _, ok = number(indexSize); !ok {
					break
				}
			}
			offset, ok1 := number(offsetSize)
			length, ok2 := number(lengthSize)
			if ok = ok1 && ok2; !ok {
				break
			}
			// The first run of an item, where it is in the file itself.
			isWanted := false
			for _, id := range wanted {
				isWanted = isWanted || id != 0 && uint64(id) == item
			}
			if i == 0 && isWanted && method&0xF == 0 && base+offset < uint64(file.size) && length <= uint64(file.size) {
				places[uint32(item)] = heifPlace{int64(base + offset), int64(length)}
			}
		}
	}
	return places
}

// cr3Box is the name of the box that holds a Canon raw file's data.
var cr3Box = []byte{0x85, 0xC0, 0xB6, 0x87, 0x82, 0x0F, 0x11, 0xE0, 0x81, 0x11, 0xF4, 0xCE, 0x46, 0x2B, 0x6A, 0x48}

// A raw file of Canon's newer cameras (CR3) is made of boxes too. One
// box of the movie header, named by sixteen bytes, holds the camera's
// data as small TIFFs: CMT1 is the first directory, CMT2 the one of the
// shot, and CMT4 the one of the place.
// The format: https://github.com/lclevy/canon_cr3
func (p *imageParts) readCR3(file *pieces, from, to int64) {
	mp4Boxes(file, from, to, func(kind string, start, end int64) bool {
		if name := file.at(start, 16); kind != "uuid" || name == nil || !bytes.Equal(name, cr3Box) {
			return true
		}
		mp4Boxes(file, start+16, end, func(kind string, start, end int64) bool {
			t, first, ok := openTIFF(file, start, end-start)
			if !ok {
				return true
			}
			switch kind {
			case "CMT1":
				p.readTIFF(t, first, true)
			case "CMT2":
				p.readShot(t, first)
			case "CMT4":
				p.readPlace(t, first)
			}
			return true
		})
		return false
	})
}
