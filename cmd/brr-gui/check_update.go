package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"brr/core"
)

// The check of Check for Updates… (gui/update.go). GitHub is a stand-in
// that answers what the step tells it to, so nothing leaves this computer,
// and no browser opens: the step notes the page that was asked for.

// checkReleases answers in place of GitHub for the whole check.
var checkReleases = &releases{}

type releases struct {
	mu     sync.Mutex
	status int
	onward string // the address the answer sends on to
	err    error
	asked  int // how often the latest release was asked for
}

func (r *releases) answer(context.Context) (status int, location string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asked++
	return r.status, r.onward, r.err
}

// says sets what GitHub answers from now on: a status and the address it
// sends on to, or a request that does not get through.
func (r *releases) says(status int, onward string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.status, r.onward, r.err = status, onward, err
}

func (r *releases) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.asked
}

// updateStep uses the entry of the menu and its dialog as a person would.
func (h *hands) updateStep() step {
	return h.step("Check for Updates… of the application menu, under About brr, asks for the latest release only when it is chosen: it says that a later one can be downloaded and a click opens its page, "+
		"that the app is up to date when there is none, and why when GitHub does not answer; a click on Close puts it away", func(t *trial) {
		const entry = "Check for Updates…"
		if bar := menuBar(); !strings.Contains(bar, core.ProgramName+" > [About "+core.ProgramName+" | "+entry+" | - | ") {
			t.fail("the application menu does not hold %q under About: %s", entry, bar)
		}
		if n := checkReleases.count(); n != 0 {
			t.fail("the latest release was asked for %d times before the entry was chosen", n)
		}

		// The check runs from the source, or is a build with any number: here it is version 1.4.0.
		session := t.s.session
		about, browser := session.About, session.OpenURL
		defer func() { session.About, session.OpenURL = about, browser }()
		session.About.Version = "1.4.0"
		var mu sync.Mutex
		var pages []string
		session.OpenURL = func(address string) error {
			mu.Lock()
			defer mu.Unlock()
			pages = append(pages, address)
			return nil
		}
		opened := func() string {
			mu.Lock()
			defer mu.Unlock()
			return strings.Join(pages, " ")
		}

		const dialog = `document.querySelector("dialog.updates")`
		part := func(id string) string { return `document.querySelector("#updates-` + id + `")` }
		// shows waits for the dialog to say this, with or without the button that opens the page.
		shows := func(what, title, says string, button, bad bool, more string) {
			t.expect(what, fmt.Sprintf(`
				const dialog = %s;
				if (!dialog?.open) return [false, "nothing opened"];
				const title = %s, says = %s, open = %s;
				return [title.textContent === %q && says.textContent === %q && open.hidden === %v && says.classList.contains("bad") === %v
					&& dialog.scrollWidth <= dialog.clientWidth%s,
					"it says: " + dialog.innerText.replace(/\s+/g, " ").trim() + "; the button that opens the page is " + (open.hidden ? "hidden" : "on show")
					+ "; the keyboard is on " + (document.activeElement.id || document.activeElement.tagName)];`,
				dialog, part("title"), part("says"), part("open"), title, says, !button, bad, more))
		}
		closes := func() {
			t.click(t.at(part("close"), 0.5), 0)
			t.expect("a click on Close", `return [!`+dialog+`.open, "it is still open"];`)
		}

		// A later release: the dialog names it, and the button opens its page.
		checkReleases.says(302, "https://github.com/utluiz/brr/releases/tag/v1.5.0", nil)
		t.inBar(entry)
		shows("a later release", "A newer version is available", "brr 1.5.0 can be downloaded from its release page. This is version 1.4.0.", true, false,
			` && says.querySelector("b.brr")?.textContent === "`+core.ProgramName+`" && document.activeElement === open`)
		t.picture("updates.png")
		t.click(t.at(part("open"), 0.5), 0)
		const page = "https://github.com/utluiz/brr/releases/latest"
		for deadline := time.Now().Add(5 * time.Second); opened() != page; time.Sleep(50 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.fail("a click on Open Release Page: the browser was asked for %q, want %q", opened(), page)
			}
		}
		closes()

		// No later release: nothing to open.
		checkReleases.says(302, "https://github.com/utluiz/brr/releases/tag/v1.4.0", nil)
		t.inBar(entry)
		shows("the release this program is", "brr is up to date", "This is version 1.4.0. No later version has been released.", false, false,
			` && title.querySelector("b.brr")?.textContent === "`+core.ProgramName+`"`)
		closes()

		// GitHub out of reach: the dialog says so in plain words, and the page can still be opened.
		checkReleases.says(0, "", errors.New("dial tcp: no route to host"))
		t.inBar(entry)
		shows("GitHub out of reach", "Updates could not be checked", "GitHub could not be reached. Check the connection to the internet and try again.", true, true, "")
		t.picture("updates-failed.png")
		closes()

		if n := checkReleases.count(); n != 3 || opened() != page {
			t.fail("the latest release was asked for %d times, want 3; the browser was asked for %q", n, opened())
		}
		t.note("GitHub was a stand-in, asked 3 times, and the browser was asked for %s", page)
	})
}
