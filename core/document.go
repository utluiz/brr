package core

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"
)

// A document says its title, its author and when it was written in a
// part of the file made for that. Three kinds of document are zip files
// that keep it in XML:
//
//   - Word, Excel and PowerPoint: docProps/core.xml, and docProps/app.xml
//     for the pages. https://ecma-international.org/publications-and-standards/standards/ecma-376/
//   - OpenDocument: meta.xml.
//     https://docs.oasis-open.org/office/OpenDocument/v1.3/os/part3-schema/OpenDocument-v1.3-os-part3-schema.html
//   - EPUB: the package file that META-INF/container.xml names.
//     https://www.w3.org/TR/epub-33/ and https://idpf.org/epub/20/spec/OPF_2.0.1_draft.htm
//
// A PDF keeps it in its own way: see pdf.go.

const (
	// docHead is how far into a file the mark of a PDF is looked for: some
	// start with a few bytes of something else.
	docHead = 1024
	// docMaxRead caps how much of a zip file is read: its list of entries,
	// which is read whole, and the few entries that hold the values.
	docMaxRead = 4 << 20
	// docMaxEntries caps the entries a zip file may say it has.
	docMaxEntries = 1 << 16
	// docMaxXML caps what is inflated and read of one XML file.
	docMaxXML = 1 << 20
	// docMaxDepth caps how deep the elements of an XML file go.
	docMaxDepth = 64
	// docMaxText caps a text that is read. A longer one is no name.
	docMaxText = 64 << 10
	// docMaxPages is the largest number that is taken for a count of pages.
	docMaxPages = 1 << 24
	// epubMaxPlace is where the places in a series end: a larger number is
	// not one.
	epubMaxPlace = 1e6
)

// The entries of a zip file that say what kind of document it is.
const (
	officeCore    = "docProps/core.xml"
	officeApp     = "docProps/app.xml"
	odfMeta       = "meta.xml"
	epubContainer = "META-INF/container.xml"
)

// DocumentData is what a document or a book says about itself. A value
// the file does not give is empty, or 0.
type DocumentData struct {
	Title, Author string
	// Created is when the document says it was written: see clockTime.
	Created time.Time
	// Pages counts the pages of a text, or the slides of a presentation.
	Pages int
	// Series is the series a book belongs to, and SeriesNumber its place
	// there: "3", or "2.5".
	Series, SeriesNumber string
	ISBN                 string

	err error // why the file could not be read
}

func (d *DocumentData) failure() error { return d.err }

// hasDocumentData reports whether a file of this name is a document that
// can be read: a PDF, a Word, Excel or PowerPoint file in its XML form,
// an OpenDocument file or an EPUB.
func hasDocumentData(name string) bool {
	return hasExtension(name, ".pdf",
		".docx", ".docm", ".dotx", ".dotm", ".xlsx", ".xlsm", ".xltx", ".xltm", ".pptx", ".pptm", ".ppsx", ".potx",
		".odt", ".ods", ".odp", ".odg", ".ott", ".ots", ".otp", ".otg",
		".epub")
}

// readDocument reads what a document says about itself. The kind of
// document shows in how the file starts, whatever its name. A file that
// is damaged, or of another kind, gives empty values.
func readDocument(file *pieces) DocumentData {
	var data DocumentData
	if file.src == nil {
		return data
	}
	source := &docSource{file: file, left: docMaxRead}
	own := &pieces{src: source, size: file.size}
	head := own.at(0, int(min(file.size, docHead)))
	switch start := bytes.Index(head, []byte("%PDF-")); {
	case bytes.HasPrefix(head, []byte("PK\x03\x04")):
		data.readZip(own)
	case start >= 0:
		source.left = pdfMaxRead
		data.readPDF(own, int64(start))
	}
	return data
}

// docSource is the file as a document is read from it: up to a number of
// bytes, so that a file made to mislead costs little, and with the first
// read that fails noted in the file, as pieces.at notes it.
type docSource struct {
	file *pieces
	left int64 // how many bytes may still be read
}

func (s *docSource) ReadAt(p []byte, off int64) (int, error) {
	if s.left -= int64(len(p)); s.left < 0 {
		return 0, io.EOF
	}
	n, err := s.file.src.ReadAt(p, off)
	if err != nil && err != io.EOF && s.file.err == nil {
		s.file.err = err
	}
	return n, err
}

// docZip lets archive/zip read a file through its pieces.
type docZip struct{ file *pieces }

func (z docZip) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 || off >= z.file.size {
		return 0, io.EOF
	}
	n := int(min(int64(len(p)), z.file.size-off))
	part := z.file.at(off, n)
	if part == nil {
		return 0, io.ErrUnexpectedEOF
	}
	copy(p, part)
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

// readZip reads the document that a zip file is. Which kind it is shows
// in the names of its entries.
func (d *DocumentData) readZip(file *pieces) {
	if count, ok := docZipCount(file); !ok || count > docMaxEntries {
		return
	}
	archive, err := zip.NewReader(docZip{file}, file.size)
	if err != nil && !errors.Is(err, zip.ErrInsecurePath) {
		return
	}
	entries := map[string]*zip.File{}
	for _, entry := range archive.File {
		switch name := entry.Name; name {
		case officeCore, officeApp, odfMeta, epubContainer:
			if entries[name] == nil {
				entries[name] = entry
			}
		}
	}
	switch {
	case entries[epubContainer] != nil:
		d.readEPUB(archive, entries[epubContainer])
	case entries[officeCore] != nil || entries[officeApp] != nil:
		d.readOffice(entries[officeCore], entries[officeApp])
	default:
		d.readODF(entries[odfMeta])
	}
}

// The record that ends a zip file is looked for in its last 1024 bytes,
// then in all that can hold it: the record and the longest comment after
// it. These are the sizes archive/zip uses.
const (
	docZipNear = 1024
	docZipTail = 65 << 10
)

// docZipCount reads how many entries a zip file says it has, the way
// archive/zip finds that number: in the record that ends the file or,
// when that one is full, in the longer record that a large zip has
// before it. archive/zip makes room for that many entries before it reads
// them, so the number is looked at first. ok is false for a file without
// such a record.
func docZipCount(file *pieces) (count uint64, ok bool) {
	tail := file.at(max(0, file.size-docZipTail), int(min(file.size, docZipTail)))
	for _, size := range [...]int{docZipNear, docZipTail} {
		block := tail[max(0, len(tail)-size):]
		at := docZipEnd(block)
		if at < 0 {
			continue
		}
		end := block[at:]
		count = uint64(binary.LittleEndian.Uint16(end[10:]))
		full := count == 0xFFFF || binary.LittleEndian.Uint32(end[12:]) == 0xFFFFFFFF || binary.LittleEndian.Uint32(end[16:]) == 0xFFFFFFFF
		// The longer record is found through 20 bytes before the short one.
		pointer := file.at(file.size-int64(len(end))-20, 20)
		if full && pointer != nil && string(pointer[:4]) == "PK\x06\x07" &&
			binary.LittleEndian.Uint32(pointer[4:]) == 0 && binary.LittleEndian.Uint32(pointer[16:]) == 1 {
			// It is in the file, wherever those bytes say it is.
			at := binary.LittleEndian.Uint64(pointer[8:])
			if at > uint64(file.size) {
				return 0, false
			}
			long := file.at(int64(at), 56)
			if long == nil || string(long[:4]) != "PK\x06\x06" {
				return 0, false
			}
			count = binary.LittleEndian.Uint64(long[32:])
		}
		return count, true
	}
	return 0, false
}

// docZipEnd finds the record that ends a zip file in the last bytes of
// it: 22 bytes that start with a mark, then a comment whose length they
// give. It is -1 when there is none, or when its comment is cut short.
func docZipEnd(block []byte) int {
	for at := len(block) - 22; at >= 0; at-- {
		if string(block[at:at+4]) == "PK\x05\x06" {
			if at+22+int(binary.LittleEndian.Uint16(block[at+20:])) > len(block) {
				return -1
			}
			return at
		}
	}
	return -1
}

// docSpaces gives the namespaces of the elements that are read the
// prefixes they have here, whatever a file calls them. Elements of other
// namespaces go by their bare names.
var docSpaces = map[string]string{
	"http://purl.org/dc/elements/1.1/":               "dc:",
	"http://purl.org/dc/terms/":                      "dcterms:",
	"urn:oasis:names:tc:opendocument:xmlns:meta:1.0": "meta:",
	"http://www.w3.org/1999/02/22-rdf-syntax-ns#":    "rdf:",
	"http://ns.adobe.com/xap/1.0/":                   "xmp:",
}

func docName(name xml.Name) string { return docSpaces[name.Space] + name.Local }

// docAttr returns the attribute of that name, whatever its namespace.
func docAttr(attrs []xml.Attr, name string) string {
	for _, attr := range attrs {
		if attr.Name.Local == name {
			return attr.Value
		}
	}
	return ""
}

// docXML reads XML and gives visit each element as it ends: the names of
// the elements it is in and, last, its own, its attributes, and the text
// straight inside it, or none when that is longer than docMaxText. It
// stops when visit returns false, at a fault in the XML, or after
// docMaxXML bytes.
func docXML(r io.Reader, visit func(path []string, attrs []xml.Attr, text string) bool) {
	type element struct {
		attrs []xml.Attr
		text  []byte
		long  bool
	}
	var (
		path []string
		open []element
	)
	d := xml.NewDecoder(io.LimitReader(r, docMaxXML))
	d.Strict = false // a book's package file is often not quite XML
	d.Entity = xml.HTMLEntity
	for {
		token, err := d.Token()
		if err != nil {
			return
		}
		switch token := token.(type) {
		case xml.StartElement:
			if len(open) == docMaxDepth {
				return
			}
			path, open = append(path, docName(token.Name)), append(open, element{attrs: token.Attr})
		case xml.CharData:
			if n := len(open); n > 0 && !open[n-1].long {
				if open[n-1].long = len(open[n-1].text)+len(token) > docMaxText; open[n-1].long {
					open[n-1].text = nil
				} else {
					open[n-1].text = append(open[n-1].text, token...)
				}
			}
		case xml.EndElement:
			n := len(open) - 1
			if n < 0 || !visit(path, open[n].attrs, string(open[n].text)) {
				return
			}
			path, open = path[:n], open[:n]
		}
	}
}

// docEntry reads an entry of a zip file as XML: see docXML. An entry that
// is not there, or that cannot be inflated, gives nothing.
func docEntry(entry *zip.File, visit func(path []string, attrs []xml.Attr, text string) bool) {
	if entry == nil {
		return
	}
	r, err := entry.Open()
	if err != nil {
		return
	}
	defer r.Close()
	docXML(r, visit)
}

// docCount reads a count of pages. A text that is no number, or a number
// that is none of pages, gives 0.
func docCount(text string) int {
	n, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil || n < 0 || n > docMaxPages {
		return 0
	}
	return n
}

// docDigits reads a number that is written in digits and nothing else.
func docDigits(text string) (int, bool) {
	if text == "" || len(text) > 4 || strings.Trim(text, "0123456789") != "" {
		return 0, false
	}
	n, err := strconv.Atoi(text)
	return n, err == nil
}

// docDate reads a date as XML files write it: 2019-05-17T14:03:05, or
// less of it, down to the year alone: what is missing counts as the
// first month, the first day, midnight. A time that ends in Z is in UTC
// and becomes the time of this computer's clock; any other keeps its
// digits. It is the zero time for a text that is no date.
func docDate(text string) time.Time {
	text = strings.TrimSpace(text)
	parts := [6]int{0, 1, 1}
	at, read := 0, 0
	for i, before := range [...]string{"", "-", "-", "T ", ":", ":"} {
		width := 2
		if i == 0 {
			width = 4
		} else if at == len(text) || !strings.Contains(before, text[at:at+1]) {
			break
		} else {
			at++
		}
		n, ok := docDigits(text[at:min(at+width, len(text))])
		if !ok || at+width > len(text) {
			return time.Time{}
		}
		parts[i], at, read = n, at+width, i+1
	}
	when := clockTime(parts[0], parts[1], parts[2], parts[3], parts[4], parts[5])
	if read > 3 && strings.HasSuffix(text, "Z") {
		return clockHere(when)
	}
	return when
}

// readOffice reads the properties of a Word, Excel or PowerPoint file:
// who wrote it and when in one entry, and in the other the count of pages
// or slides that the program wrote down when it saved the file.
func (d *DocumentData) readOffice(core, app *zip.File) {
	docEntry(core, func(path []string, _ []xml.Attr, text string) bool {
		switch path[len(path)-1] {
		case "dc:title":
			fill(&d.Title, tidyTag(text))
		case "dc:creator":
			fill(&d.Author, tidyTag(text))
		case "dcterms:created":
			if d.Created.IsZero() {
				d.Created = docDate(text)
			}
		}
		return true
	})
	docEntry(app, func(path []string, _ []xml.Attr, text string) bool {
		if name := path[len(path)-1]; name == "Pages" || name == "Slides" {
			d.Pages = docCount(text)
		}
		return d.Pages == 0
	})
}

// readODF reads the properties of an OpenDocument file. Its author is
// who wrote it first or, when it does not say, who saved it last.
func (d *DocumentData) readODF(meta *zip.File) {
	editor := ""
	docEntry(meta, func(path []string, attrs []xml.Attr, text string) bool {
		switch path[len(path)-1] {
		case "dc:title":
			fill(&d.Title, tidyTag(text))
		case "meta:initial-creator":
			fill(&d.Author, tidyTag(text))
		case "dc:creator":
			fill(&editor, tidyTag(text))
		case "meta:creation-date":
			if d.Created.IsZero() {
				d.Created = docDate(text)
			}
		case "meta:document-statistic":
			d.Pages = docCount(docAttr(attrs, "page-count"))
		}
		return true
	})
	fill(&d.Author, editor)
}

// readEPUB reads what a book says about itself in its package file. The
// series is written in one of two ways: as two entries named
// calibre:series and calibre:series_index, or, since EPUB 3, as a
// collection the book belongs to and, in an entry that points to it, the
// book's place there.
func (d *DocumentData) readEPUB(archive *zip.Reader, container *zip.File) {
	name := ""
	docEntry(container, func(path []string, attrs []xml.Attr, _ string) bool {
		if path[len(path)-1] == "rootfile" {
			name = docAttr(attrs, "full-path")
		}
		return name == ""
	})
	var pack *zip.File
	for _, entry := range archive.File {
		if pack == nil && name != "" && entry.Name == name {
			pack = entry
		}
	}
	var (
		creators         []string
		series, index    string                // as the two named entries give them
		collection, mark string                // the first collection, and what points to it: # and its id
		places           = map[string]string{} // the place in a collection, by what it points to
	)
	docEntry(pack, func(path []string, attrs []xml.Attr, text string) bool {
		text = tidyTag(text)
		switch path[len(path)-1] {
		case "metadata":
			return false // the rest lists the files of the book
		case "dc:title":
			fill(&d.Title, text)
		case "dc:creator":
			if text != "" {
				creators = append(creators, text)
			}
		case "dc:date":
			// A book may give several dates: the one of its last change is not
			// when it was written.
			if d.Created.IsZero() && docAttr(attrs, "event") != "modification" {
				d.Created = docDate(text)
			}
		case "dc:identifier":
			fill(&d.ISBN, epubISBN(docAttr(attrs, "scheme"), text))
		case "meta":
			refines := docAttr(attrs, "refines")
			switch content := docAttr(attrs, "content"); {
			case docAttr(attrs, "name") == "calibre:series":
				fill(&series, tidyTag(content))
			case docAttr(attrs, "name") == "calibre:series_index":
				fill(&index, content)
			case docAttr(attrs, "property") == "belongs-to-collection" && refines == "" && mark == "":
				collection, mark = text, "#"+docAttr(attrs, "id")
			case docAttr(attrs, "property") == "group-position":
				if _, known := places[refines]; !known {
					places[refines] = text
				}
			}
		}
		return true
	})
	d.Author = strings.Join(creators, ", ")
	if series == "" {
		series, index = collection, places[mark]
	}
	if d.Series = series; series != "" {
		d.SeriesNumber = epubPlace(index)
	}
}

// epubISBN returns the ISBN in an identifier of a book that says it is
// one, by its scheme or by how it starts: its ten or thirteen digits, the
// last of ten being an X in some.
func epubISBN(scheme, text string) string {
	text = strings.TrimSpace(text)
	marked := strings.EqualFold(scheme, "isbn")
	for _, start := range [...]string{"urn:isbn:", "isbn:"} {
		if len(text) >= len(start) && strings.EqualFold(text[:len(start)], start) {
			text, marked = text[len(start):], true
		}
	}
	if !marked || len(text) > docMaxText {
		return ""
	}
	var digits []byte
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case c >= '0' && c <= '9':
			digits = append(digits, c)
		case (c == 'X' || c == 'x') && len(digits) == 9:
			digits = append(digits, 'X')
		}
	}
	if len(digits) != 13 && len(digits) != 10 || len(digits) == 13 && digits[9] == 'X' {
		return ""
	}
	return string(digits)
}

// epubPlace tidies the place of a book in its series: "3.0" is "3", and
// "2.5" stays. A text that is no number gives nothing.
func epubPlace(text string) string {
	n, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	if err == nil && n >= 0 && n < epubMaxPlace { // which leaves out what is not a number at all
		return strconv.FormatFloat(n, 'f', -1, 64)
	}
	return ""
}
