package core

import (
	"bytes"
	"encoding/binary"
	"math"
)

// An Ogg file is a row of pages. Each page starts with "OggS", says which
// stream it belongs to and how many samples that stream has played at its
// end, and holds up to 255 segments of up to 255 bytes. A packet is a run
// of segments that ends with one of fewer than 255 bytes; it goes on in
// the next page of its stream when the page ends before it does. The
// first packet of a stream says what the stream holds: Vorbis, Opus or
// FLAC. The second one holds the tags, as the lines that a FLAC file has
// (see flac.go).
// The formats: https://www.rfc-editor.org/rfc/rfc3533,
// https://xiph.org/vorbis/doc/Vorbis_I_spec.html,
// https://www.rfc-editor.org/rfc/rfc7845 and https://xiph.org/flac/ogg_mapping.html

const (
	// oggMaxPage is the size of the largest page: a head of 27 bytes, 255
	// sizes and as many segments of 255 bytes.
	oggMaxPage = 27 + 255 + 255*255
	// oggMaxStreams is how many streams a file may start with: one of
	// sound, or a film's pictures, sound and words.
	oggMaxStreams = 16
	// oggMaxPages is how many pages are looked at to read the tags.
	oggMaxPages = 1024
	// oggMaxLines caps the lines of tags that are kept, in bytes.
	oggMaxLines = 1 << 20
)

// oggPage is the head of a page.
type oggPage struct {
	flags  byte   // 1: its first segment goes on with a packet; 2: it starts a stream
	serial uint32 // names its stream
	number uint32 // counts the pages of its stream
	sizes  []byte // of its segments
	data   int64  // where its segments start in the file
	end    int64  // and where they end
}

// oggPageAt reads the head of the page at pos.
func oggPageAt(file *pieces, pos int64) (oggPage, bool) {
	head := file.at(pos, 27)
	if head == nil || string(head[:4]) != "OggS" || head[4] != 0 {
		return oggPage{}, false
	}
	page := oggPage{flags: head[5], serial: binary.LittleEndian.Uint32(head[14:]), number: binary.LittleEndian.Uint32(head[18:])}
	if count := int(head[26]); count > 0 {
		if page.sizes = file.at(pos+27, count); page.sizes == nil {
			return oggPage{}, false
		}
	}
	page.data = pos + 27 + int64(len(page.sizes))
	page.end = page.data
	for _, size := range page.sizes {
		page.end += int64(size)
	}
	return page, true
}

// oggStream is the stream of sound of a file.
type oggStream struct {
	serial uint32
	rate   float64 // samples a second, as its pages count them
	skip   uint64  // samples at its start that are not played
	mark   string  // what its packet of tags starts with; a FLAC's starts with the head of a block
	next   int64   // where the page after its first one starts
}

// oggStreamOf finds the stream of sound among the streams that a file
// starts with, each with a page of its own.
func oggStreamOf(file *pieces) (oggStream, bool) {
	pos := int64(0)
	for stream := 0; stream < oggMaxStreams; stream++ {
		page, ok := oggPageAt(file, pos)
		if !ok || page.flags&2 == 0 {
			break
		}
		found := oggStream{serial: page.serial, next: page.end}
		switch first := file.at(page.data, int(min(page.end-page.data, 30))); {
		case len(first) >= 16 && string(first[:7]) == "\x01vorbis":
			found.rate, found.mark = float64(binary.LittleEndian.Uint32(first[12:])), "\x03vorbis"
			return found, true
		case len(first) >= 12 && string(first[:8]) == "OpusHead":
			// Opus counts 48000 samples a second, whatever went in, and
			// says how many of the first ones only start it up.
			found.rate, found.skip, found.mark = 48000, uint64(binary.LittleEndian.Uint16(first[10:])), "OpusTags"
			return found, true
		case len(first) >= 30 && string(first[:5]) == "\x7fFLAC" && string(first[9:13]) == "fLaC":
			// The first block of a FLAC file: see soundOfFLAC.
			found.rate = float64(binary.BigEndian.Uint32(first[26:]) >> 4 & 0xFFFFF)
			return found, true
		}
		pos = page.end
	}
	return oggStream{}, false
}

// oggPacket reads a packet from its start on, through the pages that cut
// it into parts.
type oggPacket struct {
	file   *pieces
	serial uint32 // of its stream
	next   int64  // where the page after this one starts
	pages  int    // how many pages were looked at
	begun  bool   // whether a part of it was found: the pages of the others are marked
	last   bool   // whether it ends in this page
	number uint32 // of this page
	whole  int64  // how many segments this page has, when they hold nothing but a part that does not end
	walked bool   // whether a step over pages failed: see skip
	pos    int64  // where it goes on in the file
	left   int64  // how many bytes of it this page has from there
}

// turn goes to the part of the packet in the next page of its stream. It
// reports false when the packet has ended, or the pages have.
func (p *oggPacket) turn() bool {
	for !p.last && p.pages < oggMaxPages {
		p.pages++
		page, ok := oggPageAt(p.file, p.next)
		if !ok {
			break
		}
		p.next = page.end
		if page.serial != p.serial {
			continue // a page of another stream
		}
		if (page.flags&1 != 0) != p.begun {
			break
		}
		p.begun, p.number, p.pos, p.left, p.whole = true, page.number, page.data, 0, int64(len(page.sizes))
		for _, size := range page.sizes {
			p.left += int64(size)
			if size < 255 {
				p.last, p.whole = true, 0
				break
			}
		}
		return true
	}
	p.last = true
	return false
}

// read returns the next n bytes of the packet, or nil when it has fewer.
func (p *oggPacket) read(n int) []byte {
	switch {
	case n == 0:
		return []byte{}
	case int64(n) <= p.left:
		p.pos, p.left = p.pos+int64(n), p.left-int64(n)
		return p.file.at(p.pos-int64(n), n)
	}
	out := make([]byte, 0, n)
	for len(out) < n {
		if p.left == 0 {
			if !p.turn() {
				return nil
			}
			continue
		}
		part := p.file.at(p.pos, int(min(int64(n-len(out)), p.left)))
		if part == nil {
			return nil
		}
		out = append(out, part...)
		p.pos, p.left = p.pos+int64(len(part)), p.left-int64(len(part))
	}
	return out
}

// skip steps over the next n bytes of the packet. A cover picture is a
// line of the tags, and fills many pages. Pages in a row that hold only a
// part of one packet are all of one size, as the programs that write them
// fill each page up: the page that n leads to is then looked for where
// such pages would put it, and those between are not read. Where it is
// not there, the pages are gone through one by one.
func (p *oggPacket) skip(n int64) bool {
	for n > p.left {
		n -= p.left
		p.left = 0
		if n > p.file.size-p.next {
			p.last = true // the file ends before the packet does
			return false
		}
		if pages := n / max(p.whole*255, 1); p.whole > 0 && pages > 0 && !p.walked {
			there := p.next + pages*(27+p.whole*256)
			head := p.file.at(there, 27)
			if head != nil && string(head[:4]) == "OggS" && head[5]&1 != 0 && binary.LittleEndian.Uint32(head[14:]) == p.serial &&
				binary.LittleEndian.Uint32(head[18:]) == p.number+1+uint32(pages) {
				p.next, n = there, n-pages*p.whole*255
			} else {
				p.walked = true
			}
		}
		if !p.turn() {
			return false
		}
	}
	p.pos, p.left = p.pos+n, p.left-n
	return true
}

// starts reports whether the packet starts as the tags of its stream do.
func (p *oggPacket) starts(mark string) bool {
	if mark == "" {
		// A block of a FLAC file: its kind, 4 for the tags, and its size.
		head := p.read(4)
		return head != nil && head[0]&0x7F == 4
	}
	head := p.read(len(mark))
	return head != nil && string(head) == mark
}

// oggLines goes through the lines of tags in a packet: the name of the
// program that wrote them, how many lines there are, then each line, all
// preceded by their length (see readComments). keep gets every line that
// is short enough to be a value. The others are stepped over, and all of
// them are when keep is nil. It reports whether the packet has the lines
// that it says.
func oggLines(p *oggPacket, keep func(line []byte)) bool {
	number := func() (int64, bool) {
		b := p.read(4)
		if b == nil {
			return 0, false
		}
		return int64(binary.LittleEndian.Uint32(b)), true
	}
	vendor, ok := number()
	if !ok || !p.skip(vendor) {
		return false
	}
	lines, ok := number()
	for lines = min(lines, maxFLACLines); ok && lines > 0; lines-- {
		length, found := number()
		switch {
		case !found:
			return false
		case keep == nil || length > maxTextFrame:
			if !p.skip(length) {
				return false
			}
		default:
			line := p.read(int(length))
			if line == nil {
				return false
			}
			keep(line)
		}
	}
	return ok
}

// oggTags reads the tags of an Ogg file. The lines that can be values are
// taken out of their packet and read as a FLAC's are.
func oggTags(file *pieces) AudioTags {
	var tags AudioTags
	stream, ok := oggStreamOf(file)
	if !ok {
		return tags
	}
	packet := oggPacket{file: file, serial: stream.serial, next: stream.next}
	if !packet.starts(stream.mark) {
		return tags
	}
	lines, count := make([]byte, 8), uint32(0) // no name of a program, then the number of lines
	oggLines(&packet, func(line []byte) {
		if len(lines)+len(line) <= oggMaxLines {
			lines = append(binary.LittleEndian.AppendUint32(lines, uint32(len(line))), line...)
			count++
		}
	})
	binary.LittleEndian.PutUint32(lines[4:], count)
	tags.readComments(&pieces{src: bytes.NewReader(lines), size: int64(len(lines))}, 0, int64(len(lines)))
	return tags
}

// oggSound reads the length of an Ogg file: the last page of its stream
// says how many samples the stream has played. That page is at the end of
// the file, which alone is read for it. The sound is what follows the
// tags.
func oggSound(file *pieces) SoundData {
	stream, ok := oggStreamOf(file)
	if !ok {
		return SoundData{}
	}
	start := int64(0)
	if packet := (oggPacket{file: file, serial: stream.serial, next: stream.next}); packet.starts(stream.mark) && oggLines(&packet, nil) {
		start = packet.pos
	}
	n := int(min(file.size, oggMaxPage))
	tail := file.at(file.size-int64(n), n)
	for at := bytes.LastIndex(tail, []byte("OggS")); at >= 0; at = bytes.LastIndex(tail[:at], []byte("OggS")) {
		if at+27 > len(tail) || tail[at+4] != 0 || binary.LittleEndian.Uint32(tail[at+14:]) != stream.serial {
			continue
		}
		// A page on which no packet ends has all ones here.
		samples := binary.LittleEndian.Uint64(tail[at+6:])
		if samples == math.MaxUint64 || samples < stream.skip {
			continue
		}
		length := soundSpan(float64(samples-stream.skip), stream.rate)
		return SoundData{Duration: length, Bitrate: soundRate(file.size-start, length)}
	}
	return SoundData{}
}
