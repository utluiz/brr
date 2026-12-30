package gui

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"brr/core"
	"brr/panels"
)

// scans stands in for a reader of text in pictures: it opens no file, and
// says of each one the page number that its name is given here. It counts
// what it was asked to read.
type scans struct {
	mu      sync.Mutex
	numbers map[string]string // by the name of the file
	read    []string
	// held, if set, keeps every reading waiting until it is closed, or
	// until the reading is stopped.
	held chan struct{}
}

func (s *scans) reader(ctx context.Context, path string, _ []core.Part) (core.TextRead, error) {
	s.mu.Lock()
	s.read = append(s.read, filepath.Base(path))
	number, held := s.numbers[filepath.Base(path)], s.held
	s.mu.Unlock()
	if held != nil {
		select {
		case <-held:
		case <-ctx.Done():
			return core.TextRead{}, ctx.Err()
		}
	}
	// A page of text, and its number alone under it.
	var lines []core.TextLine
	for row := range 20 {
		lines = append(lines, core.TextLine{Text: "the words of one line of the page", X: 0.1, Y: 0.12 + 0.035*float64(row), W: 0.8, H: 0.02})
	}
	if number != "" {
		lines = append(lines, core.TextLine{Text: number, X: 0.48, Y: 0.93, W: 0.04, H: 0.02})
	}
	return core.TextRead{Width: 1000, Height: 1400, Parts: [][]core.TextLine{lines, nil, nil}}, nil
}

// reads says how many pictures were read since it was last asked.
func (s *scans) reads() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := len(s.read)
	s.read = nil
	return n
}

// pagesSession is a session on a folder of three scanned pages and a text
// file, with the pages selected and a rule that puts the page number first.
func pagesSession(t *testing.T) (app *App, server http.Handler, dir string, book *scans, p Preview) {
	t.Helper()
	app, server, dir, _ = session(t, "scan_1.jpg", "scan_2.jpg", "scan_3.jpg", "notes.txt")
	book = &scans{numbers: map[string]string{"scan_1.jpg": "7", "scan_2.jpg": "8", "scan_3.jpg": "9"}}
	app.ReadText = book.reader
	state := panels.Default()
	state.Add.Prefix = "{page.number:2} "
	call(t, server, "/api/select", selectRequest{Op: "none"}, &p)
	call(t, server, "/api/panels", panelsRequest{State: state}, &p)
	if p.Changes != 0 || book.reads() != 0 {
		t.Errorf("nothing selected: %d changes, pictures were read", p.Changes)
	}
	var ids []int
	for _, item := range p.Items {
		if strings.HasSuffix(item.From, ".jpg") {
			ids = append(ids, item.ID)
		}
	}
	call(t, server, "/api/select", selectRequest{Op: "set", IDs: ids, Scan: p.Scan}, &p)
	return app, server, dir, book, p
}

// The page number of a scanned page is read for the selected pictures only,
// once: what was read is kept through the next lists, a rename and its
// undo, and a picture is read again when its file changed, when Refresh
// asks for it, and when another folder was open in between.
func TestPageNumbersAreReadOnceAndKept(t *testing.T) {
	_, server, dir, book, p := pagesSession(t)
	const named = "notes.txt>notes.txt scan_1.jpg>07 scan_1.jpg scan_2.jpg>08 scan_2.jpg scan_3.jpg>09 scan_3.jpg"
	if got := names(p); got != named || !p.CanRename || book.reads() != 3 {
		t.Errorf("the pages selected: %s; can rename %v; %+v", got, p.CanRename, p.Problems)
	}
	call(t, server, "/api/preview", map[string]bool{"changed": true}, &p)
	if got := names(p); got != named || book.reads() != 0 {
		t.Errorf("the list made again: %s; pictures were read again", got)
	}

	var done struct {
		Preview Preview `json:"preview"`
	}
	call(t, server, "/api/rename", map[string]int{"revision": p.Revision}, &done)
	if got := onDisk(t, dir); !strings.Contains(got, "07 scan_1.jpg") || !strings.Contains(got, "09 scan_3.jpg") {
		t.Errorf("on disk: %s", got)
	}
	// The pages are still selected, under their new names, and what was
	// read of them came along.
	if got := names(done.Preview); !strings.Contains(got, "07 scan_1.jpg>07 07 scan_1.jpg") || book.reads() != 0 {
		t.Errorf("after the rename: %s; pictures were read again", got)
	}
	call(t, server, "/api/undo", map[string]bool{}, &done)
	if got := names(done.Preview); got != named || book.reads() != 0 {
		t.Errorf("after the undo: %s; pictures were read again", got)
	}

	// The scan of another page is saved over the last one: that one is read again.
	book.numbers["scan_3.jpg"] = "10"
	if err := os.WriteFile(filepath.Join(dir, "scan_3.jpg"), []byte("the scan of another page"), 0o644); err != nil {
		t.Fatal(err)
	}
	call(t, server, "/api/preview", map[string]bool{"changed": true}, &p)
	if got, read := names(p), book.reads(); !strings.Contains(got, "scan_3.jpg>10 scan_3.jpg") || read != 1 {
		t.Errorf("a page that changed: %s; %d pictures read", got, read)
	}
	book.numbers["scan_3.jpg"] = "9"
	call(t, server, "/api/preview", map[string]bool{"rescan": true}, &p)
	if got := names(p); got != named || book.reads() != 3 {
		t.Errorf("after Refresh: %s", got)
	}

	// Another folder, and back: the selection is gone, and so is what was read.
	other := t.TempDir()
	call(t, server, "/api/open", map[string]string{"path": other}, &p)
	call(t, server, "/api/open", map[string]string{"path": dir}, &p)
	call(t, server, "/api/select", selectRequest{Op: "all"}, &p)
	if got := names(p); !strings.Contains(got, "scan_1.jpg>07 scan_1.jpg") || book.reads() != 3 {
		t.Errorf("back in the folder: %s", got)
	}
	// A file that is no picture has no page number: that is said, and it
	// keeps the list from being renamed.
	if p.CanRename || p.Items[0].From != "notes.txt" || p.Items[0].Problem == "" {
		t.Errorf("a text file among the pages: can rename %v; %+v", p.CanRename, p.Items[0])
	}
}

// While the pictures are read, a page is told how far the reading is, and
// can stop it: the list then comes at once, with the pages that were not
// read said so, and the next list reads them.
func TestTheReadingOfPagesShowsAndStops(t *testing.T) {
	app, server, _, book, p := pagesSession(t)
	book.reads()
	call(t, server, "/api/preview", map[string]bool{"rescan": true}, &p) // Refresh forgets what was read
	var now Working
	if call(t, server, "/api/working", nil, &now); now != (Working{}) {
		t.Errorf("with nothing under way: %+v", now)
	}

	book.mu.Lock()
	book.held = make(chan struct{})
	book.mu.Unlock()
	app.mu.Lock()
	app.forgetPages()
	app.mu.Unlock()
	answered := make(chan Preview, 1)
	go func() {
		var p Preview
		call(t, server, "/api/preview", map[string]bool{}, &p)
		answered <- p
	}()
	for began := time.Now(); now.What != "pages" || now.Total != 3; time.Sleep(5 * time.Millisecond) {
		if time.Since(began) > 5*time.Second {
			t.Fatalf("the reading does not show: %+v", now)
		}
		call(t, server, "/api/working", nil, &now)
	}
	if now.Done != 0 || !now.CanStop {
		t.Errorf("while the pages are read: %+v", now)
	}
	var stopped struct {
		Stopped bool `json:"stopped"`
	}
	if call(t, server, "/api/working/stop", map[string]bool{}, &stopped); !stopped.Stopped {
		t.Error("Stop found nothing to stop")
	}
	select {
	case p = <-answered:
	case <-time.After(5 * time.Second):
		t.Fatal("the list did not come after Stop")
	}
	if p.CanRename || p.Conflicts != 3 {
		t.Errorf("after Stop: can rename %v, %d conflicts: %s", p.CanRename, p.Conflicts, names(p))
	}
	if call(t, server, "/api/working", nil, &now); now != (Working{}) {
		t.Errorf("once the list came: %+v", now)
	}
	if call(t, server, "/api/working/stop", map[string]bool{}, &stopped); stopped.Stopped {
		t.Error("Stop found something to stop when nothing was under way")
	}

	close(book.held)
	book.reads()
	call(t, server, "/api/preview", map[string]bool{}, &p)
	if got := names(p); !strings.Contains(got, "scan_1.jpg>07 scan_1.jpg") || !p.CanRename || book.reads() != 3 {
		t.Errorf("the next list: %s; can rename %v", got, p.CanRename)
	}
}

// tokensWithoutReader counts the engine's tokens that a session offers
// when it was given no reader of text in pictures.
func tokensWithoutReader() (n int) {
	for _, token := range core.Tokens() {
		if !slices.Contains(token.Reads(), core.ReadsPage) {
			n++
		}
	}
	return n
}

// A token that reads the text of a picture is offered only by a program
// that was given a reader: elsewhere it could only fail.
func TestPageTokensNeedAReader(t *testing.T) {
	app, server, _, _ := session(t, "a.txt")
	offered := func() (catalogue, state bool) {
		var c Catalogue
		call(t, server, "/api/actions", nil, &c)
		for _, token := range c.Tokens {
			catalogue = catalogue || token.Name == "page.number"
		}
		var s State
		call(t, server, "/api/state", nil, &s)
		for _, token := range s.Tokens {
			state = state || (token.Name == "page.number" && token.Group == "Scanned pages" && token.Help != "" && token.Option != "")
		}
		return catalogue, state
	}
	if catalogue, state := offered(); catalogue || state {
		t.Errorf("without a reader, page.number is offered: by the catalogue %v, by the state %v", catalogue, state)
	}
	app.ReadText = (&scans{}).reader
	if catalogue, state := offered(); !catalogue || !state {
		t.Errorf("with a reader, page.number is offered by the catalogue %v, by the state %v", catalogue, state)
	}
}
