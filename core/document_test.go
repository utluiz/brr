package core

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"encoding/binary"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// docClock sets the zone of this computer's clock for one test: two
// hours ahead of UTC.
func docClock(t *testing.T) {
	old := time.Local
	time.Local = time.FixedZone("", 2*3600)
	t.Cleanup(func() { time.Local = old })
}

// docProbe is a file in a test that counts how it is read. It holds head
// at its start and tail at its end, with zeros between them: a large file
// that takes no room.
type docProbe struct {
	head, tail   []byte
	size         int64
	reads, bytes int
}

func docFile(data []byte) *docProbe { return &docProbe{head: data, size: int64(len(data))} }

func (f *docProbe) ReadAt(p []byte, off int64) (int, error) {
	f.reads++
	n := int(min(int64(len(p)), f.size-off))
	if n <= 0 {
		return 0, io.EOF
	}
	f.bytes += n
	clear(p[:n])
	if off < int64(len(f.head)) {
		copy(p[:n], f.head[off:])
	}
	if start := f.size - int64(len(f.tail)); off+int64(n) > start {
		from := max(off, start)
		copy(p[from-off:n], f.tail[from-start:])
	}
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func (f *docProbe) read() DocumentData { return readDocument(&pieces{src: f, size: f.size}) }

func docRead(data []byte) DocumentData { return docFile(data).read() }

// docRoom returns how many bytes of memory a piece of work asked for.
func docRoom(work func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	work()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// The files in testdata/document hold one short line, or a stroke, and
// were written by other programs:
//
//   - LibreOffice 26.8.3.1 (soffice --headless --convert-to), from flat
//     OpenDocument files written by hand with a title, the one who wrote
//     the file first, the one who saved it last, the dates of both and,
//     for the text, a count of one page. From the text: odt, docx, epub
//     and pdf; the pdf also with SelectPdfVersion 20, which leaves out the
//     Info dictionary, and with EncryptFile and DocumentOpenPassword. From
//     a sheet: xlsx. From three slides: odp and pptx.
//   - textutil of macOS 27.2 (-convert docx and odt, with -title, -author
//     and -creationtime 2019-05-17T14:03:05Z, which it writes as the time
//     of the zone it ran in, 09:03:05, and in the docx with a Z after it).
//   - Quartz of macOS 27.2: a CGContext that writes a PDF of two pages,
//     with kCGPDFContextTitle and kCGPDFContextAuthor, and the same with
//     kCGPDFContextOwnerPassword and kCGPDFContextUserPassword, which
//     encrypts it.
//   - tiff2pdf of libtiff 4.7.2 (-t, -a, -e 20190517140305). It writes
//     the é of its title as UTF-8 without the mark for it.
//
// The values below are the ones given to those programs, and the dates
// of the PDFs are the time they ran. unzip -p shows the same values in
// the XML. PDFKit counts the same pages in the PDFs and reads the same
// from their Info dictionaries, but for the title of tiff2pdf, which it
// reads a byte to the letter ("AmÃ©lie"); it reads no XMP packet,
// and so finds no title in the PDF without an Info dictionary, nor in
// the encrypted one of LibreOffice.
func TestDocumentsWrittenByOtherPrograms(t *testing.T) {
	docClock(t)
	notes := DocumentData{Title: "Für Elise / Notes", Author: "Clara Schumann"}
	with := func(d DocumentData, created time.Time, pages int) DocumentData {
		d.Created, d.Pages = created, pages
		return d
	}
	for name, want := range map[string]DocumentData{
		// A date without a zone keeps its digits; one in UTC is two hours later here.
		"libreoffice.odt":  with(notes, clockTime(2019, 5, 17, 14, 3, 5), 1),
		"libreoffice.docx": with(notes, clockTime(2019, 5, 17, 16, 3, 5), 1),
		"textutil.odt":     with(notes, clockTime(2019, 5, 17, 9, 3, 5), 0),
		"textutil.docx":    with(notes, clockTime(2019, 5, 17, 11, 3, 5), 0),
		// A sheet has no pages. LibreOffice does not count the slides, in
		// either kind of file.
		"libreoffice.xlsx": {Title: "Budget 2019", Author: "Ada Lovelace", Created: clockTime(2019, 5, 17, 16, 3, 5)},
		"libreoffice.pptx": {Title: "Three slides", Author: "Grace Hopper", Created: clockTime(2019, 5, 17, 16, 3, 5)},
		"libreoffice.odp":  {Title: "Three slides", Author: "Grace Hopper", Created: clockTime(2019, 5, 17, 14, 3, 5)},
		// Its book has the date of the last change only.
		"libreoffice.epub": notes,
		// D:20261230142532-06'00': the digits of the place it was written in.
		"libreoffice.pdf": with(notes, clockTime(2026, 12, 30, 14, 25, 32), 1),
		// From the XMP packet: 2026-12-30T14:25:34-06:00.
		"libreoffice-2.0.pdf": with(notes, clockTime(2026, 12, 30, 14, 25, 34), 1),
		// D:20261230202542Z00'00'.
		"quartz.pdf": with(notes, clockTime(2026, 12, 30, 22, 25, 42), 2),
		// D:20190517140305.
		"tiff2pdf.pdf": {Title: "Amélie", Author: "Ada Lovelace", Created: clockTime(2019, 5, 17, 14, 3, 5), Pages: 1},
		// The texts of an encrypted file are not read; its pages are counted.
		"quartz-locked.pdf": {Pages: 2},
		// LibreOffice leaves the XMP packet of its encrypted file as it is:
		// 2026-12-30T14:25:35-06:00.
		"libreoffice-locked.pdf": with(notes, clockTime(2026, 12, 30, 14, 25, 35), 1),
	} {
		file, done := openPieces(filepath.Join("testdata", "document", name))
		got := readDocument(file)
		done()
		if file.err != nil || got != want || !hasDocumentData(name) {
			t.Errorf("%s: %v\n got %+v\nwant %+v", name, file.err, got, want)
		}
		// A file this small is read in one go, and under any name.
		data, err := os.ReadFile(filepath.Join("testdata", "document", name))
		if err != nil {
			t.Fatal(err)
		}
		if src := docFile(data); src.read() != want || src.reads != 1 {
			t.Errorf("%s: %d reads", name, src.reads)
		}
	}
	file, done := openPieces(filepath.Join("testdata", "document", "missing.pdf"))
	defer done()
	if got := readDocument(file); file.err == nil || got != (DocumentData{}) {
		t.Errorf("a file that is not there: %v, %+v", file.err, got)
	}
}

func TestDocumentNames(t *testing.T) {
	for _, name := range strings.Fields("a.pdf A.PDF a.docx a.docm a.dotx a.dotm a.xlsx a.xlsm a.xltx a.xltm a.pptx a.pptm a.ppsx a.potx " +
		"a.odt a.ods a.odp a.odg a.ott a.ots a.otp a.otg a.epub a.tar.EPUB") {
		if !hasDocumentData(name) {
			t.Errorf("%s is not taken for a document", name)
		}
	}
	for _, name := range strings.Fields("a.doc a.xls a.ppt a.rtf a.txt a.zip a.mobi pdf .pdf.bak docx") {
		if hasDocumentData(name) {
			t.Errorf("%s is taken for a document", name)
		}
	}
}

// docZipOf builds a zip file from names, each followed by what the entry
// holds.
func docZipOf(entries ...string) []byte {
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for i := 0; i+1 < len(entries); i += 2 {
		entry, err := w.Create(entries[i])
		if err == nil {
			_, err = entry.Write([]byte(entries[i+1]))
		}
		if err != nil {
			panic(err)
		}
	}
	if err := w.Close(); err != nil {
		panic(err)
	}
	return out.Bytes()
}

const (
	officeCoreStart = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:dcterms="http://purl.org/dc/terms/" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">`
	officeAppStart  = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Properties xmlns="http://schemas.openxmlformats.org/officeDocument/2006/extended-properties" xmlns:vt="http://schemas.openxmlformats.org/officeDocument/2006/docPropsVTypes">`
	odfMetaStart    = `<?xml version="1.0" encoding="UTF-8"?><office:document-meta xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" xmlns:meta="urn:oasis:names:tc:opendocument:xmlns:meta:1.0" xmlns:dc="http://purl.org/dc/elements/1.1/" office:version="1.3"><office:meta>`
	odfMetaEnd      = `</office:meta></office:document-meta>`
)

// What the programs here do not write: the count of slides, as
// PowerPoint writes it, and files that leave things out.
func TestOfficeAndOpenDocumentProperties(t *testing.T) {
	docClock(t)
	for _, c := range []struct {
		name string
		data []byte
		want DocumentData
	}{
		{"slides, and a title on two lines", docZipOf("[Content_Types].xml", "<Types/>",
			officeCore, officeCoreStart+"<dc:title> Two\r\nlines </dc:title><dc:creator>One; Two</dc:creator><cp:lastModifiedBy>Three</cp:lastModifiedBy>"+
				`<dcterms:created xsi:type="dcterms:W3CDTF">2019-05-17T23:30:00Z</dcterms:created><dcterms:modified xsi:type="dcterms:W3CDTF">2020-01-01T00:00:00Z</dcterms:modified></cp:coreProperties>`,
			officeApp, officeAppStart+"<TotalTime>3</TotalTime><Words>12</Words><Application>Microsoft Office PowerPoint</Application><Paragraphs>4</Paragraphs>"+
				"<Slides>7</Slides><Notes>0</Notes><TitlesOfParts><vt:vector size=\"1\" baseType=\"lpstr\"><vt:lpstr>Pages</vt:lpstr></vt:vector></TitlesOfParts></Properties>"),
			DocumentData{Title: "Two lines", Author: "One; Two", Created: clockTime(2019, 5, 18, 1, 30, 0), Pages: 7}},
		{"the count of pages alone, under the namespace of the strict form", docZipOf(officeApp,
			`<Properties xmlns="http://purl.oclc.org/ooxml/officeDocument/extendedProperties"><Pages>12</Pages><Slides>3</Slides></Properties>`),
			DocumentData{Pages: 12}},
		{"a count that is none", docZipOf(officeCore, officeCoreStart+"<dc:title>T</dc:title></cp:coreProperties>",
			officeApp, officeAppStart+"<Pages>-4</Pages><Slides>many</Slides></Properties>"),
			DocumentData{Title: "T"}},
		{"only the one who saved it last", docZipOf("mimetype", "application/vnd.oasis.opendocument.text", odfMeta,
			odfMetaStart+`<dc:creator>The last one</dc:creator><dc:date>2020-01-02T03:04:05</dc:date><meta:creation-date>2019-05-17T14:03:05.123456789</meta:creation-date>`+
				`<meta:document-statistic meta:table-count="0" meta:page-count="42" meta:word-count="9"/>`+odfMetaEnd),
			DocumentData{Author: "The last one", Created: clockTime(2019, 5, 17, 14, 3, 5), Pages: 42}},
		{"the one who wrote it first, named after the other", docZipOf(odfMeta,
			odfMetaStart+`<dc:creator>The last one</dc:creator><meta:initial-creator>The first one</meta:initial-creator><dc:title>&lt;T &amp; T&gt;</dc:title>`+odfMetaEnd),
			DocumentData{Title: "<T & T>", Author: "The first one"}},
		{"a title that is too long to be one", docZipOf(odfMeta, odfMetaStart+"<dc:title>"+strings.Repeat("a", docMaxText/2)+"<![CDATA["+strings.Repeat("b", docMaxText/2+1)+"]]> c</dc:title>"+
			"<meta:initial-creator>Short</meta:initial-creator>"+odfMetaEnd), DocumentData{Author: "Short"}},
		{"a title seventy elements deep", docZipOf(odfMeta, odfMetaStart+strings.Repeat("<a>", 70)+"<dc:title>T</dc:title>"+strings.Repeat("</a>", 70)+odfMetaEnd), DocumentData{}},
		{"properties that are encrypted", docZipOf(odfMeta, "\x8a\x03\xf1<dc:title>\x00\xff"), DocumentData{}},
		{"properties cut short", docZipOf(odfMeta, odfMetaStart+"<dc:title>Whole</dc:title><meta:initial-creator>Cut sh"), DocumentData{Title: "Whole"}},
		{"a zip file of another kind", docZipOf("folder/meta.xml", odfMetaStart+"<dc:title>T</dc:title>"+odfMetaEnd, "docProps/Core.xml", "<x/>"), DocumentData{}},
		{"an empty zip file", docZipOf(), DocumentData{}},
		{"no zip file, whatever its start says", []byte("PK\x03\x04 and then nothing of the kind"), DocumentData{}},
		{"an old Word file", []byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1" + strings.Repeat("\x00", 600)), DocumentData{}},
		{"an empty file", nil, DocumentData{}},
	} {
		if got := docRead(c.data); got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

// epubOf builds a book whose package file says this about it.
func epubOf(metadata string) []byte {
	return docZipOf("mimetype", "application/epub+zip",
		epubContainer, `<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles>`+
			`<rootfile full-path="book/package.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`,
		"book/package.opf", `<?xml version="1.0" encoding="UTF-8"?><package xmlns="http://www.idpf.org/2007/opf" xmlns:dc="http://purl.org/dc/elements/1.1/" version="3.0" unique-identifier="id">`+
			`<metadata xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:opf="http://www.idpf.org/2007/opf">`+metadata+`</metadata>`+
			`<manifest><item id="text" href="text.xhtml" media-type="application/xhtml+xml"/></manifest><dc:title>Not this one</dc:title></package>`)
}

// The series and the ISBN of a book: LibreOffice writes neither.
func TestEPUBBooks(t *testing.T) {
	docClock(t)
	for _, c := range []struct {
		name, metadata string
		want           DocumentData
	}{
		{"a series as EPUB 3 has it", `<dc:identifier id="id">urn:isbn:9780261102361</dc:identifier><dc:title>The Two Towers</dc:title>
			<dc:creator id="a">J. R. R. Tolkien</dc:creator><dc:creator>Alan Lee</dc:creator><dc:date>1954-11-11</dc:date>
			<meta refines="#a" property="role" scheme="marc:relators">aut</meta>
			<meta property="belongs-to-collection" id="series">The Lord of the Rings</meta>
			<meta refines="#series" property="collection-type">series</meta>
			<meta refines="#series" property="group-position">2</meta>
			<meta property="dcterms:modified">2020-01-02T03:04:05Z</meta>`,
			DocumentData{Title: "The Two Towers", Author: "J. R. R. Tolkien, Alan Lee", Created: clockTime(1954, 11, 11, 0, 0, 0),
				Series: "The Lord of the Rings", SeriesNumber: "2", ISBN: "9780261102361"}},
		{"a series as two named entries, as EPUB 2 files have it", `<dc:identifier opf:scheme="uuid" id="id">2aa48d6b-24ca-448d-ba60-383eff55f86b</dc:identifier>
			<dc:title>Second Foundation</dc:title><dc:creator opf:file-as="Asimov, Isaac" opf:role="aut">Isaac Asimov</dc:creator>
			<dc:date opf:event="modification">2020-01-02</dc:date><dc:date opf:event="publication">1953-05-01T00:00:00+00:00</dc:date>
			<dc:identifier opf:scheme="ISBN">978-0-553-29336-1</dc:identifier><dc:description>Two&nbsp;words &amp; more</dc:description>
			<meta name="calibre:series" content=" Foundation "/><meta name="calibre:series_index" content="3.0"/><meta content="8" name="calibre:rating"/>`,
			DocumentData{Title: "Second Foundation", Author: "Isaac Asimov", Created: clockTime(1953, 5, 1, 0, 0, 0),
				Series: "Foundation", SeriesNumber: "3", ISBN: "9780553293361"}},
		{"both: the named entries win, and half a place stays", `<meta refines="#c" property="group-position">7</meta>
			<meta property="belongs-to-collection" id="c">A collection</meta><meta content="2.5" name="calibre:series_index"/><meta content="A series" name="calibre:series"/>`,
			DocumentData{Series: "A series", SeriesNumber: "2.5"}},
		{"the place before its collection, and a collection inside another", `<meta refines="#in" property="group-position">1.50</meta>
			<meta property="belongs-to-collection" id="in">The inner one</meta><meta property="belongs-to-collection" id="out" refines="#in">The outer one</meta>
			<meta refines="#out" property="group-position">9</meta><meta property="belongs-to-collection" id="next">Another</meta>`,
			DocumentData{Series: "The inner one", SeriesNumber: "1.5"}},
		{"a place without a series, a series without a place", `<meta name="calibre:series_index" content="1.0"/>
			<meta property="belongs-to-collection">Alone</meta><meta refines="#" property="group-position">first</meta>`,
			DocumentData{Series: "Alone"}},
		{"places alone", `<meta name="calibre:series_index" content="1.0"/><meta property="group-position">4</meta>`, DocumentData{}},
		{"a year alone, and a time in UTC", `<dc:date>2011</dc:date><dc:date>2011-07-19T22:30:00Z</dc:date>`,
			DocumentData{Created: clockTime(2011, 1, 1, 0, 0, 0)}},
		{"a date that is none, then one in UTC", `<dc:date>last summer</dc:date><dc:date>2011-07-19T22:30:00Z</dc:date>`,
			DocumentData{Created: clockTime(2011, 7, 20, 0, 30, 0)}},
		{"nothing", ``, DocumentData{}},
	} {
		if got := docRead(epubOf(c.metadata)); got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
	for name, data := range map[string][]byte{
		"no package file is named": docZipOf(epubContainer, `<container><rootfiles/></container>`, "book/package.opf", `<package><metadata><title>T</title></metadata></package>`),
		"the named one is missing": docZipOf(epubContainer, `<container><rootfiles><rootfile full-path="gone.opf"/></rootfiles></container>`),
		"the container is no XML":  docZipOf(epubContainer, `full-path="book/package.opf"`),
	} {
		if got := docRead(data); got != (DocumentData{}) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestEPUBNumbers(t *testing.T) {
	for _, c := range []struct{ scheme, text, want string }{
		{"ISBN", "978-0-306-40615-7", "9780306406157"},
		{"", "urn:isbn:9780306406157", "9780306406157"},
		{"", "URN:ISBN:0-8044-2957-X", "080442957X"},
		{"isbn", " 0 8044 2957 x ", "080442957X"},
		{"", "isbn:0306406152", "0306406152"},
		{"ISBN", "urn:isbn:978-0306406157", "9780306406157"},
		{"", "9780306406157", ""}, // it does not say that it is one
		{"uuid", "2aa48d6b-24ca-448d-ba60-383eff55f86b", ""},
		{"DOI", "10.1000/182", ""},
		{"ISBN", "12345", ""},
		{"ISBN", "97803064061X7", ""},
		{"ISBN", "", ""},
	} {
		if got := epubISBN(c.scheme, c.text); got != c.want {
			t.Errorf("ISBN %q %q: got %q, want %q", c.scheme, c.text, got, c.want)
		}
	}
	for _, c := range [][2]string{
		{"3.0", "3"}, {"2.5", "2.5"}, {"3", "3"}, {" 10 ", "10"}, {"1.50", "1.5"}, {"0", "0"}, {"03", "3"}, {"0.5", "0.5"},
		{"", ""}, {"one", ""}, {"-1", ""}, {"NaN", ""}, {"Inf", ""}, {"1e9", ""}, {"2,5", ""},
	} {
		if got := epubPlace(c[0]); got != c[1] {
			t.Errorf("place %q: got %q, want %q", c[0], got, c[1])
		}
	}
}

func TestDocumentDates(t *testing.T) {
	docClock(t)
	for text, want := range map[string]time.Time{
		"2019-05-17T14:03:05":           clockTime(2019, 5, 17, 14, 3, 5),
		"2019-05-17T14:03:05.123456789": clockTime(2019, 5, 17, 14, 3, 5),
		"2019-05-17T14:03:05+09:00":     clockTime(2019, 5, 17, 14, 3, 5),
		"2019-05-17T14:03:05-06:00":     clockTime(2019, 5, 17, 14, 3, 5),
		"2019-05-17T14:03:05Z":          clockTime(2019, 5, 17, 16, 3, 5),
		"2019-05-17T23:03:05.25Z":       clockTime(2019, 5, 18, 1, 3, 5),
		" 2019-05-17T14:03Z ":           clockTime(2019, 5, 17, 16, 3, 0),
		"2019-05-17 14:03":              clockTime(2019, 5, 17, 14, 3, 0),
		"2019-05-17":                    clockTime(2019, 5, 17, 0, 0, 0),
		"2019-05-17Z":                   clockTime(2019, 5, 17, 0, 0, 0), // a day is not moved to another
		"2019-05":                       clockTime(2019, 5, 1, 0, 0, 0),
		"2019":                          clockTime(2019, 1, 1, 0, 0, 0),
		"":                              {},
		"May 2019":                      {},
		"19-05-17":                      {},
		"2019-5-17":                     {},
		"2019-13-01":                    {},
		"2019-02-30":                    {},
		"2019-05-17T25:00:00":           {},
		"0000-01-01":                    {},
	} {
		if got := docDate(text); got != want {
			t.Errorf("%q: got %v, want %v", text, got, want)
		}
	}
}

// docFlood returns deflated bytes that inflate to start and then to
// spaces, some megabytes of them: one block of a megabyte, over and over.
func docFlood(start string, megabytes int) []byte {
	block := func(text string) []byte {
		var out bytes.Buffer
		w, err := flate.NewWriter(&out, flate.BestCompression)
		if err == nil {
			_, err = w.Write([]byte(text))
		}
		if err == nil {
			err = w.Flush()
		}
		if err != nil {
			panic(err)
		}
		return out.Bytes()
	}
	out := append(block(start), bytes.Repeat(block(strings.Repeat(" ", 1<<20)), megabytes)...)
	return append(out, 1, 0, 0, 0xFF, 0xFF) // the last block, an empty one
}

// A zip file that is made to cost time or room costs neither.
func TestDocumentZipFilesMadeToMislead(t *testing.T) {
	// An entry of a megabyte that inflates to a gigabyte.
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	flood := docFlood(odfMetaStart+"<dc:title>Before the flood</dc:title>", 1<<10)
	entry, err := w.CreateRaw(&zip.FileHeader{Name: odfMeta, Method: zip.Deflate, CompressedSize64: uint64(len(flood)), UncompressedSize64: 1 << 30})
	must(t, err)
	_, err = entry.Write(flood)
	must(t, err)
	must(t, w.Close())
	src := docFile(out.Bytes())
	if got := src.read(); got.Title != "Before the flood" || src.bytes > 4*pieceSize || len(flood) < 1<<20 {
		t.Errorf("an entry that inflates to a gigabyte: %+v, %d bytes read of %d", got, src.bytes, src.size)
	}

	// More entries than a document has: the list of them is not read to its end.
	out.Reset()
	w = zip.NewWriter(&out)
	for i := range 60000 {
		_, err := w.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("a/folder/with/a/long/name/for/each/of/its/many/files/%05d.xml", i)})
		must(t, err)
	}
	entry, err = w.Create(odfMeta)
	must(t, err)
	_, err = entry.Write([]byte(odfMetaStart + "<dc:title>After sixty thousand</dc:title>" + odfMetaEnd))
	must(t, err)
	must(t, w.Close())
	src = docFile(out.Bytes())
	if got := src.read(); got != (DocumentData{}) || src.bytes > docMaxRead {
		t.Errorf("sixty thousand entries: %+v, %d bytes read of %d", got, src.bytes, src.size)
	}

	// A gigabyte of zeros that ends as a zip file does. One says in the
	// long record of a large zip that it has thirty million entries, which
	// a file of its size could hold; one says in the short record that it
	// has as many as fit there. Two more say that the long record is past
	// the end of any file.
	const many = 30_000_000
	long := append([]byte("PK\x06\x06"), make([]byte, 52)...)
	binary.LittleEndian.PutUint64(long[4:], 44)
	binary.LittleEndian.PutUint64(long[24:], many)
	binary.LittleEndian.PutUint64(long[32:], many)
	pointer := append([]byte("PK\x06\x07"), make([]byte, 16)...)
	binary.LittleEndian.PutUint64(pointer[8:], 1<<30-22-20-56)
	binary.LittleEndian.PutUint32(pointer[16:], 1)
	past, before := bytes.Clone(pointer), bytes.Clone(pointer)
	binary.LittleEndian.PutUint64(past[8:], 1<<63-10)
	binary.LittleEndian.PutUint64(before[8:], 1<<63+10)
	short := append([]byte("PK\x05\x06\x00\x00\x00\x00\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff"), 0, 0)
	few := append([]byte("PK\x05\x06\x00\x00\x00\x00\xff\xfe\xff\xfe"), make([]byte, 10)...)
	binary.LittleEndian.PutUint32(few[12:], 46*0xFEFF)
	binary.LittleEndian.PutUint32(few[16:], 1<<20)
	for name, tail := range map[string][]byte{
		"thirty million entries":      bytes.Join([][]byte{long, pointer, short}, nil),
		"a long record past the end":  bytes.Join([][]byte{long, past, short}, nil),
		"a long record before zero":   bytes.Join([][]byte{long, before, short}, nil),
		"sixty-five thousand entries": few,
		"no end at all":               nil,
	} {
		src := &docProbe{head: []byte("PK\x03\x04"), tail: tail, size: 1 << 30}
		var got DocumentData
		room := docRoom(func() { got = src.read() })
		if got != (DocumentData{}) || src.reads > 4 || room > 4<<20 {
			t.Errorf("%s: %+v, %d reads, %d bytes of memory", name, got, src.reads, room)
		}
		if count, ok := docZipCount(&pieces{src: src, size: src.size}); name == "thirty million entries" && (!ok || count != many) {
			t.Errorf("%s: counted %d, %v", name, count, ok)
		}
	}

	// A document with a film inside is read at its two ends.
	film := make([]byte, 5<<20)
	out.Reset()
	w = zip.NewWriter(&out)
	entry, err = w.Create(officeCore)
	must(t, err)
	_, err = entry.Write([]byte(officeCoreStart + "<dc:title>With a film</dc:title></cp:coreProperties>"))
	must(t, err)
	entry, err = w.CreateHeader(&zip.FileHeader{Name: "ppt/media/film.mp4", Method: zip.Store})
	must(t, err)
	_, err = entry.Write(film)
	must(t, err)
	entry, err = w.Create(officeApp)
	must(t, err)
	_, err = entry.Write([]byte(officeAppStart + "<Slides>2</Slides></Properties>"))
	must(t, err)
	must(t, w.Close())
	src = docFile(out.Bytes())
	if got := src.read(); got != (DocumentData{Title: "With a film", Pages: 2}) || src.reads > 4 || src.bytes > 4*pieceSize {
		t.Errorf("a film inside: %+v, %d reads and %d bytes of %d", got, src.reads, src.bytes, src.size)
	}
}

// docSamples are documents built here, of each kind, to be damaged.
func docSamples() [][]byte {
	samples := [][]byte{
		docZipOf(officeCore, officeCoreStart+"<dc:title>T</dc:title><dc:creator>A</dc:creator></cp:coreProperties>", officeApp, officeAppStart+"<Pages>2</Pages></Properties>"),
		docZipOf(odfMeta, odfMetaStart+`<dc:title>T</dc:title><meta:document-statistic meta:page-count="3"/>`+odfMetaEnd),
		epubOf(`<dc:title>T</dc:title><dc:identifier>urn:isbn:9780261102361</dc:identifier><meta property="belongs-to-collection" id="c">S</meta><meta refines="#c" property="group-position">2</meta>`),
	}
	for _, c := range pdfCases() {
		samples = append(samples, c.data)
	}
	return samples
}

// A document that is cut short or damaged gives fewer values, never a
// crash, and is not read for long.
func TestDamagedDocuments(t *testing.T) {
	samples := docSamples()
	files, _ := filepath.Glob(filepath.Join("testdata", "document", "*"))
	for _, name := range files {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		samples = append(samples, data)
	}
	if len(samples) < 25 {
		t.Fatalf("only %d samples", len(samples))
	}
	random := rand.New(rand.NewPCG(2019, 517))
	for _, data := range samples {
		// Every cut of a small one; of a larger one, about two thousand.
		for cut := 0; cut <= len(data); cut += max(1, len(data)/2000) {
			docRead(data[:cut])
		}
		for range 300 {
			damaged := bytes.Clone(data)
			for range 1 + random.IntN(3) {
				damaged[random.IntN(len(damaged))] ^= byte(1 << random.IntN(8))
			}
			docRead(damaged)
		}
		// The bytes that say where things are and how long they are do the
		// most harm: each byte near the end, set to the values that mislead.
		for at := max(0, len(data)-300); at < len(data); at++ {
			for _, b := range []byte{0x00, 0x7F, 0x80, 0xFF} {
				damaged := bytes.Clone(data)
				damaged[at] = b
				docRead(damaged)
			}
		}
	}
}
