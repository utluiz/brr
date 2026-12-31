//go:build !windows && !darwin

package clitool

import (
	"os"
	"path/filepath"
)

// New returns the tool at path, to be linked in ~/.local/bin: the user's
// own folder for programs, which the desktops' specification names and
// most distributions have terminals search.
func New(path string) *Tool {
	bin := "/usr/local/bin"
	if home, err := os.UserHomeDir(); err == nil {
		bin = filepath.Join(home, ".local", "bin")
	}
	return &Tool{Path: path, Bin: bin, searched: func() []string { return filepath.SplitList(os.Getenv("PATH")) }}
}
