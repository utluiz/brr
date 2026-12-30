package core

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf16"
)

// The files in testdata/audio are a tenth of a second of silence, tagged
// by other programs: ffmpeg 9.0 (-metadata; MP3 with -id3v2_version 3 and
// 4, M4A as AAC and ALAC, with and without -movflags +faststart, FLAC) and
// LAME 4.0 (--id3v2-utf16, --id3v2-latin1, --id3v1-only, --add-id3v2).
// The values below are the ones given to those programs; ffprobe reads
// the same ones back.
func TestTagsWrittenByOtherPrograms(t *testing.T) {
	whole := AudioTags{Title: "Für Elise / Live", Artist: "AC/DC", Album: "Привет, мир", AlbumArtist: "Various Artists",
		Composer: "Ludwig van Beethoven", Genre: "Hard Rock", Year: "2019", Track: 3, Tracks: 12, Disc: 1, Discs: 2}
	for name, want := range map[string]AudioTags{
		"ffmpeg-v23.mp3": {Title: "Für Elise / Live", Artist: "AC/DC", Album: "Привет, мир", AlbumArtist: "Various Artists",
			Composer: "Ludwig van Beethoven", Genre: "Hard Rock", Year: "2019", Track: 3, Tracks: 12, Disc: 1, Discs: 2},
		"ffmpeg-v24.mp3":   {Title: "夜に駆ける", Artist: "YOASOBI", Album: "THE BOOK", Genre: "J-Pop", Year: "2021", Track: 7},
		"ffmpeg-cover.mp3": {Title: "With a cover", Artist: "Someone", Track: 1},
		"lame-utf16.mp3": {Title: "Déjà Vu", Artist: "Beyoncé", Album: "B'Day", AlbumArtist: "Beyoncé", Genre: "R&B", Year: "2006",
			Track: 2, Tracks: 11, Disc: 1},
		"lame-latin1.mp3":       {Title: "Café del Mar", Artist: "Energy 52", Album: "Café del Mar", Genre: "Trance", Year: "1993", Track: 1},
		"lame-v1.mp3":           {Title: "So What", Artist: "Miles Davis", Album: "Kind of Blue", Genre: "Jazz", Year: "1959", Track: 1},
		"lame-both.mp3":         {Title: "Both tags", Artist: "Both", Genre: "Rock", Track: 5},
		"no-tags.mp3":           {},
		"ffmpeg-aac.m4a":        whole,
		"ffmpeg-faststart.m4a":  {Title: "夜に駆ける", Artist: "YOASOBI", Album: "THE BOOK", Genre: "J-Pop", Year: "2021", Track: 7},
		"ffmpeg-alac-cover.m4a": {Title: "With a cover", Artist: "Someone", Track: 1},
		"no-tags.m4a":           {},
		"ffmpeg.flac":           whole,
		"ffmpeg-cover.flac":     {Title: "With a cover", Artist: "Someone", Track: 1, Tracks: 9},
		"no-tags.flac":          {},
	} {
		got := readAudioTags(filepath.Join("testdata", "audio", name))
		if got.err != nil || *got != want {
			t.Errorf("%s:\n got %+v\nwant %+v", name, *got, want)
		}
	}
	if got := readAudioTags(filepath.Join("testdata", "audio", "missing.mp3")); got.err == nil || !got.empty() {
		t.Errorf("a file that is not there: %+v", got)
	}
}

// frame builds a frame of a tag, as version 2.2, 2.3 or 2.4 writes it.
func frame(version int, id string, flags byte, content []byte) []byte {
	out := []byte(id)
	switch version {
	case 2:
		out = append(out, byte(len(content)>>16), byte(len(content)>>8), byte(len(content)))
	case 3:
		out = binary.BigEndian.AppendUint32(out, uint32(len(content)))
		out = append(out, 0, flags)
	case 4:
		out = append(out, sevenBits(len(content))...)
		out = append(out, 0, flags)
	}
	return append(out, content...)
}

func sevenBits(n int) []byte {
	return []byte{byte(n >> 21 & 0x7F), byte(n >> 14 & 0x7F), byte(n >> 7 & 0x7F), byte(n & 0x7F)}
}

// tag puts frames into a tag, followed by something that is not a tag.
func tag(version int, flags byte, frames ...[]byte) []byte {
	body := bytes.Join(frames, nil)
	out := append([]byte{'I', 'D', '3', byte(version), 0, flags}, sevenBits(len(body))...)
	return append(append(out, body...), 0xFF, 0xFB, 0x90, 0x64, 0, 0, 0, 0)
}

func plain(text string) []byte    { return append([]byte{0}, text...) }
func utf8Text(text string) []byte { return append([]byte{3}, text...) }

func wide(encoding byte, order binary.AppendByteOrder, mark bool, text string) []byte {
	out := []byte{encoding}
	units := utf16.Encode([]rune(text))
	if mark {
		units = append([]uint16{0xFEFF}, units...)
	}
	for _, unit := range units {
		out = order.AppendUint16(out, unit)
	}
	return out
}

func unsynced(b []byte) []byte { return bytes.ReplaceAll(b, []byte{0xFF}, []byte{0xFF, 0}) }

func read(data []byte) AudioTags {
	return readTags(&pieces{src: bytes.NewReader(data), size: int64(len(data))}, true)
}

func TestID3Versions(t *testing.T) {
	long := strings.Repeat("long ", 40) // 200 bytes: the two ways to write a size differ from 128 on
	for _, c := range []struct {
		name string
		data []byte
		want AudioTags
	}{
		{"version 2.2", tag(2, 0, frame(2, "TT2", 0, plain("Title")), frame(2, "TP1", 0, plain("Artist")), frame(2, "TAL", 0, plain("Album")),
			frame(2, "PIC", 0, make([]byte, 500)), frame(2, "TRK", 0, plain("4/9")), frame(2, "TYE", 0, plain("1999")), frame(2, "TCO", 0, plain("(17)"))),
			AudioTags{Title: "Title", Artist: "Artist", Album: "Album", Genre: "Rock", Year: "1999", Track: 4, Tracks: 9}},
		{"version 2.3, the whole tag unsynchronised", func() []byte {
			body := bytes.Join([][]byte{frame(3, "TIT2", 0, wide(1, binary.LittleEndian, true, "Ünïcode")), frame(3, "TPE1", 0, plain("\xff\xff"))}, nil)
			body = unsynced(body)
			return append(append([]byte{'I', 'D', '3', 3, 0, 0x80}, sevenBits(len(body))...), body...)
		}(), AudioTags{Title: "Ünïcode", Artist: "ÿÿ"}},
		{"version 2.3, extended header and a grouped frame", tag(3, 0x40, []byte{0, 0, 0, 6, 0, 0, 0, 0, 0, 0},
			frame(3, "TIT2", 0x20, append([]byte{7}, plain("Grouped")...)), frame(3, "TPE1", 0x80, []byte{0, 0, 0, 9, 1, 2, 3}), frame(3, "TALB", 0, plain("Album\x00junk"))),
			AudioTags{Title: "Grouped", Album: "Album"}},
		{"version 2.4, several values", tag(4, 0, frame(4, "TPE1", 0, utf8Text("One\x00Two")), frame(4, "TCON", 0, utf8Text("17\x00Live\x0032")),
			frame(4, "TDRC", 0, utf8Text("2004-10-31T12:00")), frame(4, "TPOS", 0, utf8Text("2"))),
			AudioTags{Artist: "One, Two", Genre: "Rock, Live, Classical", Year: "2004", Disc: 2}},
		{"version 2.4, a frame unsynchronised with its size given twice", tag(4, 0,
			frame(4, "TIT2", 0x03, append(sevenBits(18), unsynced(wide(1, binary.LittleEndian, true, "Marked"))...)),
			frame(4, "TPE1", 0, wide(2, binary.BigEndian, false, "Big end first")), frame(4, "TALB", 0, wide(1, binary.BigEndian, true, "Marked big"))),
			AudioTags{Title: "Marked", Artist: "Big end first", Album: "Marked big"}},
		{"version 2.4, sizes as the standard has them", tag(4, 0, frame(4, "TIT2", 0, utf8Text(long)), frame(4, "TPE1", 0, utf8Text("After"))),
			AudioTags{Title: strings.TrimSpace(long), Artist: "After"}},
		{"version 2.4, sizes as plain numbers", tag(4, 0, frame(3, "TIT2", 0, utf8Text(long)), frame(3, "TPE1", 0, utf8Text("After"))),
			AudioTags{Title: strings.TrimSpace(long), Artist: "After"}},
		{"only a release date, and text that is not what it says", tag(4, 0, frame(4, "TDRL", 0, utf8Text("2011-03")), frame(4, "TIT2", 0, utf8Text("Caf\xe9"))),
			AudioTags{Title: "Café", Year: "2011"}},
		{"line breaks and no number", tag(3, 0, frame(3, "TIT2", 0, plain(" Two\r\nlines ")), frame(3, "TRCK", 0, plain("A1")), frame(3, "TYER", 0, plain("n/a"))),
			AudioTags{Title: "Two  lines"}},
		{"not a tag", []byte("ID3 is not always a tag, and this is too short to be one"), AudioTags{}},
		{"a version from the future", tag(5, 0, frame(4, "TIT2", 0, utf8Text("Title"))), AudioTags{}},
	} {
		if got := read(c.data); got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestGenreNames(t *testing.T) {
	for text, want := range map[string]string{
		"Rock": "Rock", "17": "Rock", "(17)": "Rock", "(17)Hard Rock": "Hard Rock", "(17)(18)": "Rock", "0": "Blues", "191": "Psybient",
		"192": "192", "(255)": "(255)", "(RX)": "Remix", "(CR)": "Cover", "((Brackets)": "(Brackets)", "()": "()", "+17": "+17", "(Live": "(Live",
	} {
		if got := genreName(text); got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
	if len(id3Genres) != 192 {
		t.Errorf("%d genres, want 192", len(id3Genres))
	}
}

// counted says how much of a file was read.
type counted struct {
	src   io.ReaderAt
	bytes int
	reads int
}

func (c *counted) ReadAt(p []byte, off int64) (int, error) {
	n, err := c.src.ReadAt(p, off)
	c.bytes += n
	c.reads++
	return n, err
}

func TestAPictureInATagIsNotRead(t *testing.T) {
	// The picture comes first, and is far larger than what is read in one go.
	picture := make([]byte, 3<<20)
	for _, version := range []int{3, 4} {
		data := tag(version, 0, frame(version, "APIC", 0, picture), frame(version, "TIT2", 0, plain("After the picture")),
			frame(version, "APIC", 0, picture), frame(version, "TPE1", 0, plain("After two")))
		src := &counted{src: bytes.NewReader(data)}
		got := readMP3Tags(&pieces{src: src, size: int64(len(data))})
		if got.Title != "After the picture" || got.Artist != "After two" {
			t.Errorf("version 2.%d: %+v", version, got)
		}
		if src.bytes > 4*pieceSize || src.reads > 4 {
			t.Errorf("version 2.%d: read %d bytes of %d, in %d reads", version, src.bytes, len(data), src.reads)
		}
	}

	// A song with ordinary tags takes one read. One with only the old
	// kind of tag, at its end, takes two, however long it is.
	for name, reads := range map[string]int{"ffmpeg-v23.mp3": 1, "lame-v1.mp3": 2} {
		data, err := os.ReadFile(filepath.Join("testdata", "audio", name))
		if err != nil {
			t.Fatal(err)
		}
		data = append(make([]byte, 5<<20), data...) // five megabytes of sound before it
		if name == "ffmpeg-v23.mp3" {
			data = append(data[5<<20:], data[:5<<20]...) // or after it
		}
		src := &counted{src: bytes.NewReader(data)}
		got := readMP3Tags(&pieces{src: src, size: int64(len(data))})
		if got.Title == "" || src.reads != reads || src.bytes > pieceSize+128 {
			t.Errorf("%s: %q, %d reads and %d bytes, want %d reads", name, got.Title, src.reads, src.bytes, reads)
		}
	}
}

// A tag that is cut short or damaged gives fewer values, never a crash.
func TestDamagedTags(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join("testdata", "audio", "*"))
	samples := [][]byte{
		tag(2, 0, frame(2, "TT2", 0, plain("Title")), frame(2, "TRK", 0, plain("4/9"))),
		tag(3, 0x40, []byte{0, 0, 0, 6, 0, 0, 0, 0, 0, 0}, frame(3, "TIT2", 0x20, append([]byte{7}, plain("Grouped")...))),
		tag(4, 0x80, frame(4, "TIT2", 0x43, append([]byte{1, 0, 0, 0, 18}, unsynced(wide(1, binary.LittleEndian, true, "Marked"))...))),
	}
	for _, name := range files {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		samples = append(samples, data)
	}
	if len(samples) < 18 {
		t.Fatalf("only %d samples", len(samples))
	}
	for _, data := range samples {
		for cut := 0; cut <= len(data); cut++ {
			read(data[:cut])
		}
		for at := 0; at < min(len(data), 200); at++ {
			for _, b := range []byte{0x00, 0x7F, 0x80, 0xFF} {
				damaged := bytes.Clone(data)
				damaged[at] = b
				read(damaged)
			}
		}
	}
}

func TestAudioTokens(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"ffmpeg-v23.mp3", "ffmpeg-v24.mp3", "lame-v1.mp3", "no-tags.mp3"} {
		data, err := os.ReadFile(filepath.Join("testdata", "audio", name))
		if err != nil {
			t.Fatal(err)
		}
		must(t, os.WriteFile(filepath.Join(dir, name), data, 0o644))
	}
	must(t, os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("ID3 not a song"), 0o644))
	must(t, os.Mkdir(filepath.Join(dir, "folder.mp3"), 0o755))

	names := func(chain *Chain, in Input) string {
		var got []string
		plan := chain.Preview(in)
		for _, item := range plan.Items {
			got = append(got, item.To)
			for _, issue := range item.Issues {
				got = append(got, "("+issue.Message+")")
			}
		}
		return strings.Join(got, " | ")
	}
	scan := func() Input {
		in, ps := Scan(context.Background(), ScanOptions{In: []string{dir}})
		if len(ps) > 0 || len(in.Files) != 6 {
			t.Fatalf("scan: %d files, %v", len(in.Files), ps)
		}
		return in
	}

	// Files are listed by name: ffmpeg-v23, ffmpeg-v24, folder.mp3, lame-v1, no-tags, notes.txt.
	chain := mustCompile(t, actions(`  - {type: template, text: "{audio.track:2} {audio.artist|Unknown} - {audio.title|Untitled}"}`))
	in := scan()
	chain.Prepare(context.Background(), &in)
	want := "03 AC_DC - Für Elise _ Live.mp3 | 07 YOASOBI - 夜に駆ける.mp3 |  Unknown - Untitled | 01 Miles Davis - So What.mp3 |  Unknown - Untitled.mp3 |  Unknown - Untitled.txt"
	if got := names(chain, in); got != want {
		t.Errorf("template:\n got %s\nwant %s", got, want)
	}

	// Every token, in a field of another action, with and without options.
	chain = mustCompile(t, actions(`  - {type: add_prefix, text: "{audio.album_artist:7}.{audio.album}.{audio.disc}.{audio.track}.{audio.year}.{audio.genre}.{audio.composer::6}_"}`))
	in = scan()
	in.Selected = []bool{true, false, false, false, false, true}
	chain.Prepare(context.Background(), &in)
	want = "Various.Привет, мир.1.3.2019.Hard Rock.Ludwig_ffmpeg-v23.mp3 | ffmpeg-v24.mp3 | folder.mp3 | lame-v1.mp3 | no-tags.mp3 | ......_notes.txt"
	if got := names(chain, in); got != want {
		t.Errorf("prefix:\n got %s\nwant %s", got, want)
	}
	// Only the selected song was read.
	if in.Files[0].Audio == nil || in.Files[1].Audio != nil || in.Files[3].Audio != nil || in.Files[5].Audio != nil {
		t.Errorf("read: %v %v %v %v", in.Files[0].Audio, in.Files[1].Audio, in.Files[3].Audio, in.Files[5].Audio)
	}
	// It is read once: a second Prepare keeps what the first one found.
	first := in.Files[0].Audio
	if chain.Prepare(context.Background(), &in); in.Files[0].Audio != first {
		t.Error("the tags were read again")
	}

	// A chain without such a token reads nothing, and so does one whose
	// step with the token is switched off.
	for _, lines := range []string{`  - {type: add_prefix, text: "{date}_{{audio.title}}"}`, `  - {type: add_prefix, text: "{audio.title}", enabled: false}`} {
		chain, in := mustCompile(t, actions(lines)), scan()
		if chain.Prepare(context.Background(), &in); in.Files[0].Audio != nil {
			t.Errorf("%s: the tags were read", lines)
		}
	}

	// Tokens are found in the lists of replace_list too.
	chain = mustCompile(t, actions(`  - {type: replace_list, pairs: [[ffmpeg, "{audio.artist}"]]}`))
	in = scan()
	if chain.Prepare(context.Background(), &in); in.Files[0].Audio == nil {
		t.Error("replace_list: the tags were not read")
	}

	// A preview without Prepare says so on the file, and renames nothing wrongly.
	chain = mustCompile(t, actions(`  - {type: add_prefix, text: "{audio.title} "}`))
	in = scan()
	if got := names(chain, in); !strings.HasPrefix(got, "ffmpeg-v23.mp3 | ({audio.title}: the file's tags were not read)") {
		t.Errorf("without Prepare: %s", got)
	}

	// Nor is anything read once the work was called off.
	stopped, stop := context.WithCancel(context.Background())
	stop()
	if chain.Prepare(stopped, &in); in.Files[0].Audio != nil {
		t.Error("read after the work was called off")
	}

	// A song that cannot be read is a problem of that song alone.
	if runtime.GOOS != "windows" && os.Getuid() != 0 {
		must(t, os.Chmod(filepath.Join(dir, "lame-v1.mp3"), 0))
		in = scan()
		chain.Prepare(context.Background(), &in)
		got := names(chain, in)
		if !strings.Contains(got, "lame-v1.mp3 | ({audio.title}: the file's tags cannot be read: permission denied)") || !strings.HasPrefix(got, "Für Elise _ Live ffmpeg-v23.mp3 | ") {
			t.Errorf("unreadable: %s", got)
		}
	}
}

func TestAudioTokenOptions(t *testing.T) {
	for text, code := range map[string]string{
		"{audio.title:x}": "token.option", "{audio.track:99}": "token.option", "{audio.cover}": "token.unknown", "{audio}": "token.unknown",
	} {
		_, ps := Compile(mustLoad(t, actions(`  - {type: add_prefix, text: "`+text+`"}`)))
		if len(ps) != 1 || ps[0].Code != code || ps[0].Path != "/actions/0/text" {
			t.Errorf("%s: %+v, want %s", text, ps, code)
		}
	}
	listed := 0
	for _, token := range Tokens() {
		if strings.HasPrefix(token.Name, "audio.") {
			listed++
			// What a song says in its tags, and how it plays.
			if token.Help == "" || len(token.reads) != 1 || token.reads[0] != "audio" && token.reads[0] != "sound" ||
				token.Option == "" && token.Name != "audio.bitrate" {
				t.Errorf("%+v", token)
			}
		}
	}
	if listed != 12 || Tokens()[0].Name != "name" {
		t.Errorf("%d audio tokens; the list starts with %s", listed, Tokens()[0].Name)
	}
}

// box builds a box of an M4A file, and item an entry of its list of tags.
func box(kind string, content ...[]byte) []byte {
	body := bytes.Join(content, nil)
	return append(append(binary.BigEndian.AppendUint32(nil, uint32(8+len(body))), kind...), body...)
}

func item(kind string, written uint32, value []byte) []byte {
	return box(kind, box("data", binary.BigEndian.AppendUint32(nil, written), make([]byte, 4), value))
}

// m4a builds a file the way most programs do: the sound, then the rest.
func m4a(sound int, items ...[]byte) []byte {
	return bytes.Join([][]byte{box("ftyp", []byte("M4A \x00\x00\x02\x00isomiso2")), box("free"), box("mdat", make([]byte, sound)),
		box("moov", box("mvhd", make([]byte, 100)), box("trak", make([]byte, sound/4)),
			box("udta", box("meta", make([]byte, 4), box("hdlr", make([]byte, 25)), box("ilst", items...))))}, nil)
}

func TestM4ATags(t *testing.T) {
	text := func(kind, value string) []byte { return item(kind, 1, []byte(value)) }
	items := [][]byte{text("\xa9nam", "Title"), item("\xa9ART", 2, wide(0, binary.BigEndian, false, "Wide")[1:]), text("\xa9too", "A program"),
		item("gnre", 0, []byte{0, 18}), text("\xa9gen", "Not this one"), text("\xa9day", "2004-10-31T08:00:00Z"),
		item("trkn", 0, []byte{0, 0, 0, 5, 0, 0}), item("disk", 0, []byte{0, 0, 0, 2, 0, 3}), text("aART", " Album\r\nartist "), text("\xa9wrt", "Caf\xe9")}
	want := AudioTags{Title: "Title", Artist: "Wide", Genre: "Rock", Year: "2004", Track: 5, Disc: 2, Discs: 3, AlbumArtist: "Album  artist", Composer: "Café"}

	long := binary.BigEndian.AppendUint64([]byte{0, 0, 0, 1, 'm', 'd', 'a', 't'}, 16+40)
	list := box("ilst", items...)
	toTheEnd := box("moov", box("udta", box("meta", make([]byte, 4), list)))
	copy(toTheEnd, []byte{0, 0, 0, 0})
	for name, data := range map[string][]byte{
		"as most programs write it":               m4a(100, items...),
		"a box of a long size, one to the end":    bytes.Join([][]byte{box("ftyp", make([]byte, 20)), long, make([]byte, 40), toTheEnd}, nil),
		"a list that follows meta with no gap":    bytes.Join([][]byte{box("ftyp", make([]byte, 20)), box("moov", box("udta", box("meta", list)))}, nil),
		"the tags first, as for sound on the web": bytes.Join([][]byte{box("ftyp", make([]byte, 20)), box("moov", box("udta", box("meta", make([]byte, 4), list))), box("mdat", make([]byte, 99))}, nil),
	} {
		if got := read(data); got != want {
			t.Errorf("%s:\n got %+v\nwant %+v", name, got, want)
		}
	}
	for name, data := range map[string][]byte{
		"no list":             bytes.Join([][]byte{box("ftyp", make([]byte, 20)), box("moov", box("udta", box("meta", make([]byte, 4))))}, nil),
		"a size that is off":  append(box("ftyp", make([]byte, 20)), 0, 0, 0, 4, 'm', 'o', 'o', 'v', 0, 0, 0, 0),
		"a size past the end": append(box("ftyp", make([]byte, 20)), 0, 1, 0, 0, 'm', 'o', 'o', 'v', 0, 0, 0, 0),
	} {
		if got := read(data); !got.empty() {
			t.Errorf("%s: %+v", name, got)
		}
	}

	// Five megabytes of sound and a cover of three are stepped over.
	data := m4a(5<<20, item("covr", 13, make([]byte, 3<<20)), text("\xa9nam", "After the cover"))
	src := &counted{src: bytes.NewReader(data)}
	got := readTags(&pieces{src: src, size: int64(len(data))}, false)
	if got.Title != "After the cover" || src.reads > 5 || src.bytes > 5*pieceSize {
		t.Errorf("%+v: read %d bytes of %d, in %d reads", got, src.bytes, len(data), src.reads)
	}
}

// flac builds a FLAC file from blocks of metadata: the last one is marked.
func flac(blocks ...[]byte) []byte {
	out := []byte("fLaC")
	for i, block := range blocks {
		kind := block[0]
		if i == len(blocks)-1 {
			kind |= 0x80
		}
		content := block[1:]
		out = append(append(out, kind, byte(len(content)>>16), byte(len(content)>>8), byte(len(content))), content...)
	}
	return append(out, 0xFF, 0xF8, 0, 0)
}

// comments builds the block of tags, of kind 4.
func comments(lines ...string) []byte {
	out := append(binary.LittleEndian.AppendUint32([]byte{4}, 6), "vendor"...)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(lines)))
	for _, line := range lines {
		out = append(binary.LittleEndian.AppendUint32(out, uint32(len(line))), line...)
	}
	return out
}

func TestFLACTags(t *testing.T) {
	info := make([]byte, 35) // kind 0, then 34 bytes about the sound
	lines := []string{"Title=Title", "ARTIST=One", "artist=Two", "LYRICS=" + strings.Repeat("la ", 30000), "Album Artist=Both", "album=",
		"YEAR=1999", "tracknumber=03", "TOTALTRACKS=12", "DISCNUMBER=2/3", "DISCTOTAL=9", "GENRE=17", "no equals sign", "COMPOSER=Caf\xe9"}
	want := AudioTags{Title: "Title", Artist: "One, Two", AlbumArtist: "Both", Year: "1999", Track: 3, Tracks: 12, Disc: 2, Discs: 3, Genre: "Rock", Composer: "Café"}
	old := tag(3, 0, frame(3, "TIT2", 0, plain("From the tag in front")))
	old = old[:len(old)-8] // without the sound that tag() adds

	for name, data := range map[string][]byte{
		"tags after the first block":     flac(info, comments(lines...), make([]byte, 100)),
		"tags last":                      flac(info, make([]byte, 100), comments(lines...)),
		"behind the tag of an MP3":       append(bytes.Clone(old), flac(info, comments(lines...))...),
		"more lines said than there are": flac(info, append(comments(lines...)[:11], append([]byte{99}, comments(lines...)[12:]...)...)),
	} {
		if got := read(data); got != want {
			t.Errorf("%s:\n got %+v\nwant %+v", name, got, want)
		}
	}
	for name, data := range map[string][]byte{
		"no tags":                      flac(info, make([]byte, 100)),
		"tags cut short":               flac(info, comments(lines...))[:60],
		"a line longer than the block": flac(info, append(comments("TITLE=Title")[:15], 0xFF, 0xFF, 0xFF, 0x7F)),
	} {
		if got := read(data); !got.empty() {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// With no tags of its own, the tag in front is what there is. A file
	// that is not named as a FLAC is not searched behind that tag.
	plainFLAC := append(bytes.Clone(old), flac(info)...)
	if got := read(plainFLAC); got.Title != "From the tag in front" {
		t.Errorf("only the tag in front: %+v", got)
	}
	tagged := append(bytes.Clone(old), flac(info, comments("TITLE=Inside"))...)
	if got := readTags(&pieces{src: bytes.NewReader(tagged), size: int64(len(tagged))}, false); got.Title != "From the tag in front" {
		t.Errorf("not named as a FLAC: %+v", got)
	}

	// A cover of three megabytes before the tags is stepped over.
	data := flac(info, append([]byte{6}, make([]byte, 3<<20)...), comments("TITLE=After the cover"))
	src := &counted{src: bytes.NewReader(data)}
	got := readTags(&pieces{src: src, size: int64(len(data))}, true)
	if got.Title != "After the cover" || src.reads > 2 || src.bytes > 2*pieceSize {
		t.Errorf("%+v: read %d bytes of %d, in %d reads", got, src.bytes, len(data), src.reads)
	}
}

func TestAudioTokensInEveryFormat(t *testing.T) {
	dir := t.TempDir()
	for from, to := range map[string]string{"ffmpeg-aac.m4a": "a.m4a", "ffmpeg-faststart.m4a": "b.M4B", "ffmpeg.flac": "c.flac", "lame-utf16.mp3": "d.MP3",
		"ffmpeg-cover.flac": "e.ape"} {
		data, err := os.ReadFile(filepath.Join("testdata", "audio", from))
		if err != nil {
			t.Fatal(err)
		}
		must(t, os.WriteFile(filepath.Join(dir, to), data, 0o644))
	}
	chain := mustCompile(t, actions(`  - {type: template, text: "{audio.track:2} {audio.artist|Unknown} - {audio.title|Untitled}"}`))
	in, _ := Scan(context.Background(), ScanOptions{In: []string{dir}})
	chain.Prepare(context.Background(), &in)
	var got []string
	plan := chain.Preview(in)
	for _, item := range plan.Items {
		got = append(got, item.To)
	}
	// A kind of file that is not read, here .ape, has no tags.
	want := "03 AC_DC - Für Elise _ Live.m4a | 07 YOASOBI - 夜に駆ける.M4B | 03 AC_DC - Für Elise _ Live.flac | 02 Beyoncé - Déjà Vu.MP3 |  Unknown - Untitled.ape"
	if strings.Join(got, " | ") != want {
		t.Errorf("\n got %s\nwant %s", strings.Join(got, " | "), want)
	}
}

// An M4A goes by other names: .m4r is a ringtone, .m4p a song sold with a
// lock on it, and .mp4 the same kind of file, with or without pictures.
func TestM4AUnderOtherNames(t *testing.T) {
	dir := t.TempDir()
	data := m4a(100, item("\xa9nam", 1, []byte("Title")), item("\xa9ART", 1, []byte("Artist")), item("trkn", 0, []byte{0, 0, 0, 5, 0, 0}))
	for _, name := range []string{"a.mp4", "b.M4R", "c.m4p"} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	chain := mustCompile(t, actions(`  - {type: template, text: "{name} {audio.track:2} {audio.artist|Unknown} - {audio.title|Untitled}"}`))
	in, _ := Scan(context.Background(), ScanOptions{In: []string{dir}})
	chain.Prepare(context.Background(), &in)
	var got []string
	plan := chain.Preview(in)
	for _, item := range plan.Items {
		got = append(got, item.To)
	}
	want := "a 05 Artist - Title.mp4 | b 05 Artist - Title.M4R | c 05 Artist - Title.m4p"
	if strings.Join(got, " | ") != want {
		t.Errorf("\n got %s\nwant %s", strings.Join(got, " | "), want)
	}
}
