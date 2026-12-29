package core

import (
	"os"
	"syscall"
	"time"
)

// fileTimes returns when a file was created and last read.
func fileTimes(info os.FileInfo) (created, accessed time.Time) {
	if data, ok := info.Sys().(*syscall.Win32FileAttributeData); ok {
		created = time.Unix(0, data.CreationTime.Nanoseconds())
		accessed = time.Unix(0, data.LastAccessTime.Nanoseconds())
	}
	return created, accessed
}
