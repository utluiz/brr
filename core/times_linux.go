package core

import (
	"os"
	"syscall"
	"time"
)

// fileTimes returns when a file was last read. Linux reports no creation
// time through this call, so created is zero.
func fileTimes(info os.FileInfo) (created, accessed time.Time) {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		accessed = time.Unix(st.Atim.Unix())
	}
	return created, accessed
}
