package core

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// renameNoReplace renames a file and fails if the new name is taken:
// MoveFileEx without MOVEFILE_REPLACE_EXISTING.
func renameNoReplace(from, to string) error {
	fromPtr, err := windows.UTF16PtrFromString(longPath(from))
	if err != nil {
		return err
	}
	toPtr, err := windows.UTF16PtrFromString(longPath(to))
	if err != nil {
		return err
	}
	err = windows.MoveFileEx(fromPtr, toPtr, 0)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, windows.ERROR_ALREADY_EXISTS), errors.Is(err, windows.ERROR_FILE_EXISTS):
		return &osLinkError{from, to, os.ErrExist}
	}
	return &osLinkError{from, to, err}
}

// longPath returns the form of a path that may exceed 260 characters,
// for local drives and for network shares.
func longPath(path string) string {
	if len(path) < 248 || strings.HasPrefix(path, `\\?\`) {
		return path
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	if strings.HasPrefix(abs, `\\`) {
		return `\\?\UNC\` + abs[2:]
	}
	return `\\?\` + abs
}
