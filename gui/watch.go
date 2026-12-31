package gui

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"brr/core"
)

// The folder changes outside the app as well: a file is saved, made,
// renamed or deleted elsewhere. A page asks every little while whether the
// folder still reads as the list shows it. When it does not, the page asks
// for the list again.
//
// The folder is read rather than listened to: listening holds a handle for
// each file of the folder on macOS, and says nothing on many network
// folders. A reading asks the disk what the list asked it, no more.
//
// A reading and a rename by the app take turns. Windows does not rename a
// folder that is open, and one is while it is read: a rename that met a
// reading there would fail.

// Changed says whether the folder holds something else than the list shows.
type Changed struct {
	Changed bool `json:"changed"`
	// Folders is true when a folder came, went or has another name: the
	// tree is then out of date too.
	Folders bool `json:"folders"`
}

// changed reads the folder as the list did and compares the two readings.
// The session is free while the disk is read, so a slow folder holds up no
// other request. A list that was read again meanwhile, by a rename for
// instance, is not compared: the next question is.
func (a *App) changed(ctx context.Context) (out Changed) {
	a.mu.Lock()
	scanned, scans := a.scanned, a.scans
	a.mu.Unlock()
	// What the list was read for, as scan noted it: the folder and the filter.
	folder, filter, read := strings.Cut(scanned, "\x00")
	var sel *core.Select
	if !read || json.Unmarshal([]byte(filter), &sel) != nil {
		return out // no list was read yet
	}
	a.reading.Lock()
	input, problems := core.Scan(ctx, core.ScanOptions{In: []string{folder}, Select: sel})
	a.reading.Unlock()
	if ctx.Err() != nil {
		return out // the page went away: half a reading says nothing
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.scans != scans {
		return out
	}
	was, now := a.input.Files, input.Files
	out.Changed = !slices.EqualFunc(was, now, sameItem) ||
		!slices.EqualFunc(a.scanProblems, problems, func(x, y core.Problem) bool { return x.Message == y.Message })
	out.Folders = out.Changed && !slices.Equal(foldersOf(was), foldersOf(now))
	return out
}

// alone keeps the readings of changed off the folder while the app renames
// in it, until done is called. One that is under way is waited for.
func (a *App) alone() (done func()) {
	a.reading.Lock()
	return a.reading.Unlock
}

// sameItem says whether two readings show the same of an item: where it
// is, its name, kind and size, and when it was made and last written. When
// it was last read is left out: a reading changes that.
func sameItem(x, y core.FileEntry) bool {
	return x.Dir == y.Dir && x.Name == y.Name && x.IsDir == y.IsDir && x.NonRegular == y.NonRegular && x.Size == y.Size &&
		x.ModTime.Equal(y.ModTime) && x.Created.Equal(y.Created)
}

// foldersOf lists the folders of a reading, by path: what the tree shows of it.
func foldersOf(files []core.FileEntry) (out []string) {
	for i := range files {
		if files[i].IsDir {
			out = append(out, files[i].Path())
		}
	}
	return out
}
