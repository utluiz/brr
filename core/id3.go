package core

import (
	"bytes"
	"encoding/binary"
	"io"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

// The tags of an MP3 file are ID3 tags: version 2.2, 2.3 or 2.4 at the
// start of the file, or version 1 in its last 128 bytes.
// The formats: https://id3.org/Developer%20Information

const (
	// pieceSize is how much of a file is read in one go.
	pieceSize = 64 << 10
	// maxWholeTag caps a tag that has to be read whole: see readID3v2.
	maxWholeTag = 32 << 20
	// maxTextFrame caps the texts that are read. A longer one is no name.
	maxTextFrame = 64 << 10
)

// pieces reads a file a piece at a time, from any place in it. A tag is
// then read in one go, and a picture inside it is stepped over, not read:
// on a network folder each read is a round trip, and a cover picture is
// most of a tag.
type pieces struct {
	src  io.ReaderAt
	size int64 // of the whole file
	off  int64 // where buf starts in the file
	buf  []byte
	err  error // the first read that failed
}

// at returns n bytes from off, or nil when the file does not have them.
// A damaged file may give any place, also one so far off that adding to it
// would wrap around.
func (p *pieces) at(off int64, n int) []byte {
	if off < 0 || n < 0 || int64(n) > p.size-off {
		return nil
	}
	if off < p.off || off+int64(n) > p.off+int64(len(p.buf)) {
		buf := make([]byte, min(int64(max(n, pieceSize)), p.size-off))
		got, err := p.src.ReadAt(buf, off)
		if got < n {
			if err != nil && err != io.EOF && p.err == nil {
				p.err = err
			}
			return nil
		}
		p.off, p.buf = off, buf[:got]
	}
	start := off - p.off
	return p.buf[start : start+int64(n)]
}

// readMP3Tags reads the tags of an MP3 file. Version 1 fills what version
// 2 left empty. It sits at the other end of the file, one more read away,
// so it is read only when version 2 lacks something that it can give.
func readMP3Tags(file *pieces) AudioTags {
	var tags AudioTags
	tags.readID3v2(file)
	if tags.Title == "" || tags.Artist == "" || tags.Album == "" || tags.Year == "" || tags.Genre == "" || tags.Track == 0 {
		tags.readID3v1(file)
	}
	return tags
}

// tagField is a value that tags give, whatever the kind of file.
type tagField int

const (
	_ tagField = iota
	tagTitle
	tagArtist
	tagAlbum
	tagAlbumArtist
	tagComposer
	tagGenre
	tagTrack
	tagDisc
	tagYear
	tagReleased
	tagBPM
)

// id3Fields names the frames that are read: four letters in versions 2.3
// and 2.4, three in 2.2.
var id3Fields = map[string]tagField{
	"TIT2": tagTitle, "TT2": tagTitle,
	"TPE1": tagArtist, "TP1": tagArtist,
	"TALB": tagAlbum, "TAL": tagAlbum,
	"TPE2": tagAlbumArtist, "TP2": tagAlbumArtist,
	"TCOM": tagComposer, "TCM": tagComposer,
	"TCON": tagGenre, "TCO": tagGenre,
	"TRCK": tagTrack, "TRK": tagTrack,
	"TPOS": tagDisc, "TPA": tagDisc,
	"TDRC": tagYear, "TYER": tagYear, "TYE": tagYear,
	"TDRL": tagReleased,
	"TBPM": tagBPM, "TBP": tagBPM,
}

// readID3v2 reads the tag at the start of the file, if there is one.
func (t *AudioTags) readID3v2(file *pieces) {
	head := file.at(0, 10)
	if head == nil || string(head[:3]) != "ID3" {
		return
	}
	version, flags := head[3], head[5]
	size, ok := synchsafe(head[6:10])
	if !ok || version < 2 || version > 4 {
		return
	}
	body, pos, end := file, int64(10), min(10+size, file.size)
	unsync := flags&0x80 != 0
	if unsync && version < 4 {
		// The whole tag was changed so that nothing in it looks like the
		// start of sound. Sizes inside count the bytes before that change,
		// so undo it first; this is the one case that reads the whole tag.
		if size > maxWholeTag {
			return
		}
		raw := file.at(pos, int(end-pos))
		if raw == nil {
			return
		}
		plain := resync(raw)
		body, pos, end = &pieces{src: bytes.NewReader(plain), size: int64(len(plain))}, 0, int64(len(plain))
	}
	switch {
	case version == 2 && flags&0x40 != 0:
		return // compressed, in a way that was never defined
	case version == 3 && flags&0x40 != 0: // an extended header: step over it
		extra := body.at(pos, 4)
		if extra == nil {
			return
		}
		pos += 4 + int64(binary.BigEndian.Uint32(extra))
	case version == 4 && flags&0x40 != 0:
		extra := body.at(pos, 4)
		length, ok := synchsafe(extra)
		if extra == nil || !ok || length < 6 {
			return
		}
		pos += length
	}

	headLen := int64(10)
	if version == 2 {
		headLen = 6
	}
	released := ""
	for pos+headLen <= end {
		head := body.at(pos, int(headLen))
		if head == nil || head[0] == 0 {
			break // the rest is padding
		}
		var (
			id     string
			length int64
			format byte
		)
		if version == 2 {
			id, length = string(head[:3]), int64(head[3])<<16|int64(head[4])<<8|int64(head[5])
		} else {
			id, format = string(head[:4]), head[9]
			length = int64(binary.BigEndian.Uint32(head[4:8]))
			if version == 4 {
				length = id3v24Size(body, pos+headLen, end, head[4:8])
			}
		}
		pos += headLen
		if pos+length > end {
			break
		}
		if field := id3Fields[id]; field != 0 && length > 1 && length <= maxTextFrame {
			data := id3Body(body.at(pos, int(length)), version, format, unsync)
			if values := id3Text(data, version); len(values) > 0 {
				if field == tagReleased {
					released = yearOf(values[0])
				} else {
					t.set(field, values)
				}
			}
		}
		pos += length
	}
	fill(&t.Year, released)
}

// synchsafe reads a number written with seven bits to the byte, as the
// sizes of a tag are, so that no byte of it is 0xFF.
func synchsafe(b []byte) (int64, bool) {
	if len(b) != 4 || (b[0]|b[1]|b[2]|b[3])&0x80 != 0 {
		return 0, false
	}
	return int64(b[0])<<21 | int64(b[1])<<14 | int64(b[2])<<7 | int64(b[3]), true
}

// id3v24Size reads the size of a frame of version 2.4, which starts at
// data. It is written with seven bits to the byte, but some programs
// wrote it as a plain number. Where the two differ, the plain number is
// taken only if what follows it, and not the other, is a frame, the
// padding or the end of the tag.
func id3v24Size(body *pieces, data, end int64, b []byte) int64 {
	plain := int64(binary.BigEndian.Uint32(b))
	safe, ok := synchsafe(b)
	if !ok || safe == plain {
		return plain
	}
	// follows says what comes after a frame of this length: 2 for a
	// frame, 1 for the padding or the end of the tag, 0 for neither.
	follows := func(length int64) int {
		next := data + length
		if next >= end {
			if next == end {
				return 1
			}
			return 0
		}
		if first := body.at(next, 1); first == nil || first[0] == 0 {
			if first != nil {
				return 1
			}
			return 0
		}
		if id := body.at(next, 4); id != nil && strings.Trim(string(id), "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789") == "" {
			return 2
		}
		return 0
	}
	// A zero is found inside many a frame; four letters of a name are not.
	if follows(plain) > follows(safe) {
		return plain
	}
	return safe
}

// resync undoes "unsynchronisation": a zero byte was put after each 0xFF.
func resync(b []byte) []byte {
	if !bytes.Contains(b, []byte{0xFF, 0}) {
		return b
	}
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); i++ {
		out = append(out, b[i])
		if b[i] == 0xFF && i+1 < len(b) && b[i+1] == 0 {
			i++
		}
	}
	return out
}

// id3Body takes off what a frame's flags say was put around its content.
// It returns nil for a frame that is compressed or encrypted.
func id3Body(data []byte, version, format byte, unsync bool) []byte {
	drop := func(n int) {
		if len(data) < n {
			data = nil
		} else {
			data = data[n:]
		}
	}
	switch version {
	case 3:
		if format&0xC0 != 0 {
			return nil
		}
		if format&0x20 != 0 {
			drop(1) // the group the frame belongs to
		}
	case 4:
		if format&0x0C != 0 {
			return nil
		}
		if unsync || format&0x02 != 0 {
			data = resync(data)
		}
		if format&0x40 != 0 {
			drop(1) // the group
		}
		if format&0x01 != 0 {
			drop(4) // the size of the content, once more
		}
	}
	return data
}

// id3Text reads the content of a text frame: a byte that says how the
// text is written, then the text. Version 2.4 allows several values, with
// a zero between them; before it, what follows a zero is not text.
func id3Text(data []byte, version byte) []string {
	if len(data) < 2 {
		return nil
	}
	var text string
	switch body := data[1:]; data[0] {
	case 0:
		text = latin1(body)
	case 1:
		text = utf16Text(body, false)
	case 2:
		text = utf16Text(body, true)
	case 3:
		if text = string(body); !utf8.ValidString(text) {
			text = latin1(body) // not what it says it is
		}
	default:
		return nil
	}
	parts := strings.Split(text, "\x00")
	if version < 4 {
		parts = parts[:1]
	}
	var values []string
	for _, part := range parts {
		if part = tidyTag(part); part != "" {
			values = append(values, part)
		}
	}
	return values
}

// latin1 reads text of one byte to the character. Tags call it
// ISO 8859-1; Windows programs wrote their own, wider version of it.
func latin1(b []byte) string {
	text, err := charmap.Windows1252.NewDecoder().Bytes(b)
	if err != nil {
		return ""
	}
	return string(text)
}

// utf16Text reads text of two bytes to the unit. Its first unit may say
// which byte comes first; without it, bigEndian decides.
func utf16Text(b []byte, bigEndian bool) string {
	units := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		unit := uint16(b[i]) | uint16(b[i+1])<<8
		if bigEndian {
			unit = uint16(b[i])<<8 | uint16(b[i+1])
		}
		if i == 0 && unit == 0xFFFE {
			bigEndian, unit = !bigEndian, 0xFEFF // read the wrong way round
		}
		units = append(units, unit)
	}
	return string(utf16.Decode(units))
}

// tidyTag makes a value of a tag fit for one line: no byte order marks,
// no line breaks or other control characters, no spaces around it.
func tidyTag(text string) string {
	text = strings.Map(func(r rune) rune {
		switch {
		case r == 0xFEFF:
			return -1
		case unicode.IsControl(r), r == 0x2028, r == 0x2029: // the two line breaks that are not control characters
			return ' '
		}
		return r
	}, text)
	return strings.TrimSpace(text)
}

// set stores a value read from a frame. The first frame of a kind wins.
func (t *AudioTags) set(field tagField, values []string) {
	text := strings.Join(values, ", ")
	switch field {
	case tagTitle:
		fill(&t.Title, text)
	case tagArtist:
		fill(&t.Artist, text)
	case tagAlbum:
		fill(&t.Album, text)
	case tagAlbumArtist:
		fill(&t.AlbumArtist, text)
	case tagComposer:
		fill(&t.Composer, text)
	case tagGenre:
		names := make([]string, len(values))
		for i, value := range values {
			names[i] = genreName(value)
		}
		fill(&t.Genre, strings.Join(names, ", "))
	case tagTrack:
		for _, value := range values {
			if t.Track == 0 {
				t.Track, t.Tracks = partOf(value)
			}
		}
	case tagDisc:
		for _, value := range values {
			if t.Disc == 0 {
				t.Disc, t.Discs = partOf(value)
			}
		}
	case tagYear:
		for _, value := range values {
			fill(&t.Year, yearOf(value))
		}
	case tagBPM:
		for _, value := range values {
			if t.BPM == 0 {
				t.BPM = soundBeats(value)
			}
		}
	}
}

func fill(into *string, text string) {
	if *into == "" {
		*into = text
	}
}

// partOf reads "3/12": the third of twelve. The second number may be
// missing; a number that cannot be read is 0.
func partOf(text string) (n, of int) {
	first, second, _ := strings.Cut(text, "/")
	number := func(text string) int {
		n, err := strconv.Atoi(strings.TrimSpace(text))
		if err != nil || n < 0 || n > 99999 {
			return 0
		}
		return n
	}
	return number(first), number(second)
}

// yearOf takes the year from a date such as "2019-05-17" or "2019".
func yearOf(text string) string {
	if len(text) < 4 || strings.Trim(text[:4], "0123456789") != "" || text[:4] == "0000" {
		return ""
	}
	return text[:4]
}

// genreName turns a genre as tags write it into words. "(17)" and "17"
// stand for a name of the list below, and "(17)Hard Rock" for Hard Rock.
func genreName(text string) string {
	if strings.HasPrefix(text, "((") {
		return text[1:] // a name that starts with a bracket
	}
	ref, name := text, ""
	if inside, after, ok := strings.Cut(strings.TrimPrefix(text, "("), ")"); ok && strings.HasPrefix(text, "(") {
		ref, name = inside, strings.TrimSpace(after)
	}
	switch n, err := strconv.Atoi(ref); {
	case name != "" && !strings.HasPrefix(name, "("):
		return name
	case err == nil && n >= 0 && n < len(id3Genres) && strings.Trim(ref, "0123456789") == "":
		return id3Genres[n]
	case ref == "RX" && name == "":
		return "Remix"
	case ref == "CR" && name == "":
		return "Cover"
	}
	return text
}

// readID3v1 reads the tag in the last 128 bytes of the file, if there is
// one: fields of a fixed length, filled up with zeros or spaces.
func (t *AudioTags) readID3v1(file *pieces) {
	tag := file.at(file.size-128, 128)
	if tag == nil || string(tag[:3]) != "TAG" {
		return
	}
	fill(&t.Title, id3v1Text(tag, 3, 33))
	fill(&t.Artist, id3v1Text(tag, 33, 63))
	fill(&t.Album, id3v1Text(tag, 63, 93))
	fill(&t.Year, yearOf(id3v1Text(tag, 93, 97)))
	if t.Track == 0 && tag[125] == 0 {
		t.Track = int(tag[126]) // version 1.1: the end of the comment is the track
	}
	if genre := int(tag[127]); t.Genre == "" && genre < len(id3Genres) {
		t.Genre = id3Genres[genre]
	}
}

// id3v1Text reads a text of the old tag: letters of western Europe in a
// field of a fixed length, which zeros or spaces fill up.
func id3v1Text(tag []byte, from, to int) string {
	field := tag[from:to]
	if end := bytes.IndexByte(field, 0); end >= 0 {
		field = field[:end]
	}
	return tidyTag(latin1(field))
}

// id3Genres are the genres that tags name by number.
var id3Genres = [...]string{
	"Blues", "Classic Rock", "Country", "Dance", "Disco", "Funk", "Grunge", "Hip-Hop", "Jazz", "Metal", "New Age",
	"Oldies", "Other", "Pop", "R&B", "Rap", "Reggae", "Rock", "Techno", "Industrial", "Alternative", "Ska",
	"Death Metal", "Pranks", "Soundtrack", "Euro-Techno", "Ambient", "Trip-Hop", "Vocal", "Jazz+Funk", "Fusion",
	"Trance", "Classical", "Instrumental", "Acid", "House", "Game", "Sound Clip", "Gospel", "Noise", "AlternRock",
	"Bass", "Soul", "Punk", "Space", "Meditative", "Instrumental Pop", "Instrumental Rock", "Ethnic", "Gothic",
	"Darkwave", "Techno-Industrial", "Electronic", "Pop-Folk", "Eurodance", "Dream", "Southern Rock", "Comedy", "Cult",
	"Gangsta", "Top 40", "Christian Rap", "Pop/Funk", "Jungle", "Native American", "Cabaret", "New Wave", "Psychedelic",
	"Rave", "Showtunes", "Trailer", "Lo-Fi", "Tribal", "Acid Punk", "Acid Jazz", "Polka", "Retro", "Musical",
	"Rock & Roll", "Hard Rock", "Folk", "Folk-Rock", "National Folk", "Swing", "Fast Fusion", "Bebop", "Latin",
	"Revival", "Celtic", "Bluegrass", "Avantgarde", "Gothic Rock", "Progressive Rock", "Psychedelic Rock",
	"Symphonic Rock", "Slow Rock", "Big Band", "Chorus", "Easy Listening", "Acoustic", "Humour", "Speech", "Chanson",
	"Opera", "Chamber Music", "Sonata", "Symphony", "Booty Bass", "Primus", "Porn Groove", "Satire", "Slow Jam", "Club",
	"Tango", "Samba", "Folklore", "Ballad", "Power Ballad", "Rhythmic Soul", "Freestyle", "Duet", "Punk Rock",
	"Drum Solo", "A Cappella", "Euro-House", "Dance Hall", "Goa", "Drum & Bass", "Club-House", "Hardcore Techno",
	"Terror", "Indie", "BritPop", "Negerpunk", "Polsk Punk", "Beat", "Christian Gangsta Rap", "Heavy Metal",
	"Black Metal", "Crossover", "Contemporary Christian", "Christian Rock", "Merengue", "Salsa", "Thrash Metal",
	"Anime", "Jpop", "Synthpop", "Abstract", "Art Rock", "Baroque", "Bhangra", "Big Beat", "Breakbeat", "Chillout",
	"Downtempo", "Dub", "EBM", "Eclectic", "Electro", "Electroclash", "Emo", "Experimental", "Garage", "Global", "IDM",
	"Illbient", "Industro-Goth", "Jam Band", "Krautrock", "Leftfield", "Lounge", "Math Rock", "New Romantic",
	"Nu-Breakz", "Post-Punk", "Post-Rock", "Psytrance", "Shoegaze", "Space Rock", "Trop Rock", "World Music",
	"Neoclassical", "Audiobook", "Audio Theatre", "Neue Deutsche Welle", "Podcast", "Indie Rock", "G-Funk", "Dubstep",
	"Garage Rock", "Psybient",
}
