package core

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"math/rand/v2"
	"testing"
	"unicode/utf16"

	"golang.org/x/text/encoding/charmap"
)

// fontName is one line of a font's table of names.
type fontName struct {
	platform, letters, language, which uint16
	text                               string
}

// The ways a name is written, for fontName.
const (
	fontWindows = 3
	fontMac     = 1
)

// fontNameTable writes the table "name" of a font.
func fontNameTable(names ...fontName) []byte {
	var lines, texts []byte
	for _, n := range names {
		var data []byte
		if n.platform == fontMac {
			data, _ = charmap.Macintosh.NewEncoder().Bytes([]byte(n.text))
		} else {
			for _, unit := range utf16.Encode([]rune(n.text)) {
				data = binary.BigEndian.AppendUint16(data, unit)
			}
		}
		for _, v := range []uint16{n.platform, n.letters, n.language, n.which, uint16(len(data)), uint16(len(texts))} {
			lines = binary.BigEndian.AppendUint16(lines, v)
		}
		texts = append(texts, data...)
	}
	out := binary.BigEndian.AppendUint16(binary.BigEndian.AppendUint16(make([]byte, 2), uint16(len(names))), uint16(6+len(lines)))
	return append(append(out, lines...), texts...)
}

// fontOf writes a font of two tables whose first byte is at base in its
// file: a table gives its place from the start of the file.
func fontOf(kind string, base int, names []byte) []byte {
	head := make([]byte, 54)
	out := append([]byte(kind), 0, 2, 0, 32, 0, 1, 0, 0)
	at := base + 12 + 2*16
	for _, table := range []struct {
		name string
		data []byte
	}{{"head", head}, {"name", names}} {
		out = append(append(out, table.name...), 0, 0, 0, 0)
		out = binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(out, uint32(at)), uint32(len(table.data)))
		at += len(table.data)
	}
	return append(append(out, head...), names...)
}

// woffOf writes a WOFF with the table of names alone, packed or not.
func woffOf(names []byte, packed bool) []byte {
	data := names
	if packed {
		var buf bytes.Buffer
		w := zlib.NewWriter(&buf)
		_, _ = w.Write(names)
		_ = w.Close()
		data = buf.Bytes()
	}
	out := append([]byte("wOFFOTTO"), make([]byte, 36)...)
	binary.BigEndian.PutUint16(out[12:], 1)
	out = append(out, "name"...)
	for _, v := range []int{44 + 20, len(data), len(names), 0} {
		out = binary.BigEndian.AppendUint32(out, uint32(v))
	}
	return append(out, data...)
}

func fontOfBytes(data []byte) FontData {
	return readFont(&pieces{src: bytes.NewReader(data), size: int64(len(data))})
}

// Fonts made by hand, as the format says. The reader was checked against
// the fonts that come with LibreOffice, which are too large to keep here.
func TestTheNamesOfAFont(t *testing.T) {
	english := []fontName{
		{fontWindows, 1, 0x0409, fontFamily, "Fira Sans Light"}, {fontWindows, 1, 0x0409, fontStyle, "Italic"},
		{fontWindows, 1, 0x0409, fontFullName, "Fira Sans Light Italic"}, {fontWindows, 1, 0x0409, fontVersion, "Version 4.203;PS 004.203;hotconv 1.0.88"},
		{fontWindows, 1, 0x0409, fontTypoFamily, "Fira Sans"}, {fontWindows, 1, 0x0409, fontTypoStyle, "Light Italic"},
	}
	fira := FontData{Family: "Fira Sans", Style: "Light Italic", Name: "Fira Sans Light Italic", Version: "4.203"}
	plain := []fontName{{fontWindows, 1, 0x0409, fontFamily, "Alef"}, {fontWindows, 1, 0x0409, fontStyle, "Bold"}, {fontWindows, 1, 0x0409, fontFullName, "Alef Bold"}}
	second := fontOf("\x00\x01\x00\x00", 20+300, fontNameTable(fontName{fontWindows, 1, 0x0409, fontFamily, "The second font"}))
	first := fontOf("\x00\x01\x00\x00", 20, fontNameTable(plain...))
	collection := append([]byte("ttcf\x00\x01\x00\x00\x00\x00\x00\x02"), 0, 0, 0, 20, 0, 0, 1, 64)
	collection = append(append(collection, first...), make([]byte, 320-20-len(first))...)
	collection = append(collection, second...)
	for _, c := range []struct {
		name string
		file []byte
		want FontData
	}{
		{"the family and style a list of styles shows", fontOf("\x00\x01\x00\x00", 0, fontNameTable(english...)), fira},
		{"an OpenType font", fontOf("OTTO", 0, fontNameTable(plain...)), FontData{Family: "Alef", Style: "Bold", Name: "Alef Bold"}},
		{"English before another language, whichever comes first",
			fontOf("OTTO", 0, fontNameTable(fontName{fontWindows, 1, 0x0407, fontFamily, "Schrift"}, fontName{fontWindows, 1, 0x0809, fontFamily, "Fount"},
				fontName{fontWindows, 1, 0x0409, fontFamily, "Font"}, fontName{fontWindows, 1, 0x0407, fontStyle, "Fett"})),
			FontData{Family: "Font", Style: "Fett"}},
		{"Windows before the Mac, and the Mac's own letters",
			fontOf("true", 0, fontNameTable(fontName{fontMac, 0, 0, fontFamily, "Café Mac"}, fontName{fontWindows, 1, 0x0409, fontFamily, "Café Windows"},
				fontName{fontMac, 0, 0, fontStyle, "Régulier"})),
			FontData{Family: "Café Windows", Style: "Régulier"}},
		{"a name with no language", fontOf("OTTO", 0, fontNameTable(fontName{0, 3, 0, fontFamily, "Any"})), FontData{Family: "Any"}},
		{"a collection: its first font", collection, FontData{Family: "Alef", Style: "Bold", Name: "Alef Bold"}},
		{"WOFF, packed", woffOf(fontNameTable(english...), true), fira},
		{"WOFF, as it is", woffOf(fontNameTable(plain...), false), FontData{Family: "Alef", Style: "Bold", Name: "Alef Bold"}},
		{"no table of names", fontOf("OTTO", 0, nil)[:12+16], FontData{}},
		{"WOFF2, which is packed another way", append([]byte("wOF2"), make([]byte, 60)...), FontData{}},
		{"not a font", []byte("%PDF-1.7 and so on, for a while"), FontData{}},
	} {
		if got := fontOfBytes(c.file); got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
	for text, want := range map[string]string{
		"Version 1.002;PS 001.002;hotconv 1.0.88": "1.002", "Version 2": "2", "1.0": "1.0", "v3.14 beta": "3.14", "Version 1.": "1", "Version": "", "": "",
	} {
		if got := fontVersionNumber(text); got != want {
			t.Errorf("fontVersionNumber(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestDamagedFonts(t *testing.T) {
	names := fontNameTable(fontName{fontWindows, 1, 0x0409, fontFamily, "Fira Sans"}, fontName{fontMac, 0, 0, fontStyle, "Bold"})
	random := rand.New(rand.NewPCG(3, 4))
	for _, data := range [][]byte{fontOf("OTTO", 0, names), woffOf(names, true), woffOf(names, false)} {
		for cut := range data {
			fontOfBytes(data[:cut])
		}
		for range 2000 {
			damaged := bytes.Clone(data)
			for range 1 + random.IntN(4) {
				damaged[random.IntN(len(damaged))] = byte(random.IntN(256))
			}
			fontOfBytes(damaged)
		}
	}
	// A table of names that claims to be larger than any is not read, and
	// a font of zeros takes a few reads.
	huge := fontOf("OTTO", 0, names)
	binary.BigEndian.PutUint32(huge[12+16+12:], 1<<31)
	if got := fontOfBytes(huge); got != (FontData{}) {
		t.Errorf("a table of names of 2 GB: %+v", got)
	}
	for _, head := range []string{"OTTO\xff\xff", "wOFF\x00\x00\x00\x00\x00\x00\x00\x00\xff\xff", "ttcf\x00\x01\x00\x00\x00\x00\x00\x02\x00\x00\x00\x40"} {
		src := &zeros{head: []byte(head)}
		readFont(&pieces{src: src, size: 1 << 30})
		if src.reads > 4 {
			t.Errorf("%q: %d reads of a file of 1 GB of zeros, want a few", head[:4], src.reads)
		}
	}
}
