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
	"unicode/utf16"
)

// imageOf reads a picture that is in memory. The place of a photo is
// rounded to the five digits a name gets.
func imageOf(data []byte) ImageData {
	d := readImage(&pieces{src: bytes.NewReader(data), size: int64(len(data))})
	d.Latitude, d.Longitude = math.Round(d.Latitude*1e5)/1e5, math.Round(d.Longitude*1e5)/1e5
	return d
}

func picture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "image", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// The files in testdata/image are small pictures of two colours, written
// by other programs. The ones named imageio are from ImageIO of macOS
// 27.2, through testdata/image/photos.swift, which gives them the values
// below; sips reads the same camera and size back. The ones named ffmpeg
// are one frame of ffmpeg 9.0's test picture: -f lavfi -i
// testsrc=size=37x21 -frames:v 1.
func TestPicturesWrittenByOtherPrograms(t *testing.T) {
	whole := ImageData{Width: 32, Height: 24, Taken: clockTime(2019, 5, 17, 14, 3, 5), Make: "Canon", Model: "Canon EOS R5",
		Lens: "RF50mm F1.8 STM", ISO: 400, Aperture: 2.8, FocalLength: 50, ExposureTop: 1, ExposureBottom: 250,
		Latitude: -23.55052, Longitude: -46.63331, Placed: true,
		Title: "Praça da Sé", Author: "Ana Souza", Keywords: "são paulo, praça", Rating: 4}
	larger := whole
	larger.Width, larger.Height = 64, 48
	// A phone held upright stores the picture lying down: 32x24, or 64x48.
	upright := ImageData{Width: 24, Height: 32, Taken: clockTime(2021, 12, 31, 23, 59, 58), Make: "Apple", Model: "iPhone 15 Pro"}
	tall := upright
	tall.Width, tall.Height = 48, 64
	for name, want := range map[string]ImageData{
		"imageio.jpg":          whole,
		"imageio.tif":          whole,
		"imageio.png":          whole,
		"imageio.heic":         larger,
		"imageio.avif":         larger,
		"imageio-upright.jpg":  upright,
		"imageio-upright.tif":  upright,
		"imageio-upright.heic": tall,
		// No date of a shot, so the date the picture became a file.
		"imageio-scan.jpg":  {Width: 32, Height: 24, Taken: clockTime(2001, 2, 3, 4, 5, 6)},
		"imageio-plain.jpg": {Width: 32, Height: 24},
		"imageio-plain.png": {Width: 32, Height: 24},
		"imageio.gif":       {Width: 33, Height: 21},
		"imageio.bmp":       {Width: 33, Height: 21},
		"imageio.psd":       {Width: 33, Height: 21},
		"ffmpeg.jpg":        {Width: 37, Height: 21},
		"ffmpeg.png":        {Width: 37, Height: 21},
		"ffmpeg.gif":        {Width: 37, Height: 21},
		"ffmpeg.bmp":        {Width: 37, Height: 21},
		"ffmpeg.tif":        {Width: 37, Height: 21},
	} {
		if got := imageOf(picture(t, name)); got != want {
			t.Errorf("%s:\n got %+v\nwant %+v", name, got, want)
		}
	}
	// A file that is not there carries the reason, as a song does.
	file, done := openPieces(filepath.Join("testdata", "image", "missing.jpg"))
	defer done()
	if got := readImage(file); file.err == nil || got != (ImageData{}) {
		t.Errorf("a file that is not there: %+v, %v", got, file.err)
	}
}

// tiffMaker writes a TIFF by hand: directories of entries, with the
// values that do not fit in an entry after each directory.
type tiffMaker struct {
	order interface {
		binary.ByteOrder
		binary.AppendByteOrder
	}
	mark  uint16
	extra []byte // what a maker puts between the start and the first directory
}

type tiffDir struct {
	lines []tiffLine
	next  *tiffDir
	at    uint32
}

type tiffLine struct {
	tag, kind uint16
	count     uint32
	data      []byte
	under     []*tiffDir // the directories the entry points to
}

func (m *tiffMaker) text(tag uint16, s string) tiffLine {
	return tiffLine{tag: tag, kind: tiffText, count: uint32(len(s) + 1), data: append([]byte(s), 0)}
}

func (m *tiffMaker) shorts(tag uint16, values ...uint16) tiffLine {
	var data []byte
	for _, v := range values {
		data = m.order.AppendUint16(data, v)
	}
	return tiffLine{tag: tag, kind: tiffShort, count: uint32(len(values)), data: data}
}

func (m *tiffMaker) longs(tag uint16, values ...uint32) tiffLine {
	var data []byte
	for _, v := range values {
		data = m.order.AppendUint32(data, v)
	}
	return tiffLine{tag: tag, kind: tiffLong, count: uint32(len(values)), data: data}
}

// ratios takes each fraction as its top and its bottom.
func (m *tiffMaker) ratios(tag uint16, values ...uint32) tiffLine {
	line := m.longs(tag, values...)
	line.kind, line.count = tiffRatio, uint32(len(values)/2)
	return line
}

func (m *tiffMaker) bytes(tag uint16, data []byte) tiffLine {
	return tiffLine{tag: tag, kind: tiffByte, count: uint32(len(data)), data: data}
}

func (m *tiffMaker) dirs(tag uint16, under ...*tiffDir) tiffLine {
	return tiffLine{tag: tag, kind: tiffLong, count: uint32(len(under)), under: under}
}

// file lays the directories out one after another and writes them.
func (m *tiffMaker) file(first *tiffDir) []byte {
	var all []*tiffDir
	var gather func(d *tiffDir)
	gather = func(d *tiffDir) {
		for ; d != nil; d = d.next {
			all = append(all, d)
			for _, line := range d.lines {
				for _, under := range line.under {
					gather(under)
				}
			}
		}
	}
	gather(first)
	at := uint32(8 + len(m.extra))
	for _, d := range all {
		d.at = at
		at += uint32(2 + 12*len(d.lines) + 4)
		for _, line := range d.lines {
			if n := max(len(line.data), 4*len(line.under)); n > 4 {
				at += uint32(n + n&1)
			}
		}
	}
	out := []byte("II")
	if m.order.String() == "BigEndian" {
		out = []byte("MM")
	}
	out = m.order.AppendUint16(out, m.mark)
	out = m.order.AppendUint32(out, uint32(8+len(m.extra)))
	out = append(out, m.extra...)
	for _, d := range all {
		out = m.order.AppendUint16(out, uint16(len(d.lines)))
		outside := d.at + uint32(2+12*len(d.lines)+4)
		var after []byte
		for _, line := range d.lines {
			data := line.data
			for _, under := range line.under {
				data = m.order.AppendUint32(data, under.at)
			}
			out = m.order.AppendUint16(out, line.tag)
			out = m.order.AppendUint16(out, line.kind)
			out = m.order.AppendUint32(out, line.count)
			if len(data) <= 4 {
				out = append(out, append(data, 0, 0, 0, 0)[:4]...)
				continue
			}
			out = m.order.AppendUint32(out, outside+uint32(len(after)))
			after = append(after, data...)
			if len(data)%2 == 1 {
				after = append(after, 0)
			}
		}
		next := uint32(0)
		if d.next != nil {
			next = d.next.at
		}
		out = m.order.AppendUint32(out, next)
		out = append(out, after...)
	}
	return out
}

func jpegSegment(mark byte, data []byte) []byte {
	return append(binary.BigEndian.AppendUint16([]byte{0xFF, mark}, uint16(len(data)+2)), data...)
}

// jpegOf is a JPEG of a size with these segments before its picture.
func jpegOf(width, height uint16, segments ...[]byte) []byte {
	out := append([]byte{0xFF, 0xD8}, bytes.Join(segments, nil)...)
	size := binary.BigEndian.AppendUint16(binary.BigEndian.AppendUint16([]byte{8}, height), width)
	out = append(out, jpegSegment(0xC0, append(size, 3, 1, 0x11, 0, 2, 0x11, 1, 3, 0x11, 1))...)
	return append(out, 0xFF, 0xDA, 0, 2, 0xFF, 0xD9)
}

func jpegExif(tiff []byte) []byte { return jpegSegment(0xE1, append([]byte("Exif\x00\x00"), tiff...)) }

func jpegXMP(packet string) []byte {
	return jpegSegment(0xE1, append([]byte("http://ns.adobe.com/xap/1.0/\x00"), packet...))
}

// xmpPacket wraps properties in the description of a packet.
func xmpPacket(attributes, properties string) string {
	return `<?xpacket begin="" id="W5M0MpCehiHzreSzNTczkc9d"?><x:xmpmeta xmlns:x="adobe:ns:meta/">` +
		`<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><rdf:Description rdf:about=""` +
		` xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:xmp="http://ns.adobe.com/xap/1.0/"` +
		` xmlns:photoshop="http://ns.adobe.com/photoshop/1.0/" xmlns:exif="http://ns.adobe.com/exif/1.0/" ` + attributes + `>` +
		properties + `</rdf:Description></rdf:RDF></x:xmpmeta><?xpacket end="w"?>`
}

// The raw files of cameras are TIFFs that keep the photo away from the
// first directory. These are laid out as each maker does; the real files
// they were checked against are too large to keep here.
func TestTheSizeOfARawPhoto(t *testing.T) {
	little := &tiffMaker{order: binary.LittleEndian, mark: 42}
	big := &tiffMaker{order: binary.BigEndian, mark: 42}
	canon := &tiffMaker{order: binary.LittleEndian, mark: 42, extra: []byte("CR\x02\x00\x00\x00\x00\x00")}
	panasonic := &tiffMaker{order: binary.LittleEndian, mark: 0x55}
	olympus := &tiffMaker{order: binary.LittleEndian, mark: 0x4F52}
	shot := func(m *tiffMaker, more ...tiffLine) *tiffDir {
		return &tiffDir{lines: append([]tiffLine{m.text(0x9003, "2019:05:17 14:03:05")}, more...)}
	}
	for _, c := range []struct {
		name string
		file []byte
		want ImageData
	}{
		{"DNG: a thumbnail first, the photo under it, with the part to show",
			little.file(&tiffDir{lines: []tiffLine{
				little.longs(0x00FE, 1), little.longs(0x0100, 256), little.longs(0x0101, 171),
				little.text(0x010F, "Leica"), little.text(0x0110, "M11"),
				little.dirs(0x014A, &tiffDir{lines: []tiffLine{little.longs(0x0100, 6048), little.longs(0x0101, 4024), little.longs(0xC620, 6000, 4000)}}),
				little.dirs(0x8769, shot(little)),
			}}),
			ImageData{Width: 6000, Height: 4000, Taken: clockTime(2019, 5, 17, 14, 3, 5), Make: "Leica", Model: "M11"}},
		{"NEF: the large end first, two pictures under the thumbnail, on its side",
			big.file(&tiffDir{lines: []tiffLine{
				big.longs(0x00FE, 1), big.longs(0x0100, 160), big.longs(0x0101, 120),
				big.text(0x010F, "NIKON CORPORATION"), big.text(0x0110, "NIKON D750"), big.shorts(0x0112, 8),
				big.dirs(0x014A,
					&tiffDir{lines: []tiffLine{big.longs(0x0100, 570), big.longs(0x0101, 375)}},
					&tiffDir{lines: []tiffLine{big.longs(0x0100, 6032), big.longs(0x0101, 4032)}}),
				big.dirs(0x8769, shot(big, big.shorts(0x8827, 800))),
			}}),
			ImageData{Width: 4032, Height: 6032, Taken: clockTime(2019, 5, 17, 14, 3, 5), Make: "NIKON CORPORATION", Model: "NIKON D750", ISO: 800}},
		{"CR2: a preview first and a thumbnail after it; the size is with the shot",
			canon.file(&tiffDir{
				lines: []tiffLine{
					canon.shorts(0x0100, 1536), canon.shorts(0x0101, 1024), canon.text(0x010F, "Canon"), canon.text(0x0110, "Canon EOS 80D"),
					canon.dirs(0x8769, shot(canon, canon.shorts(0xA002, 6000), canon.shorts(0xA003, 4000))),
				},
				next: &tiffDir{lines: []tiffLine{canon.shorts(0x0100, 160), canon.shorts(0x0101, 120)}},
			}),
			ImageData{Width: 6000, Height: 4000, Taken: clockTime(2019, 5, 17, 14, 3, 5), Make: "Canon", Model: "Canon EOS 80D"}},
		{"RW2: the edges of the photo on the sensor",
			panasonic.file(&tiffDir{lines: []tiffLine{
				panasonic.shorts(0x0004, 4), panasonic.shorts(0x0005, 8), panasonic.shorts(0x0006, 2740), panasonic.shorts(0x0007, 3656),
				panasonic.text(0x010F, "Panasonic"), panasonic.text(0x0110, "DMC-LX3"),
			}}),
			ImageData{Width: 3648, Height: 2736, Make: "Panasonic", Model: "DMC-LX3"}},
		{"ORF: a mark of its own",
			olympus.file(&tiffDir{lines: []tiffLine{olympus.shorts(0x0100, 4640), olympus.shorts(0x0101, 3472), olympus.text(0x0110, "E-M10")}}),
			ImageData{Width: 4640, Height: 3472, Model: "E-M10"}},
		{"a plain TIFF with a second page",
			little.file(&tiffDir{lines: []tiffLine{little.shorts(0x0100, 800), little.shorts(0x0101, 600)},
				next: &tiffDir{lines: []tiffLine{little.shorts(0x0100, 80), little.shorts(0x0101, 60)}}}),
			ImageData{Width: 800, Height: 600}},
		{"a mark that is no TIFF's", (&tiffMaker{order: binary.LittleEndian, mark: 43}).file(&tiffDir{lines: []tiffLine{little.shorts(0x0100, 800), little.shorts(0x0101, 600)}}), ImageData{}},
	} {
		if got := imageOf(c.file); got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

// What a camera writes about the shot and the place, value by value.
func TestWhatACameraWrites(t *testing.T) {
	m := &tiffMaker{order: binary.LittleEndian, mark: 42}
	photo := func(main []tiffLine, shot []tiffLine, place []tiffLine) ImageData {
		lines := main
		if shot != nil {
			lines = append(lines, m.dirs(0x8769, &tiffDir{lines: shot}))
		}
		if place != nil {
			lines = append(lines, m.dirs(0x8825, &tiffDir{lines: place}))
		}
		return imageOf(jpegOf(400, 300, jpegExif(m.file(&tiffDir{lines: lines}))))
	}
	sized := ImageData{Width: 400, Height: 300}
	with := func(change func(d *ImageData)) ImageData {
		d := sized
		change(&d)
		return d
	}
	for _, c := range []struct {
		name      string
		got, want ImageData
	}{
		{"north and east", photo(nil, nil, []tiffLine{m.text(1, "N"), m.ratios(2, 48, 1, 51, 1, 2952, 100), m.text(3, "E"), m.ratios(4, 2, 1, 17, 1, 4020, 100)}),
			with(func(d *ImageData) { d.Latitude, d.Longitude, d.Placed = 48.8582, 2.2945, true })},
		{"south and west", photo(nil, nil, []tiffLine{m.text(1, "S"), m.ratios(2, 33, 1, 51, 1, 2484, 100), m.text(3, "W"), m.ratios(4, 151, 1, 12, 1, 5460, 100)}),
			with(func(d *ImageData) { d.Latitude, d.Longitude, d.Placed = -33.8569, -151.21517, true })},
		{"no satellites: zeros", photo(nil, nil, []tiffLine{m.text(1, "N"), m.ratios(2, 0, 1, 0, 1, 0, 1), m.text(3, "E"), m.ratios(4, 0, 1, 0, 1, 0, 1)}), sized},
		{"a place with a zero under a stroke", photo(nil, nil, []tiffLine{m.ratios(2, 48, 1, 51, 0, 0, 1), m.ratios(4, 2, 1, 17, 1, 0, 1)}), sized},
		{"a place off the map", photo(nil, nil, []tiffLine{m.ratios(2, 148, 1, 0, 1, 0, 1), m.ratios(4, 2, 1, 17, 1, 0, 1)}), sized},
		{"a latitude alone", photo(nil, nil, []tiffLine{m.ratios(2, 48, 1, 51, 1, 0, 1)}), sized},
		{"the shot", photo([]tiffLine{m.text(0x010F, "SONY "), m.text(0x0110, "ILCE-7M4\x00\x00")},
			[]tiffLine{m.ratios(0x829A, 10, 2500), m.ratios(0x829D, 56, 10), m.shorts(0x8827, 3200), m.ratios(0x920A, 235, 10), m.text(0xA434, "FE 24-70mm F2.8 GM II")}, nil),
			with(func(d *ImageData) {
				d.Make, d.Model, d.Lens, d.ISO, d.Aperture, d.FocalLength = "SONY", "ILCE-7M4", "FE 24-70mm F2.8 GM II", 3200, 5.6, 23.5
				d.ExposureTop, d.ExposureBottom = 10, 2500
			})},
		{"a date of zeros, then the one of the file", photo(nil, []tiffLine{m.text(0x9003, "0000:00:00 00:00:00"), m.text(0x9004, "2010:01:02 03:04:05")}, nil),
			with(func(d *ImageData) { d.Taken = clockTime(2010, 1, 2, 3, 4, 5) })},
		{"a date of spaces", photo(nil, []tiffLine{m.text(0x9003, "    :  :     :  :  ")}, nil), sized},
		{"on its side", photo([]tiffLine{m.shorts(0x0112, 6)}, nil, nil), ImageData{Width: 300, Height: 400}},
		{"upside down", photo([]tiffLine{m.shorts(0x0112, 3)}, nil, nil), sized},
		{"an aperture of nothing", photo(nil, []tiffLine{m.ratios(0x829D, 0, 10), m.ratios(0x920A, 50, 0)}, nil), sized},
	} {
		if c.got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, c.got, c.want)
		}
	}
}

// wideBytes is a text as Windows writes it in a photo.
func wideBytes(text string) []byte {
	var out []byte
	for _, unit := range utf16.Encode([]rune(text + "\x00")) {
		out = binary.LittleEndian.AppendUint16(out, unit)
	}
	return out
}

// The words about a photo are kept in up to four places. The packet of a
// photo program has the say, then the older records, then what Windows
// writes; the photographer's name is the camera's first.
func TestTheWordsOfAPhotoByPlace(t *testing.T) {
	m := &tiffMaker{order: binary.BigEndian, mark: 42}
	windows := jpegExif(m.file(&tiffDir{lines: []tiffLine{
		m.bytes(0x9C9B, wideBytes("Título do Windows")), m.bytes(0x9C9D, wideBytes("Autora do Windows")),
		m.bytes(0x9C9E, wideBytes("praia; verão ;;")), m.shorts(0x4746, 3),
	}}))
	camera := jpegExif(m.file(&tiffDir{lines: []tiffLine{m.text(0x013B, "From the camera"), m.shorts(0x4746, 2)}}))
	records := func(lines ...[]byte) []byte {
		block := append([]byte("Photoshop 3.0\x008BIM\x04\x04\x00\x00"), binary.BigEndian.AppendUint32(nil, uint32(len(bytes.Join(lines, nil))))...)
		return jpegSegment(0xED, append(block, bytes.Join(lines, nil)...))
	}
	record := func(number byte, text string) []byte {
		return append(binary.BigEndian.AppendUint16([]byte{0x1C, 2, number}, uint16(len(text))), text...)
	}
	older := records(record(5, "Title of the records"), record(25, "one"), record(25, "two"), record(80, "First"), record(80, "Second"), record(120, "A caption"))
	packet := jpegXMP(xmpPacket(`xmp:Rating="5"`,
		`<dc:title><rdf:Alt><rdf:li xml:lang="pt-BR">Título</rdf:li><rdf:li xml:lang="x-default">Title of the packet</rdf:li></rdf:Alt></dc:title>`+
			`<dc:creator><rdf:Seq><rdf:li>Ana</rdf:li><rdf:li>Bia</rdf:li></rdf:Seq></dc:creator>`+
			`<dc:subject><rdf:Bag><rdf:li>sea</rdf:li><rdf:li> sun </rdf:li><rdf:li></rdf:li></rdf:Bag></dc:subject>`))
	for _, c := range []struct {
		name string
		file []byte
		want ImageData
	}{
		{"Windows alone", jpegOf(8, 8, windows), ImageData{Title: "Título do Windows", Author: "Autora do Windows", Keywords: "praia, verão", Rating: 3}},
		{"the records alone", jpegOf(8, 8, older), ImageData{Title: "Title of the records", Author: "First, Second", Keywords: "one, two"}},
		{"the packet alone", jpegOf(8, 8, packet), ImageData{Title: "Title of the packet", Author: "Ana, Bia", Keywords: "sea, sun", Rating: 5}},
		{"all of them", jpegOf(8, 8, windows, older, packet), ImageData{Title: "Title of the packet", Author: "Ana, Bia", Keywords: "sea, sun", Rating: 5}},
		{"the records and Windows", jpegOf(8, 8, windows, older), ImageData{Title: "Title of the records", Author: "First, Second", Keywords: "one, two", Rating: 3}},
		{"the camera's name of the photographer", jpegOf(8, 8, camera, older, packet), ImageData{Title: "Title of the packet", Author: "From the camera", Keywords: "sea, sun", Rating: 5}},
		{"records in the letters of western Europe", jpegOf(8, 8, records(record(5, "Caf\xe9"))), ImageData{Title: "Café"}},
		{"records cut short", jpegOf(8, 8, records(record(5, "Whole"), []byte{0x1C, 2, 25, 0, 99, 'x'})), ImageData{Title: "Whole"}},
	} {
		c.want.Width, c.want.Height = 8, 8
		if got := imageOf(c.file); got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
	// The records of the picture ImageIO wrote give the same words as its
	// packet: without the packet nothing but the stars is lost.
	stripped := picture(t, "imageio.jpg")
	at := bytes.Index(stripped, []byte("http://ns.adobe.com/xap/1.0/\x00")) - 4
	stripped = append(stripped[:at:at], stripped[at+2+int(binary.BigEndian.Uint16(stripped[at+2:])):]...)
	if got := imageOf(stripped); got.Title != "Praça da Sé" || got.Author != "Ana Souza" || got.Keywords != "são paulo, praça" || got.Rating != 0 || got.ISO != 400 {
		t.Errorf("without the packet: %+v", got)
	}
}

func TestXMPPackets(t *testing.T) {
	old := time.Local
	time.Local = time.FixedZone("", 2*3600)
	t.Cleanup(func() { time.Local = old })
	for _, c := range []struct {
		name, packet string
		want         photoWords
	}{
		{"values as elements", xmpPacket("", `<xmp:Rating>3</xmp:Rating><photoshop:DateCreated>2019-05-17T14:03:05</photoshop:DateCreated>`),
			photoWords{rating: 3, taken: clockTime(2019, 5, 17, 14, 3, 5)}},
		{"the date of the shot before the others", xmpPacket(`xmp:CreateDate="2020-01-01T00:00:00" exif:DateTimeOriginal="2019-05-17T14:03:05+09:00" photoshop:DateCreated="2019-12-31"`, ""),
			photoWords{taken: clockTime(2019, 5, 17, 14, 3, 5)}},
		{"a date in UTC is told by this computer's clock", xmpPacket(`xmp:CreateDate="2019-05-17T23:03:05Z"`, ""), photoWords{taken: clockTime(2019, 5, 18, 1, 3, 5)}},
		{"a title in one language only", xmpPacket("", `<dc:title><rdf:Alt><rdf:li xml:lang="fr">Le titre</rdf:li></rdf:Alt></dc:title>`), photoWords{title: "Le titre"}},
		{"no stars, and a photo turned down", xmpPacket(`xmp:Rating="0"`, `<xmp:Rating>-1</xmp:Rating>`), photoWords{}},
		{"a packet cut short", xmpPacket("", `<dc:subject><rdf:Bag><rdf:li>kept</rdf:li><rdf:li>lo`)[:420], photoWords{keywords: []string{"kept"}}},
		{"no packet at all", "\x00\x01\x02 not XML <<<", photoWords{}},
		{"nothing", "", photoWords{}},
	} {
		got := readXMP([]byte(c.packet))
		if got.title != c.want.title || got.author != c.want.author || strings.Join(got.keywords, "|") != strings.Join(c.want.keywords, "|") ||
			got.rating != c.want.rating || !got.taken.Equal(c.want.taken) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestDatesInsideFiles(t *testing.T) {
	old := time.Local
	time.Local = time.FixedZone("", -3*3600)
	t.Cleanup(func() { time.Local = old })
	none := time.Time{}
	for text, want := range map[string]time.Time{
		"2019:05:17 14:03:05":        clockTime(2019, 5, 17, 14, 3, 5),
		"2019-05-17T14:03:05":        clockTime(2019, 5, 17, 14, 3, 5),
		"2019:05:17 14:03:05.123456": clockTime(2019, 5, 17, 14, 3, 5),
		"2019:05:17":                 clockTime(2019, 5, 17, 0, 0, 0),
		"2019:02:30 10:00:00":        none,
		"2019:05:17 25:00:00":        none,
		"0000:00:00 00:00:00":        none,
		"19:05:17 14:03:05":          none,
		"20190517":                   none,
		"":                           none,
	} {
		if got := exifDate(text); !got.Equal(want) {
			t.Errorf("exifDate(%q) = %v, want %v", text, got, want)
		}
	}
	for text, want := range map[string]time.Time{
		"2019-05-17T14:03:05":       clockTime(2019, 5, 17, 14, 3, 5),
		"2019-05-17T14:03:05+09:00": clockTime(2019, 5, 17, 14, 3, 5),
		"2019-05-17T14:03:05.25Z":   clockTime(2019, 5, 17, 11, 3, 5),
		"2019-05-17T01:03Z":         clockTime(2019, 5, 16, 22, 3, 0),
		"2019-05-17 14:03":          clockTime(2019, 5, 17, 14, 3, 0),
		" 2019-05-17 ":              clockTime(2019, 5, 17, 0, 0, 0),
		"2019-05":                   none,
		"2019":                      none,
		"2019-13-01":                none,
		"17/05/2019":                none,
		"":                          none,
	} {
		if got := isoDate(text); !got.Equal(want) {
			t.Errorf("isoDate(%q) = %v, want %v", text, got, want)
		}
	}
	// A date that this computer's zone has no such hour for keeps its digits.
	if got := clockThere(time.Date(2019, 5, 17, 14, 3, 5, 0, time.FixedZone("", 9*3600))); !got.Equal(clockTime(2019, 5, 17, 14, 3, 5)) {
		t.Errorf("clockThere: %v", got)
	}
	if got := clockHere(time.Date(2019, 5, 17, 1, 3, 5, 0, time.UTC)); !got.Equal(clockTime(2019, 5, 16, 22, 3, 5)) {
		t.Errorf("clockHere: %v", got)
	}
}

func riffChunk(kind string, data []byte) []byte {
	out := append(binary.LittleEndian.AppendUint32([]byte(kind), uint32(len(data))), data...)
	if len(data)%2 == 1 {
		out = append(out, 0)
	}
	return out
}

func webpOf(chunks ...[]byte) []byte {
	body := append([]byte("WEBP"), bytes.Join(chunks, nil)...)
	return append(binary.LittleEndian.AppendUint32([]byte("RIFF"), uint32(len(body))), body...)
}

// The pictures of kinds that no program here writes, made by hand as
// their formats say. Each kind was also read from a real file.
func TestPicturesMadeByHand(t *testing.T) {
	m := &tiffMaker{order: binary.LittleEndian, mark: 42}
	camera := m.file(&tiffDir{lines: []tiffLine{m.text(0x0110, "Pixel 8"), m.dirs(0x8769, &tiffDir{lines: []tiffLine{m.text(0x9003, "2024:02:29 08:09:10")}})}})
	phone := ImageData{Taken: clockTime(2024, 2, 29, 8, 9, 10), Model: "Pixel 8"}
	sized := func(width, height int, d ImageData) ImageData {
		d.Width, d.Height = width, height
		return d
	}
	lossy := append([]byte{0, 0, 0, 0x9D, 0x01, 0x2A}, 0x40, 0x41, 0xF0, 0x80) // 320 and 240, each under two bits of scale
	lossless := binary.LittleEndian.AppendUint32([]byte{0x2F}, 399|299<<14)
	canvas := []byte{0x08, 0, 0, 0, 0xFF, 0x03, 0, 0xFF, 0x02, 0} // 1024 by 768, less one
	pngChunk := func(kind string, data []byte) []byte {
		return append(append(binary.BigEndian.AppendUint32(nil, uint32(len(data))), kind...), append(data, 0, 0, 0, 0)...)
	}
	header := binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(nil, 640), 480)
	png := func(chunks ...[]byte) []byte {
		return append([]byte("\x89PNG\r\n\x1a\n"), bytes.Join(append([][]byte{pngChunk("IHDR", append(header, 8, 2, 0, 0, 0))}, chunks...), nil)...)
	}
	raf := append(make([]byte, 0, 4096), "FUJIFILMCCD-RAW 0201FF159501X-T3"...)
	raf = append(raf, make([]byte, 84-len(raf))...)
	embedded := picture(t, "imageio.jpg")
	raf = binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(raf, 160), uint32(len(embedded)))
	raf = append(append(raf, make([]byte, 160-len(raf))...), embedded...)
	fromJPEG := imageOf(embedded)
	fromJPEG.Width, fromJPEG.Height = 0, 0
	shot := m.file(&tiffDir{lines: []tiffLine{m.text(0x9003, "2024:02:29 08:09:10"), m.shorts(0x8827, 12800)}})
	place := m.file(&tiffDir{lines: []tiffLine{m.text(1, "N"), m.ratios(2, 35, 1, 0, 1, 0, 1), m.text(3, "E"), m.ratios(4, 139, 1, 30, 1, 0, 1)}})
	main := m.file(&tiffDir{lines: []tiffLine{m.shorts(0x0100, 6000), m.shorts(0x0101, 4000), m.text(0x010F, "Canon"), m.text(0x0110, "Canon EOS R6"), m.shorts(0x0112, 8)}})
	cr3 := bytes.Join([][]byte{
		box("ftyp", []byte("crx \x00\x00\x00\x01crx isom")),
		box("moov", box("uuid", cr3Box, box("CNCV", []byte("CanonCR3_001/00.09.00/00.00.00")), box("CMT1", main), box("CMT2", shot), box("CMT3", make([]byte, 8)), box("CMT4", place))),
		box("mdat", make([]byte, 64)),
	}, nil)
	for _, c := range []struct {
		name string
		file []byte
		want ImageData
	}{
		{"WebP that loses detail", webpOf(riffChunk("VP8 ", lossy)), ImageData{Width: 320, Height: 240}},
		{"WebP that loses none", webpOf(riffChunk("VP8L", lossless)), ImageData{Width: 400, Height: 300}},
		{"WebP with a canvas, the camera's data after an odd chunk, and a packet",
			webpOf(riffChunk("VP8X", canvas), riffChunk("ICCP", []byte("odd")), riffChunk("VP8 ", lossy), riffChunk("EXIF", camera),
				riffChunk("XMP ", []byte(xmpPacket(`xmp:Rating="2"`, "")))),
			sized(1024, 768, ImageData{Taken: phone.Taken, Model: phone.Model, Rating: 2})},
		{"WebP whose camera data starts as in a JPEG", webpOf(riffChunk("VP8L", lossless), riffChunk("EXIF", append([]byte("Exif\x00\x00"), camera...))), sized(400, 300, phone)},
		{"PNG with the camera's data after the picture", png(pngChunk("IDAT", make([]byte, 100)), pngChunk("eXIf", camera), pngChunk("IEND", nil)), sized(640, 480, phone)},
		{"PNG with a packet, and one that is packed",
			png(pngChunk("iTXt", append([]byte("XML:com.adobe.xmp\x00\x01\x00\x00\x00"), "packed"...)),
				pngChunk("iTXt", append([]byte("XML:com.adobe.xmp\x00\x00\x00en\x00XMP\x00"), xmpPacket(`xmp:Rating="1"`, "")...)), pngChunk("IEND", nil)),
			ImageData{Width: 640, Height: 480, Rating: 1}},
		{"PNG: nothing after the end is read", png(pngChunk("IEND", nil), pngChunk("eXIf", camera)), ImageData{Width: 640, Height: 480}},
		{"a Fujifilm raw file: the camera's data of the JPEG in it, not its size", raf, fromJPEG},
		{"a Canon raw file of boxes", cr3, ImageData{Width: 4000, Height: 6000, Taken: phone.Taken, Make: "Canon", Model: "Canon EOS R6", ISO: 12800,
			Latitude: 35, Longitude: 139.5, Placed: true}},
		{"JPEG with fillers and marks without a length", append([]byte{0xFF, 0xD8, 0xFF, 0xFF, 0xFF, 0x01, 0xFF, 0xD0}, jpegOf(50, 40, jpegExif(camera))[2:]...), sized(50, 40, phone)},
		{"JPEG whose camera data is no TIFF", jpegOf(50, 40, jpegExif([]byte("XX*\x00\x08\x00\x00\x00"))), ImageData{Width: 50, Height: 40}},
		{"an old BMP", append(append([]byte("BM"), make([]byte, 12)...), 12, 0, 0, 0, 0x40, 0x01, 0xF0, 0x00, 1, 0, 24, 0), ImageData{Width: 320, Height: 240}},
		{"a BMP stored top down", append(append([]byte("BM"), make([]byte, 12)...), 40, 0, 0, 0, 0x40, 0x01, 0, 0, 0x10, 0xFF, 0xFF, 0xFF), ImageData{Width: 320, Height: 240}},
		{"too short to be a picture", []byte("GIF89a"), ImageData{}},
		{"a text", []byte("Not a picture at all, only words."), ImageData{}},
	} {
		if got := imageOf(c.file); got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

// A picture that is damaged, cut short or made to mislead gives what can
// be read, and never takes long.
func TestDamagedPictures(t *testing.T) {
	names, err := filepath.Glob(filepath.Join("testdata", "image", "*"))
	if err != nil || len(names) < 15 {
		t.Fatalf("%d files: %v", len(names), err)
	}
	random := rand.New(rand.NewPCG(1, 2))
	for _, name := range names {
		if strings.HasSuffix(name, ".swift") {
			continue
		}
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for cut := range data {
			imageOf(data[:cut])
		}
		for range 300 {
			damaged := bytes.Clone(data)
			for range 1 + random.IntN(4) {
				damaged[random.IntN(len(damaged))] = byte(random.IntN(256))
			}
			imageOf(damaged)
		}
	}
	// A download that is not finished: a start, then zeros for a gigabyte.
	for name, head := range map[string][]byte{
		"JPEG": {0xFF, 0xD8, 0xFF, 0xE1},
		"PNG":  []byte("\x89PNG\r\n\x1a\n"),
		"WebP": []byte("RIFF\x00\x00\x00\x40WEBP"),
		"TIFF": []byte("II*\x00\x08\x00\x00\x00"),
		"HEIC": []byte("\x00\x00\x00\x18ftypheic\x00\x00\x00\x00mif1heic"),
		"RAF":  []byte("FUJIFILMCCD-RAW "),
		"BMP":  []byte("BM"),
	} {
		src := &zeros{head: head}
		readImage(&pieces{src: src, size: 1 << 30})
		if src.reads > 4 {
			t.Errorf("%s: %d reads of a file of 1 GB of zeros, want a few", name, src.reads)
		}
	}
	// A list of places that claims many runs of no bytes at all.
	iloc := append([]byte{0, 0, 0, 0, 0x00, 0x00, 0xFF, 0xFF}, bytes.Repeat([]byte{0, 1, 0, 0, 0xFF, 0xFF}, 20000)...)
	heic := bytes.Join([][]byte{box("ftyp", []byte("heic\x00\x00\x00\x00mif1")), box("meta", make([]byte, 4),
		box("iinf", []byte{0, 0, 0, 0, 0, 1}, box("infe", []byte{2, 0, 0, 0, 0, 1, 0, 0}, []byte("Exif\x00"))), box("iloc", iloc))}, nil)
	started := time.Now()
	imageOf(heic)
	if took := time.Since(started); took > time.Second {
		t.Errorf("a list of places with empty runs took %v", took)
	}
	// A TIFF whose directories point at each other.
	m := &tiffMaker{order: binary.LittleEndian, mark: 42}
	loop := m.file(&tiffDir{lines: []tiffLine{m.shorts(0x0100, 10), m.shorts(0x0101, 10), m.longs(0x014A, 8, 8, 8), m.longs(0x8769, 8)}})
	binary.LittleEndian.PutUint32(loop[len(loop)-4:], 8)
	if got := imageOf(loop); got.Width != 10 || got.Height != 10 {
		t.Errorf("directories that point at each other: %+v", got)
	}
}
