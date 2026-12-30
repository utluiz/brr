package core

import (
	"bytes"
	"compress/zlib"
	"encoding/xml"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// A PDF file is a row of numbered objects: dictionaries, lists, texts and
// numbers, some followed by a stream of bytes. A table at its end says
// where each object starts, and the trailer after it names two of them:
// Info, a dictionary with the title, the author and the date, and Root,
// which leads to the count of pages. A change to the file is appended to
// it with a table of its own, which says where the table before it is
// (Prev). Since PDF 1.5 a table may be the stream of an object, and
// objects may be packed into the stream of another.
// The format: https://opensource.adobe.com/dc-acrobat-sdk-docs/pdfstandards/PDF32000_2008.pdf
// (objects in 7.3, the tables in 7.5, texts in 7.9.2, dates in 7.9.4, Info
// and the XMP packet in 14.3).

const (
	// pdfMaxRead caps how much of a PDF is read.
	pdfMaxRead = 24 << 20
	// pdfMaxObject caps how far one object is read.
	pdfMaxObject = 1 << 20
	// pdfMaxWork caps the bytes of objects that are looked at, in all.
	pdfMaxWork = 4 << 20
	// pdfMaxDepth caps the lists and dictionaries inside each other.
	pdfMaxDepth = 32
	// pdfMaxItems caps the items that are kept of a list or a dictionary.
	pdfMaxItems = 1 << 14
	// pdfMaxWord caps a name, a number or a keyword.
	pdfMaxWord = 127
	// pdfMaxTables caps the tables of a file: its first one and those of
	// the changes appended since.
	pdfMaxTables = 256
	// pdfMaxRuns caps the runs of objects that one table lists.
	pdfMaxRuns = 1 << 12
	// pdfMaxLoads caps the objects that are read from a file.
	pdfMaxLoads = 64
	// pdfMaxHops caps the references that lead to another reference.
	pdfMaxHops = 8
	// pdfMaxInflate caps what the streams of a file inflate to, in all.
	pdfMaxInflate = 16 << 20
	// pdfLine is the length of a line of a table: the place of one object.
	pdfLine = 20
)

// The objects of a PDF, as they are read. A number is an int64 or a
// float64, a text a []byte, a list a []any, and null is nil.
type (
	pdfName string         // /Title
	pdfRef  int64          // 12 0 R: the object of that number
	pdfDict map[string]any // << /Title (…) /Count 3 >>, by its names
)

// pdfReader reads objects as they are written, from a place in the file
// or in a stream that was taken out of it.
type pdfReader struct {
	src  *pieces
	pos  int64
	end  int64  // nothing is read from here on
	far  int64  // the bytes before it were looked at
	work *int64 // how many bytes may still be looked at, by all the readers of a file
}

// reader starts to read at off. It goes no further than an object may.
func (p *pdfFile) reader(src *pieces, off int64) *pdfReader {
	return &pdfReader{src: src, pos: off, end: min(src.size, off+pdfMaxObject), work: &p.work}
}

// peek returns the next byte, or -1 at the end.
func (r *pdfReader) peek() int {
	if r.pos >= r.end {
		return -1
	}
	if r.pos >= r.far {
		if r.far = r.pos + 1; *r.work <= 0 {
			r.end = r.pos
			return -1
		}
		*r.work--
	}
	b := r.src.at(r.pos, 1)
	if b == nil {
		r.end = r.pos // what cannot be read is not asked for again
		return -1
	}
	return int(b[0])
}

// next returns the next byte and steps over it.
func (r *pdfReader) next() int {
	c := r.peek()
	if c >= 0 {
		r.pos++
	}
	return c
}

func pdfSpace(c int) bool {
	return c == 0 || c == '\t' || c == '\n' || c == '\f' || c == '\r' || c == ' '
}

// pdfPlain reports whether a byte is part of a name, a number or a
// keyword: it is no space and none of the marks that end one.
func pdfPlain(c int) bool {
	return c >= 0 && !pdfSpace(c) && !strings.ContainsRune("()<>[]{}/%", rune(c))
}

// pdfHex returns the value of a hex digit, or -1.
func pdfHex(c int) int {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10
	}
	return -1
}

// space steps over spaces and comments.
func (r *pdfReader) space() {
	for {
		switch c := r.peek(); {
		case c == '%':
			for ; c >= 0 && c != '\n' && c != '\r'; c = r.peek() {
				r.pos++
			}
		case pdfSpace(c):
			r.pos++
		default:
			return
		}
	}
}

// word reads a number or a keyword.
func (r *pdfReader) word() string {
	r.space()
	var word []byte
	for c := r.peek(); pdfPlain(c); c = r.peek() {
		if len(word) < pdfMaxWord {
			word = append(word, byte(c))
		}
		r.pos++
	}
	return string(word)
}

// number reads a whole number that is not below zero.
func (r *pdfReader) number() (int64, bool) {
	n, err := strconv.ParseInt(r.word(), 10, 64)
	return n, err == nil && n >= 0
}

// value reads one object. ok is false where none is written.
func (r *pdfReader) value(depth int) (value any, ok bool) {
	r.space()
	switch c := r.peek(); {
	case c < 0 || depth > pdfMaxDepth:
		return nil, false
	case c == '/':
		r.pos++
		return pdfName(r.name()), true
	case c == '(':
		r.pos++
		return r.text(), true
	case c == '[':
		r.pos++
		return r.list(depth)
	case c == '<':
		r.pos++
		if r.peek() != '<' {
			return r.hex(), true
		}
		r.pos++
		return r.dict(depth)
	case !pdfPlain(c):
		return nil, false
	}
	word := r.word()
	switch word {
	case "true":
		return true, true
	case "false":
		return false, true
	case "null":
		return nil, true
	}
	if n, err := strconv.ParseInt(word, 10, 64); err == nil {
		// Two numbers and an R are a reference to an object.
		after := r.pos
		if _, second := r.number(); n >= 0 && second && r.word() == "R" {
			return pdfRef(n), true
		}
		r.pos = after
		return n, true
	}
	if n, err := strconv.ParseFloat(word, 64); err == nil {
		return n, true
	}
	return nil, false
}

// name reads a name, after its slash. #2F in it stands for the byte 0x2F.
func (r *pdfReader) name() string {
	var name []byte
	for c := r.peek(); pdfPlain(c); c = r.peek() {
		r.pos++
		if c == '#' {
			after := r.pos
			if high, low := pdfHex(r.next()), pdfHex(r.next()); high >= 0 && low >= 0 {
				c = high<<4 | low
			} else {
				r.pos = after
			}
		}
		if len(name) < pdfMaxWord {
			name = append(name, byte(c))
		}
	}
	return string(name)
}

// text reads a text in brackets, after the first of them. Brackets
// inside it come in pairs. A backslash gives the character after it
// another meaning, starts the number of a byte in octal, or stands at the
// end of a line that goes on in the next.
func (r *pdfReader) text() []byte {
	var text []byte
	for open := 1; ; {
		c := r.next()
		switch c {
		case -1:
			return text
		case '(':
			open++
		case ')':
			if open--; open == 0 {
				return text
			}
		case '\\':
			switch c = r.next(); c {
			case -1:
				return text
			case 'n':
				c = '\n'
			case 'r':
				c = '\r'
			case 't':
				c = '\t'
			case 'b':
				c = '\b'
			case 'f':
				c = '\f'
			case '\r':
				if r.peek() == '\n' {
					r.pos++
				}
				continue
			case '\n':
				continue
			case '0', '1', '2', '3', '4', '5', '6', '7':
				c -= '0'
				for digits := 1; digits < 3 && r.peek() >= '0' && r.peek() <= '7'; digits++ {
					c = c<<3 | (r.next() - '0')
				}
			}
		}
		if len(text) <= docMaxText {
			text = append(text, byte(c))
		}
	}
}

// hex reads a text written in hex digits, after its <. A last digit
// that is alone counts as followed by a 0.
func (r *pdfReader) hex() []byte {
	var text []byte
	half := -1
	for c := r.next(); c >= 0 && c != '>'; c = r.next() {
		switch digit := pdfHex(c); {
		case digit < 0: // a space between the digits
		case half < 0:
			half = digit
		default:
			if len(text) <= docMaxText {
				text = append(text, byte(half<<4|digit))
			}
			half = -1
		}
	}
	if half >= 0 {
		text = append(text, byte(half<<4))
	}
	return text
}

// list reads a list, after its [.
func (r *pdfReader) list(depth int) ([]any, bool) {
	list := []any{}
	for {
		r.space()
		if r.peek() == ']' {
			r.pos++
			return list, true
		}
		item, ok := r.value(depth + 1)
		if !ok {
			return list, false
		}
		if len(list) < pdfMaxItems {
			list = append(list, item)
		}
	}
}

// dict reads a dictionary, after its <<: names, each with its value.
func (r *pdfReader) dict(depth int) (pdfDict, bool) {
	dict := pdfDict{}
	for {
		r.space()
		switch r.next() {
		case '>':
			return dict, r.next() == '>'
		case '/':
			name := r.name()
			value, ok := r.value(depth + 1)
			if !ok {
				return dict, false
			}
			if len(dict) < pdfMaxItems {
				dict[name] = value
			}
		default:
			return dict, false
		}
	}
}

// pdfFile is a PDF that is being read.
type pdfFile struct {
	objects *pieces // the file, as its objects are read from it
	tables  *pieces // the file, as its tables are
	base    int64   // where its "%PDF-" is: the places in its tables count from there
	found   []*pdfTable
	next    []pdfNext          // the tables that are not read yet, in the order to ask them
	seen    []int64            // where the tables are that were read, or could not be
	locked  bool               // the file is encrypted
	loads   int                // how many objects were read
	work    int64              // how many bytes of objects may still be looked at
	room    int                // how much its streams may still inflate to
	packs   map[int64]*pdfPack // the streams that hold objects, by the number of their object
}

// pdfTable is a cross-reference table, or the stream that stands for
// one: where objects are, and the trailer.
type pdfTable struct {
	trailer pdfDict
	runs    []pdfRun
	rows    []byte // of a stream; the lines of a table stay in the file
	widths  [3]int // of the three numbers in a row of a stream, in bytes
}

// pdfRun is a run of objects in a table: count of them, numbered from
// first on, whose lines or rows start at at.
type pdfRun struct{ first, count, at int64 }

// pdfNext is where a table is that may have to be read. extra marks the
// stream that a table has beside it, in a file made for programs of
// before PDF 1.5 as well: it points on to no other table.
type pdfNext struct {
	off   int64
	extra bool
}

// pdfPlace says where an object is: at an offset in the file, or, when
// pack is not 0, in the stream of the object of that number.
type pdfPlace struct{ offset, pack int64 }

// pdfPack is a stream that holds objects: pairs of numbers first, an
// object's number and where it starts, then the objects from first on.
type pdfPack struct {
	text  *pieces
	first int64
}

// readPDF reads what a PDF says about itself. base is where it starts in
// the file.
func (d *DocumentData) readPDF(file *pieces, base int64) {
	p := &pdfFile{objects: file, tables: file, base: base, work: pdfMaxWork, room: pdfMaxInflate, packs: map[int64]*pdfPack{}}
	if file.size > pieceSize {
		// A table is looked into between the objects it leads to. It is read
		// through pieces of its own, so that each look is not a read.
		p.tables = &pieces{src: file.src, size: file.size}
	}
	// The file ends with the word startxref and the place of its newest table.
	tail := p.tables.at(max(0, file.size-pieceSize), int(min(file.size, pieceSize)))
	mark := bytes.LastIndex(tail, []byte("startxref"))
	if mark < 0 {
		return
	}
	start, ok := p.reader(p.tables, file.size-int64(len(tail)-mark-len("startxref"))).number()
	if !ok {
		return
	}
	p.next = []pdfNext{{off: start}}
	newest := p.table(0)
	if newest == nil {
		return
	}
	// The texts of an encrypted file cannot be read. Its numbers can.
	p.locked = newest.trailer["Encrypt"] != nil
	// Most programs write Root and then Info, at the end of the file: read
	// in that order, the two are one piece of it.
	root, _ := p.resolve(newest.trailer["Root"]).(pdfDict)
	if info, ok := p.resolve(newest.trailer["Info"]).(pdfDict); ok && !p.locked {
		d.Title, d.Author = p.text(info["Title"]), p.text(info["Author"])
		d.Created = pdfDate(p.text(info["CreationDate"]))
	}
	pages, _ := p.resolve(root["Pages"]).(pdfDict)
	if count := p.whole(pages["Count"]); count <= docMaxPages {
		d.Pages = int(count)
	}
	if d.Title == "" || d.Author == "" || d.Created.IsZero() {
		p.readXMP(d, root["Metadata"])
	}
}

// table returns a table of the file, the newest being the first, and nil
// when there are no more. A table is read when it is asked for.
func (p *pdfFile) table(i int) *pdfTable {
	for i >= len(p.found) {
		if len(p.next) == 0 || len(p.seen) == pdfMaxTables {
			return nil
		}
		next := p.next[0]
		p.next = p.next[1:]
		if slices.Contains(p.seen, next.off) {
			continue // tables that point to each other
		}
		p.seen = append(p.seen, next.off)
		table := p.readTable(p.base + next.off)
		if table == nil {
			continue
		}
		p.found = append(p.found, table)
		if next.extra {
			continue
		}
		// A file made for programs of before PDF 1.5 as well has, beside a
		// table, a stream for the objects that only the others can read
		// (XRefStm). It is asked before the older tables.
		if off, ok := table.trailer["XRefStm"].(int64); ok {
			p.next = append(p.next, pdfNext{off, true})
		}
		if off, ok := table.trailer["Prev"].(int64); ok {
			p.next = append(p.next, pdfNext{off, false})
		}
	}
	return p.found[i]
}

// readTable reads the table at off: the word xref, runs of lines, each
// run after the number of its first object and the count of them, then
// the trailer. A table that does not start with that word is a stream.
func (p *pdfFile) readTable(off int64) *pdfTable {
	r := p.reader(p.tables, off)
	r.space()
	switch start := r.pos; {
	case r.peek() < 0:
		return nil
	case r.word() != "xref":
		return p.readTableStream(start)
	}
	table := &pdfTable{}
	for len(table.runs) < pdfMaxRuns {
		r.space()
		start := r.pos
		first, ok := r.number()
		if !ok {
			r.pos = start
			if r.word() == "trailer" {
				trailer, _ := r.value(0)
				table.trailer, _ = trailer.(pdfDict)
			}
			break
		}
		count, ok := r.number()
		r.space()
		if !ok || count > (p.tables.size-r.pos)/pdfLine {
			return nil // more lines than the file has room for
		}
		table.runs = append(table.runs, pdfRun{first, count, r.pos})
		r = p.reader(p.tables, r.pos+count*pdfLine)
	}
	if table.trailer == nil {
		return nil
	}
	return table
}

// readTableStream reads the table that the object at off has as its
// stream: rows of three numbers, each number of a width that W gives,
// for the runs of objects that Index lists. The dictionary of the object
// is the trailer.
func (p *pdfFile) readTableStream(off int64) *pdfTable {
	value, data := p.object(p.tables, off)
	dict, _ := value.(pdfDict)
	length, _ := dict["Length"].(int64)
	table := &pdfTable{trailer: dict, rows: p.inflate(p.tables, dict, data, length)}
	widths, _ := dict["W"].([]any)
	if table.rows == nil || len(widths) != len(table.widths) {
		return nil
	}
	width := int64(0)
	for i := range table.widths {
		w, ok := widths[i].(int64)
		if !ok || w < 0 || w > 8 {
			return nil
		}
		table.widths[i], width = int(w), width+w
	}
	if width == 0 {
		return nil
	}
	index, ok := dict["Index"].([]any)
	if !ok {
		index = []any{int64(0), dict["Size"]}
	}
	at := int64(0)
	for i := 0; i+1 < len(index) && len(table.runs) < pdfMaxRuns; i += 2 {
		first, _ := index[i].(int64)
		count, _ := index[i+1].(int64)
		// A run has no more objects than there are rows for it.
		if count = min(count, (int64(len(table.rows))-at)/width); first >= 0 && count > 0 {
			table.runs = append(table.runs, pdfRun{first, count, at})
			at += count * width
		}
	}
	return table
}

// place looks an object up in one table. ok is false when the table does
// not list it, or lists it as not in use.
func (p *pdfFile) place(table *pdfTable, number int64) (place pdfPlace, ok bool) {
	for _, run := range table.runs {
		i := number - run.first
		if i < 0 || i >= run.count {
			continue
		}
		if table.rows == nil {
			// A line is ten digits of an offset, five more, and an n for an
			// object that is in use.
			line := p.tables.at(run.at+i*pdfLine, pdfLine)
			if line == nil || line[17] != 'n' {
				return place, false
			}
			offset, err := strconv.ParseInt(string(line[:10]), 10, 64)
			return pdfPlace{offset: offset}, err == nil
		}
		// A row is the kind of place, then two numbers that depend on it:
		// an offset, or the object whose stream holds this one.
		var fields [3]int64
		row := table.rows[run.at+i*int64(table.widths[0]+table.widths[1]+table.widths[2]):]
		for field, width := range table.widths {
			for _, b := range row[:width] {
				fields[field] = fields[field]<<8 | int64(b)
			}
			row = row[width:]
		}
		switch {
		case table.widths[0] == 0 || fields[0] == 1:
			return pdfPlace{offset: fields[1]}, true
		case fields[0] == 2:
			return pdfPlace{pack: fields[1]}, fields[1] > 0
		}
		return place, false
	}
	return place, false
}

// find says where an object is. The newest table that lists it wins: an
// older table is read only when the newer ones do not know the object.
func (p *pdfFile) find(number int64) (pdfPlace, bool) {
	for i := 0; ; i++ {
		table := p.table(i)
		if table == nil {
			return pdfPlace{}, false
		}
		if place, ok := p.place(table, number); ok {
			return place, true
		}
	}
}

// object reads the object that is written at off: its number, the word
// obj and its value. data is where the bytes of its stream start, or 0
// for an object without one.
func (p *pdfFile) object(src *pieces, off int64) (value any, data int64) {
	r := p.reader(src, off)
	if _, ok := r.number(); !ok {
		return nil, 0
	}
	if _, ok := r.number(); !ok || r.word() != "obj" {
		return nil, 0
	}
	value, ok := r.value(0)
	if !ok {
		return nil, 0
	}
	if _, isDict := value.(pdfDict); isDict && r.word() == "stream" {
		// The bytes start after the end of that line.
		if r.peek() == '\r' {
			r.pos++
		}
		if r.peek() == '\n' {
			r.pos++
		}
		data = r.pos
	}
	return value, data
}

// load reads the object of a number: see object.
func (p *pdfFile) load(number int64) (value any, data int64) {
	if p.loads++; p.loads > pdfMaxLoads {
		return nil, 0
	}
	place, ok := p.find(number)
	switch {
	case !ok:
		return nil, 0
	case place.pack != 0:
		return p.unpack(place.pack, number), 0
	}
	at := p.base + place.offset
	return p.object(p.near(at, 1), at)
}

// near returns what to read n bytes at off through: the pieces of the
// tables when the one they hold has those bytes, which saves a read, as
// the objects that are asked for are often written just before the table.
func (p *pdfFile) near(off, n int64) *pieces {
	if held := int64(len(p.tables.buf)); off >= p.tables.off && n <= held && off-p.tables.off <= held-n {
		return p.tables
	}
	return p.objects
}

// unpack reads an object that is packed into the stream of another.
func (p *pdfFile) unpack(pack, number int64) any {
	held, read := p.packs[pack]
	if !read {
		p.packs[pack] = nil // while it is read, it is not asked for again
		// The stream belongs to an object of the file itself, never to a
		// packed one. In an encrypted file its bytes cannot be read.
		if place, ok := p.find(pack); ok && place.pack == 0 && !p.locked {
			at := p.base + place.offset
			value, data := p.object(p.near(at, 1), at)
			dict, _ := value.(pdfDict)
			first, _ := dict["First"].(int64)
			length := p.whole(dict["Length"])
			if text := p.inflate(p.near(data, length), dict, data, length); text != nil {
				held = &pdfPack{&pieces{src: bytes.NewReader(text), size: int64(len(text))}, first}
			}
		}
		p.packs[pack] = held
	}
	if held == nil {
		return nil
	}
	head := p.reader(held.text, 0)
	head.end = min(head.end, held.first)
	for {
		packed, ok := head.number()
		at, ok2 := head.number()
		if !ok || !ok2 {
			return nil
		}
		if packed == number {
			value, _ := p.reader(held.text, held.first+at).value(0)
			return value
		}
	}
}

// inflate returns the bytes of a stream that starts at data and is
// length bytes long, as they were before the stream was written. The
// streams that are read here are written as they are or deflated, and no
// other way.
func (p *pdfFile) inflate(src *pieces, dict pdfDict, data, length int64) []byte {
	if data == 0 || length <= 0 || length > int64(p.room) {
		return nil
	}
	filter, settings := dict["Filter"], dict["DecodeParms"]
	if list, ok := filter.([]any); ok && len(list) == 1 {
		filter = list[0]
		if list, ok := settings.([]any); ok && len(list) == 1 {
			settings = list[0]
		}
	}
	text := src.at(data, int(length))
	switch {
	case text == nil:
		return nil
	case filter == nil:
	case filter == pdfName("FlateDecode"):
		inflater, err := zlib.NewReader(bytes.NewReader(text))
		if err != nil {
			return nil
		}
		// What was inflated before a fault is kept: a checksum that is off
		// does not make the bytes before it wrong.
		if text, _ = io.ReadAll(io.LimitReader(inflater, int64(p.room)+1)); len(text) > p.room {
			return nil
		}
	default:
		return nil
	}
	p.room -= len(text)
	how, _ := settings.(pdfDict)
	return pdfUnpredict(text, how)
}

// pdfUnpredict undoes what makes rows of numbers deflate better, the
// way PNG pictures do it: each row starts with a byte that says how its
// bytes were written, as they are or as the difference to the byte
// before, the byte above or a mix of both. It returns nil for settings
// that make no sense.
func pdfUnpredict(text []byte, how pdfDict) []byte {
	number := func(name string, missing int64) int64 {
		if n, ok := how[name].(int64); ok {
			return n
		}
		return missing
	}
	predictor, columns := number("Predictor", 1), number("Columns", 1)
	colors, bits := number("Colors", 1), number("BitsPerComponent", 8)
	switch {
	case predictor == 1:
		return text
	case predictor < 10 || columns < 1 || columns > int64(len(text)) || colors < 1 || colors > 32 || bits < 1 || bits > 16:
		return nil
	}
	step, row := int(colors*bits+7)/8, int((colors*bits*columns+7)/8)
	out := make([]byte, 0, len(text))
	for ; len(text) > row; text = text[row+1:] {
		start := len(out)
		for i, b := range text[1 : row+1] {
			var left, up, corner byte
			if i >= step {
				left = out[start+i-step]
			}
			if start > 0 {
				up = out[start+i-row]
				if i >= step {
					corner = out[start+i-row-step]
				}
			}
			switch text[0] {
			case 1:
				b += left
			case 2:
				b += up
			case 3:
				b += byte((int(left) + int(up)) / 2)
			case 4:
				// The one of the three that is nearest to left + up - corner.
				guess := int(left) + int(up) - int(corner)
				toLeft, toUp, toCorner := pdfGap(guess, int(left)), pdfGap(guess, int(up)), pdfGap(guess, int(corner))
				switch {
				case toLeft <= toUp && toLeft <= toCorner:
					b += left
				case toUp <= toCorner:
					b += up
				default:
					b += corner
				}
			}
			out = append(out, b)
		}
	}
	return out
}

// pdfGap is how far two numbers are apart.
func pdfGap(a, b int) int {
	return max(a, b) - min(a, b)
}

// resolve follows a reference to the object it names. What is no
// reference is returned as it is.
func (p *pdfFile) resolve(value any) any {
	for range pdfMaxHops {
		ref, ok := value.(pdfRef)
		if !ok {
			return value
		}
		value, _ = p.load(int64(ref))
	}
	return nil
}

// whole returns a whole number, or 0 for what is none or below zero.
func (p *pdfFile) whole(value any) int64 {
	n, _ := p.resolve(value).(int64)
	return max(n, 0)
}

// text returns a text of the Info dictionary, fit for one line.
func (p *pdfFile) text(value any) string {
	text, _ := p.resolve(value).([]byte)
	if len(text) > docMaxText {
		return ""
	}
	return tidyTag(pdfText(text))
}

// pdfMarks are the characters of PDFDocEncoding that are not those of
// Latin-1: the bytes 0x18 to 0x1F, then 0x80 to 0xA0.
var pdfMarks = [2][]rune{[]rune("˘ˇˆ˙˝˛˚˜"), []rune("•†‡…—–ƒ⁄‹›−‰„“”‘’‚™ﬁﬂŁŒŠŸŽıłœšž\uFFFD€")}

// pdfText reads a text as a PDF writes it: in UTF-16 or UTF-8 after a
// mark that says so, or else one byte to the character, in an alphabet
// of its own (PDFDocEncoding). Programs write UTF-8 without the mark as
// well, so a text that reads as UTF-8 is taken for it.
func pdfText(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte{0xFE, 0xFF}), bytes.HasPrefix(b, []byte{0xFF, 0xFE}):
		return utf16Text(b, true)
	case utf8.Valid(b):
		return string(b)
	}
	text := make([]rune, len(b))
	for i, c := range b {
		switch {
		case c >= 0x18 && c <= 0x1F:
			text[i] = pdfMarks[0][c-0x18]
		case c >= 0x80 && c <= 0xA0:
			text[i] = pdfMarks[1][c-0x80]
		default:
			text[i] = rune(c)
		}
	}
	return string(text)
}

// pdfDate reads a date as a PDF writes it: D:20190517140305+02'00'. All
// of it after the year may be missing, and counts as the first month, the
// first day, midnight. A time in UTC (Z) becomes the time of this
// computer's clock; any other keeps its digits. It is the zero time for a
// text that is no date.
func pdfDate(text string) time.Time {
	text = strings.TrimPrefix(text, "D:")
	parts := [6]int{0, 1, 1}
	at := 0
	for i := range parts {
		width := 2
		if i == 0 {
			width = 4
		}
		n, ok := docDigits(text[min(at, len(text)):min(at+width, len(text))])
		if !ok || at+width > len(text) {
			if i == 0 {
				return time.Time{}
			}
			break
		}
		parts[i], at = n, at+width
	}
	when := clockTime(parts[0], parts[1], parts[2], parts[3], parts[4], parts[5])
	if strings.HasPrefix(text[at:], "Z") {
		return clockHere(when)
	}
	return when
}

// readXMP fills what the Info dictionary left empty from the XMP packet
// of the file: XML in the stream of an object that the catalog names
// (Metadata), where a value with several parts is a list of items.
func (p *pdfFile) readXMP(d *DocumentData, metadata any) {
	ref, ok := metadata.(pdfRef)
	if !ok {
		return
	}
	value, data := p.load(int64(ref))
	dict, _ := value.(pdfDict)
	var (
		title, created string
		creators       []string
	)
	length := p.whole(dict["Length"])
	docXML(bytes.NewReader(p.inflate(p.near(data, length), dict, data, length)), func(path []string, attrs []xml.Attr, text string) bool {
		of := "" // what a list is the value of
		if len(path) > 2 {
			of = path[len(path)-3]
		}
		switch name := path[len(path)-1]; {
		case name == "rdf:li" && of == "dc:title":
			// A title may come in several languages: the one for any language
			// is the one to take.
			if title == "" || docAttr(attrs, "lang") == "x-default" {
				title = tidyTag(text)
			}
		case name == "rdf:li" && of == "dc:creator":
			if text = tidyTag(text); text != "" {
				creators = append(creators, text)
			}
		case name == "xmp:CreateDate":
			fill(&created, text)
		case name == "rdf:Description":
			// A value of one part may be an attribute of the description.
			for _, attr := range attrs {
				if docName(attr.Name) == "xmp:CreateDate" {
					fill(&created, attr.Value)
				}
			}
		}
		return true
	})
	fill(&d.Title, title)
	fill(&d.Author, strings.Join(creators, ", "))
	if d.Created.IsZero() {
		d.Created = docDate(created)
	}
}
