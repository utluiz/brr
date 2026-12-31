package core

import (
	"bytes"
	"encoding/binary"
	"io"
	"slices"
	"strings"
)

const (
	// flacPadding is the room left behind the tags of a FLAC file that is
	// written anew, so that the next change is written in place.
	flacPadding = 4096
	// flacMaxWriteBlocks is how many blocks a file may have before its
	// sound for its tags to be written.
	flacMaxWriteBlocks = 1024
)

// flacNames gives the name of the line that each tag is written as.
var flacNames = map[tagField]string{
	tagTitle: "TITLE", tagArtist: "ARTIST", tagAlbum: "ALBUM", tagAlbumArtist: "ALBUMARTIST", tagComposer: "COMPOSER",
	tagGenre: "GENRE", tagYear: "DATE", tagTrack: "TRACKNUMBER", tagDisc: "DISCNUMBER", tagBPM: "BPM",
}

// flacTotals names the lines that say how many tracks or discs there are.
var flacTotals = map[string]tagField{"TRACKTOTAL": tagTrack, "TOTALTRACKS": tagTrack, "DISCTOTAL": tagDisc, "TOTALDISCS": tagDisc}

// tagWriteOrder is the order new tags are written in.
var tagWriteOrder = []tagField{tagTitle, tagArtist, tagAlbum, tagAlbumArtist, tagComposer, tagGenre, tagYear, tagTrack, tagDisc, tagBPM}

// flacEdit makes the change that writes tags into a FLAC file. The blocks
// before the sound are written again as they are and in their order, but
// for the block of tags, and for the padding, which takes what room is
// left: with enough of it the sound stays where it is.
func flacEdit(file io.ReaderAt, size int64, set map[tagField]string) (tagEdit, error) {
	var edit tagEdit
	start := make([]byte, 10)
	if _, err := file.ReadAt(start, 0); err != nil {
		return edit, errTagDamaged
	}
	from := int64(0)
	if string(start[:3]) == "ID3" { // the tag of an MP3 in front, which some programs wrote: it stays
		length, ok := synchsafe(start[6:10])
		if !ok {
			return edit, errTagDamaged
		}
		if from = 10 + length; start[3] == 4 && start[5]&0x10 != 0 {
			from += 10
		}
	}
	type block struct {
		kind       byte
		at, length int64
	}
	var (
		blocks []block
		tagged bool
	)
	mark := make([]byte, 4)
	if _, err := file.ReadAt(mark, from); err != nil || string(mark) != "fLaC" {
		return edit, errTagForm("no FLAC file")
	}
	pos := from + 4
	for last := false; !last; {
		if _, err := file.ReadAt(mark, pos); err != nil || len(blocks) == flacMaxWriteBlocks {
			return edit, errTagDamaged
		}
		b := block{mark[0] & 0x7F, pos + 4, int64(mark[1])<<16 | int64(mark[2])<<8 | int64(mark[3])}
		blocks, last, tagged = append(blocks, b), mark[0]&0x80 != 0, tagged || b.kind == 4
		if pos = b.at + b.length; pos > size {
			return edit, errTagDamaged
		}
	}
	if pos > maxTagHead {
		return edit, errTagForm("more than 64 MB before the sound")
	}
	head := make([]byte, pos)
	if _, err := file.ReadAt(head, 0); err != nil {
		return edit, errTagDamaged
	}
	adds := false
	for _, value := range set {
		adds = adds || value != ""
	}
	type part struct {
		kind byte
		body []byte
	}
	var (
		parts  []part
		length = from + 4
		padAt  = -1 // where the padding is: the first of it, which takes the room of all
	)
	add := func(kind byte, body []byte) {
		parts, length = append(parts, part{kind, body}), length+4+int64(len(body))
	}
	for i, b := range blocks {
		body := head[b.at : b.at+b.length]
		switch b.kind {
		case 1:
			if padAt < 0 {
				padAt = len(parts)
			}
		case 4:
			lines, err := flacComments(body, set)
			if err != nil {
				return edit, err
			}
			add(4, lines)
		default:
			add(b.kind, body)
		}
		if i == 0 && !tagged && adds { // no tags yet: they follow the first block, which says how the sound is written
			lines, err := flacComments(nil, set)
			if err != nil {
				return edit, err
			}
			add(4, lines)
		}
	}
	if padAt < 0 {
		padAt = len(parts)
	}
	switch room := pos - length; {
	case room == 0:
	case room >= 4 && room-4 <= 0xFFFFFF:
		parts = slices.Insert(parts, padAt, part{1, make([]byte, room-4)})
	default:
		parts = slices.Insert(parts, padAt, part{1, make([]byte, flacPadding)})
	}
	out := append([]byte(nil), head[:from+4]...)
	for i, p := range parts {
		if i == len(parts)-1 {
			p.kind |= 0x80 // the last before the sound
		}
		out = append(append(out, p.kind, byte(len(p.body)>>16), byte(len(p.body)>>8), byte(len(p.body))), p.body...)
	}
	edit.old, edit.head = pos, out
	return edit, nil
}

// flacComments writes the block of tags again with the values of set: the
// name of the program that wrote it and every line that set does not
// speak of stay as they are and where they are. old is nil for a file
// that has no tags.
func flacComments(old []byte, set map[tagField]string) ([]byte, error) {
	vendor, lines := []byte("brr"), [][]byte(nil)
	if old != nil {
		pos := 0
		next := func() ([]byte, bool) {
			if pos+4 > len(old) {
				return nil, false
			}
			length := int(binary.LittleEndian.Uint32(old[pos:]))
			if pos += 4; length < 0 || length > len(old)-pos {
				return nil, false
			}
			pos += length
			return old[pos-length : pos], true
		}
		var ok bool
		if vendor, ok = next(); !ok || pos+4 > len(old) {
			return nil, errTagDamaged
		}
		count := binary.LittleEndian.Uint32(old[pos:])
		pos += 4
		for ; count > 0; count-- {
			line, ok := next()
			if !ok {
				return nil, errTagDamaged
			}
			lines = append(lines, line)
		}
	}
	for _, field := range tagWriteOrder {
		if value, written := set[field]; written {
			lines = flacSet(lines, field, value)
		}
	}
	out := binary.LittleEndian.AppendUint32(nil, uint32(len(vendor)))
	out = binary.LittleEndian.AppendUint32(append(out, vendor...), uint32(len(lines)))
	for _, line := range lines {
		out = append(binary.LittleEndian.AppendUint32(out, uint32(len(line))), line...)
	}
	if len(out) > 0xFFFFFF {
		return nil, errTagForm("more than 16 MB of tags")
	}
	return out, nil
}

// flacSet gives the lines of tags with one tag written. A line that says
// it is written again where it is, under the name it has, in whatever
// case and spelling, and a second line of that name is taken away. The
// number of a track or a disc stays in the form the file has: 3/12 in one
// line, or two lines, the number and how many there are. A tag that the
// file lacks becomes a line after the last.
func flacSet(lines [][]byte, field tagField, value string) [][]byte {
	n, of := value, ""
	if field == tagTrack || field == tagDisc {
		n, of, _ = strings.Cut(value, "/")
	}
	var (
		kept          = make([][]byte, 0, len(lines)+2)
		seen          = map[string]bool{}
		number        = -1 // where the line of the number is
		joined, total bool // the number says how many there are; a line of its own does
	)
	for _, line := range lines {
		name, was, found := bytes.Cut(line, []byte("="))
		upper := ""
		if found && len(name) <= 64 { // a longer name is none that is written here
			upper = strings.ToUpper(string(name))
		}
		counts := upper != "" && flacTotals[upper] == field
		switch {
		case upper == "" || flacFields[upper] != field && !counts:
			kept = append(kept, line)
		case value == "" || seen[upper] || counts && of == "":
			// taken away: the tag, a second line of a name, or how many there are where the value does not say
		case counts:
			seen[upper], total = true, true
			kept = append(kept, []byte(string(name)+"="+tagLike(field, string(was), of)))
		default:
			seen[upper] = true
			now := value
			if field == tagTrack || field == tagDisc {
				if now = n; bytes.IndexByte(was, '/') >= 0 {
					now, joined = value, true
				}
			}
			if number < 0 {
				number = len(kept)
			}
			kept = append(kept, []byte(string(name)+"="+tagLike(field, string(was), now)))
		}
	}
	if value == "" {
		return kept
	}
	if number < 0 {
		number = len(kept)
		kept = append(kept, []byte(flacNames[field]+"="+n))
	}
	if of != "" && !joined && !total {
		name := "TRACKTOTAL"
		if field == tagDisc {
			name = "DISCTOTAL"
		}
		kept = slices.Insert(kept, number+1, []byte(name+"="+of))
	}
	return kept
}
