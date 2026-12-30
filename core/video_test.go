package core

import (
	"bytes"
	"encoding/binary"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// videoOf reads a video that is held in memory.
func videoOf(data []byte) VideoData {
	return readVideo(&pieces{src: bytes.NewReader(data), size: int64(len(data))})
}

// videoZone makes a test run as on a computer whose clock is three hours
// behind UTC, so that 12:03 in UTC reads 09:03 wherever the test runs.
func videoZone(t *testing.T) {
	t.Helper()
	local := time.Local
	time.Local = time.FixedZone("here", -3*60*60)
	t.Cleanup(func() { time.Local = local })
}

// The files in testdata/video are a fraction of a second of one colour, 64
// pixels by 36 (64 by 64 as AV1), written by ffmpeg 9.0.2 with -fflags
// +bitexact from -f lavfi -i color=c=teal:size=64x36:rate=25 (or
// rate=30000/1001), five pictures or two:
//   - H.264 (libx264) as MP4, with -movflags +faststart, as 3GP, and with
//     -metadata creation_time=2019-05-17T12:03:05Z;
//   - a MOV with -movflags use_metadata_tags and -metadata
//     com.apple.quicktime.creationdate=2019-05-17T14:03:05+0200, .make and
//     .model, its sound (-f lavfi -i anullsrc, AAC) before its picture;
//   - a MOV and an MP4 with -metadata date=, the MOV with make= and model=;
//   - copies of an MP4 turned with -display_rotation 90, 270 and 180 before
//     -i and -c copy, and one of a Matroska file turned by 90;
//   - fragmented with -movflags +frag_keyframe+empty_moov+default_base_moof,
//     and with -g 2 -movflags +frag_keyframe, six pictures;
//   - HEVC (libx265, -tag:v hvc1), AV1 (libsvtav1), MPEG-4 (mpeg4), ProRes
//     (prores_ks) and Motion JPEG (mjpeg) as MP4 or MOV;
//   - Matroska with H.264 (one after AAC sound), HEVC, AV1, MPEG-4,
//     msmpeg4v3 and huffyuv, and WebM with VP9 (libvpx-vp9) and VP8 (libvpx).
//
// The values below are the ones given to ffmpeg and the ones ffprobe 9.0.2
// reads back, with two exceptions. ffprobe gives the width and the height
// of a picture that is shown turned as they are stored, next to the turn.
// And it takes from the fragments, which are not read here, the length of
// the two fragmented files, 0.2 and 0.24 seconds, and the 25 pictures a
// second of the one whose moov lists no picture.
func TestVideosWrittenByOtherPrograms(t *testing.T) {
	videoZone(t)
	made := clockTime(2019, 5, 17, 9, 3, 5) // 12:03:05 in UTC
	there := clockTime(2012, 7, 1, 9, 15, 30)
	fifth := 200 * time.Millisecond
	files := map[string]VideoData{
		"h264.mp4":           {Taken: made, Duration: fifth, Width: 64, Height: 36, FPS: 25, Codec: "h264"},
		"h264-faststart.mp4": {Taken: made, Duration: fifth, Width: 64, Height: 36, FPS: 25, Codec: "h264"},
		"h264.3gp":           {Duration: fifth, Width: 64, Height: 36, FPS: 25, Codec: "h264"},
		"nothing.mp4":        {Duration: fifth, Width: 64, Height: 36, FPS: 25, Codec: "h264"},
		// The date of the place, not the one of the file, which it has too.
		"apple-keys.mov": {Taken: clockTime(2019, 5, 17, 14, 3, 5), Duration: fifth, Width: 64, Height: 36, FPS: 25, Codec: "h264",
			Make: "Apple", Model: "iPhone 11 Pro"},
		"userdata.mov": {Taken: there, Duration: 166833333, Width: 64, Height: 36, FPS: 29.97, Codec: "h264",
			Make: "Canon", Model: "Canon EOS 5D Mark III"},
		"itunes.mp4":          {Taken: there, Duration: fifth, Width: 64, Height: 36, FPS: 25, Codec: "h264"},
		"rotated-90.mp4":      {Taken: made, Duration: fifth, Width: 36, Height: 64, FPS: 25, Codec: "h264"},
		"rotated-270.mp4":     {Duration: fifth, Width: 36, Height: 64, FPS: 25, Codec: "h264"},
		"rotated-180.mp4":     {Duration: fifth, Width: 64, Height: 36, FPS: 25, Codec: "h264"},
		"fragmented.mp4":      {Taken: made, Width: 64, Height: 36, Codec: "h264"},
		"fragmented-moov.mp4": {Width: 64, Height: 36, FPS: 25, Codec: "h264"},
		"hevc.mp4":            {Duration: fifth, Width: 64, Height: 36, FPS: 25, Codec: "hevc"},
		"av1.mp4":             {Duration: fifth, Width: 64, Height: 64, FPS: 25, Codec: "av1"},
		"mpeg4.mp4":           {Duration: fifth, Width: 64, Height: 36, FPS: 25, Codec: "mpeg4"},
		"prores.mov":          {Duration: 80 * time.Millisecond, Width: 64, Height: 36, FPS: 25, Codec: "prores"},
		"mjpeg.mov":           {Duration: 80 * time.Millisecond, Width: 64, Height: 36, FPS: 25, Codec: "mjpeg"},
		// The sound runs on for a second.
		"h264.mkv":       {Taken: made, Duration: 1024 * time.Millisecond, Width: 64, Height: 36, FPS: 25, Codec: "h264"},
		"nothing.mkv":    {Duration: fifth, Width: 64, Height: 36, FPS: 25, Codec: "h264"},
		"rotated-90.mkv": {Duration: fifth, Width: 36, Height: 64, FPS: 25, Codec: "h264"},
		"hevc.mkv":       {Duration: 166 * time.Millisecond, Width: 64, Height: 36, FPS: 29.97, Codec: "hevc"},
		"av1.mkv":        {Duration: fifth, Width: 64, Height: 64, FPS: 25, Codec: "av1"},
		"mpeg4.mkv":      {Duration: fifth, Width: 64, Height: 36, FPS: 25, Codec: "mpeg4"},
		// Ways to compress that have no short name: the Matroska id, and
		// the four letters of a codec of Windows.
		"msmpeg4.mkv": {Duration: 80 * time.Millisecond, Width: 64, Height: 36, FPS: 25, Codec: "mpeg4/ms/v3"},
		"vfw.mkv":     {Duration: 80 * time.Millisecond, Width: 64, Height: 36, FPS: 25, Codec: "hfyu"},
		"vp9.webm":    {Taken: made, Duration: fifth, Width: 64, Height: 36, FPS: 25, Codec: "vp9"},
		"vp8.webm":    {Duration: fifth, Width: 64, Height: 36, FPS: 25, Codec: "vp8"},
	}
	for name, want := range files {
		file, done := openPieces(filepath.Join("testdata", "video", name))
		got := readVideo(file)
		done()
		if file.err != nil || got != want {
			t.Errorf("%s: %v\n got %+v\nwant %+v", name, file.err, got, want)
		}
	}
	if found, _ := filepath.Glob(filepath.Join("testdata", "video", "*")); len(found) != len(files) {
		t.Errorf("%d files in testdata/video, %d of them read", len(found), len(files))
	}
	file, done := openPieces(filepath.Join("testdata", "video", "missing.mp4"))
	defer done()
	if got := readVideo(file); file.err == nil || got != (VideoData{}) {
		t.Errorf("a file that is not there: %+v, %v", got, file.err)
	}
}

// A video is told by how it starts, and looked for by its name.
func TestVideoKinds(t *testing.T) {
	for name, want := range map[string]bool{
		"a.mp4": true, "a.M4V": true, "a.mov": true, "a.qt": true, "a.3gp": true, "a.3g2": true, "a.MKV": true, "a.webm": true,
		"a.avi": false, "a.mp3": false, "mp4": false, "a.mkv.txt": false,
	} {
		if hasVideoData(name) != want {
			t.Errorf("%s: %v, want %v", name, !want, want)
		}
	}
	// A Matroska file under the name of an MP4, and the other way round.
	dir := t.TempDir()
	for from, to := range map[string]string{"vp9.webm": "a.mp4", "hevc.mp4": "b.mkv"} {
		data, err := os.ReadFile(filepath.Join("testdata", "video", from))
		must(t, err)
		must(t, os.WriteFile(filepath.Join(dir, to), data, 0o644))
	}
	for name, codec := range map[string]string{"a.mp4": "vp9", "b.mkv": "hevc"} {
		file, done := openPieces(filepath.Join(dir, name))
		if got := readVideo(file); got.Codec != codec {
			t.Errorf("%s: %+v, want %s", name, got, codec)
		}
		done()
	}
	for name, data := range map[string][]byte{
		"an empty file": nil, "a short one": []byte("ftyp"), "an AVI": []byte("RIFF\x00\x01\x00\x00AVI LIST"),
		"a text": []byte("set free the files"), "zeros": make([]byte, 100), "the tag of an MP3": []byte("ID3\x04\x00\x00\x00\x00\x00\x00ftyp"),
	} {
		if got := videoOf(data); got != (VideoData{}) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestVideoDates(t *testing.T) {
	videoZone(t)
	day := func(hour, minute, second int) time.Time { return clockTime(2019, 5, 17, hour, minute, second) }
	for text, want := range map[string]time.Time{
		// With the time zone of its place, or with none: the digits stay.
		"2019-05-17T14:03:05+0200":  day(14, 3, 5),
		"2019-05-17T14:03:05+02:00": day(14, 3, 5),
		"2019-05-17T14:03:05-0700":  day(14, 3, 5),
		"2019-05-17T14:03:05+0000":  day(14, 3, 5),
		"2019-05-17T14:03:05":       day(14, 3, 5),
		"2019-05-17 14:03:05":       day(14, 3, 5),
		"2019-05-17 14:03:05+0200":  day(14, 3, 5),
		"2019-05-17T14:03:05.25":    day(14, 3, 5),
		"2019-05-17":                day(0, 0, 0),
		// In UTC: what the clock of this computer showed.
		"2019-05-17T12:03:05Z":        day(9, 3, 5),
		"2019-05-17T12:03:05.000000Z": day(9, 3, 5),
		"2019-05-17 02:03:05Z":        clockTime(2019, 5, 16, 23, 3, 5),
		// No date.
		"": {}, "2019": {}, "2019-05": {}, "2019-02-30T10:00:00": {}, "2019-05-17T25:00:00": {}, "0000-01-01T00:00:00": {},
		"2019-05-17T14:03:05+0200 or so": {}, "17.05.2019": {}, "next week": {},
	} {
		if got := videoDate(text); got != want {
			t.Errorf("%q: got %v, want %v", text, got, want)
		}
	}
}

// movShape says what a movie that is built by hand holds: one box of each
// kind that is read, with nothing set but what is said here.
type movShape struct {
	version       byte      // of the boxes with dates: 1 writes them in eight bytes
	made          uint64    // in seconds since 1904
	scale, length uint64    // the units of time in a second, and how many the movie lasts
	handler, four string    // of its track
	width, height uint16    // of its picture
	matrix        [4]uint32 // the terms that scale and shear it: a, b, c and d
	rate, span    uint64    // the units in a second and the length of the track
	frames        uint32
	lists         int      // how many more bytes each of its long lists has
	early         bool     // the lists of the track come before what says its kind
	before, more  [][]byte // boxes before the track, and after it
}

func movU16(n uint16) []byte { return binary.BigEndian.AppendUint16(nil, n) }
func movU32(n uint32) []byte { return binary.BigEndian.AppendUint32(nil, n) }
func movU64(n uint64) []byte { return binary.BigEndian.AppendUint64(nil, n) }

// wide writes a date or a length as the version of its box has it.
func (s movShape) wide(n uint64) []byte {
	if s.version == 1 {
		return movU64(n)
	}
	return movU32(uint32(n))
}

// trak builds the track.
func (s movShape) trak() []byte {
	m := s.matrix
	if m == [4]uint32{} {
		m = [4]uint32{0x10000, 0, 0, 0x10000} // as it is
	}
	matrix := bytes.Join([][]byte{movU32(m[0]), movU32(m[1]), movU32(0), movU32(m[2]), movU32(m[3]), movU32(0), make([]byte, 8), movU32(0x40000000)}, nil)
	tkhd := box("tkhd", []byte{s.version, 0, 0, 3}, s.wide(s.made), s.wide(s.made), movU32(1), make([]byte, 4), s.wide(s.length),
		make([]byte, 16), matrix, movU32(uint32(s.width)<<16), movU32(uint32(s.height)<<16))
	mdhd := box("mdhd", []byte{s.version, 0, 0, 0}, s.wide(s.made), s.wide(s.made), movU32(uint32(s.rate)), s.wide(s.span), make([]byte, 4))
	hdlr := box("hdlr", make([]byte, 8), []byte(s.handler), make([]byte, 13))
	stsd := box("stsd", make([]byte, 4), movU32(1), box(s.four, make([]byte, 24), movU16(s.width), movU16(s.height), make([]byte, 50)))
	stbl := box("stbl", stsd, box("stts", make([]byte, 8)), box("ctts", make([]byte, 8+s.lists)), box("stsz", make([]byte, 8), movU32(s.frames), make([]byte, s.lists)),
		box("stco", make([]byte, 8+s.lists)))
	minf := box("minf", box("vmhd", make([]byte, 12)), stbl)
	if s.early {
		return box("trak", box("mdia", minf, hdlr, mdhd), tkhd)
	}
	return box("trak", tkhd, box("mdia", mdhd, hdlr, minf))
}

// moov builds the movie.
func (s movShape) moov() []byte {
	mvhd := box("mvhd", []byte{s.version, 0, 0, 0}, s.wide(s.made), s.wide(s.made), movU32(uint32(s.scale)), s.wide(s.length), make([]byte, 80))
	parts := append([][]byte{mvhd}, s.before...)
	if s.handler != "" {
		parts = append(parts, s.trak())
	}
	return box("moov", append(parts, s.more...)...)
}

// movFile builds a file from its boxes, behind the one that starts an MP4.
func movFile(boxes ...[]byte) []byte {
	return append(box("ftyp", []byte("isom\x00\x00\x02\x00isomiso2mp41")), bytes.Join(boxes, nil)...)
}

// movLong builds a box whose size is written in eight bytes.
func movLong(kind string, content ...[]byte) []byte {
	body := bytes.Join(content, nil)
	return append(append(append(movU32(1), kind...), movU64(uint64(16+len(body)))...), body...)
}

// movNote builds a text of QuickTime's user data: its length, its
// language, then the text.
func movNote(kind, text string) []byte {
	return box(kind, movU16(uint16(len(text))), movU16(0x55c4), []byte(text))
}

// movKeyed builds a list of values that are named by keys, as QuickTime
// and Android write it: pairs of a key and its value.
func movKeyed(pairs ...string) []byte {
	keys, items := [][]byte{make([]byte, 4), movU32(uint32(len(pairs) / 2))}, [][]byte{}
	for i := 0; i < len(pairs); i += 2 {
		keys = append(keys, box("mdta", []byte(pairs[i])))
		items = append(items, item(string(movU32(uint32(i/2+1))), 1, []byte(pairs[i+1])))
	}
	return box("meta", box("hdlr", make([]byte, 8), []byte("mdta"), make([]byte, 13)), box("keys", keys...), box("ilst", items...))
}

func TestVideoBoxesBuiltByHand(t *testing.T) {
	videoZone(t)
	const made = movEpoch + 1558094585 // 2019-05-17 12:03:05 in UTC
	taken := clockTime(2019, 5, 17, 9, 3, 5)
	plain := movShape{made: made, scale: 1000, length: 90500, handler: "vide", four: "avc1", width: 1920, height: 1080, rate: 30000, span: 2715713, frames: 2713}
	whole := VideoData{Taken: taken, Duration: 90500 * time.Millisecond, Width: 1920, Height: 1080, FPS: 29.97, Codec: "h264"}
	with := func(change func(*movShape)) movShape {
		s := plain
		change(&s)
		return s
	}
	but := func(change func(*VideoData)) VideoData {
		d := whole
		change(&d)
		return d
	}
	sound := movShape{handler: "soun", four: "mp4a", rate: 48000, span: 48000}.trak()
	upright := [4]uint32{0, 0x10000, 0xFFFF0000, 0}
	pictures := make([]byte, 40)
	fragment := box("moof", box("mfhd", make([]byte, 8)))

	for _, c := range []struct {
		name string
		data []byte
		want VideoData
	}{
		{"as most programs write it", movFile(box("free"), box("mdat", pictures), plain.moov()), whole},
		{"the movie first, as for the web", movFile(plain.moov(), box("mdat", pictures)), whole},
		{"pictures in a box of a long size", movFile(movLong("mdat", pictures), plain.moov()), whole},
		{"a movie in a box of a long size", movFile(box("mdat", pictures), movLong("moov", plain.moov()[8:])), whole},
		{"a movie that runs to the end", func() []byte {
			data := movFile(box("mdat", pictures), plain.moov())
			copy(data[len(data)-len(plain.moov()):], make([]byte, 4))
			return data
		}(), whole},
		{"an old movie of QuickTime, which starts with its pictures", bytes.Join([][]byte{box("wide"), box("mdat", pictures), plain.moov()}, nil), whole},
		{"one that starts with the movie", plain.moov(), whole},

		// Twenty hours that were filmed in 2050 do not fit four bytes.
		{"dates and lengths of eight bytes", movFile(with(func(s *movShape) {
			s.version, s.made, s.scale, s.length, s.matrix = 1, movEpoch+2524608000, 90000, 90000*72000, upright
			s.rate, s.span, s.frames = 25, 25*72000, 25*72000
		}).moov()), VideoData{Taken: clockTime(2049, 12, 31, 21, 0, 0), Duration: 20 * time.Hour, Width: 1080, Height: 1920, FPS: 25, Codec: "h264"}},
		{"a date counted from 1970", movFile(with(func(s *movShape) { s.made = 1558094585 }).moov()), whole},
		{"no date", movFile(with(func(s *movShape) { s.made = 0 }).moov()), but(func(d *VideoData) { d.Taken = time.Time{} })},
		{"a date after the year 9999", movFile(with(func(s *movShape) { s.version, s.made = 1, 1<<63 }).moov()),
			but(func(d *VideoData) { d.Taken = time.Time{} })},
		{"a length that is not known", movFile(with(func(s *movShape) { s.length = math.MaxUint32 }).moov()),
			but(func(d *VideoData) { d.Duration = 0 })},
		{"no unit of time", movFile(with(func(s *movShape) { s.scale, s.rate = 0, 0 }).moov()),
			but(func(d *VideoData) { d.Duration, d.FPS = 0, 0 })},
		{"a version from the future", movFile(with(func(s *movShape) { s.version = 2 }).moov()),
			VideoData{Width: 1920, Height: 1080, Codec: "h264"}},

		{"held upright", movFile(with(func(s *movShape) { s.matrix = upright }).moov()), but(func(d *VideoData) { d.Width, d.Height = 1080, 1920 })},
		{"upside down", movFile(with(func(s *movShape) { s.matrix = [4]uint32{0xFFFF0000, 0, 0, 0xFFFF0000} }).moov()), whole},
		{"the sound before the picture", movFile(with(func(s *movShape) { s.before = [][]byte{sound} }).moov()), whole},
		{"a track in another order", movFile(with(func(s *movShape) { s.early, s.matrix = true, upright }).moov()),
			but(func(d *VideoData) { d.Width, d.Height = 1080, 1920 })},
		{"two tracks of pictures", movFile(with(func(s *movShape) {
			s.more = [][]byte{movShape{handler: "vide", four: "jpeg", width: 160, height: 90, rate: 1, span: 1, frames: 1}.trak()}
		}).moov()), whole},
		{"only sound", movFile(with(func(s *movShape) { s.handler, s.before = "", [][]byte{sound} }).moov()),
			VideoData{Taken: taken, Duration: 90500 * time.Millisecond}},
		{"letters that have no short name", movFile(with(func(s *movShape) { s.four = "H263" }).moov()), but(func(d *VideoData) { d.Codec = "h263" })},
		{"letters filled up with a space", movFile(with(func(s *movShape) { s.four = "raw " }).moov()), but(func(d *VideoData) { d.Codec = "raw" })},
		{"letters that are none", movFile(with(func(s *movShape) { s.four = "\x00\x01\xa9\xff" }).moov()), but(func(d *VideoData) { d.Codec = "" })},

		// A phone with Android names itself in keys, in a list that has no
		// version in front. The name of an iPhone goes before any other.
		{"an Android phone", movFile(with(func(s *movShape) {
			s.more = [][]byte{movKeyed("com.android.version", "14", "com.android.manufacturer", "Google", "com.android.model", "Pixel 8")}
		}).moov()), but(func(d *VideoData) { d.Make, d.Model = "Google", "Pixel 8" })},
		{"three names of the camera", movFile(with(func(s *movShape) {
			s.more = [][]byte{box("udta", movNote("\xa9mak", "A make in the user data"), movNote("\xa9mod", "A model in the user data")),
				movKeyed("com.android.manufacturer", "A make of Android", "com.android.model", "A model of Android", "com.apple.quicktime.make", "A make of Apple")}
		}).moov()), but(func(d *VideoData) { d.Make, d.Model = "A make of Apple", "A model in the user data" })},
		{"a date of the place, and one in the user data", movFile(with(func(s *movShape) {
			s.more = [][]byte{movKeyed("com.apple.quicktime.creationdate", "2021-12-31T23:59:59-0800"), box("udta", movNote("\xa9day", "2020-01-01T00:00:00Z"))}
		}).moov()), but(func(d *VideoData) { d.Taken = clockTime(2021, 12, 31, 23, 59, 59) })},
		{"a date in UTC in the user data", movFile(with(func(s *movShape) {
			s.more = [][]byte{box("udta", movNote("\xa9day", "2020-01-01T00:00:00Z"))}
		}).moov()), but(func(d *VideoData) { d.Taken = clockTime(2019, 12, 31, 21, 0, 0) })},
		{"a day alone", movFile(with(func(s *movShape) { s.more = [][]byte{box("udta", movNote("\xa9day", "2020-02-29"))} }).moov()),
			but(func(d *VideoData) { d.Taken = clockTime(2020, 2, 29, 0, 0, 0) })},
		{"a year alone", movFile(with(func(s *movShape) { s.more = [][]byte{box("udta", movNote("\xa9day", "2020"))} }).moov()), whole},
		{"a key that is no date", movFile(with(func(s *movShape) { s.more = [][]byte{movKeyed("com.apple.quicktime.creationdate", "yesterday")} }).moov()), whole},
		{"texts that need tidying", movFile(with(func(s *movShape) {
			s.more = [][]byte{box("udta", movNote("\xa9mak", " Caf\xe9\r\n"), movNote("\xa9mod", "\ufeffTwo\x00lines"), movNote("\xa9day", ""), make([]byte, 4))}
		}).moov()), but(func(d *VideoData) { d.Make, d.Model = "Café", "Two lines" })},
		{"a name twice, and one too long to be a name", movFile(with(func(s *movShape) {
			s.more = [][]byte{box("udta", movNote("\xa9mak", "The first"), movNote("\xa9mak", "The second"), movNote("\xa9mod", strings.Repeat("long ", 400)))}
		}).moov()), but(func(d *VideoData) { d.Make = "The first" })},
		{"a text longer than its box", movFile(with(func(s *movShape) {
			s.more = [][]byte{box("udta", box("\xa9mak", movU16(500), movU16(0), []byte("Short")))}
		}).moov()), but(func(d *VideoData) { d.Make = "Short" })},
		{"more keys said than there are", movFile(with(func(s *movShape) {
			keyed := movKeyed("com.apple.quicktime.make", "Apple")
			binary.BigEndian.PutUint32(keyed[8+33+12:], 4000000000)
			s.more = [][]byte{keyed}
		}).moov()), but(func(d *VideoData) { d.Make = "Apple" })},

		// A movie in fragments lists few of its pictures, or none: its own
		// length is theirs. Only mehd gives the length of the whole.
		{"fragments, their length in four bytes", movFile(with(func(s *movShape) {
			s.length, s.more = 2000, [][]byte{box("mvex", box("mehd", make([]byte, 4), movU32(90500)), box("trex", make([]byte, 24)))}
		}).moov(), fragment, box("mdat", pictures)), whole},
		{"fragments, their length in eight bytes", movFile(with(func(s *movShape) {
			s.length, s.more = 0, [][]byte{box("mvex", box("trex", make([]byte, 24)), box("mehd", []byte{1, 0, 0, 0}, movU64(90500)))}
		}).moov(), box("mdat", pictures), fragment), whole},
		{"fragments of a length that is not said", movFile(with(func(s *movShape) {
			s.more = [][]byte{box("mvex", box("trex", make([]byte, 24)))}
		}).moov(), box("mdat", pictures), fragment, box("mdat", pictures), fragment), but(func(d *VideoData) { d.Duration = 0 })},
		{"fragments that never came", movFile(with(func(s *movShape) {
			s.more = [][]byte{box("mvex", box("trex", make([]byte, 24)))}
		}).moov(), box("mdat", pictures)), whole},
		{"a fragment without a movie", movFile(fragment, box("mdat", pictures), plain.moov()), VideoData{}},

		{"no movie", movFile(box("mdat", pictures)), VideoData{}},
		{"a movie cut short", movFile(plain.moov())[:300], VideoData{}},
		{"pictures cut short after the movie", movFile(plain.moov(), box("mdat", pictures))[:len(movFile(plain.moov()))+20], whole},
		{"a size that is off", movFile(append(movU32(4), "moov\x00\x00\x00\x00"...)), VideoData{}},
	} {
		if got := videoOf(c.data); got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}

	// The count of pictures is in stsz, or in stz2 where they are small.
	data := bytes.Replace(movFile(plain.moov()), []byte("stsz"), []byte("stz2"), 1)
	if got := videoOf(data); got != whole || !bytes.Contains(data, []byte("stz2")) {
		t.Errorf("stz2:\n got %+v\nwant %+v", got, whole)
	}
}

// ebmlID writes the id of an element: as many bytes as it has.
func ebmlID(id uint32) []byte { return bytes.TrimLeft(movU32(id), "\x00") }

// ebmlItem builds an element: its id, the size of what it holds in as few
// bytes as it takes, and that.
func ebmlItem(id uint32, content ...[]byte) []byte {
	wide := 1
	for len(bytes.Join(content, nil)) >= 1<<(7*wide)-1 {
		wide++
	}
	return ebmlSized(id, wide, content...)
}

// ebmlSized is ebmlItem with a size written in a given count of bytes.
func ebmlSized(id uint32, wide int, content ...[]byte) []byte {
	body := bytes.Join(content, nil)
	size := movU64(uint64(len(body)) | 1<<(7*wide))
	return append(append(ebmlID(id), size[8-wide:]...), body...)
}

// ebmlOpen builds an element that does not say its size: every bit of it
// is set.
func ebmlOpen(id uint32, wide int, content ...[]byte) []byte {
	size := movU64(1<<(7*wide+1) - 1)
	return append(append(ebmlID(id), size[8-wide:]...), bytes.Join(content, nil)...)
}

// ebmlWhole writes a whole number in as few bytes as it takes, and
// ebmlReal one with a fraction, in eight.
func ebmlWhole(n uint64) []byte  { return bytes.TrimLeft(movU64(n), "\x00") }
func ebmlReal(f float64) []byte  { return movU64(math.Float64bits(f)) }
func ebmlShort(f float32) []byte { return movU32(math.Float32bits(f)) }

// mkvStart is the head of a Matroska file, and mkvFile a file with one
// segment that holds the elements given.
var mkvStart = ebmlItem(ebmlHead, ebmlItem(0x4286, []byte{1}), ebmlItem(0x4282, []byte("matroska")))

func mkvFile(elements ...[]byte) []byte {
	return append(bytes.Clone(mkvStart), ebmlItem(mkvSegment, elements...)...)
}

// mkvPicture builds a track of pictures of 1920 by 1080, 25 a second. laid
// is one more element about the picture, and more are those of the track.
func mkvPicture(codec string, laid []byte, more ...[]byte) []byte {
	video := ebmlItem(mkvVideo, ebmlItem(mkvPixelWidth, ebmlWhole(1920)), ebmlItem(mkvPixelHeight, ebmlWhole(1080)), laid)
	return ebmlItem(mkvTrackEntry, append([][]byte{ebmlItem(0xD7, []byte{1}), ebmlItem(mkvTrackType, []byte{1}), ebmlItem(mkvCodecID, []byte(codec)),
		ebmlItem(mkvFrameTime, ebmlWhole(40000000)), video}, more...)...)
}

func TestVideoElementsBuiltByHand(t *testing.T) {
	videoZone(t)
	const made = (1558094585 - 978307200) * 1e9 // 2019-05-17 12:03:05 in UTC, in nanoseconds since 2001
	whole := VideoData{Taken: clockTime(2019, 5, 17, 9, 3, 5), Duration: 90500 * time.Millisecond, Width: 1920, Height: 1080, FPS: 25, Codec: "vp9"}
	but := func(change func(*VideoData)) VideoData {
		d := whole
		change(&d)
		return d
	}
	info := ebmlItem(mkvInfo, ebmlItem(mkvTimeScale, ebmlWhole(1000000)), ebmlItem(0x4D80, []byte("a program")),
		ebmlItem(mkvDate, movU64(made)), ebmlItem(mkvDuration, ebmlReal(90500)))
	picture := mkvPicture("V_VP9", nil)
	sound := ebmlItem(mkvTrackEntry, ebmlItem(0xD7, []byte{2}), ebmlItem(mkvTrackType, []byte{2}), ebmlItem(mkvCodecID, []byte("A_OPUS")),
		ebmlItem(mkvFrameTime, ebmlWhole(20000000)))
	tracks := ebmlItem(mkvTracks, picture)
	cluster := ebmlItem(mkvCluster, make([]byte, 300))
	void := ebmlItem(0xEC, make([]byte, 90))
	windows := func(four string) []byte {
		return ebmlItem(mkvCodecPrivate, make([]byte, 16), []byte(four), make([]byte, 20))
	}
	odd := ebmlItem(mkvTrackEntry, ebmlSized(mkvVideo, 3, ebmlSized(mkvPixelWidth, 2, movU64(1920)), ebmlSized(mkvPixelHeight, 8, movU16(1080))),
		ebmlSized(mkvCodecID, 4, []byte("V_MPEG4/ISO/AVC\x00\x00\x00")), ebmlSized(mkvFrameTime, 8, movU32(40000000)), ebmlSized(mkvTrackType, 5, movU16(1)))

	for _, c := range []struct {
		name string
		data []byte
		want VideoData
	}{
		{"as most programs write it", mkvFile(ebmlItem(0x114D9B74, make([]byte, 40)), void, info, tracks, cluster, cluster), whole},
		{"the tracks first, the sound before the picture", mkvFile(ebmlItem(mkvTracks, ebmlItem(0xBF, make([]byte, 4)), sound, picture), void, info, cluster), whole},
		{"sizes of eight bytes", append(bytes.Clone(mkvStart), ebmlSized(mkvSegment, 8, ebmlSized(mkvInfo, 8, info[5:]), ebmlSized(mkvTracks, 8, picture), cluster)...), whole},
		{"sizes, numbers and a text longer than they need to be", mkvFile(info, ebmlSized(mkvTracks, 2, odd)), but(func(d *VideoData) { d.Codec = "h264" })},
		{"a segment that does not say its size", append(bytes.Clone(mkvStart), ebmlOpen(mkvSegment, 8, info, tracks, ebmlOpen(mkvCluster, 1, make([]byte, 300)))...), whole},
		{"the same, in one byte", append(bytes.Clone(mkvStart), ebmlOpen(mkvSegment, 1, info, tracks)...), whole},
		{"a segment cut short", mkvFile(info, tracks, cluster, cluster)[:len(mkvFile(info, tracks))+100], whole},
		{"something before the segment", append(append(bytes.Clone(mkvStart), void...), ebmlItem(mkvSegment, info, tracks)...), whole},

		{"a length of four bytes, in units of a second", mkvFile(ebmlItem(mkvInfo, ebmlItem(mkvDuration, ebmlShort(90.5)), ebmlItem(mkvTimeScale, ebmlWhole(1e9))), tracks),
			but(func(d *VideoData) { d.Taken = time.Time{} })},
		{"a unit of time that holds nothing", mkvFile(ebmlItem(mkvInfo, ebmlItem(mkvTimeScale), ebmlItem(mkvDuration, ebmlReal(90500)), ebmlItem(mkvDate, movU64(made))), tracks), whole},
		{"a date before 2001", mkvFile(ebmlItem(mkvInfo, ebmlItem(mkvDate, movU64(1<<64-86400e9)), ebmlItem(mkvDuration, ebmlReal(90500))), tracks),
			but(func(d *VideoData) { d.Taken = clockTime(2000, 12, 30, 21, 0, 0) })},
		{"a date of four bytes", mkvFile(ebmlItem(mkvInfo, ebmlItem(mkvDate, movU32(1)), ebmlItem(mkvDuration, ebmlReal(90500))), tracks),
			but(func(d *VideoData) { d.Taken = time.Time{} })},
		{"a length without end", mkvFile(ebmlItem(mkvInfo, ebmlItem(mkvDuration, ebmlReal(math.Inf(1))), ebmlItem(mkvDate, movU64(made))), tracks),
			but(func(d *VideoData) { d.Duration = 0 })},
		{"a length that is no number", mkvFile(ebmlItem(mkvInfo, ebmlItem(mkvDuration, ebmlReal(math.NaN())), ebmlItem(mkvDate, movU64(made))), tracks),
			but(func(d *VideoData) { d.Duration = 0 })},
		{"a length below zero", mkvFile(ebmlItem(mkvInfo, ebmlItem(mkvDuration, ebmlReal(-5)), ebmlItem(mkvDate, movU64(made))), tracks),
			but(func(d *VideoData) { d.Duration = 0 })},

		{"turned to the left", mkvFile(info, ebmlItem(mkvTracks, mkvPicture("V_VP9", ebmlItem(mkvProjection, ebmlItem(0x7671, []byte{0}), ebmlItem(mkvRoll, ebmlShort(-90)))))),
			but(func(d *VideoData) { d.Width, d.Height = 1080, 1920 })},
		{"turned by three quarters", mkvFile(info, ebmlItem(mkvTracks, mkvPicture("V_VP9", ebmlItem(mkvProjection, ebmlItem(mkvRoll, ebmlReal(270)))))),
			but(func(d *VideoData) { d.Width, d.Height = 1080, 1920 })},
		{"upside down", mkvFile(info, ebmlItem(mkvTracks, mkvPicture("V_VP9", ebmlItem(mkvProjection, ebmlItem(mkvRoll, ebmlReal(180)))))), whole},
		{"an id without a short name", mkvFile(info, ebmlItem(mkvTracks, mkvPicture("V_THEORA", nil))), but(func(d *VideoData) { d.Codec = "theora" })},
		{"a codec of Windows", mkvFile(info, ebmlItem(mkvTracks, mkvPicture(mkvMicrosoft, nil, windows("XVID")))), but(func(d *VideoData) { d.Codec = "xvid" })},
		{"one that has a short name", mkvFile(info, ebmlItem(mkvTracks, mkvPicture(mkvMicrosoft, nil, windows("AVC1")))), but(func(d *VideoData) { d.Codec = "h264" })},
		{"one that does not say which", mkvFile(info, ebmlItem(mkvTracks, mkvPicture(mkvMicrosoft, nil))), but(func(d *VideoData) { d.Codec = "" })},
		{"a picture too large to be one", mkvFile(info, ebmlItem(mkvTracks, ebmlItem(mkvTrackEntry, ebmlItem(mkvTrackType, []byte{1}),
			ebmlItem(mkvVideo, ebmlItem(mkvPixelWidth, movU64(1<<63)), ebmlItem(mkvPixelHeight, ebmlWhole(1080))), ebmlItem(mkvFrameTime, ebmlWhole(1))))),
			but(func(d *VideoData) { d.Width, d.FPS, d.Codec = 0, 0, "" })},
		{"only sound", mkvFile(info, ebmlItem(mkvTracks, sound), cluster), VideoData{Taken: whole.Taken, Duration: whole.Duration}},

		{"pictures before the tracks", mkvFile(info, cluster, tracks), VideoData{Taken: whole.Taken, Duration: whole.Duration}},
		{"tracks that do not say their size", mkvFile(info, ebmlOpen(mkvTracks, 1, picture)), VideoData{Taken: whole.Taken, Duration: whole.Duration}},
		{"something that does not say its size, before all the rest", mkvFile([]byte{0xEC, 0xFF, 0x80}, info, tracks), VideoData{}},
		{"tracks longer than the segment", mkvFile(info, tracks[:len(tracks)-10]), VideoData{Taken: whole.Taken, Duration: whole.Duration}},
		{"a number of nine bytes", mkvFile(info, ebmlItem(mkvTracks, ebmlItem(mkvTrackEntry, ebmlItem(mkvTrackType, make([]byte, 9))), picture)), whole},
		{"an id of five bytes", mkvFile(info, []byte{0x08, 0x11, 0x22, 0x33, 0x44, 0x81, 0x00}, tracks), VideoData{Taken: whole.Taken, Duration: whole.Duration}},
		{"a size of nine bytes", mkvFile(info, append([]byte{0xEC, 0x00, 0x80}, make([]byte, 8)...), tracks), VideoData{Taken: whole.Taken, Duration: whole.Duration}},
		{"no segment", append(bytes.Clone(mkvStart), void...), VideoData{}},
		{"a head that does not say its size", ebmlOpen(ebmlHead, 1, ebmlItem(mkvSegment, info, tracks)), VideoData{}},
	} {
		if got := videoOf(c.data); got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

// The pictures of a video are stepped over, wherever they are.
func TestVideoPicturesAreNotRead(t *testing.T) {
	pictures := make([]byte, 5<<20)
	moov := movShape{scale: 1000, length: 5000, handler: "vide", four: "hvc1", width: 3840, height: 2160, rate: 600, span: 3000, frames: 150,
		more: [][]byte{box("udta", movNote("\xa9mak", "Camera"))}}.moov()
	split := movShape{scale: 1000, handler: "vide", four: "hvc1", width: 3840, height: 2160, rate: 600,
		more: [][]byte{box("mvex", box("mehd", make([]byte, 4), movU32(5000)), box("trex", make([]byte, 24)))}}.moov()
	// A long movie has long lists, of its pictures and of its sound, each
	// of them more than is read in one go.
	sound := movShape{handler: "soun", four: "mp4a", rate: 48000, span: 48000, lists: 3 * pieceSize}.trak()
	long := movShape{scale: 1000, length: 5000, handler: "vide", four: "hvc1", width: 3840, height: 2160, rate: 600, span: 3000, frames: 150, lists: 3 * pieceSize}
	long.more = [][]byte{sound, box("udta", movNote("\xa9mak", "Camera"))}
	soundFirst := long
	soundFirst.before, soundFirst.more = [][]byte{sound}, [][]byte{box("udta", movNote("\xa9mak", "Camera"))}
	info := ebmlItem(mkvInfo, ebmlItem(mkvDuration, ebmlReal(5000)))
	tracks := ebmlItem(mkvTracks, mkvPicture("V_MPEGH/ISO/HEVC", nil))
	cluster := ebmlItem(mkvCluster, pictures)

	for _, c := range []struct {
		name  string
		data  []byte
		reads int
	}{
		{"an MP4 with the movie last", movFile(box("mdat", pictures), moov), 2},
		{"an MP4 with the movie first", movFile(moov, box("mdat", pictures), box("free", make([]byte, 8))), 1},
		{"an MP4 in fragments", movFile(split, box("moof", make([]byte, 100)), box("mdat", pictures), box("moof", make([]byte, 100)), box("mdat", pictures)), 1},
		// The start of the file, of the movie and of the track of pictures;
		// the count of pictures, behind a long list; the sound; the camera.
		{"an MP4 whose movie is long", movFile(box("mdat", pictures), long.moov()), 5},
		{"the same, with the movie first", movFile(long.moov(), box("mdat", pictures)), 4},
		{"the same, with the sound before the picture", movFile(box("mdat", pictures), soundFirst.moov()), 5},
		{"a Matroska file", mkvFile(info, tracks, cluster, cluster, ebmlItem(0x1C53BB6B, make([]byte, 100))), 1},
		{"a Matroska file with large things before its tracks", mkvFile(info, ebmlItem(0x1941A469, pictures), tracks, cluster), 2},
		{"a Matroska file with large things after them", mkvFile(info, tracks, ebmlItem(0x1941A469, pictures), cluster), 1},
	} {
		src := &counted{src: bytes.NewReader(c.data)}
		got := readVideo(&pieces{src: src, size: int64(len(c.data))})
		if got.Codec != "hevc" || got.Duration != 5*time.Second || src.reads != c.reads || src.bytes > c.reads*pieceSize {
			t.Errorf("%s: %+v, read %d bytes of %d in %d reads, want %d reads", c.name, got, src.bytes, len(c.data), src.reads, c.reads)
		}
	}
}

// A download that is not finished starts as a video and goes on in zeros.
func TestVideoOfZerosIsNotReadWhole(t *testing.T) {
	join := func(parts ...[]byte) []byte { return bytes.Join(parts, nil) }
	start, segment := movFile(), join(mkvStart, ebmlOpen(mkvSegment, 8))
	large := []byte{0x1F, 0xFF, 0xFF, 0xF0} // a size of 256 MB
	for name, head := range map[string][]byte{
		"zeros after the start of an MP4":  start,
		"zeros in a movie":                 join(start, movU32(500<<20), []byte("moov")),
		"zeros in a track":                 join(start, movU32(1), []byte("moov"), movU64(600<<20), movU32(400<<20), []byte("trak")),
		"zeros after pictures":             join(start, movU32(1), []byte("mdat"), movU64(900<<20)),
		"zeros after a movie in fragments": movFile(movShape{more: [][]byte{box("mvex")}}.moov()),
		"zeros after the head of a WebM":   mkvStart,
		"zeros in a segment":               segment,
		"zeros in what a file says":        join(segment, ebmlID(mkvInfo), large),
		"zeros in a track of a WebM":       join(segment, ebmlID(mkvTracks), large, []byte{mkvTrackEntry, 0x10, 0x10, 0x00, 0x00}),
		"zeros after a large thing":        join(segment, ebmlID(0x1941A469), large),
	} {
		src := &zeros{head: head}
		got := readVideo(&pieces{src: src, size: 1 << 30})
		if got != (VideoData{}) || src.reads > 3 {
			t.Errorf("%s: %+v in %d reads of a file of 1 GB, want nothing in a few", name, got, src.reads)
		}
	}
}

// A file made to keep a reader busy is given up on.
func TestVideoOfManySmallPartsIsGivenUpOn(t *testing.T) {
	moov := movShape{scale: 1000, length: 5000, handler: "vide", four: "avc1", width: 640, height: 360}.moov()
	info := ebmlItem(mkvInfo, ebmlItem(mkvDuration, ebmlReal(5000)))
	for name, data := range map[string][]byte{
		"empty boxes before the movie":   movFile(bytes.Repeat(box("free"), 200000), moov),
		"empty boxes in the movie":       movFile(box("moov", bytes.Repeat(box("free"), 200000), moov[8:])),
		"empty boxes in a list":          movFile(box("moov", box("meta", box("keys", make([]byte, 8)), box("ilst", bytes.Repeat(box("\x00\x00\x00\x01"), 200000))), moov[8:])),
		"empty elements in a segment":    mkvFile(bytes.Repeat([]byte{0xEC, 0x80}, 800000), info),
		"empty elements before one":      append(bytes.Clone(mkvStart), append(bytes.Repeat([]byte{0xEC, 0x80}, 800000), ebmlItem(mkvSegment, info)...)...),
		"empty elements in what it says": mkvFile(ebmlItem(mkvInfo, bytes.Repeat([]byte{0xEC, 0x80}, 800000), info[5:])),
	} {
		src := &counted{src: bytes.NewReader(data)}
		got := readVideo(&pieces{src: src, size: int64(len(data))})
		if got != (VideoData{}) || src.reads > 1 {
			t.Errorf("%s: %+v in %d reads of %d bytes, want nothing in one", name, got, src.reads, len(data))
		}
	}
	// As many keys as a list can say are not made room for.
	keyed := movKeyed("com.apple.quicktime.make", "Apple")
	binary.BigEndian.PutUint32(keyed[8+33+12:], math.MaxUint32)
	keyed = append(keyed[:8+33+16], bytes.Repeat(box("mdta", []byte("a.key.of.no.use")), 100000)...)
	binary.BigEndian.PutUint32(keyed[8+33:], uint32(len(keyed)-8-33))
	data := movFile(box("moov", box("meta", keyed[8:]), moov[8:]))
	if allocated := testing.AllocsPerRun(5, func() { videoOf(data) }); allocated > 4*movMaxKeys {
		t.Errorf("keys without end: %v allocations", allocated)
	}
}

// videoSane fails the test when a value read from a damaged file is one
// that no file can mean.
func videoSane(t *testing.T, name string, d VideoData) {
	t.Helper()
	ok := d.Width >= 0 && d.Width <= videoMaxSide && d.Height >= 0 && d.Height <= videoMaxSide && d.FPS >= 0 && d.FPS <= videoMaxFPS &&
		d.Duration >= 0 && d.Taken.Year() <= 9999 && d.Taken.Location() == time.UTC
	for _, text := range []string{d.Codec, d.Make, d.Model} {
		ok = ok && utf8.ValidString(text) && text == tidyTag(text) && len(text) <= 4*videoMaxText
	}
	if !ok {
		t.Fatalf("%s: %+v", name, d)
	}
}

// A video that is cut short or damaged gives fewer values, never a crash,
// and none that is not one.
func TestVideoDamaged(t *testing.T) {
	names, _ := filepath.Glob(filepath.Join("testdata", "video", "*"))
	samples := map[string][]byte{
		"a movie built by hand": movFile(box("mdat", make([]byte, 40)), movShape{version: 1, made: movEpoch + 1558094585, scale: 1000, length: 90500, handler: "vide",
			four: "avc1", width: 1920, height: 1080, matrix: [4]uint32{0, 0x10000, 0xFFFF0000, 0}, rate: 30000, span: 2715713, frames: 2713,
			more: [][]byte{box("udta", movNote("\xa9day", "2020-01-01T00:00:00Z"), movNote("\xa9mak", "Camera")),
				movKeyed("com.apple.quicktime.creationdate", "2021-12-31T23:59:59-0800", "com.android.model", "Pixel 8"),
				box("mvex", box("mehd", []byte{1, 0, 0, 0}, movU64(90500)))}}.moov(), box("moof", make([]byte, 16))),
		"a Matroska file built by hand": mkvFile(ebmlItem(mkvInfo, ebmlItem(mkvTimeScale, ebmlWhole(1000000)), ebmlItem(mkvDate, movU64(579787385e9)),
			ebmlItem(mkvDuration, ebmlShort(90500))), ebmlSized(mkvTracks, 8, mkvPicture(mkvMicrosoft, ebmlItem(mkvProjection, ebmlItem(mkvRoll, ebmlReal(90))),
			ebmlItem(mkvCodecPrivate, make([]byte, 16), []byte("XVID"), make([]byte, 20)))), ebmlOpen(mkvCluster, 1, make([]byte, 50))),
	}
	for _, name := range names {
		data, err := os.ReadFile(name)
		must(t, err)
		samples[filepath.Base(name)] = data
	}
	if len(samples) < 20 {
		t.Fatalf("only %d samples", len(samples))
	}
	random := rand.New(rand.NewPCG(2019, 517))
	for name, data := range samples {
		for cut := 0; cut <= len(data); cut++ {
			videoSane(t, name, videoOf(data[:cut]))
		}
		// Each byte of the file in turn, then a few at once, anywhere.
		for at := range data {
			for _, b := range []byte{0x00, 0x01, 0x7F, 0x80, 0xFF} {
				damaged := bytes.Clone(data)
				damaged[at] = b
				videoSane(t, name, videoOf(damaged))
			}
		}
		for range 300 {
			damaged := bytes.Clone(data)
			for range 1 + random.IntN(4) {
				damaged[random.IntN(len(damaged))] = byte(random.IntN(256))
			}
			videoSane(t, name, videoOf(damaged))
		}
	}
}
