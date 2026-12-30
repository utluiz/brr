package core

import (
	"encoding/binary"
	"strconv"
	"strings"
)

// A WMA file is made of objects, each starting with sixteen bytes that
// name its kind and eight that give its size. The first object, the
// header, holds the objects that describe the file. One has the title and
// the author; another has any number of named values, where the album,
// the track and the like are; a third says how long the file plays. Texts
// are written two bytes to the unit, the small end first.
// The format: https://learn.microsoft.com/en-us/windows/win32/wmformat/overview-of-the-asf-format
// and its names: https://learn.microsoft.com/en-us/windows/win32/wmformat/attribute-list

// The kinds of object that are read.
const (
	asfHeader   = "\x30\x26\xb2\x75\x8e\x66\xcf\x11\xa6\xd9\x00\xaa\x00\x62\xce\x6c"
	asfLength   = "\xa1\xdc\xab\x8c\x47\xa9\xcf\x11\x8e\xe4\x00\xc0\x0c\x20\x53\x65" // how the file plays
	asfContent  = "\x33\x26\xb2\x75\x8e\x66\xcf\x11\xa6\xd9\x00\xaa\x00\x62\xce\x6c" // the title and the author
	asfExtended = "\x40\xa4\xd0\xd2\x07\xe3\xd2\x11\x97\xf0\x00\xa0\xc9\x5e\xa8\x50" // the named values
)

const (
	// asfMaxObjects is how many objects of the header are looked at.
	asfMaxObjects = 256
	// asfMaxValues is how many named values of a file are looked at.
	asfMaxValues = 256
	// asfMaxName caps the names of values that are read, in bytes: the
	// names in asfFields are shorter.
	asfMaxName = 128
)

// asfFields names the values that are read.
var asfFields = map[string]tagField{
	"Title": tagTitle, "Author": tagArtist, "WM/AlbumTitle": tagAlbum, "WM/AlbumArtist": tagAlbumArtist, "WM/Composer": tagComposer,
	"WM/Genre": tagGenre, "WM/Year": tagYear, "WM/TrackNumber": tagTrack, "WM/PartOfSet": tagDisc, "WM/BeatsPerMinute": tagBPM,
}

// asfObjects visits the objects in the header of a WMA file, until visit
// says to stop. start and end are those of what an object holds. It
// returns where the header ends, or 0 for a file of another kind.
func asfObjects(file *pieces, visit func(kind string, start, end int64) bool) int64 {
	head := file.at(0, 30)
	if head == nil || string(head[:16]) != asfHeader {
		return 0
	}
	limit := file.size
	if size := binary.LittleEndian.Uint64(head[16:]); size < uint64(limit) {
		limit = int64(size)
	}
	pos := int64(30)
	for object := 0; object < asfMaxObjects && pos+24 <= limit; object++ {
		head := file.at(pos, 24)
		if head == nil {
			break
		}
		size := binary.LittleEndian.Uint64(head[16:])
		if size < 24 || size > uint64(limit-pos) || !visit(string(head[:16]), pos+24, pos+int64(size)) {
			break
		}
		pos += int64(size)
	}
	return limit
}

// asfText reads a text, up to the zero that ends it.
func asfText(b []byte) string {
	text, _, _ := strings.Cut(utf16Text(b, false), "\x00")
	return tidyTag(text)
}

// asfTags reads the tags of a WMA file. The first value of a name wins.
func asfTags(file *pieces) AudioTags {
	var tags AudioTags
	looked := 0 // at how many named values
	number := func(at int64) int64 {
		b := file.at(at, 2)
		if b == nil {
			return -1
		}
		return int64(binary.LittleEndian.Uint16(b))
	}
	asfObjects(file, func(kind string, start, end int64) bool {
		switch kind {
		case asfContent:
			// Five lengths, then as many texts: the title and the author
			// come first.
			at := start + 10
			for i, field := range []tagField{tagTitle, tagArtist} {
				length := number(start + 2*int64(i))
				if length < 0 || at+length > end {
					break
				}
				if text := asfText(file.at(at, int(length))); text != "" {
					tags.set(field, []string{text})
				}
				at += length
			}
		case asfExtended:
			// How many values there are, then for each one the length of
			// its name, the name, how the value is written, the length of
			// the value, and the value.
			at := start + 2
			for values := number(start); values > 0 && looked < asfMaxValues; values, looked = values-1, looked+1 {
				name := number(at)
				written, length := number(at+2+name), number(at+4+name)
				value := at + 6 + name
				if name < 0 || written < 0 || length < 0 || value+length > end {
					break
				}
				at = value + length
				if name > asfMaxName {
					continue
				}
				field := asfFields[asfText(file.at(value-4-name, int(name)))]
				if field == 0 {
					continue
				}
				text := ""
				switch {
				case written == 0:
					text = asfText(file.at(value, int(length)))
				case written >= 3 && written <= 5 && length >= 2 && length <= 8: // a number of four, eight or two bytes
					if b := file.at(value, int(length)); b != nil {
						var whole [8]byte
						copy(whole[:], b)
						text = strconv.FormatUint(binary.LittleEndian.Uint64(whole[:]), 10)
					}
				}
				if text != "" {
					tags.set(field, []string{text})
				}
			}
		}
		return true
	})
	return tags
}

// asfSound reads the length of a WMA file. Its header gives it in ten
// millionths of a second, with the time that a player waits before it
// starts, in thousandths, added to it. A file that is sent as it is made
// does not know its length. The sound is what follows the header.
func asfSound(file *pieces) SoundData {
	var data SoundData
	header := asfObjects(file, func(kind string, start, end int64) bool {
		if kind != asfLength {
			return true
		}
		if b := file.at(start, 68); b != nil && end-start >= 68 && b[64]&1 == 0 {
			played, waited := binary.LittleEndian.Uint64(b[40:]), binary.LittleEndian.Uint64(b[56:])
			data.Duration = soundSpan(float64(played)-float64(waited)*1e4, 1e7)
		}
		return false
	})
	data.Bitrate = soundRate(file.size-header, data.Duration)
	return data
}
