package core

import (
	"io/fs"
	"syscall"
)

// hasHiddenAttribute reports whether Windows marks the item as hidden, as
// Explorer's "Hidden" box does. The listing of the folder already carries
// the attributes, so this reads nothing more from the disk.
func hasHiddenAttribute(entry fs.DirEntry) bool {
	info, err := entry.Info()
	if err != nil {
		return false
	}
	data, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return ok && data.FileAttributes&syscall.FILE_ATTRIBUTE_HIDDEN != 0
}
