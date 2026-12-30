package core

import (
	"encoding/binary"
	"unicode/utf8"
)

// An M4A file is made of boxes, each starting with its size and a type of
// four letters, and boxes hold boxes. Its tags are the ones iTunes
// defined: a list at moov/udta/meta/ilst, where each item holds its value
// in a box called data.
// The format: https://developer.apple.com/documentation/quicktime-file-format/metadata_atoms

// mp4Fields names the items that are read. © is the byte 0xA9.
var mp4Fields = map[string]tagField{
	"\xa9nam": tagTitle, "\xa9ART": tagArtist, "\xa9alb": tagAlbum, "aART": tagAlbumArtist, "\xa9wrt": tagComposer,
	"\xa9gen": tagGenre, "gnre": tagGenre, "\xa9day": tagYear, "trkn": tagTrack, "disk": tagDisc, "tmpo": tagBPM,
}

// mp4Boxes visits the boxes between from and to, until visit says to
// stop. start and end are those of what a box holds. A box is stepped
// over, not read: the sound, and a cover picture, are boxes too.
func mp4Boxes(file *pieces, from, to int64, visit func(kind string, start, end int64) bool) {
	for pos := from; pos+8 <= to; {
		head := file.at(pos, 8)
		if head == nil {
			return
		}
		kind, size, start := string(head[4:8]), int64(binary.BigEndian.Uint32(head)), pos+8
		switch size {
		case 0: // it runs to the end
			size = to - pos
		case 1: // its size is too large for four bytes: eight follow
			long := file.at(start, 8)
			if long == nil {
				return
			}
			size, start = int64(binary.BigEndian.Uint64(long)), pos+16
		}
		end := pos + size
		if size < start-pos || end > to || end < pos {
			return
		}
		if !visit(kind, start, end) {
			return
		}
		pos = end
	}
}

// mp4Find returns the first box of a kind between from and to.
func mp4Find(file *pieces, from, to int64, kind string) (start, end int64, ok bool) {
	mp4Boxes(file, from, to, func(found string, s, e int64) bool {
		if found == kind {
			start, end, ok = s, e, true
		}
		return !ok
	})
	return start, end, ok
}

// readMP4Tags reads the tags of an M4A file.
func readMP4Tags(file *pieces) AudioTags {
	var tags AudioTags
	start, end, ok := mp4Find(file, 0, file.size, "moov")
	if ok {
		start, end, ok = mp4Find(file, start, end, "udta")
	}
	if ok {
		start, end, ok = mp4Find(file, start, end, "meta")
	}
	if !ok {
		return tags
	}
	// meta starts with four bytes of version and flags, except in files
	// that QuickTime wrote.
	list, listEnd, ok := mp4Find(file, start+4, end, "ilst")
	if !ok {
		if list, listEnd, ok = mp4Find(file, start, end, "ilst"); !ok {
			return tags
		}
	}
	mp4Boxes(file, list, listEnd, func(kind string, start, end int64) bool {
		field := mp4Fields[kind]
		if field == 0 {
			return true
		}
		// The value follows eight bytes that say how it is written.
		from, to, ok := mp4Find(file, start, end, "data")
		if !ok || to-from <= 8 || to-from > maxTextFrame {
			return true
		}
		data := file.at(from, int(to-from))
		if data == nil {
			return true
		}
		written, value := binary.BigEndian.Uint32(data[:4])&0xFFFFFF, data[8:]
		number := func(at int) int {
			if len(value) < at+2 {
				return 0
			}
			return int(binary.BigEndian.Uint16(value[at:]))
		}
		switch kind {
		case "gnre": // a genre of the list that MP3 tags use, counted from 1
			if n := number(0); n >= 1 && n <= len(id3Genres) {
				fill(&tags.Genre, id3Genres[n-1])
			}
		case "trkn":
			if tags.Track == 0 {
				tags.Track, tags.Tracks = number(2), number(4)
			}
		case "disk":
			if tags.Disc == 0 {
				tags.Disc, tags.Discs = number(2), number(4)
			}
		case "tmpo": // the beats a minute, as a number of two bytes
			if tags.BPM == 0 {
				tags.BPM = number(0)
			}
		default:
			text := string(value)
			switch {
			case written == 2:
				text = utf16Text(value, true)
			case !utf8.Valid(value):
				text = latin1(value)
			}
			if text = tidyTag(text); text != "" {
				tags.set(field, []string{text})
			}
		}
		return true
	})
	return tags
}
