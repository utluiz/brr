package core

import (
	"encoding/binary"
	"math"
	"strconv"
	"strings"
	"time"
)

// SoundData is how a music file plays. A value that cannot be told is 0.
type SoundData struct {
	Duration time.Duration
	// Bitrate is how many kilobits a second of sound take, over the whole
	// file.
	Bitrate int

	err error // why the file could not be read
}

func (d *SoundData) failure() error { return d.err }

const (
	// soundMaxSeconds is the longest time that a Duration holds.
	soundMaxSeconds = float64(math.MaxInt64 / int64(time.Second))
	// soundMaxBitrate caps the kilobits a second: no sound takes more, and
	// a larger number comes from a damaged file.
	soundMaxBitrate = 1 << 24
	// soundMaxBeats caps the beats a minute of a song.
	soundMaxBeats = 9999
	// soundMaxBoxes is how many boxes of an M4A file are looked at.
	soundMaxBoxes = 64
	// mp3Window is how far behind its tag the sound of an MP3 file is
	// looked for: half a piece, so that the sound behind a short tag is in
	// the piece that the start of the file was read in.
	mp3Window = pieceSize / 2
)

// hasSoundData reports whether a file of this name is one whose length
// can be read: every kind of file whose tags are read.
func hasSoundData(name string) bool { return hasAudioTags(name) }

// readSound reads how long a music file plays, and how much of the file a
// second of its sound takes. How the file starts says which kind it is,
// whatever its name. A file of another kind gives zeros.
func readSound(file *pieces) SoundData {
	head := file.at(0, 12)
	switch {
	case head == nil:
		return SoundData{}
	case string(head[4:8]) == "ftyp":
		return soundOfMP4(file)
	case string(head[:4]) == "fLaC":
		return soundOfFLAC(file, 0)
	case string(head[:4]) == "OggS":
		return oggSound(file)
	case wavStarts(head):
		return wavSound(file)
	case aiffStarts(head):
		return aiffSound(file)
	case string(head) == asfHeader[:len(head)]:
		return asfSound(file)
	}
	// What is left is an MP3, whose sound follows its tag, or a FLAC behind
	// the tag of an MP3, where some programs put one.
	from := int64(0)
	if size, ok := synchsafe(head[6:10]); ok && string(head[:3]) == "ID3" {
		from = 10 + size
		if head[3] == 4 && head[5]&0x10 != 0 {
			from += 10 // a footer, which the size does not count
		}
		if mark := file.at(from, 4); mark != nil && string(mark) == "fLaC" {
			return soundOfFLAC(file, from)
		}
	}
	return mp3Sound(file, from)
}

// soundSpan is how long so many units of sound play at so many a second:
// samples, bytes or ticks. Numbers that give no time, as those of a
// damaged file, give 0.
func soundSpan(units, perSecond float64) time.Duration {
	seconds := units / perSecond
	if !(units > 0 && perSecond > 0 && seconds < soundMaxSeconds) {
		return 0
	}
	return time.Duration(math.Round(seconds * float64(time.Second)))
}

// soundRate is how many kilobits a second the sound takes when size bytes
// of it play for so long, rounded.
func soundRate(size int64, length time.Duration) int {
	if size <= 0 || length <= 0 {
		return 0
	}
	rate := math.Round(float64(size) * 8 / length.Seconds() / 1000)
	if rate > soundMaxBitrate {
		return 0
	}
	return int(rate)
}

// soundBeats reads the beats a minute of a song from a tag: "128", or
// "127.6" and "127,6", which are rounded. What is no number is 0.
func soundBeats(text string) int {
	beats, err := strconv.ParseFloat(strings.Replace(strings.TrimSpace(text), ",", ".", 1), 64)
	if err != nil || !(beats >= 0.5 && beats <= soundMaxBeats) {
		return 0
	}
	return int(math.Round(beats))
}

// The sound of an MP3 file is a row of frames. Each starts with four
// bytes that say how many kilobits a second it takes and how many samples
// a second it plays. A file whose frames differ in size says how many
// frames it has in a first frame without sound: a Xing header, named Info
// where all frames are of one size, or the VBRI header of other encoders.
// The formats: http://www.mp3-tech.org/programmer/frame_header.html and
// http://gabriel.mp3-tech.org/mp3infotag.html

// mp3Bitrates lists the kilobits a second that a frame names by a number
// from 1 to 14.
var mp3Bitrates = [...][15]int{
	{0, 32, 64, 96, 128, 160, 192, 224, 256, 288, 320, 352, 384, 416, 448}, // MPEG 1, layer I
	{0, 32, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 384},    // MPEG 1, layer II
	{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320},     // MPEG 1, layer III
	{0, 32, 48, 56, 64, 80, 96, 112, 128, 144, 160, 176, 192, 224, 256},    // MPEG 2 and 2.5, layer I
	{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160},         // MPEG 2 and 2.5, layers II and III
}

// mp3Frame is what the four bytes at the start of a frame say.
type mp3Frame struct {
	kind    byte // the version of MPEG and the layer: all frames of a file have the same
	rate    int  // samples a second
	bitrate int  // kilobits a second
	samples int  // how many samples the frame plays
	length  int  // how many bytes it takes
	side    int  // how many bytes lie between these four and a Xing header
}

// mp3FrameAt reads the start of a frame: eleven bits that are set, then
// its numbers. It reports false for bytes that are not the start of one,
// or that name a value no frame has.
func mp3FrameAt(b []byte) (mp3Frame, bool) {
	if len(b) < 4 || b[0] != 0xFF || b[1]&0xE0 != 0xE0 {
		return mp3Frame{}, false
	}
	version, layer := b[1]>>3&3, 4-b[1]>>1&3 // version 3 is MPEG 1, 2 is MPEG 2 and 0 is MPEG 2.5
	bitrate, rate := int(b[2]>>4), int(b[2]>>2&3)
	if version == 1 || layer == 4 || bitrate == 0 || bitrate == 15 || rate == 3 {
		return mp3Frame{}, false
	}
	frame := mp3Frame{kind: b[1] & 0x1E, rate: [...]int{44100, 48000, 32000}[rate], samples: 1152}
	row, mono, padding := int(layer)-1, b[3]>>6 == 3, int(b[2]>>1&1)
	if version != 3 {
		// MPEG 2 plays half the samples a second of MPEG 1, and MPEG 2.5
		// half of that; both make layer III frames of half the samples.
		frame.rate /= 2
		if version == 0 {
			frame.rate /= 2
		}
		row = min(row+3, 4)
		if layer == 3 {
			frame.samples = 576
		}
	}
	switch {
	case version != 3 && mono:
		frame.side = 9
	case version != 3 || mono:
		frame.side = 17
	default:
		frame.side = 32
	}
	frame.bitrate = mp3Bitrates[row][bitrate]
	if layer == 1 {
		frame.samples = 384
		frame.length = (12*frame.bitrate*1000/frame.rate + padding) * 4
	} else {
		frame.length = frame.samples/8*frame.bitrate*1000/frame.rate + padding
	}
	return frame, true
}

// mp3Sound reads the length of an MP3 file whose sound starts at from,
// or some way behind it. A frame is told from other bytes that look like
// one by the frame that follows it. Without a count of frames the length
// is that of frames of one size: the sound divided by what a second of
// the first frame takes. A tag at the end of the file counts as sound
// then, since finding it takes one more read. With a count, the bitrate
// is that of the frames that follow the one with the count.
func mp3Sound(file *pieces, from int64) SoundData {
	window := file.at(from, int(min(mp3Window, file.size-from)))
	for i := 0; i+4 <= len(window); i++ {
		frame, ok := mp3FrameAt(window[i:])
		if !ok || i+frame.length+4 > len(window) {
			continue
		}
		if next, ok := mp3FrameAt(window[i+frame.length:]); !ok || next.kind != frame.kind || next.rate != frame.rate {
			continue
		}
		sound := file.size - from - int64(i)
		frames, size, cut := mp3Count(window[i:], frame)
		if frames == 0 {
			return SoundData{Duration: soundSpan(float64(sound)*8, float64(frame.bitrate)*1000), Bitrate: frame.bitrate}
		}
		if size == 0 || size > sound {
			size = sound
		}
		samples, rate := float64(frames)*float64(frame.samples), float64(frame.rate)
		return SoundData{Duration: soundSpan(samples-float64(cut), rate), Bitrate: soundRate(size-int64(frame.length), soundSpan(samples, rate))}
	}
	return SoundData{}
}

// mp3Count reads how many frames and how many bytes of sound a file has,
// from the header that its first frame holds in place of sound. Both are
// 0 in a frame without such a header, and either is where the header
// leaves it out. cut is how many samples of those frames are not played:
// the ones that the encoder put before and after the sound to fill its
// frames.
func mp3Count(b []byte, frame mp3Frame) (frames, size, cut int64) {
	number := func(at int) int64 {
		if at+4 > len(b) {
			return 0
		}
		return int64(binary.BigEndian.Uint32(b[at:]))
	}
	xing, vbri := 4+frame.side, 4+32
	switch {
	case xing+8 <= len(b) && (string(b[xing:xing+4]) == "Xing" || string(b[xing:xing+4]) == "Info"):
		// Four bytes say what follows: 1 for the frames, 2 for the bytes, 4
		// for a table of a hundred places in the sound, 8 for its quality.
		flags, at := number(xing+4), xing+8
		if flags&1 != 0 {
			frames, at = number(at), at+4
		}
		if flags&2 != 0 {
			size, at = number(at), at+4
		}
		if flags&4 != 0 {
			at += 100
		}
		if flags&8 != 0 {
			at += 4
		}
		// LAME and ffmpeg go on with their name and, 21 bytes after its
		// start, the samples that they put before and after the sound, in
		// twelve bits each.
		if at+24 <= len(b) {
			switch string(b[at : at+4]) {
			case "LAME", "Lavf", "Lavc":
				cut = (int64(b[at+21])<<4 | int64(b[at+22])>>4) + (int64(b[at+22]&0x0F)<<8 | int64(b[at+23]))
			}
		}
	case vbri+18 <= len(b) && string(b[vbri:vbri+4]) == "VBRI":
		size, frames = number(vbri+10), number(vbri+14)
	}
	return frames, size, cut
}

// soundOfFLAC reads the length of a FLAC file that starts at from. Its
// first block (see flac.go) says how many samples it has and how many a
// second it plays; the sound is what follows the last block.
func soundOfFLAC(file *pieces, from int64) SoundData {
	info := file.at(from+4, 4+18)
	if info == nil || info[0]&0x7F != 0 {
		return SoundData{}
	}
	// Twenty bits of samples a second, eight of other things, and
	// thirty-six of samples.
	packed := binary.BigEndian.Uint64(info[14:])
	length := soundSpan(float64(packed&(1<<36-1)), float64(packed>>44))
	if length == 0 {
		return SoundData{}
	}
	pos := from + 4
	for block := 0; block < maxFLACBlocks; block++ {
		head := file.at(pos, 4)
		if head == nil {
			break
		}
		pos += 4 + (int64(head[1])<<16 | int64(head[2])<<8 | int64(head[3]))
		if head[0]&0x80 != 0 {
			break
		}
	}
	return SoundData{Duration: length, Bitrate: soundRate(file.size-pos, length)}
}

// soundOfMP4 reads the length of an M4A file (see mp4.go). The box
// moov/mvhd gives it as a count of ticks, and says how many ticks a second
// has; the sound is what the boxes called mdat hold. A file cut into more
// boxes than are looked at, as one made to be sent in parts, gives no
// bitrate.
func soundOfMP4(file *pieces) SoundData {
	var (
		length time.Duration
		sound  int64
		boxes  int
	)
	mp4Boxes(file, 0, file.size, func(kind string, start, end int64) bool {
		switch kind {
		case "mdat":
			sound += end - start
		case "moov":
			mp4Boxes(file, start, end, func(kind string, start, end int64) bool {
				if kind == "mvhd" {
					length = soundOfMvhd(file.at(start, int(min(end-start, 32))))
				}
				boxes++
				return kind != "mvhd" && boxes < soundMaxBoxes
			})
		}
		boxes++
		if boxes >= soundMaxBoxes {
			sound = 0
		}
		return boxes < soundMaxBoxes
	})
	return SoundData{Duration: length, Bitrate: soundRate(sound, length)}
}

// soundOfMvhd reads the length that the box mvhd gives. Its numbers take
// four bytes each, or eight in version 1 of the box, which a long film
// needs. A length of all ones stands for one that is not known.
func soundOfMvhd(b []byte) time.Duration {
	switch {
	case len(b) >= 32 && b[0] == 1:
		if ticks := binary.BigEndian.Uint64(b[24:]); ticks != math.MaxUint64 {
			return soundSpan(float64(ticks), float64(binary.BigEndian.Uint32(b[20:])))
		}
	case len(b) >= 20 && b[0] == 0:
		if ticks := binary.BigEndian.Uint32(b[16:]); ticks != math.MaxUint32 {
			return soundSpan(float64(ticks), float64(binary.BigEndian.Uint32(b[12:])))
		}
	}
	return 0
}
