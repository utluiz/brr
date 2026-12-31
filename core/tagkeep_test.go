package core

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A write changes the tag it is asked to change and nothing else: not the
// other tags, not the way the file holds them. The tests here read that
// way from the bytes of the file, without the reader that the rest of the
// tests trust.

// frameShape is a frame of the tag at the start of an MP3.
type frameShape struct {
	ID             string
	Status, Format byte
	Data           string
}

// mp3Shape is how an MP3 holds its tags.
type mp3Shape struct {
	version, revision, flags byte // of the tag at the start; version 0 where there is none
	frames                   []frameShape
	old                      []byte // the tag of 128 bytes at the end, nil where there is none
}

func mp3ShapeOf(t *testing.T, name string, data []byte) mp3Shape {
	t.Helper()
	var shape mp3Shape
	if n := len(data); n >= 128 && string(data[n-128:n-125]) == "TAG" {
		shape.old = data[n-128:]
	}
	if len(data) < 10 || string(data[:3]) != "ID3" {
		return shape
	}
	shape.version, shape.revision, shape.flags = data[3], data[4], data[5]
	size, _ := synchsafe(data[6:10])
	body := data[10 : 10+size]
	if shape.flags&0x80 != 0 {
		body = resync(body)
	}
	for len(body) >= 10 && body[0] != 0 {
		n := int(binary.BigEndian.Uint32(body[4:8]))
		if shape.version == 4 {
			n = int(body[4])<<21 | int(body[5])<<14 | int(body[6])<<7 | int(body[7])
		}
		shape.frames = append(shape.frames, frameShape{string(body[:4]), body[8], body[9], string(body[10 : 10+n])})
		body = body[10+n:]
	}
	if len(bytes.Trim(body, "\x00")) != 0 {
		t.Errorf("%s: what follows the frames of the tag is not empty", name)
	}
	return shape
}

// said lists the frames, each as its name and what it holds.
func (s mp3Shape) said() []string {
	var out []string
	for _, f := range s.frames {
		line := fmt.Sprintf("%s %q", f.ID, f.Data)
		if f.Status != 0 || f.Format != 0 {
			line += fmt.Sprintf(" flags %02x%02x", f.Status, f.Format)
		}
		out = append(out, line)
	}
	return out
}

// ended reports whether a zero ends the text of a frame.
func (f frameShape) ended() bool {
	if n := len(f.Data); f.Data[0] == 1 || f.Data[0] == 2 {
		return n >= 3 && f.Data[n-1] == 0 && f.Data[n-2] == 0
	}
	return len(f.Data) >= 2 && f.Data[len(f.Data)-1] == 0
}

// flacShape is how a FLAC file holds its tags.
type flacShape struct {
	kinds  []byte   // the blocks before the sound, in their order
	others []string // those that are neither the tags nor padding
	vendor string
	lines  []string
}

func flacShapeOf(data []byte) flacShape {
	var shape flacShape
	for pos := 4; ; {
		last, kind := data[pos]&0x80 != 0, data[pos]&0x7F
		n := int(data[pos+1])<<16 | int(data[pos+2])<<8 | int(data[pos+3])
		body := data[pos+4 : pos+4+n]
		switch shape.kinds = append(shape.kinds, kind); kind {
		case 1:
		case 4:
			length := int(binary.LittleEndian.Uint32(body))
			shape.vendor, body = string(body[4:4+length]), body[4+length:]
			count := int(binary.LittleEndian.Uint32(body))
			for body = body[4:]; count > 0; count-- {
				length := int(binary.LittleEndian.Uint32(body))
				shape.lines, body = append(shape.lines, string(body[4:4+length])), body[4+length:]
			}
		default:
			shape.others = append(shape.others, string(body))
		}
		if pos += 4 + n; last {
			return shape
		}
	}
}

// The names under which files hold each tag, and those that ffprobe
// gives them.
var (
	frameNames = map[string][]string{
		"audio.title": {"TIT2"}, "audio.artist": {"TPE1"}, "audio.album": {"TALB"}, "audio.album_artist": {"TPE2"}, "audio.composer": {"TCOM"},
		"audio.genre": {"TCON"}, "audio.year": {"TYER", "TDRC"}, "audio.track": {"TRCK"}, "audio.disc": {"TPOS"}, "audio.bpm": {"TBPM"},
	}
	lineNames = map[string][]string{
		"audio.title": {"TITLE"}, "audio.artist": {"ARTIST"}, "audio.album": {"ALBUM"},
		"audio.album_artist": {"ALBUMARTIST", "ALBUM ARTIST", "ALBUM_ARTIST"}, "audio.composer": {"COMPOSER"}, "audio.genre": {"GENRE"},
		"audio.year": {"DATE", "YEAR"}, "audio.track": {"TRACKNUMBER", "TRACKTOTAL", "TOTALTRACKS"},
		"audio.disc": {"DISCNUMBER", "DISCTOTAL", "TOTALDISCS"}, "audio.bpm": {"BPM", "TEMPO"},
	}
	probeNames = map[string][]string{
		"audio.title": {"title"}, "audio.artist": {"artist"}, "audio.album": {"album"}, "audio.album_artist": {"album_artist"},
		"audio.composer": {"composer"}, "audio.genre": {"genre"}, "audio.year": {"date"}, "audio.track": {"track", "tracktotal", "totaltracks"},
		"audio.disc": {"disc", "disctotal", "totaldiscs"}, "audio.bpm": {"tbpm", "bpm"},
	}
	tagFieldNames = []string{"audio.title", "audio.artist", "audio.album", "audio.album_artist", "audio.composer", "audio.genre", "audio.year",
		"audio.track", "audio.disc", "audio.bpm"}
)

// lineName is the name of a line of tags, in capitals.
func lineName(line string) string {
	name, _, _ := strings.Cut(line, "=")
	return strings.ToUpper(name)
}

// probed gives the tags that ffprobe reads from a file, their names in
// small letters. ffprobe is empty where there is none.
func probed(t *testing.T, ffprobe, path string) map[string]string {
	t.Helper()
	if ffprobe == "" {
		return nil
	}
	out, err := exec.Command(ffprobe, "-v", "error", "-show_entries", "format_tags", "-of", "json", path).Output()
	if err != nil {
		t.Fatalf("%s: ffprobe: %v", filepath.Base(path), err)
	}
	var said struct {
		Format struct {
			Tags map[string]string `json:"tags"`
		} `json:"format"`
	}
	must(t, json.Unmarshal(out, &said))
	got := map[string]string{}
	for key, value := range said.Format.Tags {
		got[strings.ToLower(key)] = value
	}
	return got
}

// oneTag writes one tag into the file as a run does, with the value made
// fit first, and returns what the file holds then.
func oneTag(t *testing.T, path, field, text string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	must(t, err)
	tags, id, total := tagsOf(path, data), tagWriteFields[field], 0
	switch id {
	case tagTrack:
		total = tags.Tracks
	case tagDisc:
		total = tags.Discs
	}
	to, err := tagValue(id, text, total)
	must(t, err)
	must(t, writeTags(path, []TagChange{{Field: field, From: tags.value(id), To: to}}, filepath.Join(t.TempDir(), "undo")))
	data, err = os.ReadFile(path)
	must(t, err)
	return data
}

// One tag at a time is written into every FLAC and MP3 of testdata/audio.
// Each time, this reader and ffprobe give every other tag as they did,
// and the file holds its tags as it did: the same version and flags, the
// other frames and lines the very bytes they were and where they were,
// and the one that is written in the place and in the form of the one it
// replaces. The old value written back gives the frames and lines that
// the file came with. The part of ffprobe is left out where there is none.
func TestOneTagIsWrittenAndTheRestIsKept(t *testing.T) {
	values := map[string]string{"audio.title": "Nocturne à deux", "audio.artist": "Someone Else", "audio.album": "Another Album",
		"audio.album_artist": "Several", "audio.composer": "Clara Schumann", "audio.genre": "Polka", "audio.year": "1987", "audio.track": "4",
		"audio.disc": "3", "audio.bpm": "99"}
	ffprobe, _ := exec.LookPath("ffprobe")
	for _, name := range writableSongs(t) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			source := filepath.Join("testdata", "audio", name)
			original, err := os.ReadFile(source)
			must(t, err)
			before, heard := tagsOf(name, original), probed(t, ffprobe, source)
			for _, field := range tagFieldNames {
				id, path := tagWriteFields[field], filepath.Join(t.TempDir(), name)
				must(t, os.WriteFile(path, original, 0o644))
				written := oneTag(t, path, field, values[field])
				after := tagsOf(name, written)
				for _, other := range tagFieldNames {
					was, now := before.value(tagWriteFields[other]), after.value(tagWriteFields[other])
					if other != field && was != now {
						t.Errorf("%s: %s was %q and is %q", field, other, was, now)
					}
				}
				if got := after.value(id); !strings.HasPrefix(got, values[field]) || got == before.value(id) {
					t.Errorf("%s: reads %q", field, got)
				}
				if !bytes.Equal(soundPart(name, written), soundPart(name, original)) {
					t.Errorf("%s: the sound is not what it was", field)
				}
				if heard != nil {
					now := probed(t, ffprobe, path)
					for key := range now {
						if _, had := heard[key]; !had && !slices.Contains(probeNames[field], key) {
							t.Errorf("%s: ffprobe reads a new %s: %q", field, key, now[key])
						}
					}
					for key, was := range heard {
						if !slices.Contains(probeNames[field], key) && now[key] != was {
							t.Errorf("%s: ffprobe read %s as %q and reads %q", field, key, was, now[key])
						}
					}
					if !slices.ContainsFunc(probeNames[field], func(key string) bool { return now[key] != heard[key] }) {
						t.Errorf("%s: ffprobe reads what it read before: %v", field, now)
					}
				}
				if strings.HasSuffix(name, ".flac") {
					keptInFLAC(t, field, flacShapeOf(original), flacShapeOf(written))
				} else {
					keptInMP3(t, field, mp3ShapeOf(t, name, original), mp3ShapeOf(t, name, written))
				}

				// The old value again: the frames and the lines the file came with.
				if before.value(id) == "" {
					continue
				}
				back := oneTag(t, path, field, before.value(id))
				if strings.HasSuffix(name, ".flac") {
					was, now := flacShapeOf(original), flacShapeOf(back)
					if !slices.Equal(was.lines, now.lines) {
						t.Errorf("%s written back:\n got %q\nwant %q", field, now.lines, was.lines)
					}
					continue
				}
				was, now := mp3ShapeOf(t, name, original), mp3ShapeOf(t, name, back)
				held := slices.IndexFunc(was.frames, func(f frameShape) bool { return slices.Contains(frameNames[field], f.ID) })
				if held < 0 || field == "audio.bpm" && strings.Contains(was.frames[held].Data, ".") {
					continue // the value came from the old tag at the end, or is a rounded one
				}
				if !slices.Equal(was.frames, now.frames) {
					t.Errorf("%s written back:\n got %q\nwant %q", field, now.said(), was.said())
				}
			}
		})
	}
}

// keptInMP3 checks what a write of one tag left of the way an MP3 holds
// its tags.
func keptInMP3(t *testing.T, field string, was, now mp3Shape) {
	t.Helper()
	names := frameNames[field]
	own := func(f frameShape) bool { return slices.Contains(names, f.ID) }
	rest := func(frames []frameShape) []frameShape {
		return slices.DeleteFunc(slices.Clone(frames), own)
	}
	if (was.old == nil) != (now.old == nil) {
		t.Errorf("%s: the old tag at the end: %d bytes, were %d", field, len(now.old), len(was.old))
	}
	if was.version == 0 {
		// A new tag: of version 2.3, and with what the old one at the end says.
		if now.version != 3 || now.revision != 0 || now.flags != 0 {
			t.Errorf("%s: the new tag is of version 2.%d.%d with flags %02x", field, now.version, now.revision, now.flags)
		}
		if was.old == nil && len(now.frames) != 1 {
			t.Errorf("%s: the new tag holds %q", field, now.said())
		}
		return
	}
	if now.version != was.version || now.revision != was.revision || now.flags != was.flags {
		t.Errorf("%s: the tag is of version 2.%d.%d with flags %02x, was 2.%d.%d with %02x", field,
			now.version, now.revision, now.flags, was.version, was.revision, was.flags)
	}
	if !slices.Equal(rest(was.frames), rest(now.frames)) {
		t.Errorf("%s: the other frames:\n got %q\nwant %q", field, now.said(), was.said())
	}
	at, to := slices.IndexFunc(was.frames, own), slices.IndexFunc(now.frames, own)
	switch {
	case to < 0:
		t.Errorf("%s: no frame for it: %q", field, now.said())
	case at < 0:
		if to != len(now.frames)-1 {
			t.Errorf("%s: the new frame is not the last: %q", field, now.said())
		}
	default:
		old, fresh := was.frames[at], now.frames[to]
		if to != at || fresh.ID != old.ID || fresh.Status != old.Status || fresh.Data[0] != old.Data[0] || fresh.ended() != old.ended() {
			t.Errorf("%s: frame %d was %s %q and frame %d is %s %q", field, at, old.ID, old.Data, to, fresh.ID, fresh.Data)
		}
	}
}

// keptInFLAC checks what a write of one tag left of the way a FLAC file
// holds its tags.
func keptInFLAC(t *testing.T, field string, was, now flacShape) {
	t.Helper()
	names := lineNames[field]
	own := func(line string) bool { return slices.Contains(names, lineName(line)) }
	rest := func(lines []string) []string { return slices.DeleteFunc(slices.Clone(lines), own) }
	padding := func(kind byte) bool { return kind == 1 }
	if got, want := slices.DeleteFunc(slices.Clone(now.kinds), padding), slices.DeleteFunc(slices.Clone(was.kinds), padding); !slices.Equal(got, want) {
		t.Errorf("%s: the blocks are %v, were %v", field, now.kinds, was.kinds)
	}
	if slices.Contains(was.kinds, 1) && !slices.Equal(now.kinds, was.kinds) {
		t.Errorf("%s: the blocks with their padding are %v, were %v", field, now.kinds, was.kinds)
	}
	if !slices.Equal(now.others, was.others) || now.vendor != was.vendor {
		t.Errorf("%s: a block that holds no tags changed, or the name of the program: %q", field, now.vendor)
	}
	if !slices.Equal(rest(was.lines), rest(now.lines)) {
		t.Errorf("%s: the other lines:\n got %q\nwant %q", field, now.lines, was.lines)
	}
	at, to := slices.IndexFunc(was.lines, own), slices.IndexFunc(now.lines, own)
	switch name := func(line string) string { name, _, _ := strings.Cut(line, "="); return name }; {
	case to < 0:
		t.Errorf("%s: no line for it: %q", field, now.lines)
	case at < 0:
		if to != len(now.lines)-1 {
			t.Errorf("%s: the new line is not the last: %q", field, now.lines)
		}
	case to != at || name(now.lines[to]) != name(was.lines[at]):
		t.Errorf("%s: line %d was %q and line %d is %q", field, at, was.lines[at], to, now.lines[to])
	case field == "audio.track" || field == "audio.disc":
		// 3/12 in one line stays one line
		if strings.Contains(now.lines[to], "/") != strings.Contains(was.lines[at], "/") {
			t.Errorf("%s: line %d was %q and is %q", field, at, was.lines[at], now.lines[to])
		}
	}
}

// id3Song makes an MP3 with a tag of these frames at its start, a little
// sound, and after it what tail holds.
func id3Song(version, flags byte, tail string, frames ...frameShape) []byte {
	var body []byte
	for _, f := range frames {
		body = append(body, newID3Frame(f.ID, f.Status, []byte(f.Data), version).raw...)
		body[len(body)-len(f.Data)-1] = f.Format
	}
	if flags&0x80 != 0 {
		body = unsync(body)
	}
	n := len(body)
	out := append([]byte("ID3"), version, 0, flags, byte(n>>21)&0x7F, byte(n>>14)&0x7F, byte(n>>7)&0x7F, byte(n)&0x7F)
	return append(append(append(out, body...), 0xFF, 0xFB, 0x90, 0x00, 1, 2, 3, 4), tail...)
}

// endTag makes the tag of 128 bytes that ends an MP3.
func endTag(title, artist, album, year, comment string, track, genre byte) string {
	tag := make([]byte, 128)
	copy(tag, "TAG")
	copy(tag[3:33], title)
	copy(tag[33:63], artist)
	copy(tag[63:93], album)
	copy(tag[93:97], year)
	copy(tag[97:125], comment)
	tag[126], tag[127] = track, genre
	return string(tag)
}

// The forms that the files of testdata/audio do not have. A frame keeps
// the letters it is written in, the order of their bytes and the zero at
// its end; one that has to hold more letters than its own can write
// takes those of the rest of the tag. Frames that say the same under two
// names are both written, a second one of the same name goes, and the
// day a recording came out stays. A tag that was written so that nothing
// in it looks like sound is written so again.
func TestTheFormOfAnMP3TagIsKept(t *testing.T) {
	text := func(id, data string) frameShape { return frameShape{ID: id, Data: data} }
	for _, c := range []struct {
		name    string
		song    []byte
		changes []TagChange
		flags   byte
		want    []string
		old     string // what the old tag at the end holds then
	}{
		{name: "UTF-16 with the big end first, and flags of a frame",
			song: id3Song(3, 0, "", frameShape{"TPE1", 0x40, 0, "\x01\xfe\xff\x00A\x00B"}, text("TIT2", "\x00Old\x00"), text("TXXX", "\x00a\x00b")),
			changes: []TagChange{{Field: "audio.artist", To: "CD"}, {Field: "audio.title", To: "夜"}, {Field: "audio.album", To: "New"},
				{Field: "audio.genre", To: "夜"}},
			want: []string{`TPE1 "\x01\xfe\xff\x00C\x00D" flags 4000`, `TIT2 "\x01\xfe\xffY\x1c\x00\x00"`, `TXXX "\x00a\x00b"`, `TALB "\x00New"`,
				`TCON "\x01\xfe\xffY\x1c"`}},
		{name: "UTF-16 without a mark, in version 2.4",
			song:    id3Song(4, 0, "", text("TIT2", "\x02\x00O\x00l\x00d\x00\x00"), text("TPE1", "\x00Old")),
			changes: []TagChange{{Field: "audio.title", To: "New"}, {Field: "audio.artist", To: "夜"}, {Field: "audio.composer", To: "Bach"}},
			want:    []string{`TIT2 "\x02\x00N\x00e\x00w\x00\x00"`, `TPE1 "\x02Y\x1c"`, `TCOM "\x00Bach\x00"`}},
		{name: "a tag in UTF-8 only gets a new frame in UTF-8, ended as the others are",
			song:    id3Song(4, 0, "", text("TIT2", "\x03Old\x00"), text("TALB", "\x03Album\x00")),
			changes: []TagChange{{Field: "audio.genre", To: "Rock"}},
			want:    []string{`TIT2 "\x03Old\x00"`, `TALB "\x03Album\x00"`, `TCON "\x03Rock\x00"`}},
		{name: "a year under two names, and the day of the release",
			song: id3Song(4, 0, "", text("TYER", "\x002019"), text("TDRL", "\x002019-05-17"), text("TDRC", "\x002019-05-17T10:00"),
				text("TDRC", "\x002018")),
			changes: []TagChange{{Field: "audio.year", To: "2021"}},
			want:    []string{`TYER "\x002021"`, `TDRL "\x002019-05-17"`, `TDRC "\x002021-05-17T10:00"`}},
		{name: "the year taken away",
			song:    id3Song(4, 0, "", text("TYER", "\x002019"), text("TDRL", "\x002019-05-17"), text("TIT2", "\x00Old"), text("TDRC", "\x002019")),
			changes: []TagChange{{Field: "audio.year", To: ""}},
			want:    []string{`TIT2 "\x00Old"`}},
		{name: "a second frame of the same name",
			song:    id3Song(3, 0, "", text("TIT2", "\x00One"), text("TPE1", "\x00Artist"), text("TIT2", "\x00Two")),
			changes: []TagChange{{Field: "audio.title", To: "Three"}},
			want:    []string{`TIT2 "\x00Three"`, `TPE1 "\x00Artist"`}},
		{name: "numbers as wide as they were",
			song:    id3Song(3, 0, "", text("TRCK", "\x00007/012"), text("TPOS", "\x0001")),
			changes: []TagChange{{Field: "audio.track", To: "8/12"}, {Field: "audio.disc", To: "2/3"}},
			want:    []string{`TRCK "\x00008/012"`, `TPOS "\x0002/3"`}},
		{name: "a tag in which nothing looks like sound",
			song: id3Song(3, 0x80, "", text("TIT2", "\x00Old"), text("PRIV", "x\x00\xff\xe0\xff\x00\xff"), text("TPE1", "\x00\xff\xfe")),
			changes: []TagChange{{Field: "audio.title", To: "A title that is a good deal longer than the one before"},
				{Field: "audio.album", To: "ÿþ"}},
			flags: 0x80,
			want: []string{`TIT2 "\x00A title that is a good deal longer than the one before"`, `PRIV "x\x00\xff\xe0\xff\x00\xff"`, `TPE1 "\x00\xff\xfe"`,
				`TALB "\x00\xff\xfe"`}},
		{name: "an old tag at the end and nothing of it at the start",
			song:    id3Song(4, 0, endTag("Old title", "Old artist", "Old album", "1999", "A comment", 7, 8), text("TPE2", "\x03Various\x00")),
			changes: []TagChange{{Field: "audio.title", To: "New title"}, {Field: "audio.bpm", To: "120"}},
			want: []string{`TPE2 "\x03Various\x00"`, `TIT2 "\x03New title\x00"`, `TPE1 "\x03Old artist\x00"`, `TALB "\x03Old album\x00"`,
				`TDRC "\x031999\x00"`, `COMM "\x03XXX\x00A comment\x00"`, `TRCK "\x037\x00"`, `TCON "\x03Jazz\x00"`, `TBPM "\x03120\x00"`},
			old: endTag("New title", "Old artist", "Old album", "1999", "A comment", 7, 8)},
		{name: "an old tag at the end and a tag at the start that says the same",
			song:    id3Song(3, 0, endTag("Old title", "An artist", "", "", "", 0, 255), text("TIT2", "\x00Old title")),
			changes: []TagChange{{Field: "audio.album", To: "New album"}},
			want:    []string{`TIT2 "\x00Old title"`, `TALB "\x00New album"`},
			old:     endTag("Old title", "An artist", "New album", "", "", 0, 255)},
	} {
		dir := t.TempDir()
		path := filepath.Join(dir, "song.mp3")
		must(t, os.WriteFile(path, c.song, 0o644))
		if err := writeTags(path, c.changes, filepath.Join(dir, "undo")); err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		written, err := os.ReadFile(path)
		must(t, err)
		shape := mp3ShapeOf(t, c.name, written)
		if got := shape.said(); !slices.Equal(got, c.want) || shape.flags != c.flags || shape.version != c.song[3] {
			t.Errorf("%s: version 2.%d, flags %02x\n got %s\nwant %s", c.name, shape.version, shape.flags, strings.Join(got, "\n      "), strings.Join(c.want, "\n      "))
		}
		if string(shape.old) != c.old {
			t.Errorf("%s: the old tag at the end is %q", c.name, shape.old)
		}
		if !bytes.Equal(soundPart("song.mp3", written), soundPart("song.mp3", c.song)) {
			t.Errorf("%s: the sound is not what it was", c.name)
		}
		// What is written is read back, and a tag that was not, as before.
		tags, were := tagsOf("song.mp3", written), tagsOf("song.mp3", c.song)
		set := map[tagField]string{}
		for _, change := range c.changes {
			id := tagWriteFields[change.Field]
			if set[id] = change.To; tags.value(id) != change.To {
				t.Errorf("%s: %s reads %q", c.name, change.Field, tags.value(id))
			}
		}
		for _, field := range tagFieldNames {
			id := tagWriteFields[field]
			if _, written := set[id]; !written && tags.value(id) != were.value(id) {
				t.Errorf("%s: %s read %q and reads %q", c.name, field, were.value(id), tags.value(id))
			}
		}
	}

	// A tag taken away from a file that has the old tag only leaves it with that one.
	dir := t.TempDir()
	path := filepath.Join(dir, "old.mp3")
	song := append([]byte{0xFF, 0xFB, 0x90, 0, 1, 2, 3}, endTag("Old title", "Old artist", "", "", "", 0, 255)...)
	must(t, os.WriteFile(path, song, 0o644))
	must(t, writeTags(path, []TagChange{{Field: "audio.title", To: ""}}, filepath.Join(dir, "undo")))
	written, err := os.ReadFile(path)
	must(t, err)
	if tags := tagsOf("old.mp3", written); len(written) != len(song) || tags.Title != "" || tags.Artist != "Old artist" {
		t.Errorf("a title taken from an old tag: %d bytes, were %d: %+v", len(written), len(song), tags)
	}
}

// flacSong makes a FLAC file of these blocks, each a kind and what it
// holds, and a little sound.
func flacSong(blocks ...string) []byte {
	out := []byte("fLaC")
	for i, block := range blocks {
		kind, n := block[0], len(block)-1
		if i == len(blocks)-1 {
			kind |= 0x80
		}
		out = append(append(out, kind, byte(n>>16), byte(n>>8), byte(n)), block[1:]...)
	}
	return append(out, 0xFF, 0xF8, 1, 2, 3, 4)
}

// flacLines makes the block of tags of a FLAC file.
func flacLines(vendor string, lines ...string) string {
	out := binary.LittleEndian.AppendUint32([]byte{4}, uint32(len(vendor)))
	out = binary.LittleEndian.AppendUint32(append(out, vendor...), uint32(len(lines)))
	for _, line := range lines {
		out = append(binary.LittleEndian.AppendUint32(out, uint32(len(line))), line...)
	}
	return string(out)
}

// The forms that the files of testdata/audio do not have: names of lines
// in any case and spelling, a tag under two names, several lines of one
// name, how many tracks there are under either name, numbers with zeros
// before them, and padding that is not the last block.
func TestTheFormOfFLACTagsIsKept(t *testing.T) {
	info, picture := "\x00"+strings.Repeat("i", 34), "\x06"+strings.Repeat("p", 50)
	for _, c := range []struct {
		name    string
		song    []byte
		changes []TagChange
		kinds   []byte
		want    []string
	}{
		{name: "names as they are spelled, and padding in the middle",
			song: flacSong(info, "\x01"+strings.Repeat("\x00", 200), flacLines("someone 1.0", "Title=Old", "ARTIST=One", "unknown=kept", "artist=Two",
				"album artist=Old", "ALBUMARTIST=Old", "Year=1999", "DATE=1999-02-03", "TRACKNUMBER=03", "TOTALTRACKS=12", "TRACKTOTAL=12",
				"discnumber=1/2", "Tempo=120"), picture),
			changes: []TagChange{{Field: "audio.title", To: "New"}, {Field: "audio.artist", To: "Three"}, {Field: "audio.album_artist", To: "Several"},
				{Field: "audio.year", To: "2021"}, {Field: "audio.track", To: "4/14"}, {Field: "audio.disc", To: "2/2"}, {Field: "audio.bpm", To: "99"},
				{Field: "audio.genre", To: "Rock"}},
			kinds: []byte{0, 1, 4, 6},
			want: []string{"Title=New", "ARTIST=Three", "unknown=kept", "album artist=Several", "ALBUMARTIST=Several", "Year=2021", "DATE=2021-02-03",
				"TRACKNUMBER=04", "TOTALTRACKS=14", "TRACKTOTAL=14", "discnumber=2/2", "Tempo=99", "GENRE=Rock"}},
		{name: "how many tracks there are, where the file did not say",
			song:    flacSong(info, flacLines("someone 1.0", "TRACKNUMBER=3", "TITLE=Old")),
			changes: []TagChange{{Field: "audio.track", To: "4/12"}, {Field: "audio.disc", To: "1/2"}},
			kinds:   []byte{0, 4, 1},
			want:    []string{"TRACKNUMBER=4", "TRACKTOTAL=12", "TITLE=Old", "DISCNUMBER=1", "DISCTOTAL=2"}},
		{name: "tags taken away",
			song: flacSong(info, flacLines("someone 1.0", "TRACKNUMBER=3", "TOTALTRACKS=12", "TITLE=Old", "date=1999", "YEAR=1999"),
				"\x01"+strings.Repeat("\x00", 20)),
			changes: []TagChange{{Field: "audio.track", To: ""}, {Field: "audio.year", To: ""}},
			kinds:   []byte{0, 4, 1},
			want:    []string{"TITLE=Old"}},
		{name: "a file without a block of tags",
			song:    flacSong(info, picture),
			changes: []TagChange{{Field: "audio.title", To: "New"}},
			kinds:   []byte{0, 4, 6, 1},
			want:    []string{"TITLE=New"}},
	} {
		dir := t.TempDir()
		path := filepath.Join(dir, "song.flac")
		must(t, os.WriteFile(path, c.song, 0o644))
		if err := writeTags(path, c.changes, filepath.Join(dir, "undo")); err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		written, err := os.ReadFile(path)
		must(t, err)
		was, shape := flacShapeOf(c.song), flacShapeOf(written)
		if !slices.Equal(shape.lines, c.want) || !slices.Equal(shape.kinds, c.kinds) {
			t.Errorf("%s: blocks %v\n got %q\nwant %q", c.name, shape.kinds, shape.lines, c.want)
		}
		if !slices.Equal(shape.others, was.others) || was.vendor != "" && shape.vendor != was.vendor {
			t.Errorf("%s: a block that holds no tags changed, or the name of the program: %q", c.name, shape.vendor)
		}
		if !bytes.Equal(soundPart("song.flac", written), soundPart("song.flac", c.song)) {
			t.Errorf("%s: the sound is not what it was", c.name)
		}
		tags := tagsOf("song.flac", written)
		for _, change := range c.changes {
			if got := tags.value(tagWriteFields[change.Field]); got != change.To {
				t.Errorf("%s: %s reads %q", c.name, change.Field, got)
			}
		}
	}
	// A tag taken away from a file that has no tags changes nothing.
	dir := t.TempDir()
	path, song := filepath.Join(dir, "plain.flac"), flacSong(info, picture)
	must(t, os.WriteFile(path, song, 0o644))
	must(t, writeTags(path, []TagChange{{Field: "audio.title", To: ""}}, filepath.Join(dir, "undo")))
	if written, _ := os.ReadFile(path); !bytes.Equal(written, song) {
		t.Errorf("a tag taken from a FLAC file without tags: %d bytes, were %d", len(written), len(song))
	}
}
