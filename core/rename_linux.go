package core

import (
	"errors"

	"golang.org/x/sys/unix"
)

// renameNoReplace renames a file and fails if the new name is taken.
func renameNoReplace(from, to string) error {
	err := unix.Renameat2(unix.AT_FDCWD, from, unix.AT_FDCWD, to, unix.RENAME_NOREPLACE)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, unix.ENOTSUP), errors.Is(err, unix.EINVAL), errors.Is(err, unix.ENOSYS):
		return checkThenRename(from, to)
	}
	return &osLinkError{from, to, err}
}
