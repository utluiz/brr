package core

import (
	"encoding/binary"
	"slices"
	"strings"
	"unicode/utf8"
)

// A FLAC file starts with "fLaC" and blocks of metadata, each with its
// kind and size. Its tags are the block of kind 4: lines of NAME=value,
// as Ogg Vorbis has them, where a name may come several times.
// The formats: https://xiph.org/flac/format.html and https://xiph.org/vorbis/doc/v-comment.html

// flacFields names the lines that are read. Names are in any case.
var flacFields = map[string]tagField{
	"TITLE": tagTitle, "ARTIST": tagArtist, "ALBUM": tagAlbum, "ALBUMARTIST": tagAlbumArtist, "ALBUM ARTIST": tagAlbumArtist,
	"ALBUM_ARTIST": tagAlbumArtist, "COMPOSER": tagComposer, "GENRE": tagGenre, "DATE": tagYear, "YEAR": tagYear,
	"TRACKNUMBER": tagTrack, "DISCNUMBER": tagDisc, "BPM": tagBPM, "TEMPO": tagBPM,
}

// readFLACTags reads the tags of a FLAC file that starts at from. A block
// that is not the tags, such as a cover picture, is stepped over.
func readFLACTags(file *pieces, from int64) AudioTags {
	var tags AudioTags
	if mark := file.at(from, 4); mark == nil || string(mark) != "fLaC" {
		return tags
	}
	pos := from + 4
	for block := 0; block < maxFLACBlocks; block++ {
		head := file.at(pos, 4)
		if head == nil {
			return tags
		}
		kind, last := head[0]&0x7F, head[0]&0x80 != 0
		length := int64(head[1])<<16 | int64(head[2])<<8 | int64(head[3])
		if kind == 4 {
			tags.readComments(file, pos+4, pos+4+length)
			return tags
		}
		if last {
			return tags
		}
		pos += 4 + length
	}
	return tags
}

// maxFLACBlocks is how many blocks are stepped over to find the tags.
const maxFLACBlocks = 64

// maxFLACLines is how many lines of tags are looked at.
const maxFLACLines = 4096

// readComments reads the lines between pos and end: the name of the
// program that wrote them, how many lines there are, then each line. All
// are preceded by their length, the small end first.
func (t *AudioTags) readComments(file *pieces, pos, end int64) {
	number := func() (int64, bool) {
		b := file.at(pos, 4)
		if b == nil || pos+4 > end {
			return 0, false
		}
		pos += 4
		return int64(binary.LittleEndian.Uint32(b)), true
	}
	vendor, ok := number()
	pos += vendor
	lines, ok2 := number()
	if !ok || !ok2 {
		return
	}
	var (
		order        []tagField
		values       = map[tagField][]string{}
		tracks, disc string
	)
	for lines = min(lines, maxFLACLines); lines > 0 && pos < end; lines-- {
		length, ok := number()
		if !ok || pos+length > end {
			break
		}
		var line []byte
		if length <= maxTextFrame { // a longer one is words of a song, or a picture
			if line = file.at(pos, int(length)); line == nil {
				break
			}
		}
		pos += length
		name, value, found := strings.Cut(string(line), "=")
		if !found {
			continue
		}
		if !utf8.ValidString(value) {
			value = latin1([]byte(value))
		}
		if value = tidyTag(value); value == "" {
			continue
		}
		switch name = strings.ToUpper(name); name {
		case "TRACKTOTAL", "TOTALTRACKS":
			tracks = value
		case "DISCTOTAL", "TOTALDISCS":
			disc = value
		default:
			if field := flacFields[name]; field != 0 {
				if values[field] == nil {
					order = append(order, field)
				}
				if !slices.Contains(values[field], value) {
					values[field] = append(values[field], value)
				}
			}
		}
	}
	for _, field := range order {
		t.set(field, values[field])
	}
	if t.Tracks == 0 {
		t.Tracks, _ = partOf(tracks)
	}
	if t.Discs == 0 {
		t.Discs, _ = partOf(disc)
	}
}
