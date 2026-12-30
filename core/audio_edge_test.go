package core

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
)

// Tags that are damaged, odd or unfinished: each of these went wrong once.

// zeros is a file that starts with head and goes on in zeros: a large file
// that takes no room.
type zeros struct {
	head  []byte
	reads int
}

func (z *zeros) ReadAt(p []byte, off int64) (int, error) {
	z.reads++
	clear(p)
	if off < int64(len(z.head)) {
		copy(p, z.head[off:])
	}
	return len(p), nil
}

// A download that is not finished starts as a FLAC and goes on in zeros.
func TestAFLACOfZerosIsNotReadWhole(t *testing.T) {
	for name, head := range map[string][]byte{
		"zeros after the mark":   []byte("fLaC"),
		"a block of empty lines": []byte("fLaC\x04\xff\xff\xff\x00\x00\x00\x00\xff\xff\xff\xff"),
	} {
		src := &zeros{head: head}
		readTags(&pieces{src: src, size: 1 << 30}, true)
		if src.reads > 4 {
			t.Errorf("%s: %d reads of a file of 1 GB, want a few", name, src.reads)
		}
	}
}

func TestTagsThatRepeatOrCannotBeRead(t *testing.T) {
	info := make([]byte, 35)
	for _, c := range []struct {
		name      string
		got, want any
	}{
		{"the same value under two spellings of a key", read(flac(info, comments("ALBUMARTIST=Pink Floyd", "ALBUM ARTIST=Pink Floyd"))).AlbumArtist, "Pink Floyd"},
		{"a date that is none, then a year", read(flac(info, comments("DATE=unknown", "YEAR=1999"))).Year, "1999"},
		{"a track that is no number, then one", read(flac(info, comments("TRACKNUMBER=A1", "TRACKNUMBER=3"))).Track, 3},
		{"a track too large for a number", read(tag(3, 0, frame(3, "TIT2", 0, plain("T")), frame(3, "TRCK", 0, plain("99999999999999999999")))).Track, 0},
		{"line separators in a title", read(tag(4, 0, frame(4, "TIT2", 0, utf8Text("a\u2028b\u2029c")))).Title, "a b c"},
	} {
		if c.got != c.want {
			t.Errorf("%s: got %#v, want %#v", c.name, c.got, c.want)
		}
	}
}

// Old programs wrote the sizes of version 2.4 as plain numbers. A zero at
// the place the seven-bit reading points to is not the padding.
func TestPlainSizesWithAZeroInside(t *testing.T) {
	words := append([]byte{2, 'e', 'n', 'g', 0, 0}, wide(2, binary.BigEndian, false, strings.Repeat("la ", 50))[1:]...)
	got := read(tag(4, 0, frame(3, "USLT", 0, words), frame(3, "TIT2", 0, utf8Text("After the words"))))
	if got.Title != "After the words" {
		t.Errorf("the title after a long frame: %q", got.Title)
	}
	// Sizes as the standard has them still read the same.
	got = read(tag(4, 0, frame(4, "USLT", 0, words), frame(4, "TIT2", 0, utf8Text("After the words"))))
	if got.Title != "After the words" {
		t.Errorf("the same with seven-bit sizes: %q", got.Title)
	}
}

// A tag in front of a FLAC may end in a footer, which its size leaves out.
func TestATagWithAFooterBeforeAFLAC(t *testing.T) {
	body := frame(4, "TIT2", 0, utf8Text("From the tag in front"))
	front := append([]byte{'I', 'D', '3', 4, 0, 0x10}, sevenBits(len(body))...)
	front = append(front, body...)
	front = append(front, append([]byte{'3', 'D', 'I', 4, 0, 0x10}, sevenBits(len(body))...)...)
	got := read(append(front, flac(make([]byte, 35), comments("TITLE=Inside the FLAC", "ARTIST=Inside"))...))
	if got.Title != "Inside the FLAC" || got.Artist != "Inside" {
		t.Errorf("got %q by %q, want the FLAC's own tags", got.Title, got.Artist)
	}
}

// A tag can hold any text, and its values go into names. Each of these
// stopped a rename on Windows, hid the file or stayed in its name unseen.
func TestTagValuesFitAName(t *testing.T) {
	for value, want := range map[string]string{
		"AC/DC":                                          "AC_DC",
		`Who? What: "Why" <a|b> C:\x *`:                  `Who_ What_ _Why_ _a_b_ C__x _`,
		"tab\there\x00\x1f\x7f\u0085end":                 "tab_here____end",
		"zero\u200b width\u200c \u200dmarks\u2060\ufeff": "zero width marks",
		"\u200eleft\u200f \u202aa\u202bb\u202cc\u202dd\u202e \u2066e\u2067f\u2068g\u2069": "left abcd efg",
		".hidden":                "hidden",
		"...And Justice for All": "And Justice for All",
		"R.E.M.":                 "R.E.M",
		"Wait. . ":               "Wait",
		"夜に駆ける\u3000.":           "夜に駆ける",
		"\u202e.gpj\u202c.":      "gpj",
		"...":                    "",
		"Mr. Blue Sky":           "Mr. Blue Sky",
		"Привет, мир… 夜に駆ける": "Привет, мир… 夜に駆ける",
	} {
		if got := nameSafe(value); got != want {
			t.Errorf("%q: got %q, want %q", value, got, want)
		}
	}

	// From the tag to the name, under the rules of Windows.
	tags := read(tag(4, 0, frame(4, "TIT2", 0, utf8Text("\u200f.What's Going On?: \"Live\" <1/2>*")), frame(4, "TPE1", 0, utf8Text("\u200bAC\\DC.")),
		frame(4, "TALB", 0, utf8Text("...")), frame(4, "TCON", 0, utf8Text("Hello. World"))))
	in := Input{Files: []FileEntry{{Dir: "/d", Name: "a.mp3", Contents: Contents{Audio: &tags}}}, Rules: NameRules{Windows: true}}
	for text, want := range map[string]string{
		"{audio.title}": "What's Going On__ _Live_ _1_2__.mp3",
		// A value of nothing but dots is no value.
		"{audio.artist} - {audio.album|No album}": "AC_DC - No album.mp3",
		// The part to keep counts what is seen, and a cut leaves no dot or space at an end.
		"{audio.artist:3}{audio.genre:6}{audio.genre:5:}": "AC_HelloWorld.mp3",
	} {
		plan := mustCompile(t, actions(`  - {type: template, text: "`+text+`"}`)).Preview(in)
		if got := plan.Items[0]; got.To != want || len(got.Issues) != 0 {
			t.Errorf("%s: got %q, want %q; %v", text, got.To, want, got.Issues)
		}
	}
}

// oldTag builds the tag of version 1 that ends a file: fields of a fixed
// length, filled up with zeros.
func oldTag(title, artist, album, year string, track, genre byte) []byte {
	out := []byte("TAG")
	field := func(text string, length int) {
		out = append(append(out, text...), make([]byte, length-len(text))...)
	}
	field(title, 30)
	field(artist, 30)
	field(album, 30)
	field(year, 4)
	field("", 29) // a comment, and the zero that says a track follows
	return append(out, track, genre)
}

// Many a song has both kinds of tag, and the one at its start is not
// always the fuller one.
func TestTheOldTagFillsWhatTheNewOneLeftOut(t *testing.T) {
	old := oldTag("Old title", "Old artist", "Old album", "1987", 4, 17)
	long := "A title longer than the thirty letters the old tag has room for"
	data := append(tag(4, 0, frame(4, "TIT2", 0, utf8Text(long)), frame(4, "TPE2", 0, utf8Text("Album artist")), frame(4, "TPOS", 0, utf8Text("1/2"))), old...)
	want := AudioTags{Title: long, AlbumArtist: "Album artist", Disc: 1, Discs: 2, Artist: "Old artist", Album: "Old album", Year: "1987", Track: 4, Genre: "Rock"}
	if got := read(data); got != want {
		t.Errorf("both tags:\n got %+v\nwant %+v", got, want)
	}

	// The old tag is one more read, at the other end of the file. A song
	// whose new tag has all that the old one could give is not read there.
	full := tag(3, 0, frame(3, "TIT2", 0, plain("Title")), frame(3, "TPE1", 0, plain("Artist")), frame(3, "TALB", 0, plain("Album")),
		frame(3, "TYER", 0, plain("2001")), frame(3, "TRCK", 0, plain("2")), frame(3, "TCON", 0, plain("Jazz")))
	data = append(append(full, make([]byte, 2*pieceSize)...), old...)
	src := &counted{src: bytes.NewReader(data)}
	got := readMP3Tags(&pieces{src: src, size: int64(len(data))})
	want = AudioTags{Title: "Title", Artist: "Artist", Album: "Album", Year: "2001", Track: 2, Genre: "Jazz"}
	if got != want || src.reads != 1 {
		t.Errorf("a full new tag, in %d reads:\n got %+v\nwant %+v", src.reads, got, want)
	}
}
