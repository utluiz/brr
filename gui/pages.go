package gui

import (
	"time"

	"brr/core"
)

// The page number of a scanned page is read from its picture: a moment for
// each file, and much longer for the pages that are read a second time. As
// with the tags of a song (tags.go), the engine keeps what it read on the
// items of one reading of the folder, and the session keeps it by path for
// the items of the next one, so that a picture is read once.
//
// A file that changed since is told by its size and its date, and is read
// again. What was read is forgotten when another folder is opened, and
// when Refresh asks for everything to be read again. It is not forgotten
// with time: it is a few numbers for each page, and reading them again
// costs the wait that it saves.

// pageRead is what was read of a scanned page, and the size and date its
// file had then.
type pageRead struct {
	size     int64
	modified time.Time
	read     *core.PageRead
}

// maxPageReads bounds what a long session keeps. Past it the session
// starts again with the pages of the list on show.
const maxPageReads = 50000

// givePages gives the items of a new reading of the folder what was read
// of their pictures before, where the file is still the same.
func (a *App) givePages() {
	if len(a.pages) == 0 {
		return
	}
	for i := range a.input.Files {
		entry := &a.input.Files[i]
		if kept, ok := a.pages[entry.Path()]; ok && !entry.IsDir && !entry.NonRegular && kept.size == entry.Size && kept.modified.Equal(entry.ModTime) {
			entry.Page = kept.read
		}
	}
}

// keepPages remembers what the items of the list have of their pictures
// by now.
func (a *App) keepPages() {
	if len(a.pages) > maxPageReads {
		a.pages = nil
	}
	for i := range a.input.Files {
		entry := &a.input.Files[i]
		if entry.Page == nil {
			continue
		}
		if a.pages == nil {
			a.pages = map[string]pageRead{}
		}
		a.pages[entry.Path()] = pageRead{size: entry.Size, modified: entry.ModTime, read: entry.Page}
	}
}

// movePages follows the pictures to their new names, as moveTags does for
// the songs: what was read of a page is found again under the new path.
func (a *App) movePages(moved map[string]string, undo bool) {
	if len(a.pages) == 0 {
		return
	}
	next := make(map[string]pageRead, len(a.pages))
	for path, kept := range a.pages {
		next[follow(path, moved, undo)] = kept
	}
	a.pages = next
}

// forgetPages makes the next preview read every picture again: the items
// of the list on show lose what was read of them too.
func (a *App) forgetPages() {
	a.pages = nil
	for i := range a.input.Files {
		a.input.Files[i].Page = nil
	}
}
