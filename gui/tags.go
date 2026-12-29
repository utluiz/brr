package gui

import (
	"time"

	"brr/core"
)

// The tags of a song are read from inside its file, which is slow on a
// network folder. The engine keeps them on the items of one reading of the
// folder, and every reading starts with none: a filter that changes, a
// rename, an undo. So the session keeps them too, by path, and gives them
// back to the items of the next reading.
//
// A file that changed since is told by its size and its date, and is read
// again. Refresh forgets them all: it is how to ask for a file to be read
// again when neither shows that it changed.

// songTags is what was read from a song, and the size and date its file
// had then.
type songTags struct {
	size     int64
	modified time.Time
	tags     *core.AudioTags
}

// maxSongTags bounds what a long session keeps. Past it the session starts
// again with the songs of the list on show.
const maxSongTags = 50000

// giveTags gives the items of a new reading of the folder the tags that
// were read before, where the file is still the same.
func (a *App) giveTags() {
	if len(a.tags) == 0 {
		return
	}
	for i := range a.input.Files {
		entry := &a.input.Files[i]
		if kept, ok := a.tags[entry.Path()]; ok && !entry.IsDir && kept.size == entry.Size && kept.modified.Equal(entry.ModTime) {
			entry.Audio = kept.tags
		}
	}
}

// keepTags remembers the tags that the items of the list have by now.
func (a *App) keepTags() {
	if len(a.tags) > maxSongTags {
		a.tags = nil
	}
	for i := range a.input.Files {
		entry := &a.input.Files[i]
		if entry.Audio == nil {
			continue
		}
		if a.tags == nil {
			a.tags = map[string]songTags{}
		}
		a.tags[entry.Path()] = songTags{size: entry.Size, modified: entry.ModTime, tags: entry.Audio}
	}
}

// moveTags follows the songs to their new names, as moveSelection does
// for the selection: a rename changes neither the size nor the date of a
// file, so its tags are found again under the new path.
func (a *App) moveTags(moved map[string]string, undo bool) {
	if len(a.tags) == 0 {
		return
	}
	next := make(map[string]songTags, len(a.tags))
	for path, kept := range a.tags {
		next[follow(path, moved, undo)] = kept
	}
	a.tags = next
}

// forgetTags makes the next preview read every song again.
func (a *App) forgetTags() { a.tags = nil }
