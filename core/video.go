package core

import (
	"cmp"
	"encoding/binary"
	"math"
	"math/bits"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// A video file is of one of two families, told by how it starts. An MP4
// file or a QuickTime movie is made of boxes, as an M4A is (see mp4.go):
// moov holds what the file says about itself, mdat the pictures and the
// sound. A Matroska or WebM file is made of EBML elements, each with an
// id, a size and what it holds.
// The formats: https://developer.apple.com/documentation/quicktime-file-format
// and ISO/IEC 14496-12 for the boxes, https://www.rfc-editor.org/rfc/rfc8794
// and https://www.matroska.org/technical/elements.html for the elements.

// VideoData is what a video file says about itself. A value the file
// does not give is empty, or 0.
type VideoData struct {
	// Taken is when the video was recorded: see clockTime.
	Taken    time.Time
	Duration time.Duration
	// Width and Height are those of the picture as it is shown, in pixels.
	Width, Height int
	// FPS is how many pictures a second the video shows, to the
	// thousandth: 25, 29.97, 23.976.
	FPS float64
	// Codec says how the picture is compressed: h264, hevc, av1, vp9.
	Codec string
	// Make and Model name the camera or the phone.
	Make, Model string

	err error // why the file could not be read
}

func (d *VideoData) failure() error { return d.err }

const (
	// movMaxBoxes is how many boxes of one file are looked at.
	movMaxBoxes = 1024
	// mkvMaxElements is how many elements of one file are looked at.
	mkvMaxElements = 1024
	// movMaxKeys is how many names of QuickTime's metadata are read.
	movMaxKeys = 256
	// videoMaxText caps the texts that are read. A longer one is no date
	// and no name of a camera.
	videoMaxText = 1024
	// videoMaxSide caps the width and the height of a picture, in pixels.
	videoMaxSide = 1 << 16
	// videoMaxFPS caps the pictures a second. No video shows more.
	videoMaxFPS = 1000
	// movEpoch is how many seconds lie between the start of 1904, from
	// which a movie counts its dates, and the start of 1970.
	movEpoch = 2082844800
	// movLastSecond is the last second of the year 9999, counted from 1970.
	movLastSecond = 253402300799
)

// hasVideoData reports whether a file of this name is a video that can be
// read: one of the MP4 family, or a Matroska or WebM file.
func hasVideoData(name string) bool {
	return hasExtension(name, ".mp4", ".m4v", ".mov", ".qt", ".3gp", ".3g2", ".mkv", ".webm")
}

// readVideo reads what a video file says about itself. How the file
// starts says which kind it is, whatever its name. An MP4 starts with its
// ftyp box; a QuickTime movie older than that box starts with another.
func readVideo(file *pieces) VideoData {
	head := file.at(0, 8)
	if head == nil {
		return VideoData{}
	}
	switch string(head[4:8]) {
	case "ftyp", "moov", "mdat", "wide", "free", "skip", "pnot":
		return movRead(file)
	}
	if binary.BigEndian.Uint32(head) == ebmlHead {
		return mkvRead(file)
	}
	return VideoData{}
}

// videoNumber reads a whole number, the large end first.
func videoNumber(b []byte) uint64 {
	var n uint64
	for _, c := range b {
		n = n<<8 | uint64(c)
	}
	return n
}

// videoSpan turns a count of units of time, of which a second has scale,
// into a length. It is 0 when that cannot be told.
func videoSpan(units, scale uint64) time.Duration {
	high, low := bits.Mul64(units, uint64(time.Second))
	if high >= scale {
		return 0 // no scale, or longer than a length can say
	}
	ns, _ := bits.Div64(high, low, scale)
	if ns > math.MaxInt64 {
		return 0
	}
	return time.Duration(ns)
}

// videoRate rounds a count of pictures a second to the thousandth. It is
// 0 for what is no such count.
func videoRate(fps float64) float64 {
	if !(fps > 0 && fps <= videoMaxFPS) {
		return 0
	}
	return math.Round(fps*1000) / 1000
}

// videoSide is a width or a height in pixels, or 0 for what is neither.
func videoSide(n uint64) int {
	if n > videoMaxSide {
		return 0
	}
	return int(n)
}

// videoDateLayouts are the ways a date is written out: with the time zone
// of its place, with a Z for UTC or with neither, and as a day alone.
var videoDateLayouts = []string{
	"2006-01-02T15:04:05Z0700", "2006-01-02T15:04:05Z07:00", "2006-01-02T15:04:05",
	"2006-01-02 15:04:05Z0700", "2006-01-02 15:04:05Z07:00", "2006-01-02 15:04:05", "2006-01-02",
}

// videoDate reads a date that is written out, 2019-05-17T14:03:05+0200.
// One with the time zone of its place, or with none, keeps its digits; one
// that ends in Z is in UTC. A year alone is no date.
func videoDate(text string) time.Time {
	for _, layout := range videoDateLayouts {
		t, err := time.Parse(layout, text)
		if err != nil {
			continue
		}
		if strings.HasSuffix(text, "Z") {
			return clockHere(t)
		}
		return clockThere(t)
	}
	return time.Time{}
}

// movCodecs names the ways to compress a picture, by the four letters
// that a movie gives them.
var movCodecs = map[string]string{
	"avc1": "h264", "avc3": "h264", "hvc1": "hevc", "hev1": "hevc", "av01": "av1", "vp09": "vp9", "vp08": "vp8",
	"mp4v": "mpeg4", "jpeg": "mjpeg", "mjpa": "mjpeg",
	"apco": "prores", "apcs": "prores", "apcn": "prores", "apch": "prores", "ap4h": "prores", "ap4x": "prores",
}

// videoCodec names a way to compress a picture from its four letters: the
// name it is known by, or else the letters in lower case.
func videoCodec(four string) string {
	four = videoPlain(four)
	return cmp.Or(movCodecs[four], four)
}

// videoPlain puts a name in lower case and leaves out what is no letter,
// digit or sign of ASCII.
func videoPlain(text string) string {
	return strings.Map(func(r rune) rune {
		if r <= ' ' || r > '~' {
			return -1
		}
		return unicode.ToLower(r)
	}, text)
}

// movTexts names the texts of a movie that are read: keys of QuickTime's
// metadata, and items of its user data. © is the byte 0xA9.
var movTexts = map[string]bool{
	"com.apple.quicktime.creationdate": true, "com.apple.quicktime.make": true, "com.apple.quicktime.model": true,
	"com.android.manufacturer": true, "com.android.model": true,
	"\xa9day": true, "\xa9mak": true, "\xa9mod": true,
}

// movReader gathers what the boxes of a movie say.
type movReader struct {
	file *pieces
	left int // how many more boxes may be looked at

	made          uint64            // when the movie was made, in seconds since 1904
	scale, length uint64            // how many units of time a second has, and how many the movie lasts
	whole         uint64            // how many it lasts with its fragments
	split         bool              // the movie says that it goes on in fragments
	fragments     bool              // and a fragment follows it
	texts         map[string]string // what was found of movTexts
	track         movTrack          // the first track of pictures
}

// movTrack is what one track of a movie says.
type movTrack struct {
	handler       string // what the track holds: "vide" for pictures
	turned        bool   // the picture is shown turned by a quarter
	scale, length uint64 // as those of the movie
	frames        uint64 // how many pictures there are
	codec         string
	width, height int
}

// movRead reads a file of the MP4 family. moov is found wherever it is:
// before the pictures, or after them.
func movRead(file *pieces) VideoData {
	r := &movReader{file: file, left: movMaxBoxes, texts: map[string]string{}}
	r.boxes(0, file.size, func(kind string, start, end int64) bool {
		switch kind {
		case "moov":
			r.movie(start, end)
			return r.split // only a movie in fragments has more to say
		case "moof":
			r.fragments = true
			return false
		}
		return true
	})

	var d VideoData
	// The date an iPhone writes, then the one of a camera, then the day
	// the file was made.
	for _, text := range []string{r.texts["com.apple.quicktime.creationdate"], r.texts["\xa9day"]} {
		if d.Taken.IsZero() {
			d.Taken = videoDate(text)
		}
	}
	if d.Taken.IsZero() {
		d.Taken = movDate(r.made)
	}
	// The length that moov gives is that of the pictures it lists itself.
	// Those of the fragments are not in it: only mehd counts them.
	length := r.length
	if r.fragments || length == 0 {
		length = r.whole
	}
	d.Duration = videoSpan(length, r.scale)
	d.Make = cmp.Or(r.texts["com.apple.quicktime.make"], r.texts["\xa9mak"], r.texts["com.android.manufacturer"])
	d.Model = cmp.Or(r.texts["com.apple.quicktime.model"], r.texts["\xa9mod"], r.texts["com.android.model"])

	t := r.track
	d.Codec, d.Width, d.Height = t.codec, t.width, t.height
	if t.turned {
		d.Width, d.Height = d.Height, d.Width
	}
	d.FPS = videoRate(float64(t.frames) * float64(t.scale) / float64(t.length))
	return d
}

// movDate reads the date a movie was made: seconds since the start of
// 1904, in UTC. Some programs count from 1970, so a date before that year
// is taken as one of theirs. 0 says that no date was set.
func movDate(seconds uint64) time.Time {
	if seconds >= movEpoch {
		seconds -= movEpoch
	}
	if seconds == 0 || seconds > movLastSecond {
		return time.Time{}
	}
	return clockHere(time.Unix(int64(seconds), 0))
}

// boxes is mp4Boxes for a file that may be damaged: it stops once the
// reader has looked at as many boxes as it may, here and in the boxes
// that these hold.
func (r *movReader) boxes(from, to int64, visit func(kind string, start, end int64) bool) {
	if r.left <= 0 {
		return
	}
	mp4Boxes(r.file, from, to, func(kind string, start, end int64) bool {
		r.left--
		return visit(kind, start, end) && r.left > 0
	})
}

// find returns the first box of a kind between from and to.
func (r *movReader) find(from, to int64, kind string) (start, end int64, ok bool) {
	r.boxes(from, to, func(found string, s, e int64) bool {
		if found == kind {
			start, end, ok = s, e, true
		}
		return !ok
	})
	return start, end, ok
}

// part returns n bytes from a place in a box that ends at end, or nil
// when the box does not have them.
func (r *movReader) part(from, end int64, n int) []byte {
	if from+int64(n) > end {
		return nil
	}
	return r.file.at(from, n)
}

// wide tells how many bytes a date or a length takes in the box that
// starts here: four in version 0 of a box, eight in version 1. It is 0
// for a box of neither version.
func (r *movReader) wide(start, end int64) int {
	switch b := r.part(start, end, 1); {
	case b == nil:
		return 0
	case b[0] == 0:
		return 4
	case b[0] == 1:
		return 8
	}
	return 0
}

// times reads the start of an mvhd or an mdhd box: when it was made, how
// many units of time a second has, and how many of them it lasts.
func (r *movReader) times(start, end int64) (made, scale, length uint64) {
	w := r.wide(start, end)
	if w == 0 {
		return 0, 0, 0
	}
	// After the version: made, changed, the units, the length.
	b := r.part(start+4, end, 3*w+4)
	if b == nil {
		return 0, 0, 0
	}
	made, scale, length = videoNumber(b[:w]), videoNumber(b[2*w:2*w+4]), videoNumber(b[2*w+4:])
	if length == 1<<(8*w)-1 {
		length = 0 // every bit set: the length is not known
	}
	return made, scale, length
}

// movie reads the moov box: the dates and the length of the movie, its
// tracks, and what was noted about it.
func (r *movReader) movie(start, end int64) {
	r.boxes(start, end, func(kind string, start, end int64) bool {
		switch kind {
		case "mvhd":
			r.made, r.scale, r.length = r.times(start, end)
		case "trak":
			if r.track.handler == "" {
				if t := r.trak(start, end); t.handler == "vide" {
					r.track = t
				}
			}
		case "udta":
			r.userData(start, end)
		case "meta":
			r.meta(start, end)
		case "mvex":
			r.split = true
			if from, to, ok := r.find(start, end, "mehd"); ok {
				if w := r.wide(from, to); w != 0 {
					r.whole = videoNumber(r.part(from+4, to, w))
				}
			}
		}
		return true
	})
}

// trak reads one track: what it holds and, for one of pictures, their
// size, how they are compressed and how many there are.
func (r *movReader) trak(start, end int64) movTrack {
	var (
		t             movTrack
		minf, minfEnd int64
	)
	// pictures reads the lists of a track of pictures, in minf/stbl: the
	// one that describes them, and the one of their sizes, which starts
	// with how many there are. The lists between and after them, long in
	// a long video, are not looked at.
	pictures := func(start, end int64) {
		var described, counted bool
		stbl, stblEnd, _ := r.find(start, end, "stbl")
		r.boxes(stbl, stblEnd, func(kind string, start, end int64) bool {
			switch kind {
			case "stsd":
				// Its first entry: four letters at 12, and the size of the
				// picture at 40.
				if b := r.part(start, end, 44); b != nil {
					t.codec = videoCodec(string(b[12:16]))
					t.width, t.height = int(binary.BigEndian.Uint16(b[40:])), int(binary.BigEndian.Uint16(b[42:]))
				}
				described = true
			case "stsz", "stz2":
				if b := r.part(start, end, 12); b != nil {
					t.frames = uint64(binary.BigEndian.Uint32(b[8:]))
				}
				counted = true
			}
			return !described || !counted
		})
	}
	r.boxes(start, end, func(kind string, start, end int64) bool {
		switch kind {
		case "tkhd":
			// A matrix says how the picture is laid on the screen. It turns
			// the picture by a quarter, as a phone held upright does, when
			// its two terms that scale are 0 and its two that shear are not.
			// It follows the dates, the track's number and its length.
			if w := r.wide(start, end); w != 0 {
				m := r.part(start+28+int64(3*w), end, 20)
				t.turned = m != nil && videoNumber(m[:4]) == 0 && videoNumber(m[16:]) == 0 &&
					videoNumber(m[4:8]) != 0 && videoNumber(m[12:16]) != 0
			}
		case "mdia":
			r.boxes(start, end, func(kind string, start, end int64) bool {
				switch kind {
				case "mdhd":
					_, t.scale, t.length = r.times(start, end)
				case "hdlr":
					if b := r.part(start, end, 12); b != nil {
						t.handler = string(b[8:12])
					}
				case "minf":
					// It follows hdlr, which says whether it is worth reading.
					// One that comes before it waits.
					switch t.handler {
					case "vide":
						pictures(start, end)
					case "":
						minf, minfEnd = start, end
					}
				}
				return true
			})
		}
		return true
	})
	if t.handler == "vide" && minfEnd != 0 {
		pictures(minf, minfEnd)
	}
	return t
}

// userData reads the udta box: texts as QuickTime writes them, each after
// two bytes of its length and two of its language, and a list of tags.
func (r *movReader) userData(start, end int64) {
	r.boxes(start, end, func(kind string, start, end int64) bool {
		switch {
		case kind == "meta":
			r.meta(start, end)
		case movTexts[kind]:
			if b := r.part(start, end, 4); b != nil {
				r.note(kind, start+4, min(end, start+4+int64(binary.BigEndian.Uint16(b))))
			}
		}
		return true
	})
}

// meta reads a list of values. Its items are named by four letters, as
// iTunes names them, or by their place in a list of keys that comes
// before them, as QuickTime and Android name them.
func (r *movReader) meta(start, end int64) {
	// meta starts with four bytes of version and flags, except in files
	// that QuickTime wrote.
	if b := r.part(start, end, 4); b != nil && binary.BigEndian.Uint32(b) == 0 {
		start += 4
	}
	var keys []string
	r.boxes(start, end, func(kind string, start, end int64) bool {
		switch kind {
		case "keys":
			keys = r.keys(start, end)
		case "ilst":
			r.boxes(start, end, func(name string, start, end int64) bool {
				if keys != nil {
					place := binary.BigEndian.Uint32([]byte(name))
					if name = ""; place >= 1 && int64(place) <= int64(len(keys)) {
						name = keys[place-1] // counted from 1
					}
				}
				if movTexts[name] {
					// The value follows eight bytes that say how it is written.
					if from, to, ok := r.find(start, end, "data"); ok {
						r.note(name, from+8, to)
					}
				}
				return true
			})
		}
		return true
	})
}

// keys reads the names of a list of values: how many there are, then each
// after its size and the four letters "mdta".
func (r *movReader) keys(start, end int64) []string {
	head := r.part(start, end, 8)
	if head == nil {
		return nil
	}
	keys := []string{}
	pos := start + 8
	for range min(binary.BigEndian.Uint32(head[4:]), movMaxKeys) {
		b := r.part(pos, end, 8)
		if b == nil {
			break
		}
		size := int64(binary.BigEndian.Uint32(b))
		if size < 8 || pos+size > end {
			break
		}
		name := ""
		if size-8 <= videoMaxText {
			name = string(r.file.at(pos+8, int(size-8)))
		}
		keys = append(keys, name)
		pos += size
	}
	return keys
}

// note keeps the text between two places of the file under a name of
// movTexts. The first one of a name wins.
func (r *movReader) note(name string, from, to int64) {
	if to <= from || to-from > videoMaxText || r.texts[name] != "" {
		return
	}
	b := r.file.at(from, int(to-from))
	text := string(b)
	if !utf8.Valid(b) {
		text = latin1(b)
	}
	r.texts[name] = tidyTag(text)
}

// The ids of the elements that are read.
const (
	ebmlHead        = 0x1A45DFA3 // starts the file
	mkvSegment      = 0x18538067 // holds all the rest
	mkvInfo         = 0x1549A966 // what the file says about the whole of itself
	mkvTimeScale    = 0x2AD7B1   // how many nanoseconds a unit of its time has
	mkvDuration     = 0x4489     // how many units it lasts
	mkvDate         = 0x4461     // when it was made
	mkvTracks       = 0x1654AE6B // its tracks
	mkvTrackEntry   = 0xAE       // one of them
	mkvTrackType    = 0x83       // 1 for pictures
	mkvCodecID      = 0x86       // how the track is compressed
	mkvCodecPrivate = 0x63A2     // what its decoder needs to start
	mkvFrameTime    = 0x23E383   // how many nanoseconds one picture is shown
	mkvVideo        = 0xE0       // what a track of pictures says about them
	mkvPixelWidth   = 0xB0
	mkvPixelHeight  = 0xBA
	mkvProjection   = 0x7670 // how the picture is laid on the screen
	mkvRoll         = 0x7675 // by how many degrees it is turned
	mkvCluster      = 0x1F43B675
)

// mkvMicrosoft is the id of a track that is compressed as in an AVI file
// of Windows: four letters in the header that its decoder gets, at 16,
// name the way.
const mkvMicrosoft = "V_MS/VFW/FOURCC"

// mkvCodecs names the ways to compress a picture, by their Matroska ids.
var mkvCodecs = map[string]string{
	"V_MPEG4/ISO/AVC": "h264", "V_MPEGH/ISO/HEVC": "hevc", "V_AV1": "av1", "V_VP9": "vp9", "V_VP8": "vp8",
	"V_MPEG4/ISO/SP": "mpeg4", "V_MPEG4/ISO/ASP": "mpeg4", "V_MPEG4/ISO/AP": "mpeg4", "V_PRORES": "prores", "V_MJPEG": "mjpeg",
}

// mkvEpoch is the day from which a Matroska file counts its dates.
var mkvEpoch = time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)

// ebmlReader walks the elements of a file.
type ebmlReader struct {
	file *pieces
	left int // how many more elements may be looked at
}

// ebmlNumber reads a number whose first byte says how long it is: as many
// bytes as it has zero bits before its first set bit, and one more. An id
// keeps that bit, a size does not. The length is 0 for what is no such
// number, or one of more than most bytes.
func ebmlNumber(file *pieces, pos int64, most int, id bool) (value uint64, length int) {
	first := file.at(pos, 1)
	if first == nil || first[0] == 0 {
		return 0, 0
	}
	length = bits.LeadingZeros8(first[0]) + 1
	if length > most {
		return 0, 0
	}
	b := file.at(pos, length)
	if b == nil {
		return 0, 0
	}
	value = videoNumber(b)
	if !id {
		value &^= 1 << (7 * length)
	}
	return value, length
}

// element reads the head of the element at pos: its id, where what it
// holds starts, and how long that is. The size is -1 for an element that
// does not say it, as one that was still being written.
func (r *ebmlReader) element(pos int64) (id uint32, start, size int64, ok bool) {
	if r.left--; r.left < 0 {
		return 0, 0, 0, false
	}
	name, nameLength := ebmlNumber(r.file, pos, 4, true)
	if nameLength == 0 {
		return 0, 0, 0, false
	}
	n, length := ebmlNumber(r.file, pos+int64(nameLength), 8, false)
	if length == 0 {
		return 0, 0, 0, false
	}
	size = int64(n)
	if n == 1<<(7*length)-1 {
		size = -1 // every bit set
	}
	return uint32(name), pos + int64(nameLength+length), size, true
}

// elements visits the elements between from and to, until visit says to
// stop. start and end are those of what an element holds. An element is
// stepped over, not read. The visit ends at one that does not say its
// size, or that does not fit.
func (r *ebmlReader) elements(from, to int64, visit func(id uint32, start, end int64) bool) {
	for pos := from; pos < to; {
		id, start, size, ok := r.element(pos)
		if !ok || size < 0 || start > to || size > to-start {
			return
		}
		if !visit(id, start, start+size) {
			return
		}
		pos = start + size
	}
}

// number reads a whole number of up to eight bytes. It is 0 for one that
// holds nothing, or cannot be read.
func (r *ebmlReader) number(start, end int64) uint64 {
	if end <= start || end-start > 8 {
		return 0
	}
	return videoNumber(r.file.at(start, int(end-start)))
}

// fraction reads a number with a fraction, of four or of eight bytes.
func (r *ebmlReader) fraction(start, end int64) float64 {
	switch n := r.number(start, end); end - start {
	case 4:
		return float64(math.Float32frombits(uint32(n)))
	case 8:
		return math.Float64frombits(n)
	}
	return 0
}

// mkvRead reads a Matroska or WebM file. What it says about itself comes
// before its pictures, which are not looked at.
func mkvRead(file *pieces) VideoData {
	var d VideoData
	r := &ebmlReader{file: file, left: mkvMaxElements}
	// The segment follows the head of the file. One that was still being
	// written, or was cut short, runs to the end of the file.
	var start, end int64
	for pos := int64(0); end == 0; {
		id, from, size, ok := r.element(pos)
		switch {
		case !ok:
			return d
		case id == mkvSegment:
			start, end = from, file.size
			if size >= 0 && size < end-from {
				end = from + size
			}
		case size < 0 || size > file.size-from:
			return d
		}
		pos = from + size
	}

	scale, length := uint64(1000000), 0.0
	var info, tracks bool
	r.elements(start, end, func(id uint32, start, end int64) bool {
		switch id {
		case mkvInfo:
			info = true
			r.elements(start, end, func(id uint32, start, end int64) bool {
				switch id {
				case mkvTimeScale:
					scale = cmp.Or(r.number(start, end), scale)
				case mkvDuration:
					length = r.fraction(start, end)
				case mkvDate:
					// Nanoseconds since the start of 2001, in UTC: eight bytes,
					// below zero for a date before it.
					if end-start == 8 && file.at(start, 8) != nil {
						d.Taken = clockHere(mkvEpoch.Add(time.Duration(r.number(start, end))))
					}
				}
				return true
			})
		case mkvTracks:
			tracks = true
			r.elements(start, end, func(id uint32, start, end int64) bool {
				return id != mkvTrackEntry || !r.track(&d, start, end)
			})
		case mkvCluster:
			return false // the pictures
		}
		return !info || !tracks
	})
	if ns := length * float64(scale); ns > 0 && ns < math.MaxInt64 {
		d.Duration = time.Duration(ns)
	}
	return d
}

// track reads one track. It reports whether the track is one of pictures,
// whose size, speed and way to compress it then gives.
func (r *ebmlReader) track(d *VideoData, start, end int64) bool {
	var (
		kind, frame, width, height uint64
		codec, four                string
		roll                       float64
	)
	r.elements(start, end, func(id uint32, start, end int64) bool {
		switch id {
		case mkvTrackType:
			kind = r.number(start, end)
		case mkvCodecID:
			if end-start <= videoMaxText {
				// A text may be filled up with zeros.
				codec = strings.TrimRight(string(r.file.at(start, int(end-start))), "\x00")
			}
		case mkvCodecPrivate:
			if end-start >= 20 {
				four = string(r.file.at(start+16, 4))
			}
		case mkvFrameTime:
			frame = r.number(start, end)
		case mkvVideo:
			r.elements(start, end, func(id uint32, start, end int64) bool {
				switch id {
				case mkvPixelWidth:
					width = r.number(start, end)
				case mkvPixelHeight:
					height = r.number(start, end)
				case mkvProjection:
					r.elements(start, end, func(id uint32, start, end int64) bool {
						if id == mkvRoll {
							roll = r.fraction(start, end)
						}
						return true
					})
				}
				return true
			})
		}
		return true
	})
	if kind != 1 {
		return false
	}
	switch name, known := mkvCodecs[codec]; {
	case known:
		d.Codec = name
	case codec == mkvMicrosoft:
		d.Codec = videoCodec(four)
	default:
		d.Codec = videoPlain(strings.TrimPrefix(codec, "V_"))
	}
	d.Width, d.Height = videoSide(width), videoSide(height)
	if math.Abs(math.Mod(math.Abs(roll), 180)-90) < 1 { // turned by a quarter
		d.Width, d.Height = d.Height, d.Width
	}
	d.FPS = videoRate(1e9 / float64(frame))
	return true
}
