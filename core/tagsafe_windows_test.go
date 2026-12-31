//go:build windows

package core

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// heldOpen opens a file as another program would that lets others read
// it, and with share also write into it, but not give its name away.
func heldOpen(t *testing.T, path string, share uint32) syscall.Handle {
	t.Helper()
	name, err := syscall.UTF16PtrFromString(path)
	must(t, err)
	handle, err := syscall.CreateFile(name, syscall.GENERIC_READ, share, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	must(t, err)
	return handle
}

// A song that another program holds open, as a player does while it
// plays: Windows lets nobody else write into it, or give its name to
// another file. The song is then either left as it was or written whole,
// nothing is left beside it, and once the program lets go the write and
// its undo work.
func TestASongThatAnotherProgramHoldsOpen(t *testing.T) {
	for _, c := range writeWays {
		// Held for reading alone: nothing may write into it. It is refused before anything of it is kept.
		dir := t.TempDir()
		path, original := songFile(t, dir, c.name, c.from)
		undo := filepath.Join(dir, "kept", "undo")
		handle := heldOpen(t, path, syscall.FILE_SHARE_READ)
		if err := writeTags(path, aTitle, undo); err == nil {
			t.Errorf("%s: written into a song that a program holds for reading alone", c.way)
		}
		holds(t, c.way+", held for reading alone", path, original)
		nothingLeft(t, c.way, dir)
		if _, err := os.Stat(undo); err == nil {
			t.Errorf("%s: something was kept for the undo of a write that was refused", c.way)
		}
		must(t, syscall.CloseHandle(handle))

		// Held so that others may write: a change in place goes in, and one
		// that needs the file written anew cannot take the name. Whichever
		// it is, the song is whole.
		handle = heldOpen(t, path, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE)
		err := writeTags(path, aTitle, undo)
		now := mustRead(t, path)
		if title := tagsOf(c.name, now).Title; err == nil && title != "A title" || err != nil && string(now) != string(original) {
			t.Errorf("%s, held so that others may write: %v; the song has %d bytes, had %d, and the title %q", c.way, err, len(now), len(original), title)
		}
		nothingLeft(t, c.way, dir)
		must(t, syscall.CloseHandle(handle))

		// Let go: the write works, or has worked, and the undo gives back the very file.
		must(t, writeTags(path, aTitle, undo))
		if got := tagsOf(c.name, mustRead(t, path)).Title; got != "A title" {
			t.Errorf("%s, let go: the title is %q", c.way, got)
		}
		must(t, restoreTags(path, undo, tagStepKept))
		holds(t, c.way+", after the undo", path, original)
		nothingLeft(t, c.way, dir)
	}
}
