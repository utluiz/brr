package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"unicode"
)

// printed is a line of text at a place of a page, as wide as its text.
func printed(text string, x, y float64) TextLine {
	return TextLine{Text: text, X: x, Y: y, W: 0.012 * float64(len([]rune(text))), H: 0.02}
}

// textOfAPage is 25 lines of text under each other, as a reader gives the
// body of a printed page: from a tenth to nine tenths of its width.
func textOfAPage() []TextLine {
	var lines []TextLine
	for i := range 25 {
		lines = append(lines, TextLine{Text: "and so the text of the page goes on", X: 0.1, Y: 0.10 + 0.03*float64(i), W: 0.8, H: 0.02})
	}
	return lines
}

// scanOf is a scanned page: its text and what stands in its margins, as
// the reading of the whole page gives them; strips are what the readings
// of its top and of its bottom give.
func scanOf(margins []TextLine, strips ...[]TextLine) TextRead {
	read := TextRead{Width: 1700, Height: 2700, Parts: [][]TextLine{append(textOfAPage(), margins...)}}
	read.Parts = append(read.Parts, strips...)
	return read
}

// numberOf is the page number of a page that is read alone.
func numberOf(read TextRead) string {
	files := []FileEntry{{Dir: "/d", Name: "scan.jpg", Page: NewPageRead(read, nil)}}
	settlePages(files, []int{0})
	if files[0].page == nil {
		return ""
	}
	return files[0].page.text
}

const (
	top    = 0.05 // where a running head stands
	bottom = 0.93 // and a number under the text
)

func TestThePageNumberIsTheNumberInTheMargin(t *testing.T) {
	head := printed("A CAUCUS-RACE AND A LONG TALE.", 0.25, top)
	cases := []struct {
		name string
		read TextRead
		want string
	}{
		{"beside the running head, at the right", scanOf([]TextLine{head, printed("33", 0.86, top)}), "33"},
		{"beside the running head, at the left", scanOf([]TextLine{printed("36", 0.1, top), printed("ALICE'S ADVENTURES IN WONDERLAND.", 0.3, top)}), "36"},
		{"alone under the text", scanOf([]TextLine{printed("34", 0.48, bottom)}), "34"},
		{"over a running head and a number under the text, the number", scanOf([]TextLine{head, printed("34", 0.48, bottom)}), "34"},
		{"missed in the whole page and found in the strip of its top",
			scanOf([]TextLine{head}, []TextLine{head, printed("35", 0.9, top)}, nil), "35"},
		{"found in both, once", scanOf([]TextLine{head, printed("35", 0.9, top)}, []TextLine{printed("35", 0.901, top+0.001)}, nil), "35"},
		{"a line that the edge of the strip cuts is half a line", scanOf(nil, []TextLine{printed("12", 0.93, 0.125)}, nil), ""},
		{"a line that the edge of the bottom strip cuts", scanOf(nil, nil, []TextLine{printed("12", 0.93, 0.862)}), ""},
		{"with marks around it", scanOf([]TextLine{printed("- 12 -", 0.45, bottom)}), "12"},
		{"between brackets", scanOf([]TextLine{printed("[12]", 0.45, bottom)}), "12"},
		{"with a dot", scanOf([]TextLine{printed("12.", 0.45, bottom)}), "12"},
		{"a Roman numeral in small letters", scanOf([]TextLine{printed("xii", 0.48, bottom)}), "xii"},
		{"one in capitals is the number of a chapter", scanOf([]TextLine{printed("XII", 0.48, top)}), ""},
		{"a single capital is a word", scanOf([]TextLine{printed("I", 0.48, top)}), ""},
		{"a number of five digits is no page", scanOf([]TextLine{printed("12345", 0.48, bottom)}), ""},
		{"two numbers with a dash are no page", scanOf([]TextLine{printed("12-13", 0.48, bottom)}), ""},
		{"a year and a number: the number", scanOf([]TextLine{printed("1901", 0.48, top), printed("12", 0.48, bottom)}), "12"},
		{"the last word of a running head", scanOf([]TextLine{printed("THE RABBIT SENDS IN A LITTLE BILL. 35", 0.2, top)}), "35"},
		{"the first word of a running head", scanOf([]TextLine{printed("36 ALICE'S ADVENTURES", 0.1, top)}), "36"},
		{"the last word of the text is not", scanOf([]TextLine{printed("and there she was born in 1865", 0.1, 0.85)}), ""},
		{"a piece of a line of text is not", scanOf([]TextLine{printed("born in", 0.1, 0.85), printed("1865", 0.19, 0.85)}), ""},
		{"a number beside the middle of the text is not", scanOf([]TextLine{printed("12", 0.93, 0.40)}), ""},
		{"a year alone is no page number", scanOf([]TextLine{printed("1901", 0.48, bottom)}), ""},
		{"a single Roman letter alone is any small mark", scanOf([]TextLine{printed("i", 0.48, bottom)}), ""},
		{"more marks than a book sets around a number", scanOf([]TextLine{printed("12•))", 0.48, bottom)}), ""},
		{"a number between ones is itself, alone", scanOf([]TextLine{printed("131", 0.48, bottom)}), "131"},
		{"a few strokes of a drawing, read as a number, are too small",
			TextRead{Width: 2124, Height: 3179, Parts: [][]TextLine{{{Text: "11", X: 0.646, Y: 0.132, W: 0.007, H: 0.005},
				{Text: "TO THE MEMORY OF", X: 0.24, Y: 0.751, W: 0.46, H: 0.022}, {Text: "LEWIS CARROLL", X: 0.27, Y: 0.775, W: 0.41, H: 0.032}}}}, ""},
		{"a number in the middle of a page with little on it",
			TextRead{Width: 2124, Height: 3179, Parts: [][]TextLine{{printed("11", 0.6, 0.45), printed("TO THE MEMORY OF", 0.24, 0.75), printed("LEWIS CARROLL", 0.27, 0.78)}}}, ""},
		{"a page of text alone has none", scanOf(nil), ""},
		{"a page with nothing on it has none", TextRead{Width: 1700, Height: 2700, Parts: [][]TextLine{nil, nil, nil}}, ""},
		{"a page with its number alone", TextRead{Width: 1700, Height: 2700, Parts: [][]TextLine{{printed("7", 0.48, bottom)}}}, "7"},
		{"a copybook with only instructions and a footer",
			TextRead{Parts: [][]TextLine{{printed("Copy the poem below.", 0.06, 0.04), printed("Elizabeth Coatsworth 63", 0.68, 0.97)}}}, "63"},
		{"a running head far above two lines of text",
			TextRead{Parts: [][]TextLine{{printed("64 Elizabeth Coatsworth", 0.06, top), printed("A poem", 0.4, 0.40), printed("The first line", 0.3, 0.43)}}}, "64"},
		{"two close lines in the margin",
			TextRead{Parts: [][]TextLine{{printed("Copy the poem", 0.1, 0.90), printed("from exercise 63", 0.1, bottom)}}}, ""},
		{"an isolated line away from the edge",
			TextRead{Parts: [][]TextLine{{printed("Copy the poem", 0.1, top), printed("from exercise 63", 0.1, 0.75)}}}, ""},
		{"a word for a page and a number", scanOf([]TextLine{printed("Page 12 of 300", 0.4, bottom)}), "12"},
		{"a word, a number and a stroke", scanOf([]TextLine{printed("Page 12/300", 0.4, bottom)}), "12"},
		{"a short word and a dot", scanOf([]TextLine{printed("p. 7", 0.45, bottom)}), "7"},
		{"a word and a Roman numeral", scanOf([]TextLine{printed("page xii", 0.45, bottom)}), "xii"},
		{"a word that starts like one", scanOf([]TextLine{printed("pi", 0.45, bottom)}), ""},
		{"a word and a number in the text are not", scanOf([]TextLine{printed("Page 12", 0.93, 0.40)}), ""},
	}
	for _, c := range cases {
		if got := numberOf(c.read); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}

	// Every word of pagewords.txt, as a book prints it: "Page 12", "PAGE 12", "Page. 12".
	if len(pageWords) < 5 {
		t.Fatalf("the words for a page: %q", pageWords)
	}
	for _, word := range pageWords {
		first := []rune(word)
		first[0] = unicode.ToUpper(first[0])
		for _, text := range []string{string(first) + " 12", strings.ToUpper(word) + " 12", word + ". 12"} {
			if got := numberOf(scanOf([]TextLine{printed(text, 0.4, bottom)})); got != "12" {
				t.Errorf("%q: got %q, want 12", text, got)
			}
		}
	}
}

func TestPageNumberSpacingInAStrip(t *testing.T) {
	// The whole page missed the number and put the left edge of the
	// author's name too far to the left. Only the strip saw both.
	author := TextLine{Text: "Kobert Louis Stevenson", X: 0.083, Y: 0.968, W: 0.197, H: 0.0088}
	name := TextLine{Text: "Kobert Louls Stevenson", X: 0.102, Y: 0.967, W: 0.177, H: 0.010}
	number := TextLine{Text: "14", X: 0.057, Y: 0.967, W: 0.019, H: 0.010}
	footer := func(whole, strip []TextLine) TextRead {
		return TextRead{Width: 2479, Height: 3229, Parts: [][]TextLine{whole, nil, strip}}
	}
	for _, c := range []struct {
		name string
		read TextRead
		want string
	}{
		{"number on the left", footer([]TextLine{author}, []TextLine{number, name}), "14"},
		{"the order of the strip does not matter", footer([]TextLine{author}, []TextLine{name, number}), "14"},
		{"number on the right at the top", scanOf([]TextLine{printed("Running head", 0.6, top)},
			[]TextLine{printed("Running head", 0.55, top), printed("15", 0.76, top)}, nil), "15"},
		{"the strip shows the number belongs to the words", footer([]TextLine{name}, []TextLine{number, author}), ""},
		{"the strip missed the nearby words", footer([]TextLine{author}, []TextLine{number}), ""},
		{"the whole page saw another word in the gap", footer([]TextLine{author, printed("a", 0.079, 0.967)}, []TextLine{number, name}), ""},
		{"the strip cannot move a number read on the whole page", footer([]TextLine{number, author}, []TextLine{number, name}), ""},
	} {
		if got := numberOf(c.read); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestPageNumbersThatFollowEachOtherWin(t *testing.T) {
	// A page with these numbers in its margin, each as a number alone.
	page := func(numbers ...string) *PageRead {
		var margins []TextLine
		for i, number := range numbers {
			margins = append(margins, printed(number, 0.48, []float64{bottom, top}[i%2]))
		}
		return NewPageRead(scanOf(margins), nil)
	}
	settle := func(reads ...*PageRead) (numbers, doubtful string) {
		files := make([]FileEntry, len(reads))
		pages := make([]int, len(reads))
		for i, read := range reads {
			files[i], pages[i] = FileEntry{Dir: "/d", Name: fmt.Sprintf("scan%02d.jpg", i), Page: read}, i
		}
		var got, doubt []string
		for _, i := range settlePages(files, pages) {
			doubt = append(doubt, fmt.Sprint(i))
		}
		for i := range files {
			if files[i].page == nil {
				got = append(got, "-")
			} else {
				got = append(got, files[i].page.text)
			}
		}
		return strings.Join(got, " "), strings.Join(doubt, " ")
	}
	cases := []struct {
		name            string
		reads           []*PageRead
		want, wantDoubt string
	}{
		{"a page alone keeps its number, and there is no doubt", []*PageRead{page("12")}, "12", ""},
		{"pages that follow each other", []*PageRead{page("33"), page("34"), page("35")}, "33 34 35", ""},
		{"a page without a number has none: nothing is made up", []*PageRead{page("33"), page(), page("35")}, "33 - 35", "1"},
		{"the year of a title page, a page with nothing, and a chapter's number between the pages",
			[]*PageRead{page("1901"), page(), page("1"), page("2"), page("3"), page("2"), page("5")}, "- - 1 2 3 - 5", "0 1 5"},
		{"of two numbers, the one that fits the pages around it", []*PageRead{page("33"), page("1865", "34"), page("35")}, "33 34 35", ""},
		{"a number read wrongly between two that fit", []*PageRead{page("36"), page("37"), page("88"), page("39"), page("40")}, "36 37 - 39 40", "2"},
		{"pages left out of the scan: the numbers stay", []*PageRead{page("10"), page("11"), page("14"), page("15")}, "10 11 14 15", ""},
		{"a plate between two pages: its neighbours keep their numbers", []*PageRead{page("33"), page("34"), page(), page("35"), page(), page("36"), page("37")}, "33 34 - 35 - 36 37", "2 3 4"},
		{"a list that is not in the order of the pages: every number stays, in doubt", []*PageRead{page("12"), page("3"), page("40")}, "12 3 40", "0 1 2"},
		{"Roman numerals, then the first pages", []*PageRead{page("xi"), page("xii"), page("1"), page("2")}, "xi xii 1 2", ""},
		{"a single Roman letter that fits the pages after it", []*PageRead{page("i"), page("ii"), page("iii")}, "i ii iii", ""},
		{"a year that fits no page is no page number", []*PageRead{page("1915"), page("1"), page("2")}, "- 1 2", "0"},
		{"a book of more than a thousand pages", []*PageRead{page("1001"), page("1002"), page("1003")}, "1001 1002 1003", ""},
		{"numbers between brackets that were read as ones", []*PageRead{page("2"), page("131"), page("141"), page("151"), page("6")}, "2 3 4 5 6", ""},
		{"pages 130 to 132 keep their numbers", []*PageRead{page("130"), page("131"), page("132")}, "130 131 132", ""},
		{"what a second reading finds is added to the first", []*PageRead{page("2"), page("131").with(page("[з]")), page().with(page("4")), page("151"), page("6").with(page())}, "2 3 4 5 6", ""},
		{"a page that could not be read", []*PageRead{page("33"), NewPageRead(TextRead{}, errors.New("broken")), page("35")}, "33 - 35", ""},
	}
	for _, c := range cases {
		if got, doubt := settle(c.reads...); got != c.want || doubt != c.wantDoubt {
			t.Errorf("%s:\n got %s (in doubt: %s)\nwant %s (in doubt: %s)", c.name, got, doubt, c.want, c.wantDoubt)
		}
	}
}

// scans is a reader of pictures that are not there: what it says of each
// file, and how often each was read.
type scans struct {
	mu    sync.Mutex
	pages map[string]TextRead
	fails map[string]error
	read  map[string]int
}

func (s *scans) reader() TextReader {
	return func(_ context.Context, path string, parts []Part) (TextRead, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.read == nil {
			s.read = map[string]int{}
		}
		name := path[strings.LastIndexAny(path, `/\`)+1:]
		s.read[name]++
		if len(parts) != 3 || parts[0] != (Part{0, 0, 1, 1}) {
			return TextRead{}, fmt.Errorf("asked for the parts %v", parts)
		}
		return s.pages[name], s.fails[name]
	}
}

func (s *scans) times() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, name := range []string{"s1.jpg", "s2.png", "s3.TIFF", "s4.jpg", "notes.txt", "folder.jpg"} {
		if n := s.read[name]; n > 0 {
			out = append(out, fmt.Sprintf("%s×%d", name, n))
		}
	}
	return strings.Join(out, " ")
}

func TestPageNumberToken(t *testing.T) {
	numbered := func(number string) TextRead { return scanOf([]TextLine{printed(number, 0.48, bottom)}) }
	files := func() Input {
		return Input{Files: []FileEntry{
			{Dir: "/d", Name: "folder.jpg", IsDir: true}, {Dir: "/d", Name: "notes.txt"},
			{Dir: "/d", Name: "s1.jpg"}, {Dir: "/d", Name: "s2.png"}, {Dir: "/d", Name: "s3.TIFF"}, {Dir: "/d", Name: "s4.jpg"},
		}}
	}
	names := func(chain *Chain, in Input) string {
		var got []string
		for _, item := range chain.Preview(in).Items {
			got = append(got, item.To)
			for _, issue := range item.Issues {
				got = append(got, "("+issue.Message+")")
			}
		}
		return strings.Join(got, " | ")
	}
	const notPicture = "({page.number}: the file is not a picture whose text can be read)"

	// The quick reading finds three numbers and misses one; the better one finds it.
	quick := &scans{pages: map[string]TextRead{"s1.jpg": numbered("33"), "s2.png": scanOf(nil), "s3.TIFF": numbered("35"), "s4.jpg": numbered("36")}}
	well := &scans{pages: map[string]TextRead{"s2.png": numbered("34")}}
	var told []string
	in := files()
	in.ReadText, in.ReadTextWell = quick.reader(), well.reader()
	in.Reading = func(done, total int, again bool) { told = append(told, fmt.Sprintf("%d/%d %t", done, total, again)) }
	chain := mustCompile(t, actions(`  - {type: template, text: "p{page.number:3}"}`))
	chain.Prepare(context.Background(), &in)
	want := "folder.jpg | " + notPicture + " | notes.txt | " + notPicture + " | p033.jpg | p034.png | p035.TIFF | p036.jpg"
	if got := names(chain, in); got != want {
		t.Errorf("template:\n got %s\nwant %s", got, want)
	}
	if got := quick.times() + "; " + well.times(); got != "s1.jpg×1 s2.png×1 s3.TIFF×1 s4.jpg×1; s2.png×1" {
		t.Errorf("read: %s", got)
	}
	if got := strings.Join(told, ", "); got != "0/4 false, 1/4 false, 2/4 false, 3/4 false, 4/4 false, 0/1 true, 1/1 true" {
		t.Errorf("told: %s", got)
	}
	// A picture is read once: the next preview finds what was read.
	if chain.Prepare(context.Background(), &in); quick.times()+"; "+well.times() != "s1.jpg×1 s2.png×1 s3.TIFF×1 s4.jpg×1; s2.png×1" {
		t.Errorf("read again: %s; %s", quick.times(), well.times())
	}

	// A fallback stands in where there is no number, and the files that are no pictures keep their names with one that is their name.
	chain = mustCompile(t, actions(`  - {type: template, text: "{page.number|{name}}"}`))
	if got := names(chain, in); got != "folder.jpg | notes.txt | 33.jpg | 34.png | 35.TIFF | 36.jpg" {
		t.Errorf("fallback: %s", got)
	}

	// Without a fallback a page with no number says so, and so does the page beside it when only it is selected.
	quick = &scans{pages: map[string]TextRead{"s1.jpg": numbered("33"), "s2.png": scanOf(nil)}}
	in = files()
	in.ReadText, in.Selected = quick.reader(), []bool{false, false, true, true, false, false}
	chain = mustCompile(t, actions(`  - {type: add_prefix, text: "{page.number}_"}`))
	chain.Prepare(context.Background(), &in)
	want = "folder.jpg | notes.txt | 33_s1.jpg | s2.png | ({page.number}: no page number was found on the page) | s3.TIFF | s4.jpg"
	if got := names(chain, in); got != want {
		t.Errorf("selected:\n got %s\nwant %s", got, want)
	}
	if got := quick.times(); got != "s1.jpg×1 s2.png×1" {
		t.Errorf("only the selected pictures are read: %s", got)
	}

	// A chain without the token reads nothing.
	quick = &scans{}
	in = files()
	in.ReadText = quick.reader()
	if mustCompile(t, actions(`  - {type: add_prefix, text: "{{page.number}}_"}`)).Prepare(context.Background(), &in); quick.times() != "" {
		t.Errorf("read without the token: %s", quick.times())
	}

	// A program that reads no pictures says so; a preview without Prepare says the page was not read.
	in = files()
	if got := names(chain, in); !strings.Contains(got, "s1.jpg | ({page.number}: the page was not read)") {
		t.Errorf("without Prepare: %s", got)
	}
	chain.Prepare(context.Background(), &in)
	if got := names(chain, in); !strings.Contains(got, "s1.jpg | ({page.number}: this program cannot read the text of a picture on this system)") {
		t.Errorf("without a reader: %s", got)
	}

	// A picture that cannot be read is a problem of that picture alone, also with a fallback.
	quick = &scans{pages: map[string]TextRead{"s1.jpg": numbered("33")}, fails: map[string]error{"s2.png": errors.New("the file is damaged")}}
	in = files()
	in.ReadText = quick.reader()
	chain = mustCompile(t, actions(`  - {type: template, text: "{page.number|none}"}`))
	chain.Prepare(context.Background(), &in)
	if got := names(chain, in); !strings.Contains(got, "| 33.jpg | s2.png | ({page.number}: the picture cannot be read: the file is damaged) | none.TIFF") {
		t.Errorf("unreadable: %s", got)
	}

	// A better reading that fails leaves the quick one in place.
	quick = &scans{pages: map[string]TextRead{"s1.jpg": numbered("12"), "s2.png": numbered("40")}}
	well = &scans{fails: map[string]error{"s1.jpg": errors.New("no"), "s2.png": errors.New("no")}}
	in = files()
	in.ReadText, in.ReadTextWell, in.Selected = quick.reader(), well.reader(), []bool{false, false, true, true, false, false}
	chain.Prepare(context.Background(), &in)
	if got := names(chain, in); !strings.Contains(got, "| 12.jpg | 40.png |") || well.times() != "s1.jpg×1 s2.png×1" {
		t.Errorf("a better reading that fails: %s; read %s", got, well.times())
	}

	// Nothing is read once the work was called off, and the next preview reads it.
	quick = &scans{pages: map[string]TextRead{"s1.jpg": numbered("33")}}
	in = files()
	in.ReadText = quick.reader()
	stopped, stop := context.WithCancel(context.Background())
	stop()
	chain.Prepare(stopped, &in)
	if got := names(chain, in); quick.times() != "" || !strings.Contains(got, "s1.jpg | ({page.number}: the page was not read)") {
		t.Errorf("called off: read %q; %s", quick.times(), got)
	}
	chain.Prepare(context.Background(), &in)
	if got := names(chain, in); !strings.Contains(got, "| 33.jpg |") {
		t.Errorf("after it was called off: %s", got)
	}
}
