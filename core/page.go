package core

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// The page number of a scanned page.
//
// A scan of a book is a picture, and the number of its page is printed in
// it. {page.number} gives that number, so that the files of a scanned book
// can be named after their pages. The engine does not read pictures: a
// program that can, hands Input a TextReader, which gives the lines of
// text of a picture and where each one is. What is the page number among
// those lines is decided here: see pageCandidates and settlePages.
//
// Nothing is guessed. A page with no number in its margins has none, and
// {page.number} is then a problem of that file, or the text of its
// fallback: {page.number|none}.

// TextLine is a line of text read in a picture, and where it is. The place
// and the size are parts of the picture's width and height, from 0 to 1,
// counted from the top left corner.
type TextLine struct {
	Text       string
	X, Y, W, H float64
}

// Part is a part of a picture, in the same measure. The whole picture is
// Part{0, 0, 1, 1}.
type Part struct{ X, Y, W, H float64 }

// TextRead is the text read in a picture: the size of the picture, in
// pixels, and the lines of each part that was asked for, placed in the
// whole picture.
type TextRead struct {
	Width, Height int
	Parts         [][]TextLine
}

// TextReader reads the text printed in the parts of a picture file.
type TextReader func(ctx context.Context, path string, parts []Part) (TextRead, error)

// ErrNoTextReader says that the program was given nothing that reads the
// text of a picture.
var ErrNoTextReader = errors.New("no reader of text in pictures")

// ReadsPage is what TokenInfo.Reads says of a token that needs the text of
// a picture: a program without a TextReader leaves such a token out of
// the lists it offers.
const ReadsPage = "page"

// The parts of a page that are read: all of it, and its top and bottom
// once more by themselves. A number that stands close to the edge of the
// picture is often missed in the whole page, and found in the strip.
const pageStrip = 0.14

var pageParts = []Part{{0, 0, 1, 1}, {0, 0, 1, pageStrip}, {0, 1 - pageStrip, 1, pageStrip}}

// hasPageText reports whether a file of this name is a picture whose text
// can be read.
func hasPageText(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".tif", ".tiff", ".heic", ".heif", ".bmp", ".gif", ".webp":
		return true
	}
	return false
}

// PageRead is what was read of a scanned page: the numbers in its margins
// that may be its page number. A page that could not be read carries the
// reason.
type PageRead struct {
	candidates []pageCandidate
	// well says that the slower, better reading made it: see preparePages.
	well bool
	err  error
}

// NewPageRead makes a PageRead from the text of a page, or from the reason
// it could not be read.
func NewPageRead(read TextRead, err error) *PageRead {
	if err != nil {
		return &PageRead{err: err}
	}
	return &PageRead{candidates: pageCandidates(read)}
}

// pageCandidate is a number in the margin of a page.
type pageCandidate struct {
	text  string // as it is printed: "35", "xii"
	value int
	roman bool
	// score says how much the number looks like the page number, by its
	// page alone: see pageCandidates.
	score float64
	// weak says that the number is the page number only if it fits a page
	// nearby: see settlePages. Alone, it is more often something else: a
	// single Roman letter is any small mark read as "i" or "l", a number
	// of four digits is a year, and a number read out of another one, 3
	// out of 131, is a guess at a "[3]" whose brackets were read as ones.
	weak bool
}

// pageWords are the words that books print before a page number, as
// "Page 12" or "p. 12": see pagewords.txt.
//
//go:embed pagewords.txt
var pageWordList string

var pageWords = func() []string {
	var words []string
	for _, line := range strings.Split(pageWordList, "\n") {
		if word := strings.TrimSpace(line); word != "" && !strings.HasPrefix(word, "#") {
			words = append(words, strings.ToLower(word))
		}
	}
	// The longest first, so that "pag" does not stop at "p".
	sort.SliceStable(words, func(i, j int) bool { return len(words[i]) > len(words[j]) })
	return words
}()

// What a page number looks like. A number is 1 to 4 digits, or a Roman
// numeral up to 89 in small letters, as the opening pages of a book carry
// one: in capitals it is more often the number of a chapter, over its
// first page. Around it there may be one or two of the marks that books
// set a page number in: "- 12 -", "[12]", "(12)", "12.". More marks than
// that are what a reader makes of an ornament.
const (
	pageBefore = `[\s\[(\-–—·•*]{0,2}`
	pageAfter  = `[\s\])\-–—·•*.]{0,2}`
	pageDigits = `\d{1,4}|[ivxl]{1,7}`
)

var (
	// "Page 12", "p. 12", "p12", "Page 12 of 300", "Page 12/300"; and
	// "page xii", where the word and the numeral stand apart: "pi" is a
	// word, not page i. Capitals read the same in the word alone.
	pageLabelled = regexp.MustCompile(`(?i)^` + pageBefore + `(?:` + strings.Join(escaped(pageWords), "|") + `)(?:\.?\s*(\d{1,4})(?:\s*(?:/|\p{L}{1,3})\s*\d{1,4})?|(?:\.\s*|\s+)((?-i:[ivxl]{1,7})))` + pageAfter + `$`)
	// "12", "- 12 -".
	pageBare = regexp.MustCompile(`^` + pageBefore + `(` + pageDigits + `)` + pageAfter + `$`)
	// 131, as a quick reading gives "[3]".
	pageBetweenOnes = regexp.MustCompile(`^1(\d{1,2})1$`)
	// "12 THE TITLE" and "THE TITLE 12": the number at an end of a line of
	// words, as a running head has it.
	pageLeads  = regexp.MustCompile(`^(\d{1,4})\s+\S*\p{L}`)
	pageTrails = regexp.MustCompile(`\p{L}\S*\s+(\d{1,4})$`)
	pageRoman  = regexp.MustCompile(`^(?:xc|xl|l?x{0,3})(?:ix|iv|v?i{0,3})$`)
)

// escaped is words as a pattern reads them literally.
func escaped(words []string) []string {
	out := make([]string, len(words))
	for i, word := range words {
		out[i] = regexp.QuoteMeta(word)
	}
	return out
}

// pageValue reads a number as it is printed.
func pageValue(text string) (value int, roman, ok bool) {
	if n, err := strconv.Atoi(text); err == nil {
		return n, false, n > 0
	}
	if !pageRoman.MatchString(text) {
		return 0, false, false
	}
	worth := map[byte]int{'i': 1, 'v': 5, 'x': 10, 'l': 50}
	for i := 0; i < len(text); i++ {
		if n := worth[text[i]]; i+1 < len(text) && n < worth[text[i+1]] {
			value -= n
		} else {
			value += n
		}
	}
	return value, true, value > 0
}

// textRow is the lines of a page that stand side by side.
type textRow struct {
	top, bottom float64
	lines       []TextLine
}

func (r textRow) middle() float64 { return (r.top + r.bottom) / 2 }

// pageLines is the lines of a page, each one once: those of the whole
// page, and those of the strips that the whole page does not have. A line
// that the edge of its strip cuts is left out: half a line reads as
// anything. For each line added from a strip, keep its original row
// for measuring the space beside a number (see clearance).
func pageLines(read TextRead) ([]TextLine, map[TextLine][]TextLine) {
	if len(read.Parts) == 0 {
		return nil, nil
	}
	lines := slices.Clone(read.Parts[0])
	stripRows := make(map[TextLine][]TextLine)
	const cut = 0.004
	for n, part := range read.Parts[1:] {
		if n+1 >= len(pageParts) {
			break
		}
		strip := pageParts[n+1]
		var uncut []TextLine
		for _, line := range part {
			inner := line.Y+line.H >= strip.Y+strip.H-cut // the strip at the top ends inside the page
			if strip.Y > 0 {
				inner = line.Y <= strip.Y+cut
			}
			if !inner {
				uncut = append(uncut, line)
			}
		}
		for _, row := range textRows(uncut) {
			for _, line := range row.lines {
				if !overlaps(line, lines) {
					lines = append(lines, line)
					stripRows[line] = row.lines
				}
			}
		}
	}
	return lines, stripRows
}

// overlaps reports whether a line covers the place of one of the others:
// the same text, read twice.
func overlaps(line TextLine, others []TextLine) bool {
	for _, other := range others {
		w := min(line.X+line.W, other.X+other.W) - max(line.X, other.X)
		h := min(line.Y+line.H, other.Y+other.H) - max(line.Y, other.Y)
		if w > 0 && h > 0 && w*h > 0.3*min(line.W*line.H, other.W*other.H) {
			return true
		}
	}
	return false
}

// textRows puts the lines of a page in rows, from the top.
func textRows(lines []TextLine) []textRow {
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].Y+lines[i].H/2 < lines[j].Y+lines[j].H/2 })
	var rows []textRow
	for _, line := range lines {
		if strings.TrimSpace(line.Text) == "" || line.H <= 0 {
			continue
		}
		middle := line.Y + line.H/2
		if n := len(rows) - 1; n >= 0 && middle >= rows[n].top && middle <= rows[n].bottom {
			rows[n].lines = append(rows[n].lines, line)
			rows[n].top, rows[n].bottom = min(rows[n].top, line.Y), max(rows[n].bottom, line.Y+line.H)
			continue
		}
		rows = append(rows, textRow{top: line.Y, bottom: line.Y + line.H, lines: []TextLine{line}})
	}
	return rows
}

// lineHeight is the usual height of the lines of a page, or 0 for a page
// with too few lines to tell.
func lineHeight(lines []TextLine) float64 {
	if len(lines) < 3 {
		return 0
	}
	heights := make([]float64, len(lines))
	for i, line := range lines {
		heights[i] = line.H
	}
	sort.Float64s(heights)
	return heights[len(heights)/2]
}

// rowPitch is the usual distance from one row of a page to the next, or 0
// for a page with too few rows to tell.
func rowPitch(rows []textRow) float64 {
	if len(rows) < 4 {
		return 0
	}
	steps := make([]float64, 0, len(rows)-1)
	for i := 1; i < len(rows); i++ {
		steps = append(steps, rows[i].middle()-rows[i-1].middle())
	}
	sort.Float64s(steps)
	return steps[len(steps)/2]
}

// pageCandidates finds the numbers of a page that may be its page number,
// and says of each how much it looks like one.
//
// A page number stands in the margin: in one of the two rows of text at
// the top of the page or of the two at its bottom. There it is
//
//   - a number after a word for a page, such as "Page 12" (10 points);
//   - a number alone, with a clear space between it and what else its row
//     holds, as beside a running head (6 points);
//   - or the first or the last word of a running head, a row that stands
//     apart from the text of the page (3 points).
//
// It looks more like the page number in the outermost row (2 points), with
// nothing else in its row (1), and with more space than the lines of the
// page leave between it and the text (up to 2). A Roman numeral looks less
// like one. Some numbers are weak: they count only when they fit a page
// nearby (see pageCandidate.weak).
//
// A page with little on it, a plate or a dedication, has all its rows
// near an edge of its text. So a page number also stands in the top or
// the bottom third of the picture, and is not much smaller than the text
// of the page: a few strokes of a drawing read as "11" are neither.
func pageCandidates(read TextRead) []pageCandidate {
	lines, stripRows := pageLines(read)
	usual := lineHeight(lines)
	rows := textRows(lines)
	pitch := rowPitch(rows)
	var found []pageCandidate
	seen := map[int]bool{}
	for _, at := range []struct{ row, inner, depth int }{
		{0, 1, 0}, {len(rows) - 1, len(rows) - 2, 0}, {1, 2, 1}, {len(rows) - 2, len(rows) - 3, 1},
	} {
		if at.row < 0 || at.row >= len(rows) || seen[at.row] {
			continue
		}
		seen[at.row] = true
		row := rows[at.row]
		// How far the row stands from the next one towards the middle of
		// the page, in the page's own line distances. A row with nothing
		// beyond it stands apart.
		apart := 2.0
		if at.inner >= 0 && at.inner < len(rows) {
			gap := abs(rows[at.inner].middle() - row.middle())
			apart = 0
			if pitch > 0 {
				apart = gap / pitch
			} else if gap > 0.25 && (row.middle() < 0.1 || row.middle() > 0.9) {
				// With too few rows to measure the usual spacing, only
				// trust a gap over a quarter of the page at its outer tenth.
				apart = 2
			}
		}
		for _, line := range row.lines {
			text := strings.TrimSpace(line.Text)
			if middle := line.Y + line.H/2; (middle > 0.3 && middle < 0.7) || line.H < 0.007 || line.H < usual/2 {
				continue
			}
			var c pageCandidate
			var number string
			bare := false
			switch {
			case pageLabelled.MatchString(text):
				said := pageLabelled.FindStringSubmatch(text)
				number, c.score = said[1]+said[2], 10
			case pageBare.MatchString(text):
				if clearance(read, line, row.lines, stripRows[line]) < 1.5 {
					continue // a piece of a line of text, not a number by itself
				}
				number, c.score, bare = pageBare.FindStringSubmatch(text)[1], 6, true
			case at.depth == 0 && apart >= 1.25 && pageLeads.MatchString(text):
				number, c.score = pageLeads.FindStringSubmatch(text)[1], 3
			case at.depth == 0 && apart >= 1.25 && pageTrails.MatchString(text):
				number, c.score = pageTrails.FindStringSubmatch(text)[1], 3
			default:
				continue
			}
			var ok bool
			if c.value, c.roman, ok = pageValue(number); !ok {
				continue
			}
			c.text = number
			if at.depth == 0 {
				c.score += 2
			}
			if len(row.lines) == 1 {
				c.score++
			}
			switch {
			case apart >= 1.5:
				c.score += 2
			case apart >= 1.15:
				c.score++
			}
			if c.roman {
				c.score--
			}
			c.weak = len(number) == 4 || (c.roman && len(number) == 1)
			found = append(found, c)
			// "[3]" read as 131: the 3 is a candidate too, a weak one.
			if inner := pageBetweenOnes.FindStringSubmatch(number); bare && inner != nil && number == text {
				if value, _, ok := pageValue(inner[1]); ok {
					found = append(found, pageCandidate{text: strconv.Itoa(value), value: value, score: c.score - 2, weak: true})
				}
			}
		}
	}
	return found
}

// with returns a PageRead that has the candidates of another reading of
// the same page as well. A number that both readings found is there once.
func (p *PageRead) with(more *PageRead) *PageRead {
	both := &PageRead{candidates: append([]pageCandidate(nil), p.candidates...), well: p.well || more.well}
	for _, c := range more.candidates {
		known := false
		for i, mine := range both.candidates {
			if mine.text == c.text {
				known = true
				both.candidates[i].score = max(mine.score, c.score)
				both.candidates[i].weak = mine.weak && c.weak
			}
		}
		if !known {
			both.candidates = append(both.candidates, c)
		}
	}
	return both
}

// clearance is the space between a line and the nearest other one of its
// row, in heights of the line: a word space is a fraction of one, the
// space beside a running head is several.
func clearance(read TextRead, line TextLine, row, stripRow []TextLine) float64 {
	// A word can have a wider box on the whole page than in the strip.
	// Use the boxes read with the number, keeping any other words the
	// strip missed so that a number in the text cannot stand alone.
	if len(stripRow) > 0 {
		near := slices.Clone(stripRow)
		for _, other := range row {
			if !overlaps(other, stripRow) {
				near = append(near, other)
			}
		}
		row = near
	}
	wide := 0.7 // a page is taller than it is wide
	if read.Width > 0 && read.Height > 0 {
		wide = float64(read.Width) / float64(read.Height)
	}
	nearest := math.Inf(1) // a number alone has no neighbour
	for _, other := range row {
		if other != line {
			nearest = min(nearest, max(other.X-(line.X+line.W), line.X-(other.X+other.W), 0))
		}
	}
	return nearest * wide / line.H
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

// settlePages chooses the page number of each page among its candidates,
// and returns the pages whose number is in doubt.
//
// The pages of a book follow each other, and so do their numbers. A
// candidate that fits a page nearby, 35 two files after 33, is more likely
// the page number than one that fits none, such as a year on a title page:
// each of up to two pages it fits gives it 3 points more. The pages are
// taken in the order of the list, which is the order of the scans when
// their names count up. A weak candidate is the page number only if it
// fits such a page. No number is made up from the others: a page without
// a candidate has no number.
//
// A number that fits no page nearby and goes against the order of those
// that do fit each other is not the page number: a 2 between page 33 and
// page 35 is the number of a chapter, and an 88 there is a 38 read wrongly.
// Such a page has no number either, which is said, where the wrong number
// would give the file a wrong name.
//
// In doubt is a page with no number, and one among others whose number
// fits none of them.
func settlePages(files []FileEntry, pages []int) (doubtful []int) {
	const reach = 3 // how many pages away a number may fit
	fits := func(c pageCandidate, at, other int) bool {
		read := files[pages[other]].Page
		if read == nil {
			return false
		}
		for _, o := range read.candidates {
			if o.roman == c.roman && o.value-c.value == other-at {
				return true
			}
		}
		return false
	}
	fitted := make([]bool, len(pages)) // the pages whose number fits another page
	for at, i := range pages {
		entry := &files[i]
		entry.page = nil
		if entry.Page == nil || entry.Page.err != nil {
			continue
		}
		best, bestFits := -1.0, 0
		for n := range entry.Page.candidates {
			c := &entry.Page.candidates[n]
			fitting := 0
			for other := max(0, at-reach); other <= min(len(pages)-1, at+reach); other++ {
				if other != at && fits(*c, at, other) {
					fitting++
				}
			}
			if c.weak && fitting == 0 {
				continue
			}
			if score := c.score + 3*float64(min(fitting, 2)); score > best {
				best, bestFits, entry.page = score, fitting, c
			}
		}
		fitted[at] = bestFits > 0
		if entry.page == nil || (len(pages) > 1 && bestFits == 0) {
			doubtful = append(doubtful, i)
		}
	}
	for at, i := range pages {
		mine := files[i].page
		if mine == nil || fitted[at] {
			continue
		}
		for other := max(0, at-reach); other <= min(len(pages)-1, at+reach); other++ {
			theirs := files[pages[other]].page
			if !fitted[other] || theirs == nil || theirs.roman != mine.roman {
				continue
			}
			if (other < at && theirs.value >= mine.value) || (other > at && theirs.value <= mine.value) {
				files[i].page = nil
				break
			}
		}
	}
	return doubtful
}

// preparePages reads the selected pictures for their page numbers, where a
// token of the chain asks for one, and settles the number of each.
//
// A picture is read once: the next preview finds what was read on the
// item. Every picture gets the quick reading, Input.ReadText. The ones
// left in doubt get the slower and better one as well, Input.ReadTextWell,
// where there is one: so a book whose numbers read well at once never
// waits for it. ctx stops the reading; a picture not read by then has no number
// yet, and the next preview reads it.
func (c *Chain) preparePages(ctx context.Context, in *Input) {
	if !c.reads[ReadsPage] {
		return
	}
	var pages, unread []int
	for i := range in.Files {
		entry := &in.Files[i]
		entry.page = nil
		if entry.IsDir || entry.NonRegular || !hasPageText(entry.Name) || (in.Selected != nil && !in.Selected[i]) {
			continue
		}
		pages = append(pages, i)
		if entry.Page == nil {
			unread = append(unread, i)
		}
	}
	if in.ReadText == nil {
		for _, i := range unread {
			in.Files[i].Page = &PageRead{err: ErrNoTextReader}
		}
		return
	}
	readPages(ctx, in, unread, in.ReadText, false)
	doubtful := settlePages(in.Files, pages)
	if in.ReadTextWell == nil {
		return
	}
	var again []int
	for _, i := range doubtful {
		if read := in.Files[i].Page; read != nil && read.err == nil && !read.well {
			again = append(again, i)
		}
	}
	if len(again) > 0 {
		readPages(ctx, in, again, in.ReadTextWell, true)
		settlePages(in.Files, pages)
	}
}

// readPages reads pictures, a few at a time, and tells Input.Reading how
// far it is. A second reading adds what it finds to what the first one
// found, since each reads some typefaces better than the other; one that
// fails leaves the first in place.
func readPages(ctx context.Context, in *Input, files []int, read TextReader, well bool) {
	if len(files) == 0 {
		return
	}
	var (
		told sync.Mutex
		done int
	)
	tell := func(step int) {
		if in.Reading != nil {
			told.Lock()
			done += step
			in.Reading(done, len(files), well)
			told.Unlock()
		}
	}
	tell(0)
	next := make(chan int)
	var readers sync.WaitGroup
	for range min(4, len(files)) {
		readers.Go(func() {
			for i := range next {
				if ctx.Err() != nil {
					continue
				}
				// A reader may not know how to stop halfway: it is left to
				// finish by itself then, and what it read is dropped.
				got, path := make(chan *PageRead, 1), in.Files[i].Path()
				go func() { got <- NewPageRead(read(ctx, path, pageParts)) }()
				select {
				case <-ctx.Done():
					continue
				case page := <-got:
					switch {
					case ctx.Err() != nil:
					case !well:
						in.Files[i].Page = page
					case page.err == nil:
						page.well = true
						in.Files[i].Page = in.Files[i].Page.with(page)
					}
				}
				tell(1)
			}
		})
	}
	for _, i := range files {
		next <- i
	}
	close(next)
	readers.Wait()
}

// noValue is why a token has nothing to give for a file, where that is
// said rather than left empty: a scanned page without a page number. A
// token with a fallback, {page.number|none}, gives the fallback instead;
// without one the reason is a problem of the file.
type noValue struct{ why *Phrase }

func (n *noValue) Error() string { return n.why.Error() }

// pageNumber returns the page number of the file.
func (ctx *FileCtx) pageNumber() (*pageCandidate, error) {
	entry := ctx.Entry
	switch read := entry.Page; {
	case entry.IsDir || entry.NonRegular || !hasPageText(entry.Name):
		return nil, &noValue{because(Message{"reason.page.not_picture", "the file is not a picture whose text can be read", "Why a rule that uses the page number of a scanned page has no number for a file: the file is not a picture of a kind that is read, such as a JPEG, a PNG or a TIFF."})}
	case read == nil:
		return nil, because(Message{"reason.page.unread", "the page was not read", "Why a rule that uses the page number of a scanned page fails on a file: its picture has not been read, as when the reading was stopped."})
	case errors.Is(read.err, ErrNoTextReader):
		return nil, because(Message{"reason.page.no_reader", "this program cannot read the text of a picture on this system", "Why a rule that uses the page number of a scanned page fails on a file: the program has no way to read text in a picture on this computer."})
	case read.err != nil:
		return nil, because(Message{"reason.page.unreadable", "the picture cannot be read: {error}", "Why a rule that uses the page number of a scanned page fails on a file; {error} is what the system said of the picture."}, "error", cause(read.err))
	case entry.page == nil:
		return nil, &noValue{because(Message{"reason.page.none", "no page number was found on the page", "Why a rule that uses the page number of a scanned page has no number for a file: the picture was read, and no number stands in its margins."})}
	}
	return entry.page, nil
}

// registerPageTokens adds the tokens that read a scanned page.
func registerPageTokens() {
	RegisterToken(TokenInfo{Name: "page.number", Group: groupPage, Help: "The page number printed on a scanned page, read from its picture", Option: "number of digits, such as 3", reads: []string{ReadsPage}},
		checkDigits,
		func(ctx *FileCtx, option string) (string, error) {
			page, err := ctx.pageNumber()
			if err != nil {
				return "", err
			}
			if page.roman {
				return page.text, nil
			}
			width, _ := strconv.Atoi(option)
			return fmt.Sprintf("%0*d", width, page.value), nil
		})
}
