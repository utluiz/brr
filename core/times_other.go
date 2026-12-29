//go:build !darwin && !linux && !windows

package core

import (
	"os"
	"time"
)

func fileTimes(os.FileInfo) (created, accessed time.Time) { return }
