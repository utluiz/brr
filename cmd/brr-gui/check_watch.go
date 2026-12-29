package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// watchStep changes the folder as another program would, and looks at the
// list. It uses the page alone, no click and no key of the system, so it is
// tried wherever the check runs.
func (h *hands) watchStep() step {
	return h.step("A file that is made, renamed or deleted outside the app shows in the list with no key pressed: at once when the window comes to the front, "+
		"by itself while the window is on show, and not while it is out of sight; one made while a dialog is open is read once", func(t *trial) {
		// The page is told whether its window is on show, as the system tells one: the window
		// of the check is out of sight, or on a screen that nobody sees.
		const tell = `Object.defineProperty(document, "hidden", { configurable: true, get: () => %t })`
		t.note("the page says that its window is %s", t.read(`document.visibilityState`))
		defer t.look(`return [true, delete document.hidden];`)
		onShow := func(is bool) { t.read(`(` + fmt.Sprintf(tell, !is) + `, "")`) }
		front := func() { t.read(`(window.dispatchEvent(new Event("focus")), "")`) }
		// asked is how often the page asked for something.
		asked := func(request string) (n int) {
			t.c.mu.Lock()
			defer t.c.mu.Unlock()
			for _, line := range t.c.requests {
				if strings.HasPrefix(line, request+" ") {
					n++
				}
			}
			return n
		}
		path := func(name string) string { return filepath.Join(t.folder, name) }
		extra, named, meanwhile := path("zz_made_elsewhere.txt"), path("zz_named_elsewhere.txt"), path("zz_made_meanwhile.txt")
		var n int
		if _, err := fmt.Sscan(t.read(`rows().length`), &n); err != nil || n == 0 {
			t.fail("the list shows no items to start with: %v", err)
		}
		shows := func(what string, items int, with, without string) {
			t.expect(what, fmt.Sprintf(`return [rows().length === %d && files().includes(%q) && !(%q && files().includes(%q)), "the list shows " + rows().length + " items: " + files().slice(0, 200)];`,
				items, with, without, without))
		}

		// Out of sight, the page leaves the disk alone: it asks nothing, and the list stays.
		onShow(false)
		time.Sleep(300 * time.Millisecond) // a question that was on its way is answered
		questions := asked("GET /api/changed")
		if err := os.WriteFile(extra, nil, 0o644); err != nil {
			t.fail("cannot make a file: %v", err)
		}
		time.Sleep(2500 * time.Millisecond) // longer than the page waits between two questions
		if more := asked("GET /api/changed") - questions; more != 0 {
			t.fail("out of sight, the page asked %d times whether the folder changed", more)
		}
		t.expect("a file made while the window is out of sight", fmt.Sprintf(`return [rows().length === %d, "the list shows " + rows().length + " items"];`, n))

		// The window comes to the front: the page asks at once, whatever it was told of its window.
		front()
		shows("a file made elsewhere, once the window comes to the front", n+1, "zz_made_elsewhere", "")

		// On show, the page is told nothing more: it asks by itself, every little while.
		if err := os.Rename(extra, named); err != nil {
			t.fail("cannot rename the file: %v", err)
		}
		began := time.Now()
		onShow(true)
		shows("a file renamed elsewhere", n+1, "zz_named_elsewhere", "zz_made_elsewhere")
		t.note("a file renamed elsewhere showed by itself after %s", time.Since(began).Round(100*time.Millisecond))
		onShow(false)

		// The folder dialog stays open, and the page's request for the list waits behind it.
		// However often the window comes to the front meanwhile, the list is read once.
		opened, closed := make(chan struct{}, 1), make(chan struct{}, 1)
		closeDialog := func() {
			select {
			case closed <- struct{}{}:
			default:
			}
		}
		dialog := t.s.session.Browse
		t.s.session.Browse = func() (string, bool) { opened <- struct{}{}; <-closed; return "", false }
		defer func() { closeDialog(); t.s.session.Browse = dialog }()
		t.read(`(document.querySelector("#browse").click(), "")`)
		select {
		case <-opened:
		case <-time.After(5 * time.Second):
			t.fail("Browse… asked for no dialog")
		}
		if err := os.WriteFile(meanwhile, nil, 0o644); err != nil {
			t.fail("cannot make a file: %v", err)
		}
		reads := asked("POST /api/preview")
		for range 3 {
			front()
			time.Sleep(300 * time.Millisecond) // the page has its answer: the folder changed
		}
		closeDialog()
		shows("a file made while a dialog was open", n+2, "zz_made_meanwhile", "")
		time.Sleep(300 * time.Millisecond) // a request too many would have left by now
		if read := asked("POST /api/preview") - reads; read != 1 {
			t.fail("the list was read %d times for one file made while a dialog was open", read)
		}

		_, _ = os.Remove(named), os.Remove(meanwhile)
		front()
		t.expect("files deleted elsewhere", fmt.Sprintf(`return [rows().length === %d && !files().includes("elsewhere") && !files().includes("meanwhile"), "the list shows " + rows().length + " items"];`, n))
	})
}
