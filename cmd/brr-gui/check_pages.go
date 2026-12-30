package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"brr/core"
)

// checkBook stands in for the system's reader of text in pictures, so that
// the pages of a scanned book are tried wherever the check runs: it opens
// no file, and says of a picture the page number that its name is given
// here. While the book is held, a reading waits for its turn.
type checkBook struct {
	mu      sync.Mutex
	numbers map[string]string // by the name of the file
	read    int               // how many pictures it was asked to read
	turns   chan struct{}     // while it is held: one reading goes on for each turn
}

func (b *checkBook) reader(ctx context.Context, path string, _ []core.Part) (core.TextRead, error) {
	b.mu.Lock()
	b.read++
	number, turns := b.numbers[filepath.Base(path)], b.turns
	b.mu.Unlock()
	if turns != nil {
		select {
		case <-turns:
		case <-ctx.Done():
			return core.TextRead{}, ctx.Err()
		}
	}
	// A page of text, and its number alone under it.
	var lines []core.TextLine
	for row := range 20 {
		lines = append(lines, core.TextLine{Text: "the words of one line of the page", X: 0.1, Y: 0.12 + 0.035*float64(row), W: 0.8, H: 0.02})
	}
	lines = append(lines, core.TextLine{Text: number, X: 0.48, Y: 0.93, W: 0.04, H: 0.02})
	return core.TextRead{Width: 1000, Height: 1400, Parts: [][]core.TextLine{lines, nil, nil}}, nil
}

// hold makes the readings wait; free lets them all go on.
func (b *checkBook) hold() {
	b.mu.Lock()
	b.turns = make(chan struct{})
	b.mu.Unlock()
}

func (b *checkBook) free() {
	b.mu.Lock()
	if b.turns != nil {
		close(b.turns)
		b.turns = nil
	}
	b.mu.Unlock()
}

// readings says how many pictures the book was asked to read so far.
func (b *checkBook) readings() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.read
}

// pagesStep names scanned pages after the page number printed on them, and
// looks at the loader that shows while they are read. It uses the page
// alone, no click and no key of the system, so it is tried wherever the
// check runs.
func (h *hands) pagesStep() step {
	return h.step("A rule with {page.number} reads the selected pictures once, behind a loader that is the app's mark at work: "+
		"it says how far the reading is, goes when the names come, and its Stop ends the reading at once", func(t *trial) {
		book := &checkBook{numbers: map[string]string{"zz_scan_1.jpg": "7", "zz_scan_2.jpg": "8", "zz_scan_3.jpg": "9"}}
		session := t.s.session
		read, well := session.ReadText, session.ReadTextWell
		session.ReadText, session.ReadTextWell = book.reader, nil
		var scans []string
		for name := range book.numbers {
			scans = append(scans, filepath.Join(t.folder, name))
		}
		front := func() { t.read(`(window.dispatchEvent(new Event("focus")), "")`) }
		prefixed := t.read(`prefix().value`)
		var n int
		if _, err := fmt.Sscan(t.read(`rows().length`), &n); err != nil || n == 0 {
			t.fail("the list shows no items to start with: %v", err)
		}
		// However the step ends, the window is left as it was found.
		defer func() {
			book.free()
			session.ReadText, session.ReadTextWell = read, well
			for _, scan := range scans {
				_ = os.Remove(scan)
			}
			t.look(fmt.Sprintf(`if (prefix().value !== %[1]q) { prefix().value = %[1]q; prefix().dispatchEvent(new Event("input", { bubbles: true })); } return [true, ""];`, prefixed))
			t.look(`window.dispatchEvent(new Event("focus")); return [true, ""];`)
		}()
		for _, scan := range scans {
			if err := os.WriteFile(scan, []byte("a scanned page"), 0o644); err != nil {
				t.fail("cannot make a file: %v", err)
			}
		}
		front()
		t.expect("the scanned pages in the list", fmt.Sprintf(`return [rows().length === %d && files().includes("zz_scan_3.jpg"), "the list shows " + rows().length + " items"];`, n+3))
		t.read(fmt.Sprintf(`(mouse(rows()[%d], "mousedown"), mouse(rows()[%d], "mousedown", { shiftKey: true }), "")`, n, n+2))
		t.expect("the scanned pages selected", `return [counted(3), document.querySelector("#counts").textContent];`)

		// What the loader shows, while a reading waits for its turn. A window
		// that is never on show has no size where GTK makes it, 0 by 0 on
		// Linux: nothing has a place in it, so the loader's place is looked
		// at where the window has a size.
		const loader = `
			const busy = document.querySelector("#busy"), card = busy?.querySelector(".busy-card"), mark = busy?.querySelector(".busy-mark");
			const shown = !!busy && !busy.hidden;
			const says = shown ? busy.querySelector("#busy-says").textContent : "";
			const box = card?.getBoundingClientRect(), size = mark?.getBoundingClientRect();
			const drawn = shown && mark.querySelectorAll(".file").length === 8 && !!mark.querySelector(".b") &&
				getComputedStyle(mark.querySelector(".ground")).fill === "rgb(27, 65, 53)" && Math.round(size.width) === 56 && Math.round(size.height) === 56;
			const turns = shown && getComputedStyle(mark.querySelector(".file")).animationName === "busy-turn";
			const sized = innerWidth > 0 && innerHeight > 0;
			const inside = shown && (!sized || (box.left >= 0 && box.top >= 0 && box.right <= innerWidth && box.bottom <= innerHeight &&
				Math.abs((box.left + box.right) / 2 - innerWidth / 2) < 2));
			const stop = shown && !busy.querySelector("#busy-stop").hidden;
			const seen = shown ? "the loader says " + JSON.stringify(says) + "; the mark is " + (drawn ? "drawn" : "not drawn") + " and " + (turns ? "turns" : "stands still") +
				"; it is " + (!sized ? "in a window with no size" : inside ? "in the middle" : "out of place") + "; Stop is " + (stop ? "there" : "not there") : "no loader shows";`

		book.hold()
		t.read(`(prefix().value = "{page.number} ", prefix().dispatchEvent(new Event("input", { bubbles: true })), "")`)
		t.expect("the loader while the pages are read", loader+`
			return [shown && says === "Reading page numbers: 0 of 3" && drawn && turns && inside && stop && card.getAttribute("aria-valuenow") === "0" && card.getAttribute("aria-valuemax") === "3", seen];`)
		if nativeInput {
			t.picture("loader.png")
		}
		book.turns <- struct{}{}
		t.expect("the loader after one page", loader+`return [shown && says === "Reading page numbers: 1 of 3", seen];`)
		book.free()
		const named = `files().includes("7 zz_scan_1.jpg") && files().includes("8 zz_scan_2.jpg") && files().includes("9 zz_scan_3.jpg")`
		t.expect("the names once the pages are read", loader+`return [!shown && `+named+`, seen + "; the names: " + files().slice(-160)];`)
		if got := book.readings(); got != 3 {
			t.fail("%d pictures were read for three pages", got)
		}

		// Another rule on the same pages reads nothing again.
		t.read(`(prefix().value = "p{page.number:3} ", prefix().dispatchEvent(new Event("input", { bubbles: true })), "")`)
		t.expect("the names of another rule", `return [files().includes("p007 zz_scan_1.jpg") && files().includes("p009 zz_scan_3.jpg"), "the names: " + files().slice(-160)];`)
		if got := book.readings(); got != 3 {
			t.fail("%d pictures were read by the time a second rule used the pages", got)
		}

		// Refresh reads them again, and Stop ends that: the pages that were
		// not read say so, and nothing is renamed.
		book.hold()
		t.s.app.Event.Emit("refresh")
		t.expect("the loader after Refresh", loader+`return [shown && says === "Reading page numbers: 0 of 3" && stop, seen];`)
		t.look(`document.querySelector("#busy-stop").click(); return [true, ""];`)
		t.expect("the list after Stop", loader+`
			const unread = rows().filter((row) => row.classList.contains("conflict") && /not read/.test(row.lastChild.title)).length;
			return [!shown && unread === 3 && document.querySelector("#rename").disabled, seen + "; " + unread + " pages say that they were not read; Rename is " + (document.querySelector("#rename").disabled ? "off" : "on")];`)
		book.free()
		t.read(`(prefix().value = "{page.number} ", prefix().dispatchEvent(new Event("input", { bubbles: true })), "")`)
		t.expect("the names once the pages are read after all", loader+`return [!shown && `+named+`, seen + "; the names: " + files().slice(-160)];`)
		if got := book.readings(); got != 9 {
			t.fail("%d pictures were read in all: three pages, read once, stopped once, and read once more", got)
		}
	})
}
