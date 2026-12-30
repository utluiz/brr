package core

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"time"
	"unicode/utf8"
)

// A WAV file and an AIFF file are made alike: twelve bytes that name the
// kind of file, then chunks. Each chunk has a name of four letters, its
// size and what it holds, and a byte to fill it up after an odd size. A
// WAV writes its sizes with the small end first, an AIFF with the large
// end first.
//
// The tags of a WAV file are texts in a list called INFO, and the tag of
// an MP3 (see id3.go) in a chunk "id3 ". Its chunk "fmt " says how the
// sound in the chunk "data" is written. A WAV of more than 4 GB starts
// with "RF64", and gives the size of its sound in a chunk "ds64".
//
// An AIFF file has the texts NAME and AUTH and the tag of an MP3 in a
// chunk "ID3 ". Its chunk COMM says how the sound in the chunk SSND is
// written.
// The formats: https://www.mmsp.ece.mcgill.ca/Documents/AudioFormats/WAVE/WAVE.html,
// https://tech.ebu.ch/docs/tech/tech3306.pdf and
// https://www.mmsp.ece.mcgill.ca/Documents/AudioFormats/AIFF/AIFF.html

// riffMaxChunks is how many chunks of a file, or of a list in it, are
// looked at.
const riffMaxChunks = 256

// wavFields names the texts of a WAV file that are read, and aiffFields
// those of an AIFF file.
var (
	wavFields = map[string]tagField{
		"INAM": tagTitle, "IART": tagArtist, "IPRD": tagAlbum, "ICRD": tagYear, "IGNR": tagGenre, "ITRK": tagTrack, "IPRT": tagTrack,
	}
	aiffFields = map[string]tagField{"NAME": tagTitle, "AUTH": tagArtist}
)

// wavStarts reports whether a file that starts with these twelve bytes is
// a WAV, and aiffStarts whether it is an AIFF.
func wavStarts(head []byte) bool {
	return (string(head[:4]) == "RIFF" || string(head[:4]) == "RF64") && string(head[8:12]) == "WAVE"
}

func aiffStarts(head []byte) bool {
	return string(head[:4]) == "FORM" && (string(head[8:12]) == "AIFF" || string(head[8:12]) == "AIFC")
}

// riffChunks visits the chunks between from and to, until visit says to
// stop. start and end are those of what a chunk holds. A chunk is stepped
// over, not read: the sound is one. A chunk that says it ends after the
// file does, as the sound of a file that is not finished, is the last.
func riffChunks(file *pieces, order binary.ByteOrder, from, to int64, visit func(kind string, start, end int64) bool) {
	long := int64(0) // the size of the sound in a WAV of more than 4 GB
	pos := from
	for chunk := 0; chunk < riffMaxChunks && pos+8 <= to; chunk++ {
		head := file.at(pos, 8)
		if head == nil {
			return
		}
		kind, size, start := string(head[:4]), int64(order.Uint32(head[4:])), pos+8
		switch kind {
		case "ds64": // sizes of eight bytes: that of the file, then that of the sound
			if wide := file.at(start+8, 8); wide != nil {
				long = int64(binary.LittleEndian.Uint64(wide) & math.MaxInt64)
			}
		case "data":
			if size == math.MaxUint32 && long > 0 {
				size = min(long, file.size)
			}
		}
		if !visit(kind, start, start+size) {
			return
		}
		pos = start + size + size&1
	}
}

// riffReader reads a file from a place in it on, through its pieces.
type riffReader struct {
	file  *pieces
	start int64
}

func (r riffReader) ReadAt(b []byte, off int64) (int, error) {
	part := r.file.at(r.start+off, len(b))
	if part == nil {
		return 0, io.EOF // the file keeps the reason
	}
	return copy(b, part), nil
}

// riffText reads a chunk of text, up to its first zero byte. Old programs
// wrote it in the letters of their Windows; it is read as UTF-8 where it
// is valid as such.
func riffText(file *pieces, start, end int64) string {
	if end-start > maxTextFrame {
		return ""
	}
	b := file.at(start, int(end-start))
	if zero := bytes.IndexByte(b, 0); zero >= 0 {
		b = b[:zero]
	}
	if !utf8.Valid(b) {
		return tidyTag(latin1(b))
	}
	return tidyTag(string(b))
}

// riffTags reads the tags of a WAV or an AIFF file: the chunks of text
// that fields names, which a WAV keeps in a list, and the tag of an MP3.
// The tag says how its text is written and holds more, so it comes
// first, wherever it is in the file, and the texts fill what it left
// empty.
func riffTags(file *pieces, order binary.ByteOrder, fields map[string]tagField, listed bool) AudioTags {
	var tags, texts AudioTags
	text := func(kind string, start, end int64) bool {
		if field := fields[kind]; field != 0 {
			if value := riffText(file, start, end); value != "" {
				texts.set(field, []string{value})
			}
		}
		return true
	}
	riffChunks(file, order, 12, file.size, func(kind string, start, end int64) bool {
		switch {
		case kind == "id3 " || kind == "ID3 ":
			// The tag is read as a file of its own, which starts with what
			// was read of this one.
			tags.readID3v2(&pieces{src: riffReader{file, start}, size: end - start, off: file.off - start, buf: file.buf})
		case !listed:
			text(kind, start, end)
		case kind == "LIST":
			if list := file.at(start, 4); list != nil && string(list) == "INFO" {
				riffChunks(file, order, start+4, end, text)
			}
		}
		return true
	})
	fill(&tags.Title, texts.Title)
	fill(&tags.Artist, texts.Artist)
	fill(&tags.Album, texts.Album)
	fill(&tags.Genre, texts.Genre)
	fill(&tags.Year, texts.Year)
	if tags.Track == 0 {
		tags.Track, tags.Tracks = texts.Track, texts.Tracks
	}
	return tags
}

// wavTags reads the tags of a WAV file, and aiffTags those of an AIFF
// file.
func wavTags(file *pieces) AudioTags { return riffTags(file, binary.LittleEndian, wavFields, true) }

func aiffTags(file *pieces) AudioTags { return riffTags(file, binary.BigEndian, aiffFields, false) }

// wavSound reads the length of a WAV file: the size of its sound divided
// by the bytes that a second takes. Sound that is not compressed takes as
// many bytes a second as it has samples, times the size of one sample of
// every channel; other sound says how many bytes a second it takes.
func wavSound(file *pieces) SoundData {
	var second, sound int64
	riffChunks(file, binary.LittleEndian, 12, file.size, func(kind string, start, end int64) bool {
		switch kind {
		case "fmt ":
			if b := file.at(start, 16); b != nil && end-start >= 16 {
				format, rate, sample := binary.LittleEndian.Uint16(b), int64(binary.LittleEndian.Uint32(b[4:])), int64(binary.LittleEndian.Uint16(b[12:]))
				second = int64(binary.LittleEndian.Uint32(b[8:]))
				if (format == 1 || format == 3) && rate*sample > 0 { // whole numbers, or numbers with a fraction
					second = rate * sample
				}
			}
		case "data":
			sound = min(end, file.size) - start
		}
		return kind != "data"
	})
	length := soundSpan(float64(sound), float64(second))
	return SoundData{Duration: length, Bitrate: soundRate(sound, length)}
}

// aiffSound reads the length of an AIFF file: its chunk COMM says how many
// samples each channel has, and how many a second it plays. Sound that
// is compressed the way named ima4 counts packets of 64 samples there.
// The sound follows eight bytes of its chunk.
func aiffSound(file *pieces) SoundData {
	var (
		length time.Duration
		sound  int64
	)
	riffChunks(file, binary.BigEndian, 12, file.size, func(kind string, start, end int64) bool {
		switch kind {
		case "COMM":
			if b := file.at(start, int(min(end-start, 22))); len(b) >= 18 {
				samples := float64(binary.BigEndian.Uint32(b[2:]))
				if len(b) == 22 && string(b[18:]) == "ima4" {
					samples *= 64
				}
				length = soundSpan(samples, aiffRate(b[8:18]))
			}
		case "SSND":
			sound = min(end, file.size) - start - 8
		}
		return length == 0 || sound == 0
	})
	return SoundData{Duration: length, Bitrate: soundRate(sound, length)}
}

// aiffRate reads the samples a second of an AIFF file. They are written
// in ten bytes, as a number with a fraction: fifteen bits of exponent
// after the sign, then sixty-four bits whose first one stands for 1.
func aiffRate(b []byte) float64 {
	return math.Ldexp(float64(binary.BigEndian.Uint64(b[2:])), int(binary.BigEndian.Uint16(b)&0x7FFF)-16383-63)
}
