package core

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

// pdfDraft builds a PDF: objects, a table that says where they are, the
// end of the file, and the same again for each change that is appended.
type pdfDraft struct {
	bytes.Buffer
	at     map[int]int    // where the objects start that no table lists yet
	packed map[int][2]int // those that are in the stream of another: its number and their place there
	first  bool           // no table was written yet
}

func pdfStart() *pdfDraft {
	d := &pdfDraft{at: map[int]int{}, packed: map[int][2]int{}, first: true}
	d.WriteString("%PDF-1.7\n%\xe2\xe3\xcf\xd3\n")
	return d
}

// raw writes an object as it is given.
func (d *pdfDraft) raw(number int, text string) *pdfDraft {
	d.at[number] = d.Len()
	d.WriteString(text)
	return d
}

func (d *pdfDraft) object(number int, value string) *pdfDraft {
	return d.raw(number, fmt.Sprintf("%d 0 obj\n%s\nendobj\n", number, value))
}

// stream writes an object with a stream. dict is what its dictionary
// holds besides the length.
func (d *pdfDraft) stream(number int, dict string, data []byte) *pdfDraft {
	return d.raw(number, fmt.Sprintf("%d 0 obj\n<< %s /Length %d >>\nstream\n%s\nendstream\nendobj\n", number, dict, len(data), data))
}

func pdfDeflate(data []byte) []byte {
	var out bytes.Buffer
	w := zlib.NewWriter(&out)
	if _, err := w.Write(data); err != nil {
		panic(err)
	}
	if err := w.Close(); err != nil {
		panic(err)
	}
	return out.Bytes()
}

// pack writes objects into the stream of the object number: each value
// is given after its number.
func (d *pdfDraft) pack(number int, deflate bool, objects ...any) *pdfDraft {
	var head, body bytes.Buffer
	for i := 0; i+1 < len(objects); i += 2 {
		fmt.Fprintf(&head, "%d %d ", objects[i], body.Len())
		fmt.Fprintf(&body, "%s\n", objects[i+1])
		d.packed[objects[i].(int)] = [2]int{number, i / 2}
	}
	dict := fmt.Sprintf("/Type /ObjStm /N %d /First %d", len(objects)/2, head.Len())
	data := append(head.Bytes(), body.Bytes()...)
	if deflate {
		dict, data = dict+" /Filter /FlateDecode", pdfDeflate(data)
	}
	return d.stream(number, dict, data)
}

// runs lists the objects that no table lists yet, as runs of numbers
// that follow each other. The first table of a file starts with the
// object 0, which is never in use.
func (d *pdfDraft) runs() [][]int {
	numbers := slices.Sorted(maps.Keys(d.at))
	numbers = append(numbers, slices.Collect(maps.Keys(d.packed))...)
	if d.first {
		numbers = append(numbers, 0)
	}
	slices.Sort(numbers)
	var runs [][]int
	for i, n := range numbers {
		if i == 0 || n != numbers[i-1]+1 {
			runs = append(runs, nil)
		}
		runs[len(runs)-1] = append(runs[len(runs)-1], n)
	}
	return runs
}

// table writes a table and its trailer, and returns where it starts. An
// object packed into a stream is listed as not in use, as in a file made
// for programs of before PDF 1.5 as well.
func (d *pdfDraft) table(trailer string) int {
	start := d.Len()
	d.WriteString("xref\n")
	for _, run := range d.runs() {
		fmt.Fprintf(d, "%d %d\n", run[0], len(run))
		for _, n := range run {
			if at, ok := d.at[n]; ok {
				fmt.Fprintf(d, "%010d 00000 n \n", at)
			} else {
				d.WriteString("0000000000 65535 f \n")
			}
		}
	}
	fmt.Fprintf(d, "trailer\n<< %s >>\n", trailer)
	return start
}

// tableStream writes the table as the stream of an object, with the
// trailer in its dictionary, and returns where it starts. kind says how
// each row is written before the rows are deflated; without it they are
// written as they are.
func (d *pdfDraft) tableStream(number int, trailer string, kind func(row int) byte) int {
	start := d.Len()
	d.at[number] = start
	var rows []byte
	index := ""
	for _, run := range d.runs() {
		index += fmt.Sprintf("%d %d ", run[0], len(run))
		for _, n := range run {
			row := []byte{0, 0, 0, 0, 0, 0xFF, 0xFF}
			if at, ok := d.at[n]; ok {
				row = binary.BigEndian.AppendUint16(binary.BigEndian.AppendUint32([]byte{1}, uint32(at)), 0)
			} else if in, ok := d.packed[n]; ok {
				row = binary.BigEndian.AppendUint16(binary.BigEndian.AppendUint32([]byte{2}, uint32(in[0])), uint16(in[1]))
			}
			rows = append(rows, row...)
		}
	}
	dict := fmt.Sprintf("/Type /XRef /W [ 1 4 2 ] /Index [ %s] %s", index, trailer)
	if kind != nil {
		dict, rows = dict+" /Filter /FlateDecode /DecodeParms << /Predictor 15 /Columns 7 >>", pdfDeflate(pdfPredict(rows, 7, 1, kind))
	}
	d.stream(number, dict, rows)
	return start
}

// end writes where the newest table is: the end of the file, or of a
// change to it.
func (d *pdfDraft) end(table int) *pdfDraft {
	fmt.Fprintf(d, "startxref\n%d\n%%%%EOF\n", table)
	d.at, d.packed, d.first = map[int]int{}, map[int][2]int{}, false
	return d
}

// pdfPredict writes rows the way PNG pictures are written: kind says, row
// by row, whether a byte is written as it is (0) or as its difference to
// the byte one step to its left (1), the byte above (2), the mean of
// both (3) or the nearest of those and the one above left (4).
func pdfPredict(text []byte, row, step int, kind func(row int) byte) []byte {
	var out []byte
	for start := 0; start+row <= len(text); start += row {
		out = append(out, kind(start/row))
		for i := range row {
			var left, up, corner int
			if i >= step {
				left = int(text[start+i-step])
			}
			if start > 0 {
				up = int(text[start+i-row])
			}
			if i >= step && start > 0 {
				corner = int(text[start+i-row-step])
			}
			guess := 0
			switch kind(start / row) {
			case 1:
				guess = left
			case 2:
				guess = up
			case 3:
				guess = (left + up) / 2
			case 4:
				guess = corner
				nearest := left + up - corner
				for _, one := range []int{up, left} {
					if max(nearest, one)-min(nearest, one) <= max(nearest, guess)-min(nearest, guess) {
						guess = one
					}
				}
			}
			out = append(out, text[start+i]-byte(guess))
		}
	}
	return out
}

// pdfWide writes a text as hex digits of UTF-16, after the mark for it.
func pdfWide(text string) string {
	out := "<FEFF"
	for _, unit := range utf16.Encode([]rune(text)) {
		out += fmt.Sprintf("%04X", unit)
	}
	return out + ">"
}

type pdfCase struct {
	name string
	data []byte
	want DocumentData
}

const (
	pdfCatalog  = "<< /Type /Catalog /Pages 2 0 R >>"
	pdfPages    = "<< /Type /Pages /Kids [ 4 0 R 5 0 R 6 0 R ] /Count 3 >>"
	pdfXMPStart = "<?xpacket begin=\"\ufeff\" id=\"W5M0MpCehiHzreSzNTczkc9d\"?>\n<x:xmpmeta xmlns:x=\"adobe:ns:meta/\"><rdf:RDF xmlns:rdf=\"http://www.w3.org/1999/02/22-rdf-syntax-ns#\">"
	pdfXMPEnd   = "</rdf:RDF></x:xmpmeta>\n<?xpacket end=\"w\"?>"
	pdfXMP      = pdfXMPStart + `<rdf:Description rdf:about="" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:xmp="http://ns.adobe.com/xap/1.0/" xmp:CreateDate="2019-05-17T14:03:05+02:00">` +
		`<dc:title><rdf:Alt><rdf:li xml:lang="en-GB">A title in colour</rdf:li><rdf:li xml:lang="x-default">A title</rdf:li><rdf:li xml:lang="en-US">A title in color</rdf:li></rdf:Alt></dc:title>` +
		`<dc:creator><rdf:Seq><rdf:li>One</rdf:li><rdf:li> Two </rdf:li></rdf:Seq></dc:creator><dc:subject><rdf:Bag><rdf:li>Not read</rdf:li></rdf:Bag></dc:subject></rdf:Description>` + pdfXMPEnd
)

// pdfCases are PDFs in the shapes that the programs here do not write.
// Their dates are read where the clock is two hours ahead of UTC.
func pdfCases() []pdfCase {
	var cases []pdfCase
	add := func(name string, data []byte, want DocumentData) {
		cases = append(cases, pdfCase{name, bytes.Clone(data), want})
	}
	up := func(int) byte { return 2 }
	info := "<< /Title " + pdfWide("夜に駆ける") + " /Author (YOASOBI) /CreationDate (D:20210106) >>"
	book := DocumentData{Title: "夜に駆ける", Author: "YOASOBI", Created: clockTime(2021, 1, 6, 0, 0, 0), Pages: 3}

	d := pdfStart().object(1, pdfCatalog).object(2, pdfPages).object(3, `<< /Title (Brackets \(one\) (two (three)), octal \101\102\0503\51, a line\
that goes on \\ \q)
/Author <416461 204C6F76 656C6163 65> % a comment
/Producer (none) /CreationDate (D:20190517140305+02'00') /Trapped /False /Odd#20name -1.5 >>`)
	d.end(d.table("/Size 4 /Root 1 0 R /Info 3 0 R /ID [ <01> <02> ]"))
	plain := DocumentData{Title: `Brackets (one) (two (three)), octal AB(3), a linethat goes on \ q`, Author: "Ada Lovelace", Created: clockTime(2019, 5, 17, 14, 3, 5), Pages: 3}
	add("a table and its trailer, and all that a text may hold", d.Bytes(), plain)
	add("bytes of something else before the start", append([]byte("\xef\xbb\xbf\r\n<!-- -->"), d.Bytes()...), plain)
	add("lines of something else after the end", append(d.Bytes(), strings.Repeat("\r\n", 500)...), plain)

	d = pdfStart().pack(5, true, 1, pdfCatalog, 2, pdfPages, 3, info)
	d.end(d.tableStream(6, "/Size 7 /Root 1 0 R /Info 3 0 R", func(row int) byte { return byte(row % 5) }))
	add("the table as a stream, the objects packed into another", d.Bytes(), book)

	d = pdfStart().pack(5, false, 1, pdfCatalog, 2, pdfPages, 3, info)
	d.end(d.tableStream(6, "/Size 7 /Root 1 0 R /Info 3 0 R", nil))
	add("the same, neither of them deflated", d.Bytes(), book)

	d = pdfStart().object(1, pdfCatalog).object(2, pdfPages).object(3, "<< /Title (The first title) /Author (The first author) >>")
	first := d.table("/Size 4 /Root 1 0 R /Info 3 0 R")
	d.end(first)
	old := bytes.Clone(d.Bytes())
	d.object(3, "<< /Title (The second title) /CreationDate (D:20200102230405Z) >>")
	d.end(d.table(fmt.Sprintf("/Size 4 /Root 1 0 R /Info 3 0 R /Prev %d", first)))
	add("a change appended: its title wins", d.Bytes(), DocumentData{Title: "The second title", Created: clockTime(2020, 1, 3, 1, 4, 5), Pages: 3})
	d.object(7, "<< /Title (The third title) >>").object(2, "<< /Type /Pages /Count 4 >>").object(1, pdfCatalog)
	d.end(d.table("/Size 8 /Root 1 0 R /Info 7 0 R /Prev 3")) // which is not where a table is
	add("a second change, which does not say where the first is", d.Bytes(), DocumentData{Title: "The third title", Pages: 4})

	d = pdfStart()
	d.Write(old[d.Len():])
	d.first = false
	d.pack(7, true, 3, "<< /Title (Packed in the change) >>")
	d.end(d.tableStream(8, fmt.Sprintf("/Size 9 /Root 1 0 R /Info 3 0 R /Prev %d", first), up))
	add("a change appended as a stream to a file with a table", d.Bytes(), DocumentData{Title: "Packed in the change", Pages: 3})

	d = pdfStart().object(1, pdfCatalog).pack(5, true, 2, pdfPages, 3, info)
	stream := d.tableStream(6, "/Size 7", up)
	d.end(d.table(fmt.Sprintf("/Size 7 /Root 1 0 R /Info 3 0 R /XRefStm %d", stream)))
	add("a file for programs of before PDF 1.5 as well: a table, and a stream beside it", d.Bytes(), book)

	d = pdfStart().object(1, pdfCatalog).object(2, pdfPages).object(3, info)
	bare := d.Len()
	var rows []byte
	for number := 1; number <= 3; number++ {
		rows = binary.BigEndian.AppendUint16(rows, uint16(d.at[number]))
	}
	d.stream(4, "/Type /XRef /W [ 0 2 0 ] /Index [ 1 3 ] /Size 5 /Root 1 0 R /Info 3 0 R", rows)
	add("a table as a stream whose rows are places and nothing else", d.end(bare).Bytes(), book)

	d = pdfStart().object(1, pdfCatalog).object(2, pdfPages).stream(5, "/Type /ObjStm /N 1 /First 4", []byte("8 0 7 4 << /Title (Not listed) >>"))
	d.packed[8], d.packed[7] = [2]int{5, 0}, [2]int{5, 1}
	d.end(d.tableStream(9, "/Size 10 /Root 1 0 R /Info 7 0 R", nil))
	add("an object that the stream it is said to be in does not list", d.Bytes(), DocumentData{Pages: 3})

	d = pdfStart().object(1, pdfCatalog)
	early := d.table("/Size 4 /Root 1 0 R /Info 3 0 R /Prev 0000000000")
	d.end(0).object(2, pdfPages).object(3, info)
	late := d.table("/Size 4")
	d.end(early)
	add("a table at the start that leads to one at the end, as for the web",
		bytes.Replace(d.Bytes(), []byte("/Prev 0000000000"), fmt.Appendf(nil, "/Prev %010d", late), 1), book)

	d = pdfStart().object(1, "<< /Pages 2 0 R >>").object(2, "<< /Count 6 0 R >>").object(3, "7 0 R").object(4, "(The title)").object(5, "(D:2019)").object(6, "250")
	d.object(7, "<< /Title 4 0 R /CreationDate 5 0 R /Author 8 0 R >>")
	d.end(d.table("/Size 9 /Root 1 0 R /Info 3 0 R"))
	add("values in objects of their own", d.Bytes(), DocumentData{Title: "The title", Created: clockTime(2019, 1, 1, 0, 0, 0), Pages: 250})

	packet := pdfDeflate([]byte(pdfXMP))
	d = pdfStart().object(1, "<< /Type /Catalog /Pages 2 0 R /Metadata 4 0 R >>").object(2, pdfPages)
	d.raw(4, fmt.Sprintf("4 0 obj\n<< /Type /Metadata /Subtype /XML /Filter [ /FlateDecode ] /Length 5 0 R >>\nstream\r\n%s\r\nendstream\nendobj\n", packet))
	d.object(5, fmt.Sprint(len(packet)))
	d.end(d.table("/Size 6 /Root 1 0 R"))
	add("no Info dictionary: the XMP packet, deflated, its length in another object", d.Bytes(),
		DocumentData{Title: "A title", Author: "One, Two", Created: clockTime(2019, 5, 17, 14, 3, 5), Pages: 3})

	d = pdfStart().object(1, "<< /Type /Catalog /Pages 2 0 R /Metadata 4 0 R >>").object(2, pdfPages).object(3, "<< /Title (From Info) /Author () >>")
	d.stream(4, "/Type /Metadata /Subtype /XML", []byte(pdfXMPStart+`<rdf:Description rdf:about="" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:xmp="http://ns.adobe.com/xap/1.0/">`+
		`<dc:title><rdf:Alt><rdf:li xml:lang="x-default">From the packet</rdf:li></rdf:Alt></dc:title><dc:creator><rdf:Seq><rdf:li>The packet's author</rdf:li></rdf:Seq></dc:creator>`+
		`<xmp:CreateDate>2019-05-17T21:03:05Z</xmp:CreateDate></rdf:Description>`+pdfXMPEnd))
	d.end(d.table("/Size 5 /Root 1 0 R /Info 3 0 R"))
	add("a title in Info, the rest in the XMP packet", d.Bytes(),
		DocumentData{Title: "From Info", Author: "The packet's author", Created: clockTime(2019, 5, 17, 23, 3, 5), Pages: 3})

	locked := func(packet string, pack bool) []byte {
		d := pdfStart().object(1, "<< /Type /Catalog /Pages 2 0 R /Metadata 4 0 R >>").stream(4, "/Type /Metadata /Subtype /XML", []byte(packet))
		d.object(5, "<< /Filter /Standard /V 2 /R 3 /Length 128 /O <00> /U <00> /P -1028 >>")
		garbled := "<< /Title <8A03F1C4> /Author (\x91\x02 no words) /CreationDate (D:20190517140305) >>"
		if pack {
			d.pack(6, true, 2, pdfPages, 3, garbled)
			return d.end(d.tableStream(7, "/Size 8 /Root 1 0 R /Info 3 0 R /Encrypt 5 0 R", nil)).Bytes()
		}
		d.object(2, pdfPages).object(3, garbled)
		return d.end(d.table("/Size 6 /Root 1 0 R /Info 3 0 R /Encrypt 5 0 R")).Bytes()
	}
	add("an encrypted file: no texts, but its pages", locked("\x8a\x03\xf1<dc:title>\x00 no XML either", false), DocumentData{Pages: 3})
	add("an encrypted file whose XMP packet is not", locked(pdfXMP, false),
		DocumentData{Title: "A title", Author: "One, Two", Created: clockTime(2019, 5, 17, 14, 3, 5), Pages: 3})
	add("an encrypted file with its objects packed: nothing", locked("no XML", true), DocumentData{})

	d = pdfStart().object(1, pdfCatalog).object(2, pdfPages)
	add("no table at the end", d.Bytes(), DocumentData{})
	add("a table that is somewhere else", d.end(99999).Bytes(), DocumentData{})
	d = pdfStart().object(1, pdfCatalog).object(2, pdfPages)
	start := d.table("/Size 3 /Root 1 0 R")
	add("a table without its trailer", bytes.Replace(d.end(start).Bytes(), []byte("trailer"), []byte("no more"), 1), DocumentData{})
	return cases
}

func TestPDFShapes(t *testing.T) {
	docClock(t)
	for _, c := range pdfCases() {
		if got := docRead(c.data); got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
	d := pdfStart().object(1, pdfCatalog).object(2, pdfPages).object(3, "<< /Title ("+strings.Repeat("a", docMaxText+1)+") /Author (Short) >>")
	if got := docRead(d.end(d.table("/Size 4 /Root 1 0 R /Info 3 0 R")).Bytes()); got != (DocumentData{Author: "Short", Pages: 3}) {
		t.Errorf("a title that is too long to be one: %d bytes of it, %+v", len(got.Title), got.Author)
	}
}

// The objects of a PDF, as they are written and as they are read.
func TestPDFObjects(t *testing.T) {
	read := func(text string) (any, bool) {
		p := &pdfFile{work: pdfMaxWork}
		return p.reader(&pieces{src: strings.NewReader(text), size: int64(len(text))}, 0).value(0)
	}
	for text, want := range map[string]any{
		"<< /A#42 [ 1 -2 +3 1.5 .5 true false null (a\\)) <4142 3> /N 12 0 R 7 ]/B<<>>% a comment\n/C(\\0612)>>": pdfDict{
			"AB": []any{int64(1), int64(-2), int64(3), 1.5, 0.5, true, false, nil, []byte("a)"), []byte("AB0"), pdfName("N"), pdfRef(12), int64(7)},
			"B":  pdfDict{}, "C": []byte("12")},
		"12 0 R":                 pdfRef(12),
		"12 0 obj":               int64(12),
		"[1 2 R 3 0 R 4 5]":      []any{pdfRef(1), pdfRef(3), int64(4), int64(5)},
		"/Name#20with#2Fmarks#2": pdfName("Name with/marks#2"),
		"(a (b) c\\\r\n d\\\ne)": []byte("a (b) c de"),
		"(\\n\\r\\t\\b\\f\\\\\\(\\)\\7\\778\\400)": []byte("\n\r\t\b\f\\()\a?8\x00"),
		"< 4 1 4 2 >":                  []byte("AB"),
		"<>":                           []byte(nil),
		"\x00\t\f % one\r% two\n null": nil,
	} {
		if got, ok := read(text); !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("%q:\n got %#v, %v\nwant %#v", text, got, ok, want)
		}
	}
	for _, text := range []string{"", "]", ">>", "endobj", "<< /A >>", "<< /A 1 >", "<< 1 2 >>", "[ 1 2", "[ 1 ) ]", "% only a comment", "--1"} {
		if got, ok := read(text); ok {
			t.Errorf("%q: got %#v", text, got)
		}
	}
	// Lists go into each other so far and no further.
	nest := func(depth int) string { return strings.Repeat("[", depth) + strings.Repeat("]", depth) }
	if _, ok := read(nest(pdfMaxDepth + 1)); !ok {
		t.Errorf("%d lists in each other are not read", pdfMaxDepth+1)
	}
	if _, ok := read(nest(pdfMaxDepth + 2)); ok {
		t.Errorf("%d lists in each other are read", pdfMaxDepth+2)
	}
	// What is kept of a list, a dictionary and a text has an end.
	list, _ := read("[" + strings.Repeat(" 1", pdfMaxItems+50) + " ]")
	var names strings.Builder
	for i := range pdfMaxItems + 50 {
		fmt.Fprintf(&names, "/N%d 1 ", i)
	}
	dict, _ := read("<< " + names.String() + ">>")
	text, _ := read("(" + strings.Repeat("a", docMaxText+50) + ")")
	if len(list.([]any)) != pdfMaxItems || len(dict.(pdfDict)) != pdfMaxItems || len(text.([]byte)) != docMaxText+1 {
		t.Errorf("kept: %d items, %d names, %d bytes", len(list.([]any)), len(dict.(pdfDict)), len(text.([]byte)))
	}
}

func TestPDFTexts(t *testing.T) {
	for text, want := range map[string]string{
		"\xfe\xff\x00F\x00\xfc\x00r":              "Für",             // UTF-16 with its mark
		"\xff\xfeF\x00\xfc\x00r\x00":              "Für",             // the small end first, which the format does not have
		"\xfe\xff\xd8\x3d\xde\x00":                "😀",               // two units for one character
		"\xef\xbb\xbfF\xc3\xbcr":                  "Für",             // UTF-8 with its mark
		"F\xc3\xbcr":                              "Für",             // and without
		"F\xfcr \x80 \x92 \xa0 \x9c\x18 \x8d\x8e": "Für • ™ € œ˘ “”", // PDFDocEncoding
		"plain":        "plain",
		" a\r\nb\x00 ": "a  b",
		"":             "",
	} {
		if got := tidyTag(pdfText([]byte(text))); got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}

func TestPDFDates(t *testing.T) {
	docClock(t)
	for text, want := range map[string]time.Time{
		"D:20190517140305+02'00'": clockTime(2019, 5, 17, 14, 3, 5),
		"D:20190517140305-08'00":  clockTime(2019, 5, 17, 14, 3, 5),
		"D:20190517140305":        clockTime(2019, 5, 17, 14, 3, 5),
		"D:20190517140305Z":       clockTime(2019, 5, 17, 16, 3, 5),
		"D:20190517230305Z00'00'": clockTime(2019, 5, 18, 1, 3, 5),
		"20190517140305":          clockTime(2019, 5, 17, 14, 3, 5),
		"D:201905171403":          clockTime(2019, 5, 17, 14, 3, 0),
		"D:20190517":              clockTime(2019, 5, 17, 0, 0, 0),
		"D:201905":                clockTime(2019, 5, 1, 0, 0, 0),
		"D:2019":                  clockTime(2019, 1, 1, 0, 0, 0),
		"D:2019051":               clockTime(2019, 5, 1, 0, 0, 0),
		"D:20191345":              {},
		"D:20190230":              {},
		"D:19":                    {},
		"D:":                      {},
		"":                        {},
		"17 May 2019":             {},
		"D:+0190517":              {},
	} {
		if got := pdfDate(text); got != want {
			t.Errorf("%q: got %v, want %v", text, got, want)
		}
	}
}

func TestPDFPredictors(t *testing.T) {
	// Two rows of four, the second written each way, as worked out by hand.
	for kind, second := range [][]byte{{5, 6, 7, 9}, {5, 1, 1, 2}, {4, 4, 4, 5}, {5, 3, 3, 4}, {4, 1, 1, 2}} {
		text := append([]byte{0, 1, 2, 3, 4, byte(kind)}, second...)
		got := pdfUnpredict(text, pdfDict{"Predictor": int64(10 + kind), "Columns": int64(4)})
		if want := []byte{1, 2, 3, 4, 5, 6, 7, 9}; !bytes.Equal(got, want) {
			t.Errorf("kind %d: got %v, want %v", kind, got, want)
		}
	}
	// Rows of any bytes, three or six to the step, come back as they were.
	random := rand.New(rand.NewPCG(1, 5))
	text := make([]byte, 30*40)
	for i := range text {
		text[i] = byte(random.IntN(256))
	}
	for _, c := range []struct {
		how  pdfDict
		step int
	}{
		{pdfDict{"Predictor": int64(15), "Columns": int64(10), "Colors": int64(3)}, 3},
		{pdfDict{"Predictor": int64(12), "Columns": int64(5), "Colors": int64(3), "BitsPerComponent": int64(16)}, 6},
		{pdfDict{"Predictor": int64(15), "Columns": int64(30)}, 1},
	} {
		written := pdfPredict(text, 30, c.step, func(row int) byte { return byte(row % 5) })
		if got := pdfUnpredict(written, c.how); !bytes.Equal(got, text) {
			t.Errorf("%v: the rows came back changed", c.how)
		}
	}
	if got := pdfUnpredict(text, nil); !bytes.Equal(got, text) {
		t.Error("without settings the bytes are changed")
	}
	for _, how := range []pdfDict{
		{"Predictor": int64(2)}, {"Predictor": int64(12), "Columns": int64(0)}, {"Predictor": int64(12), "Columns": int64(1 << 40)},
		{"Predictor": int64(12), "Colors": int64(-1)}, {"Predictor": int64(12), "Colors": int64(1 << 60), "BitsPerComponent": int64(1 << 60)},
		{"Predictor": int64(12), "Columns": int64(len(text))},
	} {
		if got := pdfUnpredict(text, how); len(got) != 0 {
			t.Errorf("%v: %d bytes", how, len(got))
		}
	}
}

// A PDF that is made to cost time or room costs neither.
func TestPDFsMadeToMislead(t *testing.T) {
	// Tables that point to each other, and one that points to itself.
	d := pdfStart().object(1, "<< /Pages 2 0 R >>")
	first := d.table("/Size 9 /Root 1 0 R /Info 8 0 R /Prev 0000000000")
	d.end(first).object(2, "<< /Count 4 >>")
	second := d.table(fmt.Sprintf("/Size 9 /Root 1 0 R /Info 8 0 R /Prev %d", first))
	circle := docFile(bytes.Replace(d.end(second).Bytes(), []byte("/Prev 0000000000"), fmt.Appendf(nil, "/Prev %010d", second), 1))
	if got := circle.read(); got != (DocumentData{Pages: 4}) || circle.reads != 1 {
		t.Errorf("tables that point to each other: %+v, %d reads", got, circle.reads)
	}
	d = pdfStart().object(1, "<< /Pages 2 0 R >>")
	if got := docRead(d.end(d.table(fmt.Sprintf("/Size 9 /Root 1 0 R /Info 8 0 R /Prev %d", d.Len()))).Bytes()); got != (DocumentData{}) {
		t.Errorf("a table that points to itself: %+v", got)
	}

	// A file that was changed more often than tables are followed: what
	// only its first table knows is not found, and what the last ones know is.
	d = pdfStart().object(1, pdfCatalog).object(2, pdfPages).object(3, "<< /Title (In the first table) >>")
	last := d.table("/Size 4 /Root 1 0 R /Info 3 0 R")
	d.end(last)
	for i := range pdfMaxTables + 10 {
		d.object(4, fmt.Sprintf("<< /Change %d >>", i))
		last = d.table(fmt.Sprintf("/Size 5 /Root 1 0 R /Info 3 0 R /Prev %d", last))
		d.end(last)
		if i == pdfMaxTables-10 {
			if got, want := docRead(d.Bytes()), (DocumentData{Title: "In the first table", Pages: 3}); got != want {
				t.Errorf("after %d changes: %+v", i+1, got)
			}
		}
	}
	if got := docRead(d.Bytes()); got != (DocumentData{}) {
		t.Errorf("after %d changes: %+v", pdfMaxTables+10, got)
	}

	// Pages that are their own pages, a count and an Info dictionary that
	// are references to themselves.
	d = pdfStart().object(1, "<< /Pages 1 0 R /Count 2 0 R >>").object(2, "3 0 R").object(3, "2 0 R").object(4, "4 0 R")
	knot := docFile(d.end(d.table("/Size 5 /Root 1 0 R /Info 4 0 R")).Bytes())
	if got := knot.read(); got != (DocumentData{}) || knot.reads != 1 {
		t.Errorf("references that lead to themselves: %+v, %d reads", got, knot.reads)
	}

	// A gigabyte of zeros after the start: a download that is not finished,
	// or one that ends as a PDF does and points into the zeros.
	const size = 1 << 30
	ending := func(lines string) string { // a table, and the end of the file that says where it starts
		table := "xref\n0 " + lines + "\n0000000000 65535 f \ntrailer\n<< /Size 1 /Root 5 0 R /Prev 500 /XRefStm 900 >>\nstartxref\n"
		return table + fmt.Sprint(size-len(table)-len("1073741824\n%%EOF\n")) + "\n%%EOF\n"
	}
	scan := pdfMaxObject/pieceSize + 1 // the reads that looking for an object in zeros takes
	// A catalog and an Info dictionary at the end, whose values are five
	// objects in the zeros, a hundred megabytes from each other.
	lost := "1 0 obj\n<< /Pages 3 0 R /Metadata 4 0 R >>\nendobj\n2 0 obj\n<< /Title 5 0 R /Author 6 0 R /CreationDate 7 0 R >>\nendobj\n"
	table := func(start int) string { // for objects that start there in the file
		lines := fmt.Sprintf("%010d 00000 n \n%010d 00000 n \n", start, start+strings.Index(lost, "2 0 obj"))
		for i := range 5 {
			lines += fmt.Sprintf("%010d 00000 n \n", (i+1)*100<<20)
		}
		return "xref\n0 8\n0000000000 65535 f \n" + lines + fmt.Sprintf("trailer\n<< /Size 8 /Root 1 0 R /Info 2 0 R >>\nstartxref\n%010d\n%%%%EOF\n", start+len(lost))
	}
	lost += table(size - len(lost) - len(table(0)))
	for name, c := range map[string]struct {
		tail  string
		reads int
	}{
		"zeros to the end":                {"", 2},
		"a table in the zeros":            {"startxref\n9\n%%EOF\n", 2 + scan},
		"more lines than the file is":     {ending("99999999999"), 2},
		"a table that leads to the zeros": {ending("1"), 2 + 2*scan},
		"objects that lead to the zeros":  {lost, 2 + pdfMaxWork/pieceSize + 4},
	} {
		src := &docProbe{head: []byte("%PDF-1.7\n"), tail: []byte(c.tail), size: size}
		var got DocumentData
		room := docRoom(func() { got = src.read() })
		// Each read is of one piece, and little is kept besides.
		if got != (DocumentData{}) || src.reads > c.reads || room > uint64(c.reads)*pieceSize+4<<20 {
			t.Errorf("%s: %+v, %d reads, want %d at most; %d bytes of memory", name, got, src.reads, c.reads, room)
		}
	}

	// A stream that inflates to more than a file's streams may.
	flood := append([]byte{0x78, 0x9C}, docFlood("", 16*pdfMaxInflate>>20)...)
	src := docFile(append([]byte("%"), flood...))
	p := &pdfFile{room: pdfMaxInflate}
	var got []byte
	room := docRoom(func() {
		got = p.inflate(&pieces{src: src, size: src.size}, pdfDict{"Filter": pdfName("FlateDecode")}, 1, int64(len(flood)))
	})
	if got != nil || p.room != pdfMaxInflate || room > 8*pdfMaxInflate {
		t.Errorf("a stream that inflates too far: %d bytes, room for %d, %d bytes of memory", len(got), p.room, room)
	}
	d = pdfStart()
	start := d.Len()
	d.stream(1, "/Type /XRef /W [ 1 4 2 ] /Size 3000000 /Root 2 0 R /Filter /FlateDecode", flood)
	if got := docRead(d.end(start).Bytes()); got != (DocumentData{}) {
		t.Errorf("a table that inflates too far: %+v", got)
	}

	// Lists inside lists, a hundred thousand deep, a list without an end and
	// a dictionary of a hundred thousand names.
	for name, value := range map[string]string{
		"lists in lists":           strings.Repeat("[", 100000) + strings.Repeat("]", 100000),
		"dictionaries in each one": strings.Repeat("<< /Title ", 100000) + "(T)" + strings.Repeat(" >>", 100000),
		"a list without an end":    "[ " + strings.Repeat("1 0 R ", 400000),
		"a text without an end":    "<< /Title (" + strings.Repeat("(a\\", 400000),
		"many names":               "<< " + strings.Repeat("/A#41 1 /B (b) ", 100000) + ">>",
	} {
		d := pdfStart().object(1, pdfCatalog).object(2, pdfPages).object(3, value)
		if got := docRead(d.end(d.table("/Size 4 /Root 1 0 R /Info 3 0 R")).Bytes()); got != (DocumentData{Pages: 3}) {
			t.Errorf("%s: %+v", name, got)
		}
	}

	// Places past the end of any file, in each of the ways a place is
	// written: after startxref, as Prev and XRefStm, in the rows of a
	// stream, as First and beside the number of a packed object. Junk before
	// the file moves them further still.
	const far = "9223372036854775807"
	d = pdfStart().object(1, pdfCatalog)
	places := [][]byte{append(bytes.Clone(d.Bytes()), "startxref\n"+far+"\n%%EOF\n"...)}
	d = pdfStart().object(1, pdfCatalog).object(2, pdfPages)
	places = append(places, d.end(d.table("/Size 3 /Root 1 0 R /Info 9 0 R /Prev "+far+" /XRefStm "+far)).Bytes())
	for _, root := range []string{"1", "2", "3"} {
		d = pdfStart()
		start := d.Len()
		rows := "\x01\x7f\xff\xff\xff\xff\xff\xff\xff\x00\x00" + "\x01\xff\xff\xff\xff\xff\xff\xff\xff\x00\x00" + "\x02\x7f\xff\xff\xff\xff\xff\xff\xff\x00\x00"
		d.stream(4, "/Type /XRef /W [ 1 8 2 ] /Index [ 1 3 ] /Root "+root+" 0 R /Info "+root+" 0 R", []byte(rows))
		places = append(places, d.end(start).Bytes())
	}
	for _, pack := range [][2]string{{far, "1 0 << /Title (T) >>"}, {"22", "1 " + far + " << /Title (T) >>"}} {
		d = pdfStart().stream(5, "/Type /ObjStm /N 1 /First "+pack[0], []byte(pack[1]))
		d.packed[1] = [2]int{5, 0}
		places = append(places, d.end(d.tableStream(7, "/Size 8 /Root 1 0 R /Info 1 0 R", nil)).Bytes())
	}
	for i, data := range places {
		for _, junk := range []string{"", "junk\n"} {
			if got := docRead(append([]byte(junk), data...)); got.Title != "" || got.Pages != 0 && i != 1 {
				t.Errorf("places past the end, %d: %+v", i, got)
			}
		}
	}

	// A run of so many lines that, counted in bytes, it ends where the
	// trailer is, and an object whose line would be at the end of all
	// numbers.
	d = pdfStart().object(1, pdfCatalog)
	start = d.Len()
	run := "xref\n0 4611686018427387906\n" // two lines, and 1<<62 more
	fmt.Fprintf(d, "%s0000000000 65535 f \n0000000015 00000 n \ntrailer\n<< /Size 2 /Root %d 0 R >>\n", run, (math.MaxInt64-start-len(run))/pdfLine)
	if got := docRead(d.end(start).Bytes()); got != (DocumentData{}) {
		t.Errorf("a run of more lines than a file can have: %+v", got)
	}

	// A stream that says it is longer than any file: of a table, of packed
	// objects and of an XMP packet.
	long := " /Length " + far + " >>\nstream\n" + strings.Repeat("\x01\x00\x00\x00\x0f\x00\x00", 3) + "\nendstream\nendobj\n"
	d = pdfStart()
	start = d.Len()
	d.raw(1, "1 0 obj\n<< /Type /XRef /W [ 1 4 2 ] /Size 3 /Root 1 0 R"+long)
	if got := docRead(d.end(start).Bytes()); got != (DocumentData{}) {
		t.Errorf("a table longer than any file: %+v", got)
	}
	d = pdfStart().object(1, "<< /Pages 2 0 R /Metadata 4 0 R >>").object(2, pdfPages).raw(4, "4 0 obj\n<< /Type /Metadata"+long).raw(5, "5 0 obj\n<< /Type /ObjStm /N 1 /First 4"+long)
	d.packed[3] = [2]int{5, 0}
	if got := docRead(d.end(d.tableStream(7, "/Size 8 /Root 1 0 R /Info 3 0 R", nil)).Bytes()); got != (DocumentData{Pages: 3}) {
		t.Errorf("streams longer than any file: %+v", got)
	}

	// A table in a stream whose numbers make no sense.
	for _, dict := range []string{
		"/W [ 8 8 8 ] /Size 3", "/W [ 9 1 1 ] /Size 3", "/W [ 0 0 0 ] /Size 3", "/W [ 1 -1 2 ] /Size 3", "/W [ 1 4 ] /Size 3", "/W 7 /Size 3",
		"/W [ 1 4 2 ] /Size -3", "/W [ 1 4 2 ] /Size 99999999999999", "/W [ 1 4 2 ] /Index [ 0 9223372036854775807 ]", "/W [ 1 4 2 ] /Index [ -5 3 ]",
		"/W [ 1 4 2 ] /Index [ 9223372036854775807 3 ]", "/W [ 1 4 2 ] /Size 3 /DecodeParms << /Predictor 15 /Columns 9999999999 >>",
		"/W [ 1 4 2 ] /Size 3 /Filter /LZWDecode", "/W [ 1 4 2 ] /Size 3 /Filter [ /ASCIIHexDecode /FlateDecode ]",
	} {
		d := pdfStart().object(2, "<< /Count 3 >>")
		rows := []byte{0, 0, 0, 0, 0, 0xFF, 0xFF, 1, 0, 0, 0, 15, 0, 0, 1, 0, 0, 0, 15, 0, 0}
		start := d.Len()
		d.stream(1, "/Type /XRef /Root 1 0 R /Info 2 0 R "+dict, rows)
		docRead(d.end(start).Bytes())
	}
}

// A PDF of some megabytes is read at its end and where its objects are.
func TestALargePDFIsNotReadWhole(t *testing.T) {
	d := pdfStart().stream(4, "", make([]byte, 5<<20)).object(1, pdfCatalog).object(2, pdfPages).object(3, "<< /Title (After five megabytes) >>")
	src := docFile(d.end(d.table("/Size 5 /Root 1 0 R /Info 3 0 R")).Bytes())
	if got := src.read(); got != (DocumentData{Title: "After five megabytes", Pages: 3}) || src.reads > 2 || src.bytes > 2*pieceSize {
		t.Errorf("%+v: read %d bytes of %d, in %d reads", got, src.bytes, src.size, src.reads)
	}

	// The XMP packet in the middle of it is read when the Info dictionary
	// leaves something out, and not when it says it all.
	for info, want := range map[string]DocumentData{
		"<< /Title (T) /Author (A) >>":                            {Title: "T", Author: "A", Created: clockTime(2019, 5, 17, 14, 3, 5), Pages: 3},
		"<< /Title (T) /Author (A) /CreationDate (D:20200102) >>": {Title: "T", Author: "A", Created: clockTime(2020, 1, 2, 0, 0, 0), Pages: 3},
	} {
		d = pdfStart().stream(5, "", make([]byte, 1<<20)).stream(4, "/Type /Metadata /Subtype /XML", []byte(pdfXMP)).stream(6, "", make([]byte, 1<<20))
		d.object(1, "<< /Type /Catalog /Pages 2 0 R /Metadata 4 0 R >>").object(2, pdfPages).object(3, info)
		src = docFile(d.end(d.table("/Size 7 /Root 1 0 R /Info 3 0 R")).Bytes())
		reads := 2
		if want.Created.Year() == 2019 {
			reads = 3
		}
		if got := src.read(); got != want || src.reads != reads {
			t.Errorf("%s: %+v, in %d reads", info, got, src.reads)
		}
	}

	// With the objects at both ends of it, and packed.
	d = pdfStart().pack(5, true, 1, pdfCatalog, 3, "<< /Title (Before five megabytes) >>").stream(4, "", make([]byte, 5<<20)).pack(6, true, 2, pdfPages)
	src = docFile(d.end(d.tableStream(7, "/Size 8 /Root 1 0 R /Info 3 0 R", func(int) byte { return 2 })).Bytes())
	if got := src.read(); got != (DocumentData{Title: "Before five megabytes", Pages: 3}) || src.reads > 2 || src.bytes > 2*pieceSize {
		t.Errorf("%+v: read %d bytes of %d, in %d reads", got, src.bytes, src.size, src.reads)
	}
}
