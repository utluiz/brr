package core

import (
	"bytes"
	"encoding/binary"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// More files in testdata/audio, each a tenth of a second of silence
// written by another program:
//   - ffmpeg 9.0.2, with -metadata for every tag: ffmpeg.ogg (-c:a vorbis
//     -strict -2, two channels), ffmpeg.opus (-c:a libopus -b:a 16k),
//     ffmpeg.oga (-c:a flac), ffmpeg.wav (-c:a pcm_s16le), ffmpeg-rf64.wav
//     (the same with -rf64 always), ffmpeg.aiff (-c:a pcm_s16be
//     -write_id3v2 1), ffmpeg.wma (-c:a wmav2), ffmpeg-bpm.mp3 (-c:a
//     libmp3lame -b:a 8k), ffmpeg-bpm.m4a (-c:a aac), ffmpeg-bpm.flac
//     (-c:a flac -metadata_header_padding 0) and, without tags,
//     ffmpeg-ima4.aifc (-c:a adpcm_ima_qt). The beats a minute went in as
//     BPM=128, as TBPM=128 for the AIFF and TBPM=127.6 for the MP3, as
//     tmpo=128 for the M4A and as WM/BeatsPerMinute=128 for the WMA, which
//     also got WM/Year=2019.
//   - LAME 4.0, without tags, from 44100 samples a second in two channels:
//     lame-vbr.mp3 (-V 5), lame-cbr.mp3 (-b 64 -m m), lame-plain.mp3 (-t
//     -b 128).
//   - afconvert 2.0 of macOS 27.2, without tags: afconvert.wav (-f WAVE
//     -d LEI16), afconvert.aiff (-f AIFF -d BEI16), afconvert.aifc (-f
//     AIFC -d ulaw), afconvert.m4a (-f m4af -d aac).
//
// The values below are the ones given to those programs. ffprobe reads
// the same ones back, but for the beats a minute of the M4A, which it does
// not show: the file has them as the number 128 in its item tmpo.
func TestTagsOfMoreFormats(t *testing.T) {
	whole := AudioTags{Title: "Für Elise / Live", Artist: "AC/DC", Album: "Привет, мир", AlbumArtist: "Various Artists",
		Composer: "Ludwig van Beethoven", Genre: "Hard Rock", Year: "2019", Track: 3, Tracks: 12, Disc: 1, Discs: 2, BPM: 128}
	other := AudioTags{Title: "夜に駆ける", Artist: "YOASOBI", Album: "THE BOOK", Genre: "J-Pop", Year: "2021", Track: 7, BPM: 128}
	for name, want := range map[string]AudioTags{
		"ffmpeg.ogg": whole, "ffmpeg.opus": whole, "ffmpeg.oga": whole, "ffmpeg.aiff": whole, "ffmpeg.wma": whole,
		// ffmpeg has no place in a WAV file for the other values.
		"ffmpeg.wav":      {Title: "Für Elise / Live", Artist: "AC/DC", Album: "Привет, мир", Genre: "Hard Rock", Year: "2019", Track: 3, Tracks: 12},
		"ffmpeg-rf64.wav": {Title: "夜に駆ける", Artist: "YOASOBI", Album: "THE BOOK", Genre: "J-Pop", Year: "2021", Track: 7},
		"ffmpeg-bpm.mp3":  other, "ffmpeg-bpm.m4a": other, "ffmpeg-bpm.flac": other,
		"ffmpeg-ima4.aifc": {}, "lame-vbr.mp3": {}, "lame-cbr.mp3": {}, "lame-plain.mp3": {},
		"afconvert.wav": {}, "afconvert.aiff": {}, "afconvert.aifc": {}, "afconvert.m4a": {},
	} {
		got := readAudioTags(filepath.Join("testdata", "audio", name))
		if got.err != nil || *got != want {
			t.Errorf("%s:\n got %+v\nwant %+v", name, *got, want)
		}
	}
}

// The names that say a file may hold tags, and how long it plays.
func TestSoundAndTagsByName(t *testing.T) {
	for name, want := range map[string]bool{
		"a.ogg": true, "a.OGA": true, "a.opus": true, "a.wav": true, "a.aif": true, "a.AIFF": true, "a.aifc": true, "a.wma": true,
		"a.mp3": true, "a.flac": true, "a.m4a": true, "a.mp4": true,
		"a.wave": false, "a.ogv": false, "a.wmv": false, "a.aac": false, "ogg": false, "a.ogg.txt": false,
	} {
		if hasAudioTags(name) != want || hasSoundData(name) != want {
			t.Errorf("%s: tags %v and sound %v, want %v", name, hasAudioTags(name), hasSoundData(name), want)
		}
	}
}

// oggPages cuts the packets of a stream into pages. Every packet starts a
// page, and each page takes as many segments as per says, gone through
// over and over. The page that ends the last packet says how many samples
// the stream has played.
func oggPages(serial uint32, per []int, samples uint64, packets ...[]byte) [][]byte {
	var pages [][]byte
	for i, packet := range packets {
		var sizes []byte
		for n := len(packet); n >= 0; n -= 255 {
			sizes = append(sizes, byte(min(n, 255)))
		}
		for part := 0; len(sizes) > 0; part++ {
			count, length := min(per[len(pages)%len(per)], len(sizes)), 0
			for _, size := range sizes[:count] {
				length += int(size)
			}
			flags, played := byte(0), uint64(math.MaxUint64) // no packet ends in the page
			if part > 0 {
				flags |= 1
			}
			if i == 0 {
				flags |= 2
			}
			if count == len(sizes) {
				played = 0
				if i == len(packets)-1 {
					flags, played = flags|4, samples
				}
			}
			page := binary.LittleEndian.AppendUint64(append([]byte("OggS\x00"), flags), played)
			page = binary.LittleEndian.AppendUint32(binary.LittleEndian.AppendUint32(page, serial), uint32(len(pages)))
			page = append(page, 0, 0, 0, 0, byte(count)) // a checksum, which is not looked at
			pages = append(pages, append(append(page, sizes[:count]...), packet[:length]...))
			sizes, packet = sizes[count:], packet[length:]
		}
	}
	return pages
}

// oggVorbis and oggOpus build the first packet of a stream, and oggLinesOf
// its packet of tags.
func oggVorbis(rate uint32) []byte {
	head := binary.LittleEndian.AppendUint32(append([]byte("\x01vorbis\x00\x00\x00\x00"), 2), rate)
	return append(head, make([]byte, 14)...)
}

func oggOpus(skip uint16) []byte {
	head := binary.LittleEndian.AppendUint16([]byte("OpusHead\x01\x02"), skip)
	return append(head, 0x44, 0xAC, 0, 0, 0, 0, 0)
}

func oggLinesOf(mark string, lines ...string) []byte {
	return append([]byte(mark), comments(lines...)[1:]...)
}

func TestOggTags(t *testing.T) {
	lines := []string{"title=Title", "ARTIST=One", "artist=Two", "ALBUM=" + strings.Repeat("Long ", 80), "LYRICS=" + strings.Repeat("la ", 30000),
		"TRACKNUMBER=3/12", "DISCNUMBER=2", "DISCTOTAL=3", "DATE=1999-05-17", "GENRE=17", "BPM=127.6", "COMPOSER=Caf\xe9", "no equals sign", ""}
	want := AudioTags{Title: "Title", Artist: "One, Two", Album: strings.TrimSpace(strings.Repeat("Long ", 80)), Track: 3, Tracks: 12, Disc: 2, Discs: 3,
		Year: "1999", Genre: "Rock", BPM: 128, Composer: "Café"}
	vorbis, sound := oggLinesOf("\x03vorbis", lines...), make([]byte, 300)
	film := oggPages(7, []int{255}, 0, []byte("\x80theora and what it says of its pictures"), []byte("\x81theora"), make([]byte, 5000))
	mixed := oggPages(9, []int{3}, 4410, oggVorbis(44100), vorbis, sound)
	for name, data := range map[string][]byte{
		"Vorbis, pages filled up":      bytes.Join(oggPages(9, []int{255}, 4410, oggVorbis(44100), vorbis, sound), nil),
		"Vorbis, a page for a segment": bytes.Join(oggPages(9, []int{1}, 4410, oggVorbis(44100), vorbis, sound), nil),
		"Vorbis, pages of many sizes":  bytes.Join(oggPages(9, []int{2, 7, 1, 30}, 4410, oggVorbis(44100), vorbis, sound), nil),
		"Opus":                         bytes.Join(oggPages(9, []int{4}, 4800, oggOpus(312), oggLinesOf("OpusTags", lines...), sound), nil),
		// The pages of the pictures come first and between those of the sound.
		"the sound of a film": bytes.Join(append([][]byte{film[0], mixed[0], film[1], mixed[1], film[2]}, append(mixed[2:], film[3:]...)...), nil),
	} {
		if got := read(data); got != want {
			t.Errorf("%s:\n got %+v\nwant %+v", name, got, want)
		}
	}
	whole := bytes.Join(oggPages(9, []int{255}, 4410, oggVorbis(44100), vorbis, sound), nil)
	for name, data := range map[string][]byte{
		"a second packet that is not the tags": bytes.Join(oggPages(9, []int{255}, 4410, oggVorbis(44100), oggLinesOf("\x05vorbis", lines...), sound), nil),
		"the tags of another kind of stream":   bytes.Join(oggPages(9, []int{255}, 4410, oggVorbis(44100), oggLinesOf("OpusTags", lines...), sound), nil),
		"only the first page":                  bytes.Join(oggPages(9, []int{255}, 4410, oggVorbis(44100)), nil),
		"pictures without sound":               bytes.Join(film, nil),
		"pages of another version":             bytes.ReplaceAll(whole, []byte("OggS\x00"), []byte("OggS\x01")),
		"a second page that goes on":           bytes.Replace(whole, []byte("OggS\x00\x00"), []byte("OggS\x00\x01"), 1),
	} {
		if got := read(data); !got.empty() {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// Tags that are cut short give the lines that are whole.
	if got := read(whole[:500]); got.Title != "Title" || got.Artist != "One, Two" || got.Album != "" {
		t.Errorf("cut short: %+v", got)
	}
}

// A cover picture is one line of the tags, and fills many pages. It is
// stepped over where the pages are of one size, as programs write them:
// filled up, or of some sixteen segments each.
func TestAPictureInOggTagsIsNotRead(t *testing.T) {
	picture := "METADATA_BLOCK_PICTURE=" + strings.Repeat("A", 4<<20)
	want := AudioTags{Title: "Before the picture", Artist: "After the picture"}
	for _, c := range []struct {
		name  string
		per   []int
		reads int // of the tags; the length takes one more, at the end of the file
	}{
		{"pages filled up", []int{255}, 3},
		{"pages of sixteen segments", []int{16}, 3},
		// Pages of other sizes are gone through: the picture is read, a
		// piece at a time, and not kept.
		{"pages of two sizes", []int{90, 60}, 4<<20/pieceSize + 4},
	} {
		for _, mark := range []string{"\x03vorbis", "OpusTags"} {
			first := oggVorbis(48000)
			if mark == "OpusTags" {
				first = oggOpus(0)
			}
			tags := oggLinesOf(mark, "TITLE=Before the picture", picture, "ARTIST=After the picture")
			pages := oggPages(1, c.per, 480000, first, tags, make([]byte, 1<<20))
			data := bytes.Join(pages, nil)
			src := &counted{src: bytes.NewReader(data)}
			if got := readTags(&pieces{src: src, size: int64(len(data))}, false); got != want || src.reads > c.reads {
				t.Errorf("%s, %q: %d reads of %d bytes, want %d reads at most: %+v", c.name, mark, src.reads, len(data), c.reads, got)
			}
			// The sound is the pages that follow the tags, a megabyte and
			// the heads of its pages, and plays for ten seconds.
			sound := 0
			for i := len(pages) - 1; i == len(pages)-1 || pages[i+1][5]&1 != 0; i-- {
				sound += len(pages[i])
			}
			kbps := int(math.Round(float64(sound) * 8 / 10 / 1000))
			src = &counted{src: bytes.NewReader(data)}
			got := readSound(&pieces{src: src, size: int64(len(data))})
			if got.Duration.Seconds() != 10 || got.Bitrate != kbps || kbps < 839 || kbps > 850 || src.reads > c.reads+1 {
				t.Errorf("%s, %q: %v at %d kbps in %d reads, want 10s at %d kbps in %d reads at most", c.name, mark, got.Duration, got.Bitrate, src.reads, kbps, c.reads+1)
			}
		}
	}

	// The picture first, and a file that ends before the picture does.
	tags := oggLinesOf("\x03vorbis", picture, "TITLE=After the picture")
	data := bytes.Join(oggPages(1, []int{255}, 480000, oggVorbis(48000), tags, make([]byte, 1000)), nil)
	src := &counted{src: bytes.NewReader(data)}
	if got := readTags(&pieces{src: src, size: int64(len(data))}, false); got.Title != "After the picture" || src.reads > 3 {
		t.Errorf("the picture first: %d reads, %+v", src.reads, got)
	}
	src = &counted{src: bytes.NewReader(data[:1<<20])}
	if got := readTags(&pieces{src: src, size: 1 << 20}, false); !got.empty() || src.reads > 1 {
		t.Errorf("cut short in the picture: %d reads, %+v", src.reads, got)
	}
}

// soundChunk builds a chunk of a WAV file, or of an AIFF file with the
// other byte order. A byte fills it up after an odd size.
func soundChunk(order binary.AppendByteOrder, kind string, content ...[]byte) []byte {
	body := bytes.Join(content, nil)
	out := append(order.AppendUint32([]byte(kind), uint32(len(body))), body...)
	return append(out, make([]byte, len(body)%2)...)
}

func wavChunk(kind string, content ...[]byte) []byte {
	return soundChunk(binary.LittleEndian, kind, content...)
}

func aiffChunk(kind string, content ...[]byte) []byte {
	return soundChunk(binary.BigEndian, kind, content...)
}

// wavFile and aiffFile put chunks into a file.
func wavFile(chunks ...[]byte) []byte {
	return wavChunk("RIFF", []byte("WAVE"), bytes.Join(chunks, nil))
}

func aiffFile(chunks ...[]byte) []byte {
	return aiffChunk("FORM", []byte("AIFF"), bytes.Join(chunks, nil))
}

// wavFormat builds the chunk that says how the sound is written.
func wavFormat(format, channels uint16, rate, second uint32, sample uint16) []byte {
	out := binary.LittleEndian.AppendUint16(binary.LittleEndian.AppendUint16(nil, format), channels)
	out = binary.LittleEndian.AppendUint32(binary.LittleEndian.AppendUint32(out, rate), second)
	return wavChunk("fmt ", binary.LittleEndian.AppendUint16(binary.LittleEndian.AppendUint16(out, sample), 8*sample/channels))
}

// id3Chunk is the tag of an MP3, as a chunk holds it.
func id3Chunk(frames ...[]byte) []byte {
	whole := tag(4, 0, frames...)
	return whole[:len(whole)-8] // without the sound that tag adds
}

func TestRiffTags(t *testing.T) {
	format, sound := wavFormat(1, 2, 44100, 176400, 4), wavChunk("data", make([]byte, 1000))
	// Texts of an odd size, each followed by the byte that fills it up.
	texts := wavChunk("LIST", []byte("INFO"), wavChunk("INAM", []byte("Title")), wavChunk("ISFT", []byte("A program\x00")), wavChunk("IART", []byte("Caf\xe9\x00")),
		wavChunk("IPRD", []byte("Album\x00\x00junk")), wavChunk("ICRD", []byte("2004-10-31\x00")), wavChunk("IGNR", []byte("17")),
		wavChunk("ITRK", []byte("5\x00")), wavChunk("IPRT", []byte("9/10")), wavChunk("ICMT", []byte(strings.Repeat("words ", 20000))))
	fromTexts := AudioTags{Title: "Title", Artist: "Café", Album: "Album", Year: "2004", Genre: "Rock", Track: 5}
	id3 := id3Chunk(frame(4, "TIT2", 0, utf8Text("From the tag")), frame(4, "TPE2", 0, utf8Text("Album artist")), frame(4, "TPOS", 0, utf8Text("1/2")),
		frame(4, "TBPM", 0, utf8Text("90")), frame(4, "APIC", 0, make([]byte, 300001)))
	both := AudioTags{Title: "From the tag", AlbumArtist: "Album artist", Disc: 1, Discs: 2, BPM: 90, Artist: "Café", Album: "Album", Year: "2004", Genre: "Rock", Track: 5}
	for _, c := range []struct {
		name string
		data []byte
		want AudioTags
	}{
		{"texts before the sound", wavFile(format, texts, sound), fromTexts},
		{"texts after the sound and a chunk of an odd size", wavFile(format, wavChunk("fact", make([]byte, 5)), wavChunk("data", make([]byte, 999)), texts), fromTexts},
		{"the tag of an MP3 after the texts", wavFile(format, texts, sound, wavChunk("id3 ", id3)), both},
		{"the tag of an MP3 before the texts", wavFile(format, wavChunk("ID3 ", id3), sound, texts), both},
		{"a list of another kind", wavFile(format, wavChunk("LIST", []byte("adtl"), wavChunk("INAM", []byte("Not a title"))), sound), AudioTags{}},
		{"texts outside a list", wavFile(format, wavChunk("INAM", []byte("Not a title")), sound), AudioTags{}},
		{"a list cut short, in a text", wavFile(format, texts)[:90], AudioTags{Title: "Title"}},
		{"sound that says it never ends", wavFile(format, wavChunk("data", make([]byte, 1000))[:8], texts), AudioTags{}},
		{"a film", bytes.Replace(wavFile(format, texts, sound), []byte("WAVE"), []byte("AVI "), 1), AudioTags{}},
		{"an AIFF file", aiffFile(aiffChunk("NAME", []byte("Title")), aiffChunk("AUTH", []byte("Caf\xc3\xa9\x00")), aiffChunk("(c) ", []byte("1999 Someone")),
			aiffChunk("SSND", make([]byte, 1001)), aiffChunk("ANNO", []byte("Words"))), AudioTags{Title: "Title", Artist: "Café"}},
		{"an AIFF file with the tag of an MP3", aiffFile(aiffChunk("NAME", []byte("Title")), aiffChunk("AUTH", []byte("Author")), aiffChunk("SSND", make([]byte, 1001)),
			aiffChunk("ID3 ", id3)), AudioTags{Title: "From the tag", AlbumArtist: "Album artist", Disc: 1, Discs: 2, BPM: 90, Artist: "Author"}},
		{"texts of a WAV file in an AIFF file", aiffFile(aiffChunk("LIST", []byte("INFO"), aiffChunk("INAM", []byte("Not a title")))), AudioTags{}},
	} {
		if c.name == "sound that says it never ends" {
			binary.LittleEndian.PutUint32(c.data[40:], math.MaxUint32)
		}
		if got := read(c.data); got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}

	// Sound of five megabytes and a cover of three hundred kilobytes in the
	// tag are stepped over.
	data := wavFile(format, wavChunk("data", make([]byte, 5<<20+1)), wavChunk("id3 ", id3), texts)
	src := &counted{src: bytes.NewReader(data)}
	if got := readTags(&pieces{src: src, size: int64(len(data))}, false); got != both || src.reads > 3 || src.bytes > 3*pieceSize {
		t.Errorf("%+v: read %d bytes of %d, in %d reads", got, src.bytes, len(data), src.reads)
	}
}

// asfObject builds an object of a WMA file, and asfFile a file from the
// objects of its header.
func asfObject(kind string, content ...[]byte) []byte {
	body := bytes.Join(content, nil)
	return append(binary.LittleEndian.AppendUint64([]byte(kind), uint64(24+len(body))), body...)
}

func asfFile(objects ...[]byte) []byte {
	count := binary.LittleEndian.AppendUint32(nil, uint32(len(objects)))
	header := asfObject(asfHeader, count, []byte{1, 2}, bytes.Join(objects, nil))
	return append(header, asfObject("\x36\x26\xb2\x75\x8e\x66\xcf\x11\xa6\xd9\x00\xaa\x00\x62\xce\x6c", make([]byte, 1000))...)
}

// asfWide writes a text as a WMA file has it, with the zero that ends it.
func asfWide(text string) []byte {
	return wide(0, binary.LittleEndian, false, text+"\x00")[1:]
}

// asfTexts builds the object with the title and the author, and asfValues
// the one with named values, from what asfValue builds.
func asfTexts(texts ...string) []byte {
	var sizes, all []byte
	for _, text := range texts {
		sizes = binary.LittleEndian.AppendUint16(sizes, uint16(len(asfWide(text))))
		all = append(all, asfWide(text)...)
	}
	return asfObject(asfContent, sizes, all)
}

func asfValue(name string, written uint16, value []byte) []byte {
	out := append(binary.LittleEndian.AppendUint16(nil, uint16(len(asfWide(name)))), asfWide(name)...)
	return append(binary.LittleEndian.AppendUint16(binary.LittleEndian.AppendUint16(out, written), uint16(len(value))), value...)
}

func asfValues(values ...[]byte) []byte {
	return asfObject(asfExtended, binary.LittleEndian.AppendUint16(nil, uint16(len(values))), bytes.Join(values, nil))
}

func TestAsfTags(t *testing.T) {
	text := func(name, value string) []byte { return asfValue(name, 0, asfWide(value)) }
	texts := asfTexts("Title", "Author", "Copyright", "Description", "")
	values := asfValues(text("WM/AlbumTitle", "Альбом"), text("WM/AlbumArtist", " Album\r\nartist "), text("Title", "Not this one"),
		asfValue("WM/Picture", 1, make([]byte, 60000)), text(strings.Repeat("A long name ", 20), "Not read"),
		// The track as a number of four bytes, the year as one of two, the beats as one of eight.
		asfValue("WM/TrackNumber", 3, []byte{7, 0, 0, 0}), text("WM/TrackNumber", "9"), asfValue("WM/Year", 5, []byte{0xD4, 0x07}),
		asfValue("WM/BeatsPerMinute", 4, []byte{90, 0, 0, 0, 0, 0, 0, 0}), text("WM/PartOfSet", "1/2"), text("WM/Genre", "(17)"),
		asfValue("WM/Composer", 2, []byte{1, 0, 0, 0}), text("WM/Composer", "Caf\u00e9"), text("WM/Lyrics", strings.Repeat("la ", 9000)))
	want := AudioTags{Title: "Title", Artist: "Author", Album: "Альбом", AlbumArtist: "Album  artist", Track: 7, Year: "2004", BPM: 90, Disc: 1, Discs: 2,
		Genre: "Rock", Composer: "Café"}
	other := asfObject(asfLength, make([]byte, 80))
	if got := read(asfFile(other, texts, values)); got != want {
		t.Errorf("the texts, then the named values:\n got %+v\nwant %+v", got, want)
	}
	want.Title = "Not this one"
	if got := read(asfFile(values, other, texts)); got != want {
		t.Errorf("the named values first:\n got %+v\nwant %+v", got, want)
	}

	whole := asfFile(other, texts, values)
	short, long, past := bytes.Clone(whole), bytes.Clone(whole), bytes.Clone(whole)
	binary.LittleEndian.PutUint64(short[30+16:], 23)                // the first object is shorter than its own start
	binary.LittleEndian.PutUint64(long[30+16:], uint64(len(whole))) // or longer than the header
	binary.LittleEndian.PutUint64(past[16:], 30+104+uint64(len(texts))+40)
	// As many other values as are looked at, but for one.
	others := make([][]byte, asfMaxValues-1)
	for i := range others {
		others[i] = text("Other", "value")
	}
	for name, c := range map[string]struct {
		data []byte
		want AudioTags
	}{
		"an object too short":             {short, AudioTags{}},
		"an object too long":              {long, AudioTags{}},
		"a header that ends in an object": {past, AudioTags{Title: "Title", Artist: "Author"}},
		"an object cut short":             {whole[:30+104+24+10+12+8], AudioTags{}},
		"more values said than there are": {asfFile(asfObject(asfExtended, []byte{9, 0}, text("WM/Genre", "Jazz"))), AudioTags{Genre: "Jazz"}},
		"a file of another kind":          {append([]byte(asfHeader[:12]+"\x00\x00\x00\x00"), whole[16:]...), AudioTags{}},
		"the last value looked at":        {asfFile(asfValues(others...), asfValues(text("WM/Genre", "Jazz"), text("WM/Year", "2004"))), AudioTags{Genre: "Jazz"}},
	} {
		if got := read(c.data); got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", name, got, c.want)
		}
	}
}

// soundSamples are files that other programs wrote, and some built here:
// what the tests of damage start from.
func soundSamples(t *testing.T) map[string][]byte {
	t.Helper()
	samples := map[string][]byte{}
	for _, name := range []string{"ffmpeg.ogg", "ffmpeg.opus", "ffmpeg.oga", "ffmpeg.wav", "ffmpeg-rf64.wav", "ffmpeg.aiff", "ffmpeg-ima4.aifc", "ffmpeg.wma",
		"ffmpeg-bpm.mp3", "ffmpeg-bpm.m4a", "ffmpeg-bpm.flac", "lame-vbr.mp3", "lame-cbr.mp3", "lame-plain.mp3", "afconvert.wav", "afconvert.aiff",
		"afconvert.aifc", "afconvert.m4a"} {
		data, err := os.ReadFile(filepath.Join("testdata", "audio", name))
		if err != nil {
			t.Fatal(err)
		}
		samples[name] = data
	}
	tags := oggLinesOf("\x03vorbis", "TITLE=Title", "LYRICS="+strings.Repeat("la ", 400), "ARTIST=Artist")
	samples["an Ogg file in small pages"] = bytes.Join(oggPages(9, []int{2}, 4410, oggVorbis(44100), tags, make([]byte, 600)), nil)
	samples["a WAV file with the tag of an MP3"] = wavFile(wavFormat(1, 2, 44100, 176400, 4), wavChunk("data", make([]byte, 99)),
		wavChunk("id3 ", id3Chunk(frame(4, "TIT2", 0, utf8Text("Title")))), wavChunk("LIST", []byte("INFO"), wavChunk("IART", []byte("Artist"))))
	samples["a WMA file with numbers"] = asfFile(asfObject(asfLength, make([]byte, 80)), asfTexts("Title", "Author", "", "", ""),
		asfValues(asfValue("WM/TrackNumber", 3, []byte{7, 0, 0, 0}), asfValue("WM/Year", 0, asfWide("2004"))))
	return samples
}

// A file that is cut short or damaged gives fewer values, never a crash,
// and is not read over and over.
func TestDamagedSoundAndTags(t *testing.T) {
	random := rand.New(rand.NewSource(1))
	for name, data := range soundSamples(t) {
		try := func(what string, damaged []byte) {
			src := &counted{src: bytes.NewReader(damaged)}
			file := &pieces{src: src, size: int64(len(damaged))}
			readTags(file, true)
			readSound(file)
			if src.reads > 12 {
				t.Errorf("%s, %s: %d reads of %d bytes", name, what, src.reads, len(damaged))
			}
		}
		for cut := 0; cut <= len(data); cut++ {
			try("cut short", data[:cut])
		}
		for range 300 {
			damaged := bytes.Clone(data)
			for range 1 + random.Intn(3) {
				damaged[random.Intn(len(damaged))] = byte(random.Intn(256))
			}
			try("with other bytes", damaged)
		}
		// Sizes are where damage does most: every byte of the start, and
		// a few values for each.
		for at := 0; at < min(len(data), 400); at++ {
			for _, b := range []byte{0x00, 0x7F, 0x80, 0xFF} {
				damaged := bytes.Clone(data)
				damaged[at] = b
				try("with another byte at the start", damaged)
			}
		}
	}
}

// A download that is not finished starts as a file of its kind and goes
// on in zeros: it takes a few reads to find that nothing is there.
func TestSoundAndTagsOfZerosAreNotReadWhole(t *testing.T) {
	for name, data := range soundSamples(t) {
		for _, start := range []int{12, 40, 100, 300, len(data) / 2, len(data) - 1} {
			if start > len(data) {
				continue
			}
			src := &zeros{head: data[:start]}
			readTags(&pieces{src: src, size: 1 << 30}, true)
			tags := src.reads
			readSound(&pieces{src: src, size: 1 << 30})
			if tags > 4 || src.reads-tags > 4 {
				t.Errorf("%s, zeros after %d bytes: %d reads for the tags and %d for the length of a file of 1 GB, want a few", name, start, tags, src.reads-tags)
			}
		}
	}
}
