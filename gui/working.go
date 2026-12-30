package gui

import (
	"context"
	"net/http"
	"sync"

	"brr/core"
)

// Some of what the session does takes a while: reading the pictures of
// scanned pages, renaming a long list. A page that waits for an answer
// shows a loader, and asks here what the session is busy with, for the
// words under it. The session itself is locked meanwhile, so this is kept
// beside it, under a lock of its own.

// Working is what the session is busy with.
type Working struct {
	// What is "pages" while the pictures of scanned pages are read for
	// their page numbers, "pages.again" while the pages left in doubt are
	// read a second time, "rename" and "undo" while names change on disk,
	// and empty when the session has nothing to say.
	What string `json:"what"`
	// Done of Total are finished; Total is 0 where there is no count.
	Done  int `json:"done"`
	Total int `json:"total"`
	// CanStop says that Stop ends it before its time.
	CanStop bool `json:"can_stop"`
}

// working is the state behind Working.
type working struct {
	mu   sync.Mutex
	now  Working
	stop context.CancelFunc
}

// begin starts something that Stop can end: ctx is done once Stop was
// asked. done says that it is over.
func (w *working) begin() (ctx context.Context, done func()) {
	ctx, cancel := context.WithCancel(context.Background())
	w.mu.Lock()
	w.stop = cancel
	w.mu.Unlock()
	return ctx, func() {
		cancel()
		w.mu.Lock()
		w.now, w.stop = Working{}, nil
		w.mu.Unlock()
	}
}

// say notes how far it is.
func (w *working) say(what string, done, total int) {
	w.mu.Lock()
	w.now = Working{What: what, Done: done, Total: total, CanStop: w.stop != nil}
	w.mu.Unlock()
}

// reading is what the engine tells of the pictures it reads: see
// core.Input.Reading.
func (w *working) reading(done, total int, again bool) {
	what := "pages"
	if again {
		what = "pages.again"
	}
	w.say(what, done, total)
}

// renaming gives the function that a rename tells its steps to; more, if
// set, is told as well.
func (w *working) renaming(what string, more func(done, total int)) func(done, total int) {
	return func(done, total int) {
		w.say(what, done, total)
		if more != nil {
			more(done, total)
		}
	}
}

// idle says that what say noted is over.
func (w *working) idle() {
	w.mu.Lock()
	w.now = Working{}
	w.mu.Unlock()
}

// workingRoutes adds what the loader of the pages asks: neither waits for
// the session, which is the one that is busy.
func (a *App) workingRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/working", func(w http.ResponseWriter, r *http.Request) {
		a.work.mu.Lock()
		now := a.work.now
		a.work.mu.Unlock()
		reply(w, now, 0)
	})
	mux.HandleFunc("POST /api/working/stop", func(w http.ResponseWriter, r *http.Request) {
		a.work.mu.Lock()
		stop := a.work.stop
		a.work.mu.Unlock()
		if stop != nil {
			stop()
		}
		reply(w, map[string]bool{"stopped": stop != nil}, 0)
	})
}

// prepare reads from the files what a chain's tokens ask for, as
// core.Chain.Prepare does: with the readers this program was given, and
// so that a page can see how far it is and stop it.
func (a *App) prepare(chain *core.Chain, input *core.Input) {
	input.ReadText, input.ReadTextWell, input.Reading = a.ReadText, a.ReadTextWell, a.work.reading
	ctx, done := a.work.begin()
	defer done()
	chain.Prepare(ctx, input)
}
