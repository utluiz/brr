//go:build !darwin && !linux && !windows

package core

import (
	"errors"
	"os"
)

// lockFile has no lock to offer on this system: only the runs of one
// program are kept apart.
func lockFile(string) (*os.File, error) { return nil, errors.ErrUnsupported }
