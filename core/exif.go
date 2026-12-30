package core

import (
	"encoding/binary"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

// What a camera knows about a photo it writes as Exif: a small TIFF file
// inside the picture. A TIFF is made of directories, each a list of
// entries: a tag, the kind and number of its values, and the values
// themselves or where they are. A raw file of most cameras is a TIFF too,
// with the picture in one of its directories.
// The formats: https://www.cipa.jp/std/documents/download_e.html?CIPA_DC-008-2024-E
// and https://www.itu.int/itudoc/itu-t/com16/tiff-fx/docs/tiff6.pdf

const (
	// maxTIFFEntries is how many entries a directory may have. One that
	// claims more is not a directory.
	maxTIFFEntries = 1024
	// maxTIFFDirs is how many directories of one file are looked at.
	maxTIFFDirs = 16
	// maxTIFFSubDirs is how many of the directories under one are followed.
	maxTIFFSubDirs = 8
	// maxPhotoPacket caps a block of words about a photo that is read
	// whole: an XMP packet, the IPTC records.
	maxPhotoPacket = 1 << 20
)

// The kinds of value an entry can have that are read here.
const (
	tiffByte      = 1
	tiffText      = 2
	tiffShort     = 3
	tiffLong      = 4
	tiffRatio     = 5
	tiffUndefined = 7
)

// tiffSizes is how many bytes one value of each kind takes.
var tiffSizes = [...]int64{0, 1, 1, 2, 4, 8, 1, 1, 2, 4, 8, 4, 8, 4}

// tiffData is a TIFF somewhere in a file: the Exif block of a photo, or
// the whole of a TIFF or raw file. Places in it count from its start.
type tiffData struct {
	file  *pieces
	base  int64 // where it starts in the file
	size  int64
	order binary.ByteOrder
	// maker is the camera maker whose raw file this is, where the size of
	// the photo is kept in a way of the maker's own: see readTIFF.
	maker string
}

// tiffEntry is one entry of a directory.
type tiffEntry struct {
	tag, kind uint16
	count     int64
	at        int64 // where its values are
}

// openTIFF reads the eight bytes a TIFF starts with: which end of a
// number comes first, a mark, and where the first directory is.
func openTIFF(file *pieces, base, size int64) (t *tiffData, first int64, ok bool) {
	head := file.at(base, 8)
	if head == nil || size < 8 {
		return nil, 0, false
	}
	t = &tiffData{file: file, base: base, size: size}
	switch string(head[:2]) {
	case "II":
		t.order = binary.LittleEndian
	case "MM":
		t.order = binary.BigEndian
	default:
		return nil, 0, false
	}
	// 42 marks a TIFF. The raw files of Olympus and of Panasonic have
	// marks of their own, and one of Canon says "CR" after its start.
	switch t.order.Uint16(head[2:]) {
	case 42:
		if mark := file.at(base+8, 2); mark != nil && size >= 10 && string(mark) == "CR" {
			t.maker = "canon"
		}
	case 0x55:
		t.maker = "panasonic"
	case 0x4F52, 0x5352:
	default:
		return nil, 0, false
	}
	return t, int64(t.order.Uint32(head[4:])), true
}

func (t *tiffData) at(off int64, n int) []byte {
	if off < 0 || n < 0 || off+int64(n) > t.size {
		return nil
	}
	return t.file.at(t.base+off, n)
}

// directory reads the entries of the directory at off, and where the
// directory after it is: 0 when it is the last.
func (t *tiffData) directory(off int64) (entries []tiffEntry, next int64) {
	head := t.at(off, 2)
	if head == nil {
		return nil, 0
	}
	count := int(t.order.Uint16(head))
	if count > maxTIFFEntries {
		return nil, 0
	}
	body := t.at(off+2, count*12)
	if body == nil {
		return nil, 0
	}
	entries = make([]tiffEntry, 0, count)
	for i := range count {
		line := body[i*12:]
		e := tiffEntry{tag: t.order.Uint16(line), kind: t.order.Uint16(line[2:]), count: int64(t.order.Uint32(line[4:]))}
		if int(e.kind) >= len(tiffSizes) || tiffSizes[e.kind] == 0 {
			continue
		}
		// Values that fit in four bytes are in the entry itself.
		if e.count*tiffSizes[e.kind] <= 4 {
			e.at = off + 2 + int64(i)*12 + 8
		} else {
			e.at = int64(t.order.Uint32(line[8:]))
		}
		entries = append(entries, e)
	}
	// Some programs end the file right after the last entry.
	if tail := t.at(off+2+int64(count)*12, 4); tail != nil {
		next = int64(t.order.Uint32(tail))
	}
	return entries, next
}

// number returns the i-th value of an entry of whole numbers.
func (t *tiffData) number(e tiffEntry, i int64) (uint32, bool) {
	if i < 0 || i >= e.count {
		return 0, false
	}
	switch e.kind {
	case tiffByte, tiffUndefined:
		if b := t.at(e.at+i, 1); b != nil {
			return uint32(b[0]), true
		}
	case tiffShort:
		if b := t.at(e.at+i*2, 2); b != nil {
			return uint32(t.order.Uint16(b)), true
		}
	case tiffLong, 13:
		if b := t.at(e.at+i*4, 4); b != nil {
			return t.order.Uint32(b), true
		}
	}
	return 0, false
}

// ratio returns the i-th value of an entry of fractions: an exposure of
// 1/250, an aperture of 28/10.
func (t *tiffData) ratio(e tiffEntry, i int64) (top, bottom uint32, ok bool) {
	if e.kind != tiffRatio || i < 0 || i >= e.count {
		return 0, 0, false
	}
	b := t.at(e.at+i*8, 8)
	if b == nil {
		return 0, 0, false
	}
	top, bottom = t.order.Uint32(b), t.order.Uint32(b[4:])
	return top, bottom, bottom != 0
}

// amount returns the i-th value of an entry as a number with a fraction,
// whichever way it is written.
func (t *tiffData) amount(e tiffEntry, i int64) (float64, bool) {
	if e.kind == tiffRatio {
		top, bottom, ok := t.ratio(e, i)
		if !ok {
			return 0, false
		}
		return float64(top) / float64(bottom), true
	}
	n, ok := t.number(e, i)
	return float64(n), ok
}

// bytes returns the values of an entry as they are in the file, up to
// most of them.
func (t *tiffData) bytes(e tiffEntry, most int64) []byte {
	n := e.count * tiffSizes[e.kind]
	if n <= 0 || n > most {
		return nil
	}
	return t.at(e.at, int(n))
}

// text returns the value of an entry of letters. It ends at its first
// zero byte.
func (t *tiffData) text(e tiffEntry) string {
	if e.kind != tiffText && e.kind != tiffByte && e.kind != tiffUndefined {
		return ""
	}
	b := t.bytes(e, maxTextFrame)
	if end := strings.IndexByte(string(b), 0); end >= 0 {
		b = b[:end]
	}
	if !utf8.Valid(b) {
		return tidyTag(latin1(b))
	}
	return tidyTag(string(b))
}

// wideText returns the value of an entry that Windows wrote: UTF-16,
// the small end first, whatever the byte order of the file.
func (t *tiffData) wideText(e tiffEntry) string {
	b := t.bytes(e, maxTextFrame)
	units := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		unit := binary.LittleEndian.Uint16(b[i:])
		if unit == 0 {
			break
		}
		units = append(units, unit)
	}
	return tidyTag(string(utf16.Decode(units)))
}

// photoWords is what the words about a photo say, in one of the places a
// file keeps them: its Exif block, its XMP packet, its IPTC records.
type photoWords struct {
	title, author string
	keywords      []string
	rating        int
	taken         time.Time
}

// imageParts gathers what the parts of a picture file give, before it is
// settled which part has the say.
type imageParts struct {
	data          ImageData // what the camera wrote
	width, height int       // of the picture as it is stored
	sideways      bool      // it is shown turned by a quarter: width and height swap
	shotWidth     int       // the size of the photo as the camera's data gives it
	shotHeight    int
	edges         [4]int    // of a Panasonic raw photo on its sensor: top, left, bottom, right
	digitized     time.Time // when the picture became a file, where the camera does not say when it was taken
	windows       photoWords
	xmp           photoWords
	iptc          photoWords
}

// tiffPicture is the size of the picture one directory describes.
type tiffPicture struct{ width, height, cropWidth, cropHeight int }

// readTIFF reads the directories of a TIFF, from the one at first. whole
// says that the file is itself a TIFF or a raw file: then its size is
// that of its largest picture, which a raw file keeps in a directory
// under the first or after it. In a photo's Exif block the directory
// after the first describes a thumbnail, and is left alone.
//
// Two makers do it their own way. The directories of a Canon raw file
// give the size of a preview, and the photo's is in the camera's data.
// Panasonic gives the edges of the photo on the sensor.
func (p *imageParts) readTIFF(t *tiffData, first int64, whole bool) {
	type place struct {
		at   int64
		main bool
	}
	queue := []place{{first, true}}
	var largest tiffPicture
	for n := 0; n < len(queue) && n < maxTIFFDirs; n++ {
		entries, next := t.directory(queue[n].at)
		var found tiffPicture
		for _, e := range entries {
			switch e.tag {
			case 0x0100:
				found.width = t.size32(e, 0)
			case 0x0101:
				found.height = t.size32(e, 0)
			case 0xC620: // the part of a raw picture that is meant to be shown
				found.cropWidth, found.cropHeight = t.size32(e, 0), t.size32(e, 1)
			case 0x014A: // the directories under this one
				for i := int64(0); whole && i < e.count && i < maxTIFFSubDirs; i++ {
					if at, ok := t.number(e, i); ok {
						queue = append(queue, place{int64(at), false})
					}
				}
			}
			if queue[n].main {
				p.readMainEntry(t, e)
				if e.tag >= 4 && e.tag <= 7 && t.maker == "panasonic" {
					p.edges[e.tag-4] = t.size32(e, 0)
				}
			}
		}
		if found.width*found.height > largest.width*largest.height {
			largest = found
		}
		if whole && next != 0 {
			queue = append(queue, place{next, false})
		}
	}
	if !whole {
		return
	}
	p.width, p.height = largest.width, largest.height
	switch {
	case largest.cropWidth > 0 && largest.cropHeight > 0:
		p.width, p.height = largest.cropWidth, largest.cropHeight
	case t.maker == "canon" && p.shotWidth > 0 && p.shotHeight > 0:
		p.width, p.height = p.shotWidth, p.shotHeight
	case t.maker == "panasonic" && p.edges[3] > p.edges[1] && p.edges[2] > p.edges[0]:
		p.width, p.height = p.edges[3]-p.edges[1], p.edges[2]-p.edges[0]
	}
}

// size32 returns the i-th value of an entry as a size in pixels, 0 when
// it is none.
func (t *tiffData) size32(e tiffEntry, i int64) int {
	v, ok := t.amount(e, i)
	if !ok || v < 0 || v > maxImageSide {
		return 0
	}
	return int(v)
}

// maxImageSide is the longest side a picture is believed to have.
const maxImageSide = 1 << 30

// readMainEntry reads an entry of a TIFF's first directory: the camera,
// which way up the picture is, and where the directories of the shot and
// of the place are.
func (p *imageParts) readMainEntry(t *tiffData, e tiffEntry) {
	switch e.tag {
	case 0x010F:
		fill(&p.data.Make, t.text(e))
	case 0x0110:
		fill(&p.data.Model, t.text(e))
	case 0x0112:
		// 5 to 8 are the ways up that lay the picture on its side.
		if way, ok := t.number(e, 0); ok {
			p.sideways = way >= 5 && way <= 8
		}
	case 0x013B:
		fill(&p.data.Author, t.text(e))
	case 0x4746:
		if stars, ok := t.number(e, 0); ok && stars <= 5 {
			p.windows.rating = int(stars)
		}
	case 0x9C9B:
		fill(&p.windows.title, t.wideText(e))
	case 0x9C9D:
		fill(&p.windows.author, t.wideText(e))
	case 0x9C9E:
		if p.windows.keywords == nil {
			p.windows.keywords = wordList(t.wideText(e), ";")
		}
	case 0x02BC:
		p.xmp.merge(readXMP(t.bytes(e, maxPhotoPacket)))
	case 0x83BB:
		p.iptc.merge(readIPTC(t.bytes(e, maxPhotoPacket)))
	case 0x8769:
		if at, ok := t.number(e, 0); ok {
			p.readShot(t, int64(at))
		}
	case 0x8825:
		if at, ok := t.number(e, 0); ok {
			p.readPlace(t, int64(at))
		}
	}
}

// readShot reads the directory of how the photo was taken: when, and
// with which settings.
func (p *imageParts) readShot(t *tiffData, at int64) {
	entries, _ := t.directory(at)
	for _, e := range entries {
		switch e.tag {
		case 0x9003:
			if p.data.Taken.IsZero() {
				p.data.Taken = exifDate(t.text(e))
			}
		case 0x9004:
			if p.digitized.IsZero() {
				p.digitized = exifDate(t.text(e))
			}
		case 0x829A:
			if top, bottom, ok := t.ratio(e, 0); ok && top != 0 && p.data.ExposureTop == 0 {
				p.data.ExposureTop, p.data.ExposureBottom = top, bottom
			}
		case 0x829D:
			if v, ok := t.amount(e, 0); ok && v > 0 && v < 1000 && p.data.Aperture == 0 {
				p.data.Aperture = v
			}
		case 0x8827:
			if v, ok := t.number(e, 0); ok && p.data.ISO == 0 {
				p.data.ISO = int(v)
			}
		case 0x920A:
			if v, ok := t.amount(e, 0); ok && v > 0 && v < 100000 && p.data.FocalLength == 0 {
				p.data.FocalLength = v
			}
		case 0xA434:
			fill(&p.data.Lens, t.text(e))
		case 0xA002:
			p.shotWidth = t.size32(e, 0)
		case 0xA003:
			p.shotHeight = t.size32(e, 0)
		}
	}
}

// readPlace reads the directory of where the photo was taken: degrees,
// minutes and seconds north or south, east or west.
func (p *imageParts) readPlace(t *tiffData, at int64) {
	entries, _ := t.directory(at)
	var (
		north, east         = 1.0, 1.0
		latitude, longitude float64
		hasLat, hasLong     bool
	)
	angle := func(e tiffEntry) (float64, bool) {
		var parts [3]float64
		for i := range parts {
			v, ok := t.amount(e, int64(i))
			if !ok {
				return 0, false
			}
			parts[i] = v
		}
		return parts[0] + parts[1]/60 + parts[2]/3600, true
	}
	for _, e := range entries {
		switch e.tag {
		case 1:
			if strings.EqualFold(t.text(e), "S") {
				north = -1
			}
		case 2:
			latitude, hasLat = angle(e)
		case 3:
			if strings.EqualFold(t.text(e), "W") {
				east = -1
			}
		case 4:
			longitude, hasLong = angle(e)
		}
	}
	// A camera that found no satellites writes zeros.
	if !hasLat || !hasLong || latitude == 0 && longitude == 0 || latitude > 90 || longitude > 180 {
		return
	}
	p.data.Latitude, p.data.Longitude, p.data.Placed = north*latitude, east*longitude, true
}

// exifDate reads a date as a camera writes it, "2019:05:17 14:03:05",
// and as some programs do, with other signs between its numbers. It is
// the zero time for a text that is no date, such as one of zeros.
func exifDate(text string) time.Time {
	var numbers [6]int
	found, digits := 0, 0
	for i := 0; i <= len(text) && found < len(numbers); i++ {
		if i < len(text) && text[i] >= '0' && text[i] <= '9' {
			if digits++; digits > 4 {
				return time.Time{}
			}
			numbers[found] = numbers[found]*10 + int(text[i]-'0')
			continue
		}
		if digits > 0 {
			if found == 0 && digits != 4 {
				return time.Time{}
			}
			found, digits = found+1, 0
		}
	}
	if found < 3 {
		return time.Time{}
	}
	return clockTime(numbers[0], numbers[1], numbers[2], numbers[3], numbers[4], numbers[5])
}

// wordList splits a list of words at a sign, and tidies each.
func wordList(text, sign string) []string {
	var words []string
	for _, word := range strings.Split(text, sign) {
		if word = tidyTag(word); word != "" {
			words = append(words, word)
		}
	}
	return words
}

// merge fills what these words lack from other ones.
func (w *photoWords) merge(other photoWords) {
	fill(&w.title, other.title)
	fill(&w.author, other.author)
	if w.keywords == nil {
		w.keywords = other.keywords
	}
	if w.rating == 0 {
		w.rating = other.rating
	}
	if w.taken.IsZero() {
		w.taken = other.taken
	}
}
