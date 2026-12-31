//go:build darwin || linux

package core

import (
	"os"
	"syscall"
)

// fileID is what the system knows an item by, whatever its name: the disk
// it is on, and its number there. Another item that takes the name has
// another number, also when it is as long and has the same date.
func fileID(info os.FileInfo) fileIdentity {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fileIdentity{}
	}
	return fileIdentity{known: true, disk: diskNumber(stat.Dev), number: stat.Ino}
}

// diskNumber takes the number of a disk as each system gives it: with a
// sign on macOS, without one on Linux. It only tells one disk from another.
func diskNumber[N int32 | uint32 | uint64](n N) uint64 { return uint64(n) }
