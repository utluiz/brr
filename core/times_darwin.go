package core

import (
	"os"
	"syscall"
	"time"
)

// fileTimes returns when a file was created and last read.
func fileTimes(info os.FileInfo) (created, accessed time.Time) {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		created = time.Unix(st.Birthtimespec.Sec, st.Birthtimespec.Nsec)
		accessed = time.Unix(st.Atimespec.Sec, st.Atimespec.Nsec)
	}
	return created, accessed
}
