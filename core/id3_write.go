package core

import (
	"bytes"
	"encoding/binary"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
)

// id3Padding is the room left behind the tag of an MP3 that is written
// anew, so that the next change is written in place.
const id3Padding = 2048

// id3Names gives the frame that a tag is written as in a file that has no
// frame for it. The year has one name in version 2.3 and another in 2.4.
var id3Names = map[tagField]string{
	tagTitle: "TIT2", tagArtist: "TPE1", tagAlbum: "TALB", tagAlbumArtist: "TPE2", tagComposer: "TCOM",
	tagGenre: "TCON", tagTrack: "TRCK", tagDisc: "TPOS", tagBPM: "TBPM",
}

// id3Mirrors are the frames that say what the old tag at the end of a
// file says.
var id3Mirrors = []string{"TIT2", "TPE1", "TALB", "TYER", "TDRC", "COMM", "TRCK", "TCON"}

// id3Form is how a frame writes its text. Programs differ in it, and what
// is written here follows the file: a frame that takes the place of
// another is written as that one was, and a new one as the others of its
// tag are.
type id3Form struct {
	// coding is the byte that names the letters: 0 those of western
	// Europe, 1 UTF-16 behind a mark of its order, 2 UTF-16 with the big
	// end first, 3 UTF-8.
	coding byte
	big    bool // UTF-16: the big end first
	ended  bool // a zero ends the text
}

// id3FormOf reads the form of what a text frame holds.
func id3FormOf(data []byte) (id3Form, bool) {
	if len(data) == 0 || data[0] > 3 {
		return id3Form{}, false
	}
	form, text := id3Form{coding: data[0], big: data[0] == 2}, data[1:]
	switch n := len(text); form.coding {
	case 1, 2:
		if form.coding == 1 && n >= 2 {
			form.big = text[0] == 0xFE && text[1] == 0xFF
		}
		form.ended = n >= 2 && n%2 == 0 && text[n-1] == 0 && text[n-2] == 0
	default:
		form.ended = n >= 1 && text[n-1] == 0
	}
	return form, true
}

// content gives what a text frame with this text holds. The letters of
// western Europe write no other: a text with more in it is written the
// way wide says.
func (f id3Form) content(text string, wide id3Form) []byte {
	if f.coding == 0 && strings.IndexFunc(text, func(r rune) bool { return r > 0xFF }) >= 0 {
		f.coding, f.big = wide.coding, wide.big
	}
	data := []byte{f.coding}
	unit := func(u uint16) {
		if f.big {
			data = append(data, byte(u>>8), byte(u))
		} else {
			data = append(data, byte(u), byte(u>>8))
		}
	}
	switch f.coding {
	case 0:
		for _, r := range text {
			data = append(data, byte(r))
		}
	case 1, 2:
		if f.coding == 1 {
			unit(0xFEFF)
		}
		for _, u := range utf16.Encode([]rune(text)) {
			unit(u)
		}
		if f.ended {
			unit(0)
		}
		return data
	default:
		data = append(data, text...)
	}
	if f.ended {
		data = append(data, 0)
	}
	return data
}

// id3Frame is a frame of a tag as the file has it, its head of ten bytes
// included.
type id3Frame struct {
	id  string
	raw []byte
}

// content gives what the frame holds without what its flags say was put
// around it, and reports whether nothing was.
func (f id3Frame) content(version byte) (data []byte, plain bool) {
	return id3Body(f.raw[10:], version, f.raw[9], false), f.raw[9] == 0
}

// newID3Frame writes a frame. status is the first byte of its flags,
// which says what becomes of the frame when the file is changed.
func newID3Frame(id string, status byte, data []byte, version byte) id3Frame {
	raw := []byte(id)
	if n := len(data); version == 4 {
		raw = append(raw, byte(n>>21)&0x7F, byte(n>>14)&0x7F, byte(n>>7)&0x7F, byte(n)&0x7F)
	} else {
		raw = binary.BigEndian.AppendUint32(raw, uint32(n))
	}
	return id3Frame{id, append(append(raw, status, 0), data...)}
}

// id3Hand is how the program that wrote a tag writes its texts, which a
// new frame follows.
type id3Hand struct {
	version byte
	latin   bool    // a text that the letters of western Europe can write is written in them
	wide    id3Form // how any other text is written
	ended   bool    // a zero ends a text
}

// id3HandOf reads the hand of a tag from its text frames. A tag without
// any is written as most programs write one: version 2.4 in UTF-8, and
// version 2.3, which has none, in the letters of western Europe where
// they do and in UTF-16 where they do not, with no zero at the end.
func id3HandOf(frames []id3Frame, version byte) id3Hand {
	hand := id3Hand{version: version, latin: version != 4, wide: id3Form{coding: 3}}
	if version != 4 {
		hand.wide = id3Form{coding: 1}
	}
	texts, wide := 0, false
	for _, f := range frames {
		if f.id[0] != 'T' || f.id == "TXXX" {
			continue
		}
		data, plain := f.content(version)
		form, ok := id3FormOf(data)
		if !plain || !ok {
			continue
		}
		if texts++; texts == 1 {
			hand.ended, hand.latin = form.ended, false
		}
		if form.coding == 0 {
			hand.latin = true
		} else if !wide {
			hand.wide, wide = form, true
		}
	}
	return hand
}

// form is how a new frame is written.
func (h id3Hand) form() id3Form {
	form := h.wide
	if h.latin {
		form = id3Form{}
	}
	form.ended = h.ended
	return form
}

// text writes a new text frame.
func (h id3Hand) text(id, text string) id3Frame {
	return newID3Frame(id, 0, h.form().content(text, h.wide), h.version)
}

// replace writes a text frame again with another text, in the form it
// has: its letters, the zero at its end, and for a number or a date what
// tagLike keeps.
func (h id3Hand) replace(f id3Frame, field tagField, text string) id3Frame {
	form := h.form()
	data, plain := f.content(h.version)
	if was, ok := id3FormOf(data); ok && plain {
		form = was
	}
	if values := id3Text(data, h.version); len(values) > 0 {
		text = tagLike(field, values[0], text)
	}
	return newID3Frame(f.id, f.raw[8], form.content(text, h.wide), h.version)
}

// comment writes a comment frame: the letters, a language, which is not
// known, a description, which is empty, and the text.
func (h id3Hand) comment(text string) id3Frame {
	form := h.form()
	data := form.content(text, h.wide)
	if data[0] != form.coding {
		form = h.wide
	}
	empty := id3Form{coding: form.coding, big: form.big, ended: true}.content("", h.wide)
	out := append([]byte{data[0]}, "XXX"...)
	return newID3Frame("COMM", 0, append(append(out, empty[1:]...), data[1:]...), h.version)
}

// fromOld gives the values of the old tag at the end of a file as frames,
// for a tag at its start that has none of them. Many programs read the
// old tag only in a file that says nothing at its start: once a frame is
// written there, they would no longer find the rest.
func (h id3Hand) fromOld(tag []byte, frames []id3Frame) []id3Frame {
	for _, f := range frames {
		if slices.Contains(id3Mirrors, f.id) {
			return nil
		}
	}
	var out []id3Frame
	add := func(id, text string) {
		if text != "" {
			out = append(out, h.text(id, text))
		}
	}
	add("TIT2", id3v1Text(tag, 3, 33))
	add("TPE1", id3v1Text(tag, 33, 63))
	add("TALB", id3v1Text(tag, 63, 93))
	if year := yearOf(id3v1Text(tag, 93, 97)); h.version == 4 {
		add("TDRC", year)
	} else {
		add("TYER", year)
	}
	if text := id3v1Text(tag, 97, 127); text != "" {
		out = append(out, h.comment(text))
	}
	if tag[125] == 0 && tag[126] != 0 {
		add("TRCK", strconv.Itoa(int(tag[126])))
	}
	if genre := int(tag[127]); genre < len(id3Genres) {
		add("TCON", id3Genres[genre])
	}
	return out
}

// id3Edit makes the change that writes tags into an MP3 file. The tag at
// its start keeps its version, its flags and its frames, each where it
// is: a frame that set speaks of is written again in its place and in its
// form, and one that the tag lacks follows the last. The padding takes
// what room is left, and with enough of it the sound stays where it is.
// A file without such a tag gets one of version 2.3, which every player
// reads. The old tag at the end of the file, where there is one, is kept
// in step.
func id3Edit(file io.ReaderAt, size int64, set map[tagField]string) (tagEdit, error) {
	var (
		edit            tagEdit
		body            []byte
		version         = byte(3)
		revision, flags byte
	)
	start := make([]byte, 10)
	n, _ := file.ReadAt(start, 0)
	switch start = start[:n]; {
	case n == 10 && string(start[:3]) == "ID3":
		version, revision, flags = start[3], start[4], start[5]
		length, ok := synchsafe(start[6:10])
		if !ok {
			return edit, errTagDamaged
		}
		// What cannot be written again as it is, is not written at all.
		switch edit.old = 10 + length; {
		case version != 3 && version != 4:
			return edit, errTagForm("ID3 version 2." + strconv.Itoa(int(version)))
		case version == 4 && flags&0x80 != 0:
			return edit, errTagForm("ID3 version 2.4, unsynchronised")
		case flags&0x40 != 0:
			return edit, errTagForm("ID3 with an extended header")
		case version == 4 && flags&0x10 != 0:
			return edit, errTagForm("ID3 version 2.4 with a footer")
		case edit.old > size:
			return edit, errTagDamaged
		case edit.old > maxTagHead:
			return edit, errTagForm("a tag of more than 64 MB")
		}
		body = make([]byte, length)
		if _, err := file.ReadAt(body, 10); err != nil {
			return edit, errTagDamaged
		}
		if flags&0x80 != 0 {
			body = resync(body)
		}
	case n < 2 || start[0] != 0xFF || start[1]&0xE0 != 0xE0:
		return edit, errTagForm("no MP3 sound at the start")
	}

	var frames []id3Frame
	whole := &pieces{src: bytes.NewReader(body), size: int64(len(body))}
	for pos := int64(0); pos+10 <= int64(len(body)) && body[pos] != 0; {
		id := string(body[pos : pos+4])
		if strings.Trim(id, "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789") != "" {
			return edit, errTagDamaged
		}
		length := int64(binary.BigEndian.Uint32(body[pos+4:]))
		if version == 4 {
			length = id3v24Size(whole, pos+10, int64(len(body)), body[pos+4:pos+8])
		}
		end := pos + 10 + length
		if end > int64(len(body)) {
			return edit, errTagDamaged
		}
		frames = append(frames, id3Frame{id, body[pos:end]})
		pos = end
	}
	var old []byte // the tag at the end of the file
	if size >= edit.old+128 {
		tail := make([]byte, 128)
		if _, err := file.ReadAt(tail, size-128); err == nil && string(tail[:3]) == "TAG" {
			old = tail
		}
	}

	hand := id3HandOf(frames, version)
	adds := false
	for _, value := range set {
		adds = adds || value != ""
	}
	if adds && old != nil {
		frames = append(frames, hand.fromOld(old, frames)...)
	}
	for _, field := range tagWriteOrder {
		value, written := set[field]
		if !written {
			continue
		}
		kept, seen := frames[:0], map[string]bool{}
		for _, f := range frames {
			switch of := id3Fields[f.id]; {
			case of == tagReleased && field == tagYear && value == "":
				// the year is read from it where no other frame has one
			case of != field:
				kept = append(kept, f)
			case value == "" || seen[f.id]:
				// taken away: the tag, or a second frame of a name that a tag has once
			default:
				seen[f.id] = true
				text := value
				if year := yearOf(value); f.id == "TYER" && year != "" {
					text = year // four digits
				}
				kept = append(kept, hand.replace(f, field, text))
			}
		}
		if frames = kept; value == "" || len(seen) > 0 {
			continue
		}
		id := id3Names[field]
		if field == tagYear {
			if id = "TDRC"; version == 3 {
				id = "TYER"
				if year := yearOf(value); year != "" {
					value = year
				}
			}
		}
		frames = append(frames, hand.text(id, value))
	}

	var packed []byte
	for _, f := range frames {
		packed = append(packed, f.raw...)
	}
	if flags&0x80 != 0 {
		packed = unsync(packed)
	}
	if len(packed) > 0 || edit.old > 0 {
		padding := int64(id3Padding)
		if total := int64(10 + len(packed)); total <= edit.old {
			padding = edit.old - total
		}
		length := int64(len(packed)) + padding
		if length >= 1<<28 {
			return edit, errTagForm("a tag of more than 256 MB")
		}
		head := append([]byte("ID3"), version, revision, flags, byte(length>>21)&0x7F, byte(length>>14)&0x7F, byte(length>>7)&0x7F, byte(length)&0x7F)
		edit.head = append(append(head, packed...), make([]byte, padding)...)
	}
	if old != nil {
		if now := id3v1Set(old, set); !bytes.Equal(now, old) {
			edit.tail = now
		}
	}
	return edit, nil
}

// unsync writes a tag so that nothing in it looks like the start of
// sound: a zero follows each 0xFF that could be taken for one, and each
// that a zero follows already. resync takes them out again.
func unsync(b []byte) []byte {
	out := make([]byte, 0, len(b)+len(b)/64+1)
	for i, c := range b {
		if out = append(out, c); c == 0xFF && (i+1 == len(b) || b[i+1] >= 0xE0 || b[i+1] == 0) {
			out = append(out, 0)
		}
	}
	return out
}

// id3v1Set returns the old tag of 128 bytes at the end of an MP3 with the
// values of set, so that it does not say otherwise than the new one. It
// has room for 30 letters of western Europe a text, and none for a
// composer, a disc or the beats a minute.
func id3v1Set(tail []byte, set map[tagField]string) []byte {
	out := bytes.Clone(tail)
	put := func(field tagField, from, to int) {
		value, written := set[field]
		if !written {
			return
		}
		if field == tagYear {
			if year := yearOf(value); year != "" {
				value = year
			}
		}
		part := out[from:to]
		clear(part)
		i := 0
		for _, r := range value {
			if i == len(part) {
				break
			}
			if part[i] = '?'; r <= 0xFF {
				part[i] = byte(r)
			}
			i++
		}
	}
	put(tagTitle, 3, 33)
	put(tagArtist, 33, 63)
	put(tagAlbum, 63, 93)
	put(tagYear, 93, 97)
	if value, written := set[tagTrack]; written && out[125] == 0 { // the form that has a track, in the last byte of the comment
		if n, _ := partOf(value); n <= 0xFF {
			out[126] = byte(n)
		}
	}
	if value, written := set[tagGenre]; written {
		out[127] = 0xFF // none
		for i, name := range id3Genres {
			if i < 0xFF && strings.EqualFold(name, value) {
				out[127] = byte(i)
			}
		}
	}
	return out
}
