package core

import (
	"bytes"
	"encoding/binary"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// soundOf reads the length of a file that is built here.
func soundOf(data []byte) SoundData {
	return readSound(&pieces{src: bytes.NewReader(data), size: int64(len(data))})
}

// soundIs reports whether a file plays for so many seconds, to a
// millionth, at so many kilobits a second.
func soundIs(got SoundData, seconds float64, kbps int) bool {
	return math.Abs(got.Duration.Seconds()-seconds) < 1e-6 && got.Bitrate == kbps
}

// The files in testdata/audio: see TestTagsWrittenByOtherPrograms and
// TestTagsOfMoreFormats for the programs that wrote them. The lengths are
// the ones that ffprobe 9.0.2 gives (-show_entries format=duration), in
// millionths of a second. ffprobe rounds to those, so a length may differ
// from its number by one of them: that is what the tolerance is for.
//
// The Opus file is the one length that is not ffprobe's, which is 0.1065
// seconds: ffprobe counts the 312 samples that come before the sound,
// 6.5 thousandths of a second, which the file says are not played.
//
// The bitrates are the size of the sound in each file, over the time its
// frames take. ffprobe gives the same number for the streams of the WAV,
// AIFF and MP3 files, but for lame-vbr.mp3, where it counts the frame that
// holds no sound and says 57. The setup of Vorbis counts as sound, and so
// does what fills up the one packet of the WMA file: in files of a tenth
// of a second they are most of it.
func TestSoundOfFilesWrittenByOtherPrograms(t *testing.T) {
	const tolerance = time.Microsecond
	for name, want := range map[string]struct {
		micros int64
		kbps   int
	}{
		"ffmpeg-v23.mp3": {288000, 8}, "ffmpeg-v24.mp3": {288000, 8}, "ffmpeg-cover.mp3": {288000, 8}, "lame-utf16.mp3": {288000, 8},
		"lame-latin1.mp3": {288000, 8}, "no-tags.mp3": {288000, 8},
		// Frames of one size and no count of them: the old tag of 128 bytes
		// at the end counts as sound, for ffprobe too.
		"lame-v1.mp3": {416000, 8}, "lame-both.mp3": {416000, 8}, "lame-plain.mp3": {130563, 128},
		// A count of frames, and of the samples that are not played.
		"lame-vbr.mp3": {100000, 32}, "lame-cbr.mp3": {100000, 64}, "ffmpeg-bpm.mp3": {100000, 8},
		"ffmpeg-aac.m4a": {100000, 2}, "ffmpeg-faststart.m4a": {100000, 2}, "ffmpeg-alac-cover.m4a": {100000, 2}, "no-tags.m4a": {100000, 2},
		"ffmpeg-bpm.m4a": {100000, 2}, "afconvert.m4a": {384000, 0},
		"ffmpeg.flac": {100000, 1}, "ffmpeg-cover.flac": {100000, 1}, "no-tags.flac": {100000, 1}, "ffmpeg-bpm.flac": {100000, 1},
		"ffmpeg.ogg": {104000, 257}, "ffmpeg.opus": {100000, 6}, "ffmpeg.oga": {100000, 3},
		"ffmpeg.wav": {100000, 128}, "ffmpeg-rf64.wav": {100000, 128}, "afconvert.wav": {100000, 128},
		"ffmpeg.aiff": {100000, 128}, "afconvert.aiff": {100000, 128}, "afconvert.aifc": {100000, 64}, "ffmpeg-ima4.aifc": {104000, 34},
		"ffmpeg.wma": {128000, 203},
	} {
		file, done := openPieces(filepath.Join("testdata", "audio", name))
		got := readSound(file)
		done()
		if diff := got.Duration - time.Duration(want.micros)*time.Microsecond; file.err != nil || diff.Abs() > tolerance || got.Bitrate != want.kbps {
			t.Errorf("%s: %v at %d kbps, want %d millionths of a second at %d kbps (%v)", name, got.Duration, got.Bitrate, want.micros, want.kbps, file.err)
		}
	}
	listed, _ := filepath.Glob(filepath.Join("testdata", "audio", "[^.]*")) // not what a file manager leaves behind, such as .DS_Store
	if len(listed) != 33 {
		t.Errorf("%d files in testdata/audio, 33 of them tried here", len(listed))
	}
	file, done := openPieces(filepath.Join("testdata", "audio", "missing.mp3"))
	defer done()
	if got := readSound(file); file.err == nil || got != (SoundData{}) {
		t.Errorf("a file that is not there: %+v, %v", got, file.err)
	}
}

// mp3Frames builds frames of an MP3 file: each starts with the four bytes
// of head and takes length bytes.
func mp3Frames(head string, length, count int) []byte {
	var out []byte
	for range count {
		out = append(append(out, head...), make([]byte, length-4)...)
	}
	return out
}

// mp3First builds a first frame that holds a header in place of sound,
// at bytes after its start.
func mp3First(head string, length, at int, header ...[]byte) []byte {
	frame := mp3Frames(head, length, 1)
	copy(frame[at:], bytes.Join(header, nil))
	return frame
}

func mp3Number(n uint32) []byte { return binary.BigEndian.AppendUint32(nil, n) }

func TestMP3Sound(t *testing.T) {
	const (
		stereo = "\xFF\xFB\x90\x64" // MPEG 1, layer III, 128 kbps, 44100 samples a second: 417 bytes
		quiet  = "\xFF\xFB\x10\x64" // the same at 32 kbps: 104 bytes
		mono   = "\xFF\xFB\x10\xC4"
		half   = "\xFF\xF3\x80\x44" // MPEG 2, layer III, 64 kbps, 22050 samples a second: 208 bytes
	)
	// Fifty frames of 1152 samples behind a frame with their count, and the
	// old tag of an MP3 behind them.
	withCount := func(first []byte) []byte {
		return append(append(first, mp3Frames(quiet, 104, 50)...), oldTag("Title", "Artist", "Album", "1999", 1, 17)...)
	}
	sound, all := uint32(417+50*104), []byte{0, 0, 0, 15}
	table, quality := make([]byte, 100), make([]byte, 4)
	// LAME's name and 12 bytes, then the samples that are not played: 576
	// before the sound and 1000 after it, in twelve bits each.
	lame := append([]byte("LAME3.99r"), 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0x24, 0x03, 0xE8)
	footed := append([]byte{'I', 'D', '3', 4, 0, 0x10}, sevenBits(300)...)
	footed = append(append(footed, make([]byte, 300)...), "3DI\x04\x00\x10\x00\x00\x02\x2c"...)
	for _, c := range []struct {
		name    string
		data    []byte
		seconds float64
		kbps    int
	}{
		{"frames of one size", mp3Frames(stereo, 417, 100), 41700 * 8 / 128000.0, 128},
		{"behind a tag", append(id3Chunk(frame(4, "TIT2", 0, utf8Text("Title")), frame(4, "APIC", 0, make([]byte, 50000))), mp3Frames(stereo, 417, 100)...), 41700 * 8 / 128000.0, 128},
		{"behind a tag with a footer", append(bytes.Clone(footed), mp3Frames(stereo, 417, 100)...), 41700 * 8 / 128000.0, 128},
		{"behind bytes that are no sound", append(append(make([]byte, 999), stereo+"not a frame, though it starts as one"...), mp3Frames(stereo, 417, 100)...), 41700 * 8 / 128000.0, 128},
		{"a frame filled up with a byte", mp3Frames("\xFF\xFB\x92\x64", 418, 100), 41800 * 8 / 128000.0, 128},
		{"layer II", mp3Frames("\xFF\xFD\xA0\x44", 626, 10), 6260 * 8 / 192000.0, 192},
		{"layer I", mp3Frames("\xFF\xFF\x90\x44", 312, 10), 3120 * 8 / 288000.0, 288},
		{"MPEG 2", mp3Frames(half, 208, 10), 2080 * 8 / 64000.0, 64},
		{"a count of frames and of bytes", withCount(mp3First(stereo, 417, 36, []byte("Xing"), []byte{0, 0, 0, 3}, mp3Number(50), mp3Number(sound))), 50 * 1152 / 44100.0, 32},
		{"a count of frames alone: the tag at the end counts as sound", withCount(mp3First(stereo, 417, 36, []byte("Xing"), []byte{0, 0, 0, 1}, mp3Number(50))), 50 * 1152 / 44100.0, 33},
		{"a count of bytes alone", withCount(mp3First(quiet, 104, 36, []byte("Info"), []byte{0, 0, 0, 2}, mp3Number(sound))), float64(51*104+128) * 8 / 32000, 32},
		{"samples that are not played", withCount(mp3First(stereo, 417, 36, []byte("Info"), all, mp3Number(50), mp3Number(sound), table, quality, lame)), (50*1152 - 1576) / 44100.0, 32},
		{"the same without a table", withCount(mp3First(stereo, 417, 36, []byte("Xing"), []byte{0, 0, 0, 11}, mp3Number(50), mp3Number(sound), quality, lame)), (50*1152 - 1576) / 44100.0, 32},
		{"the name of another encoder", withCount(mp3First(stereo, 417, 36, []byte("Xing"), all, mp3Number(50), mp3Number(sound), table, quality, []byte("GOGO"), lame[4:])), 50 * 1152 / 44100.0, 32},
		{"one channel: the count comes sooner", withCount(mp3First(mono, 104, 21, []byte("Xing"), []byte{0, 0, 0, 3}, mp3Number(50), mp3Number(104+50*104))), 50 * 1152 / 44100.0, 32},
		{"MPEG 2: frames of half the samples", append(mp3First(half, 208, 21, []byte("Xing"), []byte{0, 0, 0, 1}, mp3Number(100)), mp3Frames(half, 208, 100)...), 100 * 576 / 22050.0, 64},
		{"the header of other encoders", withCount(mp3First(stereo, 417, 36, []byte("VBRI\x00\x01\x00\x00\x00\x00"), mp3Number(sound), mp3Number(50))), 50 * 1152 / 44100.0, 32},
		{"a count in the place of another kind of frame", withCount(mp3First(stereo, 417, 21, []byte("Xing"), []byte{0, 0, 0, 1}, mp3Number(9))), float64(417+50*104+128) * 8 / 128000, 128},
		{"no sound", []byte(strings.Repeat("This is not sound, nor is \xFF\xFB\x90\x64 always a frame. ", 99)), 0, 0},
		{"no tag", []byte("ID3 is not always a tag, and this is too short to be one"), 0, 0},
		{"one frame", mp3Frames(stereo, 417, 1), 0, 0},
		{"a frame followed by one of another kind", append(mp3Frames(stereo, 417, 1), mp3Frames(half, 208, 1)...), 0, 0},
		{"frames that do not say how large they are", mp3Frames("\xFF\xFB\x00\x64", 417, 10), 0, 0},
		{"a tag and nothing behind it", id3Chunk(frame(4, "TIT2", 0, utf8Text("Title"))), 0, 0},
		{"sound too far behind the start", append(make([]byte, mp3Window), mp3Frames(stereo, 417, 100)...), 0, 0},
	} {
		if got := soundOf(c.data); !soundIs(got, c.seconds, c.kbps) {
			t.Errorf("%s: %v at %d kbps, want %.6fs at %d kbps", c.name, got.Duration, got.Bitrate, c.seconds, c.kbps)
		}
	}

	// A cover of three megabytes in the tag is stepped over, and the sound
	// behind the first frames is not read. The tags take three reads: the
	// start, what follows the cover, and the old tag at the end. The length
	// takes two: the start again, and the first frames.
	data := append(id3Chunk(frame(4, "APIC", 0, make([]byte, 3<<20)), frame(4, "TIT2", 0, utf8Text("Title"))), mp3Frames(stereo, 417, 12000)...)
	src := &counted{src: bytes.NewReader(data)}
	file := &pieces{src: src, size: int64(len(data))}
	if tags, got := readTags(file, false), readSound(file); tags.Title != "Title" || !soundIs(got, 12000*417*8/128000.0, 128) || src.reads > 5 {
		t.Errorf("%q, %v at %d kbps, in %d reads", tags.Title, got.Duration, got.Bitrate, src.reads)
	}
}

// soundInfo builds the first block of a FLAC file, which says how many
// samples a second it plays and how many it has.
func soundInfo(rate uint32, samples uint64) []byte {
	block := make([]byte, 35)
	binary.BigEndian.PutUint64(block[11:], uint64(rate)<<44|1<<41|15<<36|samples)
	return block
}

func TestSoundOfFLAC(t *testing.T) {
	sound := make([]byte, 99996) // behind the four bytes of sound that flac adds
	file := func(blocks ...[]byte) []byte { return append(flac(blocks...), sound...) }
	front := id3Chunk(frame(4, "TIT2", 0, utf8Text("From the tag in front")))
	for _, c := range []struct {
		name    string
		data    []byte
		seconds float64
		kbps    int
	}{
		{"ten seconds", file(soundInfo(44100, 441000), comments("TITLE=Title"), make([]byte, 100)), 10, 80},
		{"only the first block", file(soundInfo(96000, 960000)), 10, 80},
		{"behind the tag of an MP3", append(bytes.Clone(front), file(soundInfo(44100, 441000), comments("TITLE=Title"))...), 10, 80},
		{"a day and more", file(soundInfo(192000, 1<<36-1)), (1<<36 - 1) / 192000.0, 0},
		{"a length that is not known", file(soundInfo(44100, 0), comments("TITLE=Title")), 0, 0},
		{"no samples a second", file(soundInfo(0, 441000)), 0, 0},
		{"another block first", file(comments("TITLE=Title"), soundInfo(44100, 441000)), 0, 0},
		{"cut short in the first block", file(soundInfo(44100, 441000))[:20], 0, 0},
	} {
		if got := soundOf(c.data); !soundIs(got, c.seconds, c.kbps) {
			t.Errorf("%s: %v at %d kbps, want %.6fs at %d kbps", c.name, got.Duration, got.Bitrate, c.seconds, c.kbps)
		}
	}

	// A cover of three megabytes is no sound, and is stepped over.
	data := file(soundInfo(44100, 441000), append([]byte{6}, make([]byte, 3<<20)...), comments("TITLE=After the cover"))
	src := &counted{src: bytes.NewReader(data)}
	if got := readSound(&pieces{src: src, size: int64(len(data))}); !soundIs(got, 10, 80) || src.reads > 2 {
		t.Errorf("%v at %d kbps, in %d reads", got.Duration, got.Bitrate, src.reads)
	}
}

// soundMovie builds the box mvhd of an M4A file: how many ticks a second
// has and how many the file plays, in four bytes each, or in eight for
// the count in version 1 of the box.
func soundMovie(version byte, second uint32, ticks uint64) []byte {
	out := append([]byte{version, 0, 0, 0}, make([]byte, 8+8*int(version))...)
	out = binary.BigEndian.AppendUint32(out, second)
	if version == 1 {
		out = binary.BigEndian.AppendUint64(out, ticks)
	} else {
		out = binary.BigEndian.AppendUint32(out, uint32(ticks))
	}
	return box("mvhd", out, make([]byte, 80))
}

func TestSoundOfM4A(t *testing.T) {
	start, sound := box("ftyp", []byte("M4A \x00\x00\x02\x00isomiso2")), box("mdat", make([]byte, 50000))
	rest := box("udta", box("meta", make([]byte, 4), box("ilst", item("covr", 13, make([]byte, 70000)), item("\xa9nam", 1, []byte("Title")))))
	var parts []byte
	for range 40 {
		parts = append(parts, box("moof", make([]byte, 100))...)
		parts = append(parts, box("mdat", make([]byte, 1000))...)
	}
	for _, c := range []struct {
		name    string
		data    []byte
		seconds float64
		kbps    int
	}{
		{"the sound first", bytes.Join([][]byte{start, box("free"), sound, box("moov", soundMovie(0, 44100, 441000), box("trak", make([]byte, 500)), rest)}, nil), 10, 40},
		{"the sound last", bytes.Join([][]byte{start, box("moov", soundMovie(0, 1000, 10000), rest), sound}, nil), 10, 40},
		{"sound in two boxes", bytes.Join([][]byte{start, sound, box("moov", box("trak"), soundMovie(0, 600, 6000)), sound}, nil), 10, 80},
		{"numbers of eight bytes", bytes.Join([][]byte{start, sound, box("moov", soundMovie(1, 90000, 1<<33))}, nil), (1 << 33) / 90000.0, 0},
		{"a length that is not known", bytes.Join([][]byte{start, sound, box("moov", soundMovie(0, 44100, math.MaxUint32))}, nil), 0, 0},
		{"the same in eight bytes", bytes.Join([][]byte{start, sound, box("moov", soundMovie(1, 44100, math.MaxUint64))}, nil), 0, 0},
		{"no ticks a second", bytes.Join([][]byte{start, sound, box("moov", soundMovie(0, 0, 441000))}, nil), 0, 0},
		{"a version from the future", bytes.Join([][]byte{start, sound, box("moov", soundMovie(2, 44100, 441000))}, nil), 0, 0},
		{"a box cut short", bytes.Join([][]byte{start, sound, box("moov", soundMovie(0, 44100, 441000)[:20])}, nil), 0, 0},
		{"no length", bytes.Join([][]byte{start, sound, box("moov", rest)}, nil), 0, 0},
		// A file made to be sent in parts has more boxes than are looked
		// at: its sound is not added up.
		{"sound in many boxes", bytes.Join([][]byte{start, box("moov", soundMovie(0, 44100, 441000)), parts}, nil), 10, 0},
	} {
		if got := soundOf(c.data); !soundIs(got, c.seconds, c.kbps) {
			t.Errorf("%s: %v at %d kbps, want %.6fs at %d kbps", c.name, got.Duration, got.Bitrate, c.seconds, c.kbps)
		}
	}

	// Five megabytes of sound and a cover of three are stepped over.
	data := m4a(5<<20, item("covr", 13, make([]byte, 3<<20)), item("\xa9nam", 1, []byte("After the cover")))
	copy(data[bytes.Index(data, []byte("mvhd"))+4:], soundMovie(0, 44100, 441000)[8:])
	src := &counted{src: bytes.NewReader(data)}
	if got := readSound(&pieces{src: src, size: int64(len(data))}); !soundIs(got, 10, 5<<20*8/10/1000) || src.reads > 3 {
		t.Errorf("%v at %d kbps, in %d reads", got.Duration, got.Bitrate, src.reads)
	}
}

func TestOggSound(t *testing.T) {
	tags, sound := oggLinesOf("\x03vorbis", "TITLE=Title"), make([]byte, 125000)
	vorbis := oggPages(9, []int{100}, 441000, oggVorbis(44100), tags, sound)
	film := oggPages(7, []int{255}, 99, []byte("\x80theora and what it says of its pictures"), []byte("\x81theora"), make([]byte, 5000))
	// The sound is what follows the tags, with the heads of its pages.
	rate := func(pages [][]byte, seconds float64) int {
		size := 0
		for _, page := range pages[2:] {
			size += len(page)
		}
		return int(math.Round(float64(size) * 8 / seconds / 1000))
	}
	// A last page of the largest size but one byte.
	large := oggPages(9, []int{255}, 441000, oggVorbis(44100), tags, make([]byte, 255*255+254*255+254))
	unfinished := bytes.Clone(vorbis[len(vorbis)-1])
	binary.LittleEndian.PutUint64(unfinished[6:], math.MaxUint64)
	opus := oggPages(9, []int{50}, 480312, oggOpus(312), oggLinesOf("OpusTags", "TITLE=Title"), sound)
	for _, c := range []struct {
		name    string
		data    []byte
		seconds float64
		kbps    int
	}{
		{"Vorbis", bytes.Join(vorbis, nil), 10, rate(vorbis, 10)},
		{"Opus, which does not play its first samples", bytes.Join(opus, nil), 10, rate(opus, 10)},
		{"a last page as large as a page gets", bytes.Join(large, nil), 10, rate(large, 10)},
		{"a film, whose pictures end the file", bytes.Join(slices.Concat(film[:1], vorbis, film[1:]), nil), 10, rate(slices.Concat(vorbis, film[1:]), 10)},
		{"a last page on which no packet ends", bytes.Join(slices.Concat(vorbis, [][]byte{unfinished}), nil), 10, rate(slices.Concat(vorbis, [][]byte{unfinished}), 10)},
		{"samples that are fewer than those not played", bytes.Join(oggPages(9, []int{255}, 100, oggOpus(312), oggLinesOf("OpusTags"), sound), nil), 0, 0},
		{"no samples a second", bytes.Join(oggPages(9, []int{255}, 441000, oggVorbis(0), tags, sound), nil), 0, 0},
		{"no sound yet", bytes.Join(oggPages(9, []int{255}, 0, oggVorbis(44100), tags), nil), 0, 0},
		{"pictures without sound", bytes.Join(film, nil), 0, 0},
		{"something else at the end", append(bytes.Join(vorbis, nil), make([]byte, oggMaxPage)...), 0, 0},
	} {
		if got := soundOf(c.data); !soundIs(got, c.seconds, c.kbps) {
			t.Errorf("%s: %v at %d kbps, want %.6fs at %d kbps", c.name, got.Duration, got.Bitrate, c.seconds, c.kbps)
		}
	}
	if kbps := rate(vorbis, 10); kbps < 100 || kbps > 101 {
		t.Errorf("125000 bytes in ten seconds at %d kbps", kbps)
	}

	// Only the two ends of a long file are read.
	data := bytes.Join(oggPages(9, []int{17}, 48000*600, oggVorbis(48000), tags, make([]byte, 5<<20)), nil)
	src := &counted{src: bytes.NewReader(data)}
	file := &pieces{src: src, size: int64(len(data))}
	if tags, got := readTags(file, false), readSound(file); tags.Title != "Title" || got.Duration != 10*time.Minute || src.reads != 2 || src.bytes > pieceSize+oggMaxPage {
		t.Errorf("%q, %v at %d kbps, in %d reads of %d bytes", tags.Title, got.Duration, got.Bitrate, src.reads, src.bytes)
	}
}

// aiffSoundOf builds the chunk of an AIFF file that says how its sound is
// written: how many samples each of two channels has, the samples a
// second in the ten bytes of rate, and the way the sound is compressed.
func aiffSoundOf(samples uint32, rate, kind string) []byte {
	out := binary.BigEndian.AppendUint32([]byte{0, 2}, samples)
	return aiffChunk("COMM", append(out, 0, 16), []byte(rate), []byte(kind))
}

func TestRiffSound(t *testing.T) {
	cd, half := wavFormat(1, 2, 44100, 176400, 4), wavChunk("data", make([]byte, 88200))
	never := bytes.Clone(half)
	binary.LittleEndian.PutUint32(never[4:], math.MaxUint32)
	for _, c := range []struct {
		name    string
		data    []byte
		seconds float64
		kbps    int
	}{
		{"whole numbers", wavFile(cd, half), 0.5, 1411},
		{"a chunk of an odd size before the sound", wavFile(cd, wavChunk("fact", make([]byte, 5)), wavChunk("LIST", []byte("INFO"), wavChunk("INAM", []byte("Odd"))), half), 0.5, 1411},
		{"bytes a second that are wrong", wavFile(wavFormat(1, 2, 44100, 7, 4), half), 0.5, 1411},
		{"numbers with a fraction", wavFile(wavFormat(3, 1, 48000, 0, 4), wavChunk("data", make([]byte, 96001))), 96001 / 192000.0, 1536},
		{"compressed sound", wavFile(wavFormat(0x55, 2, 44100, 16000, 1), wavChunk("data", make([]byte, 40000))), 2.5, 128},
		{"a way to write sound that is named further on", wavFile(wavFormat(0xFFFE, 6, 48000, 864000, 18), wavChunk("data", make([]byte, 432000))), 0.5, 6912},
		{"sound cut short", wavFile(cd, half)[:44+44100], 0.25, 1411},
		{"sound that says it never ends", wavFile(cd, never), 0.5, 1411},
		{"sound of an odd size, and chunks behind it", wavFile(cd, wavChunk("data", make([]byte, 44101)), wavChunk("LIST", make([]byte, 500))), 44101 / 176400.0, 1411},
		{"nothing said of the sound", wavFile(half), 0, 0},
		{"said behind the sound", wavFile(half, cd), 0, 0},
		{"no bytes a second", wavFile(wavFormat(0x55, 2, 44100, 0, 1), half), 0, 0},
		{"no sound", wavFile(cd, wavChunk("LIST", make([]byte, 500))), 0, 0},
		{"a film", bytes.Replace(wavFile(cd, half), []byte("WAVE"), []byte("AVI "), 1), 0, 0},
		{"an AIFF file", aiffFile(aiffSoundOf(88200, "\x40\x0E\xAC\x44\x00\x00\x00\x00\x00\x00", ""), aiffChunk("SSND", make([]byte, 8+352800))), 2, 1411},
		{"its sound first, of an odd size", aiffFile(aiffChunk("NAME", []byte("Odd")), aiffChunk("SSND", make([]byte, 8+4801)), aiffSoundOf(24000, "\x40\x0E\xBB\x80\x00\x00\x00\x00\x00\x00", "")), 0.5, 77},
		{"8000 samples a second", aiffFile(aiffSoundOf(4000, "\x40\x0B\xFA\x00\x00\x00\x00\x00\x00\x00", "NONE"), aiffChunk("SSND", make([]byte, 8+16000))), 0.5, 256},
		{"22050 samples a second", aiffFile(aiffSoundOf(11025, "\x40\x0D\xAC\x44\x00\x00\x00\x00\x00\x00", "sowt"), aiffChunk("SSND", make([]byte, 8+44100))), 0.5, 706},
		{"192000 samples a second", aiffFile(aiffSoundOf(96000, "\x40\x10\xBB\x80\x00\x00\x00\x00\x00\x00", ""), aiffChunk("SSND", make([]byte, 8+576000))), 0.5, 9216},
		{"44100.5 samples a second", aiffFile(aiffSoundOf(88201, "\x40\x0E\xAC\x44\x80\x00\x00\x00\x00\x00", ""), aiffChunk("SSND", make([]byte, 8+352804))), 2, 1411},
		{"packets of 64 samples", aiffFile(aiffSoundOf(1000, "\x40\x0E\xAC\x44\x00\x00\x00\x00\x00\x00", "ima4"), aiffChunk("SSND", make([]byte, 8+68000))), 64000 / 44100.0, 375},
		{"no samples a second", aiffFile(aiffSoundOf(88200, "\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00", ""), aiffChunk("SSND", make([]byte, 8+352800))), 0, 0},
		{"samples a second without end", aiffFile(aiffSoundOf(88200, "\x7F\xFF\x80\x00\x00\x00\x00\x00\x00\x00", ""), aiffChunk("SSND", make([]byte, 8+352800))), 0, 0},
		{"nothing said of the sound of an AIFF file", aiffFile(aiffChunk("SSND", make([]byte, 8+352800))), 0, 0},
		{"said in too few bytes", aiffFile(aiffChunk("COMM", make([]byte, 10)), aiffChunk("SSND", make([]byte, 8+352800))), 0, 0},
	} {
		if got := soundOf(c.data); !soundIs(got, c.seconds, c.kbps) {
			t.Errorf("%s: %v at %d kbps, want %.6fs at %d kbps", c.name, got.Duration, got.Bitrate, c.seconds, c.kbps)
		}
	}

	// A WAV file of more than 4 GB gives the size of its sound in eight
	// bytes: six hours of it take one read.
	long := binary.LittleEndian.AppendUint64(binary.LittleEndian.AppendUint64(nil, 6<<30+80), 6<<30)
	head := append([]byte("RF64\xFF\xFF\xFF\xFFWAVE"), wavChunk("ds64", long, make([]byte, 12))...)
	head = append(append(head, wavFormat(1, 2, 48000, 192000, 4)...), "data\xFF\xFF\xFF\xFF"...)
	src := &zeros{head: head}
	if got := readSound(&pieces{src: src, size: int64(len(head)) + 6<<30}); !soundIs(got, 6<<30/192000.0, 1536) || src.reads != 1 {
		t.Errorf("%v at %d kbps, in %d reads", got.Duration, got.Bitrate, src.reads)
	}
}

func TestAsfSound(t *testing.T) {
	// The time it plays in ten millionths of a second, the wait before it
	// starts in thousandths, and whether the file is sent as it is made.
	length := func(played, waited uint64, sent byte) []byte {
		body := make([]byte, 80)
		binary.LittleEndian.PutUint64(body[40:], played)
		binary.LittleEndian.PutUint64(body[56:], waited)
		body[64] = sent
		return asfObject(asfLength, body)
	}
	texts := asfTexts("Title", "Author", "", "", "")
	file := func(objects ...[]byte) []byte { return append(asfFile(objects...), make([]byte, 1250000-1024)...) }
	for _, c := range []struct {
		name    string
		data    []byte
		seconds float64
		kbps    int
	}{
		{"a hundred seconds, behind a wait of three", file(texts, length(1030000000, 3000, 2)), 100, 100},
		{"no wait", file(length(1000000000, 0, 0), texts), 100, 100},
		{"sent as it is made", file(texts, length(1030000000, 3000, 3)), 0, 0},
		{"a wait longer than the file plays", file(length(1030000000, 300000, 2)), 0, 0},
		{"nothing said of the length", file(texts), 0, 0},
		{"said in too few bytes", file(asfObject(asfLength, make([]byte, 60))), 0, 0},
		{"a file of another kind", append([]byte(asfHeader[:12]+"\x00\x00\x00\x00"), file(length(1030000000, 3000, 2))[16:]...), 0, 0},
	} {
		if got := soundOf(c.data); !soundIs(got, c.seconds, c.kbps) {
			t.Errorf("%s: %v at %d kbps, want %.6fs at %d kbps", c.name, got.Duration, got.Bitrate, c.seconds, c.kbps)
		}
	}
}

// The beats a minute of a song, in the tags of every kind of file.
func TestTagsGiveTheBeatsAMinute(t *testing.T) {
	for text, want := range map[string]int{
		"128": 128, " 128 ": 128, "127.6": 128, "127,6": 128, "127.4": 127, "090": 90, "1e2": 100, "9999": 9999,
		"": 0, "0": 0, "0.4": 0, "-128": 0, "fast": 0, "128 BPM": 0, "10000": 0, "NaN": 0, "Inf": 0, "1,2,3": 0,
	} {
		if got := soundBeats(text); got != want {
			t.Errorf("%q: got %d, want %d", text, got, want)
		}
	}
	info := make([]byte, 35)
	for name, c := range map[string]struct {
		data []byte
		want int
	}{
		"an MP3 file":                        {tag(3, 0, frame(3, "TBPM", 0, plain("127.6"))), 128},
		"an MP3 file with an old tag":        {tag(2, 0, frame(2, "TBP", 0, plain("90"))), 90},
		"an MP3 file, the first that counts": {tag(4, 0, frame(4, "TBPM", 0, utf8Text("0\x00120\x0090"))), 120},
		"an M4A file":                        {m4a(100, item("tmpo", 21, []byte{0, 128})), 128},
		"an M4A file, the first of two":      {m4a(100, item("tmpo", 21, []byte{0, 90}), item("tmpo", 21, []byte{0, 128})), 90},
		"an M4A file, in one byte":           {m4a(100, item("tmpo", 21, []byte{128})), 0},
		"a FLAC file":                        {flac(info, comments("BPM=fast", "bpm=128")), 128},
		"a FLAC file, by another name":       {flac(info, comments("TEMPO=90")), 90},
		"a FLAC file, by both names":         {flac(info, comments("BPM=120", "TEMPO=90")), 120},
		"an Ogg file":                        {bytes.Join(oggPages(9, []int{255}, 0, oggVorbis(44100), oggLinesOf("\x03vorbis", "BPM=128")), nil), 128},
		"a WAV file":                         {wavFile(wavChunk("id3 ", id3Chunk(frame(4, "TBPM", 0, utf8Text("128"))))), 128},
		"a WMA file":                         {asfFile(asfValues(asfValue("WM/BeatsPerMinute", 0, asfWide("128")))), 128},
	} {
		if got := read(c.data).BPM; got != c.want {
			t.Errorf("%s: got %d, want %d", name, got, c.want)
		}
	}
}

// A song is read once for its tags and once for its length. Both take a
// few reads, however long it is and wherever its tags are: the length is
// in the piece that the tags were read from, or takes one read at the
// start of the file and one where the tags were.
func TestSoundAndTagsTakeFewReads(t *testing.T) {
	sound := 5 << 20
	title := frame(4, "TIT2", 0, utf8Text("Title"))
	vorbis := oggPages(9, []int{17}, 48000*600, oggVorbis(48000), oggLinesOf("\x03vorbis", "TITLE=Title"), make([]byte, sound))
	last := m4a(sound, item("\xa9nam", 1, []byte("Title")))
	first := bytes.Join([][]byte{box("ftyp", make([]byte, 20)), box("moov", soundMovie(0, 600, 6000), box("udta", box("meta", make([]byte, 4),
		box("ilst", item("\xa9nam", 1, []byte("Title")))))), box("mdat", make([]byte, sound))}, nil)
	for _, c := range []struct {
		name  string
		data  []byte
		reads int
	}{
		// The old tag is looked for at the end, so the start is read twice.
		{"an MP3 file", append(id3Chunk(title), mp3Frames("\xFF\xFB\x90\x64", 417, sound/417)...), 3},
		{"a FLAC file", append(flac(soundInfo(44100, 441000), comments("TITLE=Title")), make([]byte, sound)...), 1},
		// The tags of this file are a megabyte behind the start of the
		// box that holds them and the length: three reads, then two.
		{"an M4A file, the sound first", last, 5},
		{"an M4A file, the sound last", first, 1},
		{"an Ogg file", bytes.Join(vorbis, nil), 2},
		{"a WAV file, the tags first", wavFile(wavFormat(1, 2, 44100, 176400, 4), wavChunk("LIST", []byte("INFO"), wavChunk("INAM", []byte("Title"))), wavChunk("data", make([]byte, sound))), 1},
		{"a WAV file, the tags last", wavFile(wavFormat(1, 2, 44100, 176400, 4), wavChunk("data", make([]byte, sound)), wavChunk("id3 ", id3Chunk(title))), 3},
		{"an AIFF file", aiffFile(aiffSoundOf(88200, "\x40\x0E\xAC\x44\x00\x00\x00\x00\x00\x00", ""), aiffChunk("SSND", make([]byte, sound)), aiffChunk("ID3 ", id3Chunk(title))), 3},
		{"a WMA file", append(asfFile(asfTexts("Title", "", "", "", ""), asfObject(asfLength, make([]byte, 80))), make([]byte, sound)...), 1},
	} {
		src := &counted{src: bytes.NewReader(c.data)}
		file := &pieces{src: src, size: int64(len(c.data))}
		if tags := readTags(file, false); tags.Title != "Title" {
			t.Errorf("%s: %+v", c.name, tags)
		}
		readSound(file)
		if src.reads > c.reads || src.bytes > c.reads*(pieceSize+128)+oggMaxPage {
			t.Errorf("%s: %d reads of %d bytes, want %d reads", c.name, src.reads, src.bytes, c.reads)
		}
	}
}
