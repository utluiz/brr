package core

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
)

// running keeps two runs of this program apart. It also works where the
// lock file cannot be made.
var running sync.Mutex

// errLocked says that another program holds the lock file.
var errLocked = errors.New("the lock is held")

// lockRuns takes the lock that Apply and Undo share, so that only one of
// them works at a time: two at once could move the same files, and an
// Undo could read a journal that is still being written. It does not
// wait. free is false when another run holds the lock, in this program or
// in another one; otherwise release gives the lock back.
//
// The lock is on a file in the state folder, and the system drops it when
// the program ends, so a run that dies leaves nothing to clean up. A lock
// file that cannot be made stops nothing: then the state folder cannot be
// written, where the journal refuses the run, or it has no locks at all.
func lockRuns() (release func(), free bool) {
	if !running.TryLock() {
		return nil, false
	}
	var file *os.File
	if dir := StateDir(); os.MkdirAll(dir, 0o700) == nil {
		var err error
		if file, err = lockFile(filepath.Join(dir, "lock")); errors.Is(err, errLocked) {
			running.Unlock()
			return nil, false
		}
	}
	return func() {
		if file != nil {
			file.Close() // closing gives the lock back
		}
		running.Unlock()
	}, true
}

// busy is the answer to a run that found the lock taken.
func busy() Problem {
	return problem("rename.busy", "",
		Message{"problem.rename.busy", "Another rename is running. Wait for it to finish.", "Shown when a rename or an undo is asked for while another rename or undo is still working."})
}
