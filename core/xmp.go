package core

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// The words a person gives a photo in a photo program (a title, their
// name, keywords, stars) are written in one of two ways. XMP is a
// packet of XML: properties of a description, where a property with
// several values holds a list of items. IPTC is older: short records,
// each with a number that says what it is.
// The formats: https://developer.adobe.com/xmp/docs/XMPSpecifications/
// and https://www.iptc.org/std/IIM/4.2/specification/IIMV4.2.pdf

// The namespaces of the properties that are read.
const (
	xmpDublinCore = "http://purl.org/dc/elements/1.1/"
	xmpBasic      = "http://ns.adobe.com/xap/1.0/"
	xmpPhotoshop  = "http://ns.adobe.com/photoshop/1.0/"
	xmpExif       = "http://ns.adobe.com/exif/1.0/"
	xmpRDF        = "http://www.w3.org/1999/02/22-rdf-syntax-ns#"
)

// maxXMPParts is how many parts of a packet are looked at.
const maxXMPParts = 20000

// readXMP reads the words of an XMP packet. A packet that is cut short
// or is no XML gives what was read before the fault.
func readXMP(packet []byte) photoWords {
	var (
		words    photoWords
		creators []string
		created  [3]string // when the photo was taken, in three places, the most telling first
		property xml.Name  // the property being read, of those that hold a list or a value
		inItem   bool      // inside an item of its list
		chosen   bool      // the item is the one for any language
		gotTitle bool      // a title was read, and only one for any language replaces it
		text     strings.Builder
	)
	if len(packet) == 0 {
		return words
	}
	// set stores the value of a property that has one value: it is
	// written as an attribute of the description, or as an element.
	set := func(name xml.Name, value string) {
		switch name {
		case xml.Name{Space: xmpBasic, Local: "Rating"}:
			if stars, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil && stars >= 1 && stars <= 5 {
				words.rating = int(stars)
			}
		case xml.Name{Space: xmpExif, Local: "DateTimeOriginal"}:
			fill(&created[0], value)
		case xml.Name{Space: xmpPhotoshop, Local: "DateCreated"}:
			fill(&created[1], value)
		case xml.Name{Space: xmpBasic, Local: "CreateDate"}:
			fill(&created[2], value)
		}
	}
	read := map[xml.Name]bool{
		{Space: xmpDublinCore, Local: "title"}: true, {Space: xmpDublinCore, Local: "creator"}: true, {Space: xmpDublinCore, Local: "subject"}: true,
		{Space: xmpBasic, Local: "Rating"}: true, {Space: xmpExif, Local: "DateTimeOriginal"}: true,
		{Space: xmpPhotoshop, Local: "DateCreated"}: true, {Space: xmpBasic, Local: "CreateDate"}: true,
	}
	d := xml.NewDecoder(bytes.NewReader(packet))
	d.Strict = false
	for range maxXMPParts {
		part, err := d.Token()
		if err != nil {
			break
		}
		switch part := part.(type) {
		case xml.StartElement:
			switch {
			case part.Name == xml.Name{Space: xmpRDF, Local: "Description"}:
				for _, attr := range part.Attr {
					set(attr.Name, attr.Value)
				}
			case property.Local == "" && read[part.Name]:
				property = part.Name
				text.Reset()
			case property.Local != "" && part.Name == xml.Name{Space: xmpRDF, Local: "li"}:
				inItem, chosen = true, false
				for _, attr := range part.Attr {
					chosen = chosen || attr.Name.Local == "lang" && attr.Value == "x-default"
				}
				text.Reset()
			}
		case xml.CharData:
			if property.Local != "" && text.Len()+len(part) <= maxTextFrame {
				text.Write(part)
			}
		case xml.EndElement:
			switch {
			case inItem && part.Name == xml.Name{Space: xmpRDF, Local: "li"}:
				inItem = false
				value := tidyTag(text.String())
				text.Reset()
				if value == "" {
					continue
				}
				switch property.Local {
				case "title":
					if !gotTitle || chosen {
						words.title, gotTitle = value, true
					}
				case "creator":
					creators = append(creators, value)
				case "subject":
					words.keywords = append(words.keywords, value)
				}
			case part.Name == property:
				set(property, text.String())
				property = xml.Name{}
			}
		}
	}
	words.author = strings.Join(creators, ", ")
	for _, when := range created {
		if words.taken.IsZero() {
			words.taken = isoDate(when)
		}
	}
	return words
}

// isoDate reads a date as XML files write it: 2019-05-17T14:03:05, with
// or without the time, its seconds and a time zone. One that ends in Z
// is in UTC and becomes the time of this computer's clock; any other
// keeps its digits. It is the zero time for a text that is no date.
func isoDate(text string) time.Time {
	text = strings.TrimSpace(text)
	var numbers [6]int
	widths := [6]int{4, 2, 2, 2, 2, 2}
	signs := [6]string{"", "-", "-", "T ", ":", ":"}
	at, found := 0, 0
	for ; found < len(numbers) && at < len(text); found++ {
		if found > 0 {
			if !strings.ContainsRune(signs[found], rune(text[at])) {
				break
			}
			at++
		}
		if at+widths[found] > len(text) {
			return time.Time{}
		}
		n, err := strconv.Atoi(text[at : at+widths[found]])
		if err != nil || n < 0 {
			return time.Time{}
		}
		numbers[found], at = n, at+widths[found]
	}
	if found < 3 {
		return time.Time{}
	}
	when := clockTime(numbers[0], numbers[1], numbers[2], numbers[3], numbers[4], numbers[5])
	if strings.HasSuffix(text, "Z") && found > 3 && !when.IsZero() {
		return clockHere(when)
	}
	return when
}

// readPhotoshop reads the block that Photoshop keeps in a JPEG: a row of
// resources, each "8BIM", a number, a name and its data, the last two
// padded to an even length. The resource 0x0404 holds the IPTC records.
func readPhotoshop(b []byte) photoWords {
	for len(b) >= 12 && string(b[:4]) == "8BIM" {
		id, name := binary.BigEndian.Uint16(b[4:]), 1+int(b[6])
		name += name & 1
		if 6+name+4 > len(b) {
			break
		}
		b = b[6+name:]
		size := int(binary.BigEndian.Uint32(b))
		if size < 0 || 4+size > len(b) {
			break
		}
		if id == 0x0404 {
			return readIPTC(b[4 : 4+size])
		}
		b = b[min(len(b), 4+size+size&1):]
	}
	return photoWords{}
}

// readIPTC reads IPTC records: a byte 0x1C, the group and the number of
// the record, its length, its text. A text that does not read as UTF-8
// is taken to be in the letters of western Europe.
func readIPTC(b []byte) photoWords {
	var (
		words   photoWords
		authors []string
	)
	for len(b) >= 5 && b[0] == 0x1C {
		group, record, size := b[1], b[2], int(binary.BigEndian.Uint16(b[3:]))
		if size >= 0x8000 || 5+size > len(b) { // a length that is itself several bytes long: no text of a photo is
			break
		}
		value := b[5 : 5+size]
		b = b[5+size:]
		if group != 2 {
			continue
		}
		text := string(value)
		if !utf8.Valid(value) {
			text = latin1(value)
		}
		if text = tidyTag(text); text == "" {
			continue
		}
		switch record {
		case 5:
			fill(&words.title, text)
		case 25:
			words.keywords = append(words.keywords, text)
		case 80:
			authors = append(authors, text)
		}
	}
	words.author = strings.Join(authors, ", ")
	return words
}
