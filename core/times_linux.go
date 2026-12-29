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
		accessed = time.Unix(int64(st.Atim.Sec), int64(st.Atim.Nsec))
	}
	return created, accessed
}
