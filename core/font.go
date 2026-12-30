package core

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"io"
	"strings"

	"golang.org/x/text/encoding/charmap"
)

// A font file (TrueType, OpenType) is a list of tables, each with a name
// of four letters. The table "name" holds what the font is called: its
// family, its style, its version, each in several languages and in the
// ways Windows and the Mac write text. A collection holds several fonts;
// the first is read. A WOFF file is the same tables, packed for the web.
// The formats: https://learn.microsoft.com/typography/opentype/spec/name
// and https://www.w3.org/TR/WOFF/

// FontData is what a font file says its font is called. A value the file
// does not give is empty.
type FontData struct {
	// Family is the name the styles of a typeface share, Style the one of
	// this file, and Name both: "Fira Sans", "Bold Italic", "Fira Sans
	// Bold Italic".
	Family, Style, Name string
	// Version is the font's version as a number: "1.002".
	Version string

	err error // why the file could not be read
}

func (d *FontData) failure() error { return d.err }

// hasFontData reports whether a file of this name is a font that can be
// read. A WOFF2 file is not: its tables are packed in a way that needs a
// reader of its own.
func hasFontData(name string) bool {
	return hasExtension(name, ".ttf", ".otf", ".ttc", ".otc", ".woff")
}

const (
	// maxFontTables is how many tables of a font are looked through.
	maxFontTables = 512
	// maxFontNames caps the table of names that is read whole, and how
	// many names it may list.
	maxFontNames = 1 << 20
)

// The names of a font that are read, by their number in the table.
const (
	fontFamily     = 1
	fontStyle      = 2
	fontFullName   = 4
	fontVersion    = 5
	fontTypoFamily = 16 // the family and the style as a program with a
	fontTypoStyle  = 17 // list of styles shows them: "Fira Sans", "Light Italic"
)

// readFont reads the names of a font. How the file starts says which
// kind it is, whatever its name.
func readFont(file *pieces) FontData {
	head := file.at(0, 12)
	if head == nil {
		return FontData{}
	}
	switch string(head[:4]) {
	case "ttcf": // a collection: after its version and count, where each font starts
		if at := file.at(12, 4); at != nil && binary.BigEndian.Uint32(head[8:]) > 0 {
			return fontNames(fontTable(file, int64(binary.BigEndian.Uint32(at)), 12, 16))
		}
	case "wOFF":
		return fontNames(fontTable(file, 0, 44, 20))
	case "\x00\x01\x00\x00", "OTTO", "true", "typ1":
		return fontNames(fontTable(file, 0, 12, 16))
	}
	return FontData{}
}

// fontTable returns the table "name" of the font whose header is at from.
// The header is so many bytes long, then comes a line for each table. In
// a font the line is the table's name, a check, its place and its length;
// in a WOFF it is the name, the place, the packed length and the true
// one, and a table whose packed length is the smaller is inflated.
func fontTable(file *pieces, from int64, header, line int) []byte {
	head := file.at(from, header)
	if head == nil {
		return nil
	}
	count := int(binary.BigEndian.Uint16(head[4:]))
	if string(head[:4]) == "wOFF" {
		count = int(binary.BigEndian.Uint16(head[12:]))
	}
	lines := file.at(from+int64(header), min(count, maxFontTables)*line)
	for ; len(lines) >= line; lines = lines[line:] {
		if string(lines[:4]) != "name" {
			continue
		}
		if line == 16 {
			at, size := int64(binary.BigEndian.Uint32(lines[8:])), int64(binary.BigEndian.Uint32(lines[12:]))
			if size > maxFontNames {
				return nil
			}
			return file.at(at, int(size))
		}
		at, packed, size := int64(binary.BigEndian.Uint32(lines[4:])), int64(binary.BigEndian.Uint32(lines[8:])), int64(binary.BigEndian.Uint32(lines[12:]))
		if packed > maxFontNames || size > maxFontNames {
			return nil
		}
		table := file.at(at, int(packed))
		if table == nil || packed >= size {
			return table
		}
		inflater, err := zlib.NewReader(bytes.NewReader(table))
		if err != nil {
			return nil
		}
		table, err = io.ReadAll(io.LimitReader(inflater, size))
		if err != nil {
			return nil
		}
		return table
	}
	return nil
}

// fontNames reads the table of names: a count, where the texts start,
// then a line for each name: who wrote it (Windows, the Mac), in which
// letters and language, which name it is, its length and its place among
// the texts. Of the ways a name is written the best is kept: English
// before another language, Windows before the Mac.
func fontNames(table []byte) FontData {
	if len(table) < 6 {
		return FontData{}
	}
	count, texts := int(binary.BigEndian.Uint16(table[2:])), int(binary.BigEndian.Uint16(table[4:]))
	// The names that are kept, by their number, and for each how good the
	// way it is written is.
	names, marks := map[int]string{}, map[int]int{}
	for i := 0; i < count && 6+(i+1)*12 <= len(table); i++ {
		line := table[6+i*12:]
		platform, letters, language := binary.BigEndian.Uint16(line), binary.BigEndian.Uint16(line[2:]), binary.BigEndian.Uint16(line[4:])
		which, size, at := int(binary.BigEndian.Uint16(line[6:])), int(binary.BigEndian.Uint16(line[8:])), texts+int(binary.BigEndian.Uint16(line[10:]))
		if which > fontTypoStyle || at+size > len(table) {
			continue
		}
		mark, text := 0, ""
		switch {
		case platform == 3 && (letters == 1 || letters == 10 || letters == 0): // Windows: UTF-16
			mark, text = 4, utf16Text(table[at:at+size], true)
			if language == 0x0409 {
				mark = 6
			} else if language&0x3FF == 0x09 { // English of another country
				mark = 5
			}
		case platform == 0: // Unicode, with no language
			mark, text = 3, utf16Text(table[at:at+size], true)
		case platform == 1 && letters == 0: // the Mac: its western letters
			mark = 1
			if language == 0 {
				mark = 2
			}
			if decoded, err := charmap.Macintosh.NewDecoder().Bytes(table[at : at+size]); err == nil {
				text = string(decoded)
			}
		}
		if text = tidyTag(text); text != "" && mark > marks[which] {
			names[which], marks[which] = text, mark
		}
	}
	font := FontData{Family: names[fontTypoFamily], Style: names[fontTypoStyle], Name: names[fontFullName], Version: fontVersionNumber(names[fontVersion])}
	fill(&font.Family, names[fontFamily])
	fill(&font.Style, names[fontStyle])
	return font
}

// fontVersionNumber takes the number out of a version as fonts write it:
// "Version 1.002;PS 001.002;hotconv 1.0.88" is 1.002.
func fontVersionNumber(text string) string {
	start := strings.IndexFunc(text, func(r rune) bool { return r >= '0' && r <= '9' })
	if start < 0 {
		return ""
	}
	text = text[start:]
	if end := strings.IndexFunc(text, func(r rune) bool { return (r < '0' || r > '9') && r != '.' }); end >= 0 {
		text = text[:end]
	}
	return strings.TrimRight(text, ".")
}
