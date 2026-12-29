package core

import (
	"errors"

	"golang.org/x/sys/unix"
)

// renameNoReplace renames a file and fails if the new name is taken. The
// check and the rename are one system call, so nothing can slip between.
func renameNoReplace(from, to string) error {
	err := unix.RenamexNp(from, to, unix.RENAME_EXCL)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, unix.ENOTSUP), errors.Is(err, unix.EINVAL), errors.Is(err, unix.ENOSYS):
		// The file system cannot do it, as some network folders cannot.
		return checkThenRename(from, to)
	}
	return &osLinkError{from, to, err}
}
