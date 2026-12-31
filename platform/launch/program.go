//go:build darwin || linux || windows

package launch

import "os"

// isFile reports whether path is a file, not a folder: a program that can
// be started.
func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
