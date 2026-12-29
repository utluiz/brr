//go:build !windows

package core

import "io/fs"

// hasHiddenAttribute is for Windows. Elsewhere the name alone hides an item.
func hasHiddenAttribute(fs.DirEntry) bool { return false }
